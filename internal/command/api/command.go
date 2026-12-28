// Package api implements `ofga api`: send a raw request to the OpenFGA API
// using the active profile's connection and authentication.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/cmdmeta"
	"github.com/sergiught/openfga-cli/internal/output"
	"github.com/sergiught/openfga-cli/internal/readlimit"
)

// Command is the `api` command.
type Command struct {
	cli *cli.CLI
	cmd *cobra.Command
}

// New builds the api command.
func New(cli *cli.CLI) *Command {
	c := &Command{cli: cli}
	c.cmd = &cobra.Command{
		Use:   "api <method> <path> [body]",
		Short: "Send a raw request to the OpenFGA API (uses the active profile's auth)",
		Long: "Send an arbitrary request to the OpenFGA API, reusing the active profile's " +
			"URL and authentication (token, client-credentials or private-key JWT).\n\n" +
			"The path is relative to the profile's API URL (e.g. /stores). A JSON body may " +
			"be passed as the third argument, or read from stdin by passing `-` as the body.\n\n" +
			"With --plain, successful response bytes are copied unchanged (with only a final " +
			"newline added when absent), preserving compact JSON for machine pipelines.\n\n" +
			"This is an expert escape hatch: mutating methods are sent directly without " +
			"confirmation or dry-run support.",
		Example: "  ofga api GET /stores\n" +
			"  ofga api GET /stores/<id>/authorization-models\n" +
			`  ofga api POST /stores/<id>/check '{"tuple_key":{"user":"user:anne","relation":"viewer","object":"document:roadmap"}}'` + "\n" +
			`  echo '{"name":"demo"}' | ofga api POST /stores -`,
		Args: cobra.RangeArgs(2, 3),
		RunE: c.run,
	}
	// The method is the caller's choice, so any request may change server state.
	cmdmeta.Set(c.cmd, cmdmeta.Meta{Mutates: true})
	return c
}

// Command returns the cobra command.
func (c *Command) Command() *cobra.Command { return c.cmd }

func (c *Command) run(cmd *cobra.Command, args []string) error {
	method := strings.ToUpper(args[0])
	if err := validateMethod(method); err != nil {
		return err
	}
	path := args[1]
	if err := validatePath(path); err != nil {
		return err
	}

	body, err := requestBody(args, cmd.InOrStdin())
	if err != nil {
		return err
	}

	cl, err := c.cli.Client()
	if err != nil {
		return err
	}
	req, err := cl.NewRequest(cmd.Context(), method, path, body)
	if err != nil {
		return err
	}
	resp, err := cl.BareDo(req)
	if resp != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if err != nil {
		// Non-2xx: the error carries the method/URL, status and API code+message.
		// Under a structured output mode, also emit the server error object on
		// stdout so scripts can capture it (curl-like), in addition to the
		// non-zero exit.
		if c.cli.JSON || c.cli.YAML {
			var er *openfga.ErrorResponse
			if errors.As(err, &er) {
				_ = output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]string{"code": er.Code, "message": er.Message})
			}
		}
		return err
	}
	data, err := readlimit.All(resp.Body, readlimit.APIResponse, "API response")
	if err != nil {
		return err
	}
	return c.write(cmd.OutOrStdout(), data)
}

// requestBody resolves the JSON request body from the third argument, returning
// nil when there is none. A body argument of "-" reads the body from stdin
// (matching the tool's own `--file -` convention); stdin is never consumed
// otherwise, so non-body methods (GET/DELETE/HEAD) don't block on an open pipe.
func requestBody(args []string, stdin io.Reader) (any, error) {
	var raw []byte
	if len(args) == 3 {
		if args[2] == "-" {
			b, err := readlimit.All(stdin, readlimit.Document, "API request body")
			if err != nil {
				return nil, err
			}
			raw = b
		} else {
			raw = []byte(args[2])
		}
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	if !json.Valid(raw) {
		return nil, clierr.WithCode(clierr.CodeUsage, fmt.Errorf("request body is not valid JSON"))
	}
	return json.RawMessage(raw), nil
}

func validateMethod(method string) error {
	if _, err := http.NewRequest(method, "http://localhost", nil); err != nil {
		return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("invalid HTTP method: %w", err))
	}
	return nil
}

var errOtherServer = clierr.WithCode(clierr.CodeUsage,
	errors.New("API path must be relative to the configured server and begin with a single '/'"))

// schemed tells a full URL by the parser's own rule, so also one that it can't
// parse: its error for that one quotes a piece of the password.
var schemed = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

func validatePath(path string) error {
	// Before parsing: the parser's error quotes the whole of what it was given,
	// and a full URL may hold a password.
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || schemed.MatchString(path[1:]) {
		return errOtherServer
	}
	// The SDK drops the "/" and resolves the rest, so that "/https://h" would be
	// another server, and get the credentials.
	ref, err := url.Parse(strings.TrimPrefix(path, "/"))
	if err != nil {
		// The reason alone, up to what it quotes: the whole error quotes the path,
		// query included, and the reason a piece of it.
		reason := err.Error()
		var bad *url.Error
		if errors.As(err, &bad) {
			reason = bad.Err.Error()
		}
		reason, _, _ = strings.Cut(reason, ` "`)
		return clierr.WithCode(clierr.CodeUsage, errors.New("invalid API path: "+reason))
	}
	if ref.Scheme != "" {
		return errOtherServer
	}
	// No server accepts one, and an error that quotes the address would end there.
	if strings.Contains(ref.RawQuery, " ") {
		return clierr.WithCode(clierr.CodeUsage, errors.New("invalid API path: write a space in the query as %20"))
	}
	return nil
}

// write emits the response body: filtered when --jq is set, otherwise raw
// under --json and --plain (for stable, machine-safe piping), converted to
// YAML under --output yaml, one record per line under --output jsonl, and
// pretty-printed JSON for the default human presentation.
func (c *Command) write(w io.Writer, data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	// This command hands back the server's bytes rather than a rendered
	// document, so it has to run the filter itself — every other command gets
	// this from output.Emit.
	if output.JQ != "" {
		var generic any
		if err := json.Unmarshal(data, &generic); err != nil {
			return errors.New("--jq needs a JSON response, but the server returned a body that is not JSON")
		}
		return output.Emit(w, c.cli.YAML, generic)
	}
	if c.cli.YAML {
		var generic any
		if err := json.Unmarshal(data, &generic); err != nil {
			// Not valid JSON (or empty/non-JSON body) — fall through and write
			// the raw bytes rather than failing the whole command over a
			// best-effort format conversion.
			_, err := w.Write(data)
			return err
		}
		return output.YAML(w, generic)
	}
	// Under -o jsonl a JSON body becomes records like any other command's
	// output; anything else is written as-is, as it is for YAML.
	if output.JSONL && json.Valid(data) {
		return output.RawJSONLines(w, data)
	}
	var buf bytes.Buffer
	switch {
	case c.cli.JSON && output.Compact:
		// Agent mode promises one line; json.Compact keeps the server's numbers
		// and key order, which a decode and re-encode would not.
		if json.Compact(&buf, data) == nil {
			data = buf.Bytes()
		}
	case !c.cli.JSON && !c.cli.Plain:
		if json.Indent(&buf, data, "", "  ") == nil {
			data = buf.Bytes()
		}
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		_, err := io.WriteString(w, "\n")
		return err
	}
	return nil
}
