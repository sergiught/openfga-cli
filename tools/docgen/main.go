// Command docgen generates the per-command MDX reference pages for the docs
// site (docs/site/src/content/docs/reference) from the live cobra tree, so the
// published reference can never drift from the binary. Pages are wiped and
// fully regenerated on every run; never hand-edit the output.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"charm.land/log/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/command/base"
	"github.com/sergiught/openfga-cli/internal/config"
)

// groupChildOrder is the sidebar order of the first child page within a command
// group. It sits well above the number of top-level commands so that a group's
// own overview page (index.mdx, whose order is its top-level rank) always sorts
// first inside the group's dropdown.
const groupChildOrder = 100

func main() {
	out := flag.String("out", "docs/site/src/content/docs/reference", "output directory for generated MDX pages")
	rec := flag.String("recordings", "docs/site/public/recordings", "directory holding <slug>.webm demo recordings")
	flag.Parse()
	if err := run(*out, *rec); err != nil {
		fmt.Fprintln(os.Stderr, "docgen:", err)
		os.Exit(1)
	}
}

func run(out, rec string) error {
	root := buildTree()
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "index.mdx"), renderIndex(root), 0o644); err != nil {
		return err
	}
	for i, cmd := range visibleCommands(root) {
		if err := emit(cmd, out, rec, i+1); err != nil {
			return err
		}
	}
	return nil
}

// buildTree constructs the full ofga command tree without loading any user
// config. InitDefaultCompletionCmd is normally called during Execute, so call
// it here to make the completion subcommands visible to the walk.
func buildTree() *cobra.Command {
	c := cli.New(log.New(io.Discard), config.New(), "docs")
	root := base.New(c).Command()
	root.InitDefaultCompletionCmd()
	return root
}

