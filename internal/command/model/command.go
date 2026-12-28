// Package model implements `ofga model`: write, list, inspect, and visualize
// authorization models (including a colored relation graph).
package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	transformer "github.com/openfga/language/pkg/go/transformer"
	"github.com/spf13/cobra"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/cmdmeta"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/output"
	"github.com/sergiught/openfga-cli/internal/readlimit"
	"github.com/sergiught/openfga-cli/internal/style"
)

// Command is the `model` command group.
type Command struct {
	cli *cli.CLI
	cmd *cobra.Command
}

// New builds the model command group.
func New(cli *cli.CLI) *Command {
	c := &Command{cli: cli}
	c.cmd = &cobra.Command{
		Use:     "model",
		Aliases: []string{"models"},
		RunE:    cli.GroupRunE,
		Short:   "Write, inspect and visualize authorization models",
		// The group itself takes no flags; let unknown ones pass through so a
		// typo'd subcommand carrying a flag (`model transform --file x`) reports
		// "unknown command transform" rather than "unknown flag: --file".
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
	}
	c.RegisterSubCommands()
	return c
}

// Command returns the cobra command.
func (c *Command) Command() *cobra.Command { return c.cmd }

// RegisterSubCommands wires the model sub-commands.
func (c *Command) RegisterSubCommands() {
	c.cmd.AddCommand(
		cmdmeta.Set(c.writeCmd(), cmdmeta.Meta{RequiresStore: true, Mutates: true}),
		cmdmeta.Set(c.listCmd(), cmdmeta.Meta{RequiresStore: true}),
		cmdmeta.Set(c.getCmd(), cmdmeta.Meta{RequiresStore: true}),
		cmdmeta.Set(c.latestCmd(), cmdmeta.Meta{RequiresStore: true}),
		cmdmeta.Set(c.graphCmd(), cmdmeta.Meta{RequiresStore: true}),
		cmdmeta.Set(c.testCmd(), cmdmeta.Meta{}),
		cmdmeta.Set(c.optimizeCmd(), cmdmeta.Meta{}),
		cmdmeta.Set(c.diffCmd(), cmdmeta.Meta{}),
	)
}

func (c *Command) writeCmd() *cobra.Command {
	var (
		file   string
		dryRun bool
	)
	cmd := &cobra.Command{
		Use:     "write --file <model>",
		Aliases: []string{"create"},
		Short:   "Write a new authorization model from a JSON or DSL (.fga) file",
		Example: `  ofga model write --file model.json
  ofga model write --file model.fga
  cat model.fga | ofga model write --file -`,
		Long: "Write a new authorization model. The file may be the model JSON (schema_version and type_definitions, as produced by `fga model transform` or the OpenFGA API) or the `.fga` DSL, which is transformed to JSON automatically. The format is chosen by file extension (.json/.fga), falling back to content sniffing for stdin.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var data []byte
			var err error
			if file == "-" {
				data, err = readlimit.All(cmd.InOrStdin(), readlimit.Document, "model from stdin")
			} else {
				data, err = readlimit.File(file, readlimit.Document, "model file")
			}
			if err != nil {
				return fmt.Errorf("read model: %w", err)
			}
			jsonData, err := modelInputToJSON(data, file)
			if err != nil {
				return err
			}
			var req openfga.WriteAuthorizationModelRequest
			if err := json.Unmarshal(jsonData, &req); err != nil {
				return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("parse model: %w", err))
			}
			if req.SchemaVersion == "" {
				req.SchemaVersion = "1.1"
			}
			if dryRun {
				if c.cli.JSON || c.cli.YAML {
					return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]any{
						"dry_run": true, "schema_version": req.SchemaVersion, "type_definitions": len(req.TypeDefinitions),
					})
				}
				if output.Plain {
					return output.KeyValues(cmd.OutOrStdout(), [][2]string{
						{"dry_run", "true"},
						{"schema_version", req.SchemaVersion},
						{"type_definitions", fmt.Sprint(len(req.TypeDefinitions))},
					})
				}
				output.Infof(cmd.ErrOrStderr(), "would write authorization model (schema %s, %d type definitions)",
					req.SchemaVersion, len(req.TypeDefinitions))
				return nil
			}
			cl, _, err := c.cli.ClientWithStore()
			if err != nil {
				return err
			}
			res, err := cl.AuthorizationModels.Write(cmd.Context(), &req)
			if err != nil {
				return err
			}
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, res)
			}
			output.Successf(cmd.ErrOrStderr(), "wrote authorization model")
			return output.KeyValues(cmd.OutOrStdout(), [][2]string{{"model_id", res.AuthorizationModelID}})
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "path to the model file — JSON or .fga DSL ('-' for stdin)")
	_ = cmd.MarkFlagRequired("file")
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "validate the file and show what would be written without writing it")
	return cmd
}

