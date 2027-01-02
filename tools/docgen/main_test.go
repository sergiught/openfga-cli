package main

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func testRoot() *cobra.Command {
	root := &cobra.Command{Use: "ofga", Short: "root"}
	root.PersistentFlags().String("api-url", "", "OpenFGA API URL (overrides profile/env)")

	stores := &cobra.Command{Use: "stores", Short: "Manage stores"}
	create := &cobra.Command{
		Use:     "create <name>",
		Short:   "Create a store",
		Example: "  ofga stores create my-store --use",
		Run:     func(*cobra.Command, []string) {},
	}
	create.Flags().Bool("use", false, "set the new store as the active store")
	hidden := &cobra.Command{Use: "secret", Hidden: true, Run: func(*cobra.Command, []string) {}}
	stores.AddCommand(create, hidden)

	version := &cobra.Command{Use: "version", Short: "Print the version", Run: func(*cobra.Command, []string) {}}
	root.AddCommand(stores, version)
	return root
}

func find(t *testing.T, root *cobra.Command, path ...string) *cobra.Command {
	t.Helper()
	cmd := root
	for _, name := range path {
		next := (*cobra.Command)(nil)
		for _, c := range cmd.Commands() {
			if c.Name() == name {
				next = c
			}
		}
		if next == nil {
			t.Fatalf("command %q not found under %q", name, cmd.Name())
		}
		cmd = next
	}
	return cmd
}

func TestSlug(t *testing.T) {
	root := testRoot()
	if got := slug(find(t, root, "stores", "create")); got != "stores-create" {
		t.Errorf("slug = %q, want stores-create", got)
	}
	if got := slug(find(t, root, "version")); got != "version" {
		t.Errorf("slug = %q, want version", got)
	}
}

func TestVisibleCommandsSkipsHiddenAndHelp(t *testing.T) {
	root := testRoot()
	root.InitDefaultHelpCmd()
	names := []string{}
	for _, c := range visibleCommands(root) {
		names = append(names, c.Name())
	}
	want := []string{"stores", "version"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("visibleCommands = %v, want %v", names, want)
	}
	sub := []string{}
	for _, c := range visibleCommands(find(t, root, "stores")) {
		sub = append(sub, c.Name())
	}
	if strings.Join(sub, ",") != "create" {
		t.Errorf("stores children = %v, want [create]", sub)
	}
}

func TestEscapeMDX(t *testing.T) {
	if got := escapeMDX("create <name> {arg}"); got != `create \<name> \{arg}` {
		t.Errorf("escapeMDX = %q", got)
	}
}