// emit writes the page(s) for one top-level command under its own directory:
// a childless command gets a single index.mdx (rendered as a one-item sidebar
// group); a command with children gets a group index plus one page per child.
func emit(cmd *cobra.Command, out, rec string, order int) error {
	dir := filepath.Join(out, cmd.Name())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	children := visibleCommands(cmd)
	if len(children) == 0 {
		// A childless top-level command still becomes a directory so the sidebar
		// renders it as a one-item group (a bold "<name>" header expanding to the
		// "ofga <name>" page) that matches the multi-command groups, rather than a
		// bare link. Both <name>.mdx and <name>/index.mdx route to /reference/<name>/,
		// so this keeps the URL and every link to it unchanged.
		page := renderLeafPage(cmd, hasRecording(rec, cmd), 4, order)
		return os.WriteFile(filepath.Join(dir, "index.mdx"), page, 0o644)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.mdx"), renderGroupIndex(cmd, order), 0o644); err != nil {
		return err
	}
	for i, child := range children {
		// Starlight uses the group index's sidebar order for both the group's
		// position among its siblings and the index's position inside the group,
		// so the index keeps its top-level rank (order). Offsetting the children
		// past that rank range makes the "ofga <group>" overview sort first in
		// the dropdown while leaving the group's outer position untouched.
		page := renderLeafPage(child, hasRecording(rec, child), 4, groupChildOrder+i)
		if err := os.WriteFile(filepath.Join(dir, child.Name()+".mdx"), page, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func hasRecording(rec string, cmd *cobra.Command) bool {
	_, err := os.Stat(filepath.Join(rec, slug(cmd)+".webm"))
	return err == nil
}

// slug turns "ofga stores create" into "stores-create".
func slug(cmd *cobra.Command) string {
	path := strings.Fields(cmd.CommandPath())
	return strings.Join(path[1:], "-")
}

func visibleCommands(cmd *cobra.Command) []*cobra.Command {
	out := []*cobra.Command{}
	for _, c := range cmd.Commands() {
		if c.Hidden || c.Name() == "help" || c.IsAdditionalHelpTopicCommand() {
			continue
		}
		out = append(out, c)
	}
	return out
}

// flagPattern matches a --flag in prose, with the character before it.
var flagPattern = regexp.MustCompile(`(^|[\s("'/])(--[a-z][a-z0-9-]*)`)

// escapeMDX escapes characters MDX would treat as JSX in prose positions, and
// writes flags as inline code: Markdown would turn their -- into a dash.
func escapeMDX(s string) string {
	s = strings.ReplaceAll(s, "{", `\{`)
	s = strings.ReplaceAll(s, "<", `\<`)
	return flagPattern.ReplaceAllString(s, "$1`$2`")
}

// helpText renders a command's long help as MDX. Prose is escaped. Indented
// lines become a code block, copied as they are, because MDX doesn't read an
// indent as code. An indented list stays a list.
func helpText(s string) string {
	out := []string{}
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := 0; i < len(lines); {
		text := strings.TrimLeft(lines[i], " \t")
		indent := strings.TrimSuffix(lines[i], text)
		end := i + 1
		for indent != "" && end < len(lines) && strings.TrimLeft(lines[end], " \t") != lines[end] {
			end++
		}
		code := indent != "" && !strings.HasPrefix(text, "- ")
		if code {
			out = append(out, "```")
		}
		for _, line := range lines[i:end] {
			if code {
				out = append(out, strings.TrimPrefix(line, indent))
			} else {
				out = append(out, escapeMDX(line))
			}
		}
		if code {
			out = append(out, "```")
		}
		i = end
	}
	return strings.Join(out, "\n")
}

// bareURLPattern matches bare http(s) URLs (e.g. inside a flag's default-value
// hint) so they can be wrapped as inline code instead of left as plain text,
// which Markdown would otherwise autolink.
var bareURLPattern = regexp.MustCompile(`https?://[^\s)]+`)

// escapeBareURLs wraps bare URLs in backticks so table cells render them as
// inline code rather than live links.
func escapeBareURLs(s string) string {
	return bareURLPattern.ReplaceAllString(s, "`$0`")
}

// escapeCell prepares a string for use inside a Markdown table cell: escape
// MDX-sensitive characters, escape the table's own `|` delimiter, then wrap
// any bare URL as inline code.
func escapeCell(s string) string {
	return escapeBareURLs(strings.ReplaceAll(escapeMDX(s), "|", `\|`))
}

func frontmatter(cmd *cobra.Command, order int) string {
	return fmt.Sprintf("---\ntitle: %q\ndescription: %q\nsidebar:\n  order: %d\n---\n",
		cmd.CommandPath(), cmd.Short, order)
}

func renderLeafPage(cmd *cobra.Command, recording bool, ups, order int) []byte {
	var b strings.Builder
	b.WriteString(frontmatter(cmd, order))
	b.WriteString("\n")
	if recording {
		rel := strings.Repeat("../", ups) + "components/CommandDemo.astro"
		fmt.Fprintf(&b, "import CommandDemo from '%s';\n\n", rel)
	}
	desc := cmd.Long
	if desc == "" {
		desc = cmd.Short
	}
	b.WriteString(helpText(desc) + "\n")
	if recording {
		fmt.Fprintf(&b, "\n<CommandDemo slug=%q />\n", slug(cmd))
	}

	subs := visibleCommands(cmd)
	usage := cmd.UseLine()
	if !cmd.Runnable() && len(subs) > 0 {
		usage = cmd.CommandPath() + " [command]"
	}
	b.WriteString("\n## Usage\n\n```sh\n" + usage + "\n```\n")

	b.WriteString(examples(cmd))

	if rows := flagRows(cmd.NonInheritedFlags()); len(rows) > 0 {
		b.WriteString("\n## Flags\n\n" + flagTable(rows))
	}

	// Commands below this page's level get no page of their own, so they are
	// documented here.
	if len(subs) > 0 {
		b.WriteString("\n## Subcommands\n")
		for _, sub := range subs {
			b.WriteString(subcommandSection(sub))
		}
	}

	if global := cmd.InheritedFlags(); global.HasAvailableFlags() {
		b.WriteString("\n<details>\n<summary>Global flags</summary>\n\n```\n")
		b.WriteString(strings.TrimRight(global.FlagUsages(), "\n"))
		b.WriteString("\n```\n\n</details>\n")
	}

	if cmd.HasParent() && cmd.Parent().HasParent() {
		siblings := []string{}
		for _, s := range visibleCommands(cmd.Parent()) {
			if s == cmd {
				continue
			}
			siblings = append(siblings, fmt.Sprintf("- [%s](../%s/)", escapeMDX(s.CommandPath()), s.Name()))
		}
		if len(siblings) > 0 {
			b.WriteString("\n## Related\n\n" + strings.Join(siblings, "\n") + "\n")
		}
	}
	return []byte(b.String())
}

// examples is the Examples section, or nothing for a command without any.
func examples(cmd *cobra.Command) string {
	if cmd.Example == "" {
		return ""
	}
	return "\n## Examples\n\n```sh\n" + dedent(cmd.Example) + "\n```\n"
}

// dedent drops the two spaces that indent every example line for --help.
func dedent(example string) string {
	lines := strings.Split(strings.TrimRight(example, "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimPrefix(line, "  ")
	}
	return strings.Join(lines, "\n")
}

// subcommandSection documents one subcommand: description, usage, examples
// and its own flags.
func subcommandSection(cmd *cobra.Command) string {
	var b strings.Builder
	desc := cmd.Long
	if desc == "" {
		desc = cmd.Short
	}
	fmt.Fprintf(&b, "\n### %s\n\n%s\n", escapeMDX(cmd.CommandPath()), helpText(desc))
	b.WriteString("\n```sh\n" + cmd.UseLine() + "\n```\n")
	if cmd.Example != "" {
		b.WriteString("\n**Examples**\n\n```sh\n" + dedent(cmd.Example) + "\n```\n")
	}
	if rows := flagRows(cmd.NonInheritedFlags()); len(rows) > 0 {
		b.WriteString("\n" + flagTable(rows))
	}
	return b.String()
}

func flagTable(rows []string) string {
	return "| Flag | Description | Default |\n| --- | --- | --- |\n" + strings.Join(rows, "\n") + "\n"
}

func flagRows(fs *pflag.FlagSet) []string {
	rows := []string{}
	fs.VisitAll(func(f *pflag.Flag) {
		if f.Name == "help" || f.Hidden {
			return
		}
		name := "`--" + f.Name + "`"
		if f.Shorthand != "" {
			name = "`-" + f.Shorthand + ", --" + f.Name + "`"
		}
		def := f.DefValue
		if def == "" {
			def = " "
		} else {
			def = "`" + def + "`"
		}
		usage := escapeCell(f.Usage)
		rows = append(rows, fmt.Sprintf("| %s | %s | %s |", name, usage, def))
	})
	return rows
}

func renderGroupIndex(cmd *cobra.Command, order int) []byte {
	var b strings.Builder
	b.WriteString(frontmatter(cmd, order))
	b.WriteString("\n")
	desc := cmd.Long
	if desc == "" {
		desc = cmd.Short
	}
	b.WriteString(helpText(desc) + "\n")
	// A group that also runs on its own with an argument (ofga mappings [file])
	// shows that form here, since no child page does. The other groups only
	// print their help when run bare.
	if cmd.Runnable() && cmd.Use != cmd.Name() {
		b.WriteString("\n## Usage\n\n```sh\n" + cmd.UseLine() + "\n" + cmd.CommandPath() + " [command]\n```\n")
		b.WriteString(examples(cmd))
		b.WriteString("\n## Commands\n")
	}
	b.WriteString("\n| Command | Description |\n| --- | --- |\n")
	for _, child := range visibleCommands(cmd) {
		fmt.Fprintf(&b, "| [%s](%s/) | %s |\n", child.Name(), child.Name(), escapeCell(child.Short))
	}
	return []byte(b.String())
}

func renderIndex(root *cobra.Command) []byte {
	var b strings.Builder
	b.WriteString("---\ntitle: \"Command reference\"\ndescription: \"Every ofga command, with a demo recording for each.\"\nsidebar:\n  order: 0\n  label: Overview\n---\n\n")
	b.WriteString("Generated from the CLI itself with `make docs-reference` — it cannot drift from the binary.\n")
	b.WriteString("\n| Command | Description |\n| --- | --- |\n")
	for _, cmd := range visibleCommands(root) {
		// Starlight routes both reference/api.mdx and reference/stores/index.mdx
		// to a trailing-slash URL, so leaves and groups share the same link form.
		fmt.Fprintf(&b, "| [%s](%s/) | %s |\n", cmd.Name(), cmd.Name(), escapeCell(cmd.Short))
	}
	return []byte(b.String())
}
