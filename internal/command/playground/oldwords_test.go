package playground

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// oldWords are the second names a thing once had, each with what the screens
// call it.
var oldWords = []struct {
	old *regexp.Regexp
	use string
}{
	{regexp.MustCompile(`(?i)\b(symbols?|glyphs?)\b`), "icons"},
	{regexp.MustCompile(`(?i)\b(side panel|details? pane|detail section|the detail)\b`), "details"},
	{regexp.MustCompile(`(?i)\bephemeral\b`), "say that it ends when you quit"},
	{regexp.MustCompile(`(?i)\bauth method\b|^Auth$`), "Sign-in"},
	{regexp.MustCompile(`\bKeybindings\b`), "Help"},
	{regexp.MustCompile(`(?i)\bcannot\b`), "can't for what is not possible, could not for what happened"},
	{regexp.MustCompile(`(?i)\bfailed to\b`), "could not"},
	{regexp.MustCompile(`— \(auto\)`), "not set, chosen for you"},
	{regexp.MustCompile(`back, after clearing`), "clear the filter, then go back"},
	{regexp.MustCompile(`blank clears`), "empty all fields to see everything"},
}

// rightAsItIs are texts that hold an old word and are not drawn: what a server's
// error is matched against, and what only a plain command prints.
var rightAsItIs = []string{
	"cannot write a tuple which already exists",
	"cannot fetch token",
	"cannot remove the active profile %q; switch first",
	"unknown auth method %q (use none, api_token, client_credentials or private_key_jwt)",
	"weighted graph cannot be built",
	// What the expression library says, which faultWords puts in other words.
	"^cannot fetch (.+) from <nil>$",
	"invalid operation: cannot call nil",
	// Only `ofga mappings drift` and `backfill` print these.
	"work file at %s cannot be reused (%s); reading the whole store",
	"--store-read cannot be used with --resume: a resumed run reuses the store read it saved",
}

func refuseOldWords(t *testing.T, where, text string) {
	t.Helper()
	if slices.Contains(rightAsItIs, text) {
		return
	}
	for _, w := range oldWords {
		if hit := w.old.FindString(text); hit != "" {
			t.Errorf("%s: %q in %q: use %s", where, hit, text, w.use)
		}
	}
}

// Every text written in the code of both programs, and of what they draw from,
// so that a message no test brings up is read too.
func TestNoTextUsesAnOldWord(t *testing.T) {
	for _, root := range []string{".", "../mapping", "../../ui", "../../mapping", "../../optimize", "../../config", "../../clierr"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case d.IsDir() && (d.Name() == "testdata" || d.Name() == "snapshot"):
				return fs.SkipDir
			case d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go"):
				return nil
			}
			files := token.NewFileSet()
			f, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.KeyValueExpr:
					// "words" is what the palette is searched by.
					key, ok := n.Key.(*ast.Ident)
					return !ok || key.Name != "words"
				case *ast.CallExpr:
					// The log is not a screen.
					fn, ok := n.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					on, ok := fn.X.(*ast.SelectorExpr)
					return !ok || on.Sel.Name != "Logger"
				case *ast.BasicLit:
					if s, err := strconv.Unquote(n.Value); err == nil && n.Kind == token.STRING {
						refuseOldWords(t, files.Position(n.Pos()).String(), s)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// The screens themselves, for what they draw from further off.
func TestNoScreenUsesAnOldWord(t *testing.T) {
	configtest.Isolate(t)
	states := walkStates(t)
	for _, name := range slices.Sorted(maps.Keys(states)) {
		m := states[name](t, 150, 42)
		for row := range strings.SplitSeq(ansi.Strip(m.View().Content), "\n") {
			row = strings.ReplaceAll(row, "anne-cannot-view", "") // a test's name
			refuseOldWords(t, name, row)
		}
		for row := range strings.SplitSeq(ansi.Strip(m.helpBody()), "\n") {
			refuseOldWords(t, "? on "+name, row)
		}
	}
}