// modelInputToJSON returns the model as OpenFGA JSON, accepting either the JSON
// format or the .fga DSL. The format is chosen by file extension; extensionless
// or stdin input is sniffed by its first non-space byte ('{' => JSON, else DSL).
func modelInputToJSON(data []byte, path string) ([]byte, error) {
	data = modeltest.TrimBOM(data)
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		return data, nil
	case ".fga":
		return dslToJSON(data)
	}
	if isJSONModel(data) {
		return data, nil
	}
	return dslToJSON(data)
}

// isJSONModel reports whether data looks like a JSON model (first non-space
// byte is '{') rather than DSL.
func isJSONModel(data []byte) bool {
	t := bytes.TrimSpace(data)
	return len(t) > 0 && t[0] == '{'
}

func dslToJSON(data []byte) ([]byte, error) {
	js, err := transformer.TransformDSLToJSON(string(data))
	if err != nil {
		return nil, clierr.WithCode(clierr.CodeUsage, fmt.Errorf("transform model DSL: %w", err))
	}
	return []byte(js), nil
}

func (c *Command) listCmd() *cobra.Command {
	var maxResults int
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List authorization models in the store",
		Example: "  ofga model list",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cli.RejectFlagAliasConflict(cmd, "max-results", "limit"); err != nil {
				return err
			}
			if maxResults < 0 {
				return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("--max-results must be non-negative"))
			}
			cl, _, err := c.cli.ClientWithStore()
			if err != nil {
				return err
			}
			output.Progressf(cmd.ErrOrStderr(), "fetching authorization models…")
			var models []openfga.AuthorizationModel
			for m, err := range cl.AuthorizationModels.All(cmd.Context(), nil) {
				if err != nil {
					return err
				}
				models = append(models, m)
				if maxResults > 0 && len(models) >= maxResults {
					break
				}
			}
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, models)
			}
			if len(models) == 0 {
				output.Infof(cmd.ErrOrStderr(), "no models found")
				return nil
			}
			rows := make([][]string, 0, len(models))
			for i, m := range models {
				marker := ""
				if i == 0 {
					marker = style.Success.Render("latest")
				}
				rows = append(rows, []string{
					output.SanitizeField(m.ID),
					output.SanitizeField(m.SchemaVersion),
					fmt.Sprintf("%d", len(m.TypeDefinitions)),
					marker,
				})
			}
			if err := output.Table(cmd.OutOrStdout(), []string{"MODEL ID", "SCHEMA", "TYPES", ""}, rows); err != nil {
				return err
			}
			if err := output.HumanBlankLine(cmd.OutOrStdout()); err != nil {
				return err
			}
			output.Infof(cmd.ErrOrStderr(), "%d model(s)", len(models))
			return nil
		},
	}
	cmd.Flags().IntVar(&maxResults, "max-results", 0, "cap the total number of models returned (0 = unbounded)")
	cmd.Flags().IntVar(&maxResults, "limit", 0, "alias for --max-results")
	return cmd
}

