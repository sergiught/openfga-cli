package playground

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// quietStatus lists the status texts that need no toast, as "func: expression",
// with where the person sees what happened.
var quietStatus = map[string]string{
	// The caller of populateTuples pushes what it set.
	`populateTuples: "written — the active filter hides it (press f)"`:                                     "pushed by tuplesLoadedMsg",
	`populateTuples: "written — the / filter hides it"`:                                                    "pushed by tuplesLoadedMsg",
	`populateTuples: "written — beyond the " + itoa(tuplesDisplayCap) + " rows shown (press f to narrow)"`: "pushed by tuplesLoadedMsg",

	`setQueryError: "query failed"`:                                "the answer panel shows the error",
	`dispatch: "query failed"`:                                     "the answer panel shows the error, and out of sight a toast follows",
	`dispatch: strings.ReplaceAll(msg.mode, "-", " ") + " failed"`: "a toast follows, the screen showing another mode",
	`sendQuery: "running " + mode + "…"`:                           "the answer panel says it is running",
	`selectStore: "loaded store " + s.Name`:                        "the header names the store",
	`activateResolved: status`:                                     "a switch: the header names the profile; a save is said by its caller",
	`assertionsKeys: "running assertion…"`:                         "the row shows it is running",
	`assertionsKeys: "resolving assertion…"`:                       "Queries opens and loads",
	`assertionsKeys: "running assertions…"`:                        "the rows show they are running",
	`dispatch: "running assertions…"`:                              "the rows show they are running",
	`dispatch: assertResultWord(msg.result)`:                       "the row shows the verdict",
	`dispatch: strconv.Itoa(msg.results.Summary.Passed) + "/" + strconv.Itoa(msg.results.Summary.Total) + " passed"`: "the tree and its tally show it",
	`toastErr: "connection failed: " + why`:                    "one toast said it, and the header keeps saying it",
	`runSuite: "running tests…"`:                               "the section says it is running",
	`handleTestFileEdited: "saved " + filepath.Base(msg.path)`: "savedFileNote follows the run",
}

// TestNoSilentStatus guards against a message nobody sees: m.status is never
// drawn, so each text given to it has to reach the screen some other way.
func TestNoSilentStatus(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	fset := token.NewFileSet()
	var silent, listed []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		require.NoError(t, err)
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			unsaidStatus(fn.Body.List, nil, func(rhs string, at token.Pos) {
				key := fn.Name.Name + ": " + rhs
				if _, ok := quietStatus[key]; ok {
					listed = append(listed, key)
					return
				}
				silent = append(silent, fset.Position(at).String()+"  "+key)
			})
		}
	}
	assert.Empty(t, silent, "set, and then neither pushed as a toast nor listed in quietStatus")
	for key := range quietStatus {
		assert.True(t, slices.Contains(listed, key), "quietStatus lists %q, which is not there", key)
	}
}

// unsaidStatus calls report for each text given to m.status that no later
// statement reads before the function returns. outer holds what follows each
// enclosing statement, the nearest last.
func unsaidStatus(stmts []ast.Stmt, outer [][]ast.Stmt, report func(string, token.Pos)) {
	for i, s := range stmts {
		rest := append(slices.Clip(outer), stmts[i+1:])
		if as, ok := s.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
			for k, l := range as.Lhs {
				rhs := types.ExprString(as.Rhs[k])
				// The footer draws mutationStatus itself.
				if types.ExprString(l) == "m.status" && rhs != `""` && rhs != "m.mutationStatus" && !statusRead(rest, rhs) {
					report(rhs, as.Pos())
				}
			}
		}
		// The blocks inside s, each followed by what follows s. A function
		// literal returns on its own, so nothing follows it.
		ast.Inspect(s, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				unsaidStatus(n.Body.List, nil, report)
			case *ast.BlockStmt:
				if !slices.ContainsFunc(n.List, isCase) {
					unsaidStatus(n.List, rest, report)
					return false
				}
				return true
			case *ast.CaseClause:
				unsaidStatus(n.Body, rest, report)
			default:
				return true
			}
			return false
		})
	}
}

func isCase(s ast.Stmt) bool {
	_, ok := s.(*ast.CaseClause)
	return ok
}

// statusRead reports whether m.status, or the text it was given, is read by
// what runs next.
func statusRead(follow [][]ast.Stmt, text string) bool {
	for _, stmts := range slices.Backward(follow) {
		for _, s := range stmts {
			read := false
			ast.Inspect(s, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.AssignStmt: // another write is no reader
					for _, r := range n.Rhs {
						read = read || strings.Contains(types.ExprString(r), "m.status")
					}
				case *ast.CallExpr:
					for _, a := range n.Args {
						got := types.ExprString(a)
						read = read || strings.HasPrefix(got, "m.status") ||
							got == text && strings.Contains(types.ExprString(n.Fun), "Push")
					}
				case *ast.BinaryExpr:
					read = read || types.ExprString(n.X) == "m.status"
				}
				return !read
			})
			if read {
				return true
			}
			if _, ok := s.(*ast.ReturnStmt); ok {
				return false
			}
		}
	}
	return false
}