// Markdown turns a bare -- into a dash, so a flag copied from prose would not work.
func TestEscapeMDXWritesFlagsAsCode(t *testing.T) {
	for in, want := range map[string]string{
		"many with --file.":             "many with `--file`.",
		`Stdin ("--file -") has none`:   "Stdin (\"`--file` -\") has none",
		"--json/--report-file <path>":   "`--json`/`--report-file` \\<path>",
		"--a --b":                       "`--a` `--b`",
		"already `--file`, one-way, --": "already `--file`, one-way, --",
	} {
		if got := escapeMDX(in); got != want {
			t.Errorf("escapeMDX(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHelpTextFencesIndentedLines(t *testing.T) {
	in := "Load it with --now:\n\n\tofga x > \"${f[1]}/$(brew --prefix)\"\n\nForms:\n  check <user>\n    more\n\nShapes:\n\n  - a {user}\n    or --file\n"
	want := "Load it with `--now`:\n\n```\nofga x > \"${f[1]}/$(brew --prefix)\"\n```\n\nForms:\n```\ncheck <user>\n  more\n```\n\nShapes:\n\n  - a \\{user}\n    or `--file`"
	if got := helpText(in); got != want {
		t.Errorf("helpText =\n%s\nwant\n%s", got, want)
	}
}

func TestEscapeBareURLs(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "bare URL gets wrapped in backticks",
			in:   "http://localhost:8080",
			want: "`http://localhost:8080`",
		},
		{
			name: "URL followed by a closing paren stops before the paren",
			in:   "(default http://x:8080)",
			want: "(default `http://x:8080`)",
		},
		{
			name: "no URL leaves the string unchanged",
			in:   "set the new store as the active store",
			want: "set the new store as the active store",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := escapeBareURLs(tt.in); got != tt.want {
				t.Errorf("escapeBareURLs(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestRenderLeafPage(t *testing.T) {
	root := testRoot()
	create := find(t, root, "stores", "create")

	page := string(renderLeafPage(create, false, 4, 1))
	for _, want := range []string{
		`title: "ofga stores create"`,
		`description: "Create a store"`,
		"## Usage",
		"ofga stores create <name> [flags]",
		"## Examples",
		"ofga stores create my-store --use",
		"`--use`",
		"set the new store as the active store",
		"Global flags",
		"--api-url",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("leaf page missing %q\n---\n%s", want, page)
		}
	}
	if strings.Contains(page, "CommandDemo") {
		t.Error("leaf page embeds CommandDemo without a recording")
	}

	withRec := string(renderLeafPage(create, true, 4, 1))
	for _, want := range []string{
		`<CommandDemo slug="stores-create" />`,
		"import CommandDemo from '../../../../components/CommandDemo.astro';",
	} {
		if !strings.Contains(withRec, want) {
			t.Errorf("leaf page with recording missing %q", want)
		}
	}
	if strings.Index(withRec, "<CommandDemo") < strings.Index(withRec, "\nCreate a store\n") {
		t.Errorf("the demo comes before the description\n---\n%s", withRec)
	}
}

// Cobra examples are indented for --help, which would show in a code block.
func TestExamplesDropTheHelpIndent(t *testing.T) {
	got := examples(&cobra.Command{Example: "  ofga api GET /stores \\\n    --jq .stores\n\n  ofga version"})
	want := "\n## Examples\n\n```sh\nofga api GET /stores \\\n  --jq .stores\n\nofga version\n```\n"
	if got != want {
		t.Errorf("examples = %q, want %q", got, want)
	}
}

// The sidebar groups the guides by hand, so a new guide could be left out of it.
func TestSidebarListsEveryGuide(t *testing.T) {
	const site = "../../docs/site/"
	config, err := os.ReadFile(site + "astro.config.mjs")
	if err != nil {
		t.Fatal(err)
	}
	guides, err := filepath.Glob(site + "src/content/docs/guide/*.mdx")
	if err != nil || len(guides) == 0 {
		t.Fatalf("no guides found: %v", err)
	}
	for _, guide := range guides {
		id := "guide/" + strings.TrimSuffix(filepath.Base(guide), ".mdx")
		if !strings.Contains(string(config), "'"+id+"'") {
			t.Errorf("%s is missing from the sidebar in docs/site/astro.config.mjs", id)
		}
	}
}

// A command three levels down (ofga agent skill install) gets no page of its
// own, so its parent's page documents it: usage, examples and flags.
func TestRenderLeafPageDocumentsSubcommands(t *testing.T) {
	root := &cobra.Command{Use: "ofga"}
	agent := &cobra.Command{Use: "agent", Short: "Agent tools"}
	skill := &cobra.Command{Use: "skill", Short: "Manage the skill"}
	install := &cobra.Command{
		Use:     "install",
		Short:   "Install the skill",
		Example: "  ofga agent skill install --project",
		Run:     func(*cobra.Command, []string) {},
	}
	install.Flags().Bool("project", false, "install into the current project")
	show := &cobra.Command{Use: "show", Short: "Print the skill", Run: func(*cobra.Command, []string) {}}
	skill.AddCommand(install, show)
	agent.AddCommand(skill)
	root.AddCommand(agent)

	page := string(renderLeafPage(skill, false, 4, 1))
	for _, want := range []string{
		"ofga agent skill [command]",
		"## Subcommands",
		"### ofga agent skill install",
		"ofga agent skill install [flags]",
		"ofga agent skill install --project",
		"`--project`",
		"install into the current project",
		"### ofga agent skill show",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q\n---\n%s", want, page)
		}
	}
}

func TestRenderGroupIndex(t *testing.T) {
	root := testRoot()
	page := string(renderGroupIndex(find(t, root, "stores"), 2))
	for _, want := range []string{
		`title: "ofga stores"`,
		"[create](create/)",
		"Create a store",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("group index missing %q\n---\n%s", want, page)
		}
	}
	if strings.Contains(page, "## Usage") {
		t.Errorf("a group that only holds commands got a usage section\n---\n%s", page)
	}
}

// A group that also runs on its own (ofga mappings [file]) keeps the usage and
// examples of that form, which no child page shows.
func TestRenderRunnableGroupIndex(t *testing.T) {
	group := &cobra.Command{Use: "mappings [file]", Short: "Open the workspace", Example: "  ofga mappings auth0.yaml",
		RunE: func(*cobra.Command, []string) error { return nil }}
	group.AddCommand(&cobra.Command{Use: "validate", Short: "Check a file", RunE: func(*cobra.Command, []string) error { return nil }})
	(&cobra.Command{Use: "ofga"}).AddCommand(group)
	page := string(renderGroupIndex(group, 6))
	for _, want := range []string{"## Usage", "ofga mappings [file]", "## Examples", "ofga mappings auth0.yaml", "[validate](validate/)"} {
		if !strings.Contains(page, want) {
			t.Errorf("runnable group index missing %q\n---\n%s", want, page)
		}
	}
}

func TestRunGeneratesRealTree(t *testing.T) {
	out := filepath.Join(t.TempDir(), "reference")
	rec := t.TempDir()
	if err := os.WriteFile(filepath.Join(rec, "stores-create.webm"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(out, rec); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"index.mdx",
		"api/index.mdx", // childless top-level commands get their own directory too
		"stores/index.mdx",
		"stores/create.mdx",
		"completion/bash.mdx",
		"config/path.mdx",
	} {
		if _, err := os.Stat(filepath.Join(out, p)); err != nil {
			t.Errorf("expected generated file %s: %v", p, err)
		}
	}
	// A childless command must not also leave a flat page beside its directory.
	if _, err := os.Stat(filepath.Join(out, "api.mdx")); err == nil {
		t.Error("childless command api should be a directory (api/index.mdx), not a flat api.mdx")
	}
	b, err := os.ReadFile(filepath.Join(out, "stores", "create.mdx"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `<CommandDemo slug="stores-create" />`) {
		t.Error("stores/create.mdx should embed its recording")
	}
}

// mdLinkPattern matches Markdown link targets: "](target)". It does not
// match the CommandDemo import line (a JS import, not a "](...)" link).
var mdLinkPattern = regexp.MustCompile(`\]\(([^)]+)\)`)

// bareSegmentLinkPattern matches a single bare path segment used by the
// group/root index tables, e.g. "create/" or "stores/".
var bareSegmentLinkPattern = regexp.MustCompile(`^[\w.-]+/$`)

// isRelativeInternalLink reports whether target is one of the relative,
// same-site link forms docgen emits (leaf "## Related" siblings use
// "../sibling/", index tables use bare "child/"), as opposed to an absolute
// http(s) URL or a root-absolute path.
func isRelativeInternalLink(target string) bool {
	if strings.Contains(target, "://") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "/") {
		return false
	}
	return strings.HasPrefix(target, "./") || strings.HasPrefix(target, "../") || bareSegmentLinkPattern.MatchString(target)
}

// linkBaseDir returns the directory relative links in relPath (e.g.
// "query/check.mdx", relative to the generated reference root) resolve
// against, following Starlight's routing: an index page routes to its own
// directory, a leaf page routes to a same-named pseudo-directory one level
// below (its URL has a trailing slash).
func linkBaseDir(relPath string) string {
	slash := filepath.ToSlash(relPath)
	dir := path.Dir(slash)
	name := strings.TrimSuffix(path.Base(slash), ".mdx")
	if name == "index" {
		return dir
	}
	return path.Join(dir, name)
}

// TestGeneratedLinksResolve guards against reference-page link drift: every
// relative internal link the generator emits (leaf "## Related" siblings,
// group index tables, the root index table) must resolve to a page that
// docgen actually generates. starlight-links-validator does not check this
// (relative links are either banned outright or ignored entirely), so this
// is the only thing gating it.
func TestGeneratedLinksResolve(t *testing.T) {
	out := filepath.Join(t.TempDir(), "reference")
	rec := t.TempDir()
	if err := run(out, rec); err != nil {
		t.Fatal(err)
	}

	err := filepath.Walk(out, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(p, ".mdx") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		relPath, err := filepath.Rel(out, p)
		if err != nil {
			return err
		}
		baseDir := linkBaseDir(relPath)

		for _, m := range mdLinkPattern.FindAllStringSubmatch(string(b), -1) {
			target := m[1]
			if !isRelativeInternalLink(target) {
				continue
			}
			resolved := path.Join(baseDir, target)
			leaf := filepath.Join(out, filepath.FromSlash(resolved)+".mdx")
			group := filepath.Join(out, filepath.FromSlash(resolved), "index.mdx")
			if _, err := os.Stat(leaf); err == nil {
				continue
			}
			if _, err := os.Stat(group); err == nil {
				continue
			}
			t.Errorf("%s: link %q resolves to %q, but neither %s nor %s exists", relPath, target, resolved, leaf, group)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