func (c *Command) getCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "get <model-id>",
		ValidArgsFunction: c.cli.CompleteModelIDs,
		Short:             "Show an authorization model as DSL",
		Example: `  ofga model get 01ARZ3NDEKTSV4RRFFQ69G5FAV
  ofga model get 01ARZ3NDEKTSV4RRFFQ69G5FAV --json`,
		Long: "Fetch one authorization model by ID.\n\n" +
			"Output: the `.fga` DSL by default, the raw model JSON/YAML with --json/--yaml, and a compact model_id/schema/types summary with --plain (or -o table).",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, _, err := c.cli.ClientWithStore()
			if err != nil {
				return err
			}
			m, err := cl.AuthorizationModels.Get(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return c.emitModel(cmd, m)
		},
	}
}

func (c *Command) latestCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "latest",
		Short: "Show the most recent authorization model as DSL",
		Example: `  ofga model latest
  ofga model latest --json`,
		Long: "Fetch the store's most recent authorization model.\n\n" +
			"Output: the `.fga` DSL by default, the raw model JSON/YAML with --json/--yaml, and a compact model_id/schema/types summary with --plain (or -o table).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cl, _, err := c.cli.ClientWithStore()
			if err != nil {
				return err
			}
			m, err := cl.AuthorizationModels.ReadLatest(cmd.Context())
			if err != nil {
				return err
			}
			return c.emitModel(cmd, m)
		},
	}
}

// emitModel renders a single authorization model. The default human format is
// the `.fga` DSL, which is what people read and edit; the raw JSON/YAML is
// emitted only when explicitly requested (--json/--yaml or -o json|yaml), and
// --plain/-o table prints a compact metadata summary for scripts.
func (c *Command) emitModel(cmd *cobra.Command, m *openfga.AuthorizationModel) error {
	switch {
	case c.cli.JSON || c.cli.YAML:
		return output.Emit(cmd.OutOrStdout(), c.cli.YAML, m)
	case c.cli.Plain || c.cli.Output == "table":
		return output.KeyValues(cmd.OutOrStdout(), [][2]string{
			{"model_id", m.ID},
			{"schema", m.SchemaVersion},
			{"types", fmt.Sprintf("%d", len(m.TypeDefinitions))},
		})
	default:
		dsl, err := modelToDSL(m)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), dsl)
		return err
	}
}

// modelToDSL renders an authorization model as its `.fga` DSL text by
// round-tripping through the OpenFGA JSON the transformer expects.
func modelToDSL(m *openfga.AuthorizationModel) (string, error) {
	jsonBytes, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("encode model: %w", err)
	}
	dsl, err := transformer.TransformJSONStringToDSL(string(jsonBytes))
	if err != nil {
		return "", clierr.WithCode(clierr.CodeUsage, fmt.Errorf("transform model to DSL: %w", err))
	}
	if dsl == nil {
		return "", fmt.Errorf("transform model to DSL: empty result")
	}
	return *dsl, nil
}

func (c *Command) graphCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "graph [model-id]",
		ValidArgsFunction: c.cli.CompleteModelIDs,
		Short:             "Render the model as a colored relation graph",
		Example:           "  ofga model graph",
		Long:              "Render an authorization model as a colored tree showing, for each type and relation, the directly-assignable types, implied relations, and inherited (tuple-to-userset) paths. With no argument, the latest model is used.",
		Args:              cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, _, err := c.cli.ClientWithStore()
			if err != nil {
				return err
			}
			var m *openfga.AuthorizationModel
			if len(args) == 1 {
				m, err = cl.AuthorizationModels.Get(cmd.Context(), args[0])
			} else {
				m, err = cl.AuthorizationModels.ReadLatest(cmd.Context())
			}
			if err != nil {
				return err
			}
			g := fga.ParseModel(m)
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, g)
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout(),
				style.Title.Render("Authorization Model "+output.SanitizeField(m.ID))); err != nil {
				return err
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout()); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), g.Render())
			return err
		},
	}
}
