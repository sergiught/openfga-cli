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
// with where the person sees what happened. An entry stands for one assignment.
var quietStatus = map[string]string{
	// The caller of populateTuples pushes what it set.
	`populateTuples: "written, the server filter hides it (f edits it)"`:                                          "pushed by tuplesLoadedMsg",
	`populateTuples: "written, the / filter hides it"`:                                                            "pushed by tuplesLoadedMsg",
	`populateTuples: "written, beyond the " + itoa(tuplesDisplayCap) + " rows shown (f opens the server filter)"`: "pushed by tuplesLoadedMsg",

	`dispatch: "no permission to manage stores on this server"`: "the screen explains it, or a toast follows",
	`dispatch: "the server did not accept your credentials"`:    "the screen explains it, or a toast follows",

	`setQueryError: "query failed"`:                                  "the answer panel shows the error",
	`dispatch: "query failed"`:                                       "the answer panel shows the error, and out of sight a toast follows",
	`dispatch: strings.ReplaceAll(msg.mode, "-", " ") + " failed"`:   "a toast follows, the screen showing another mode",
	`dispatch: "query complete"`:                                     "the answer is on screen, and out of sight a toast follows",
	`dispatch: strings.ReplaceAll(msg.mode, "-", " ") + " complete"`: "a toast follows, the screen showing another mode",
	`sendQuery: "running " + mode + "…"`:                             "the answer panel says it is running",
	`selectStore: "loaded store " + s.Name`:                          "the header names the store",
	`activateResolved: status`:                                       "a switch: the header names the profile; a save is said by its caller",
	`assertionsKeys: "running assertion…"`:                           "the row shows it is running",
	`assertionsKeys: "resolving assertion…"`:                         "Queries opens and loads",
	`assertionsKeys: "running assertions…"`:                          "the rows show they are running",
	`dispatch: assertResultWord(msg.result)`:                         "the row shows the verdict",
	`dispatch: strconv.Itoa(msg.results.Summary.Passed) + "/" + strconv.Itoa(msg.results.Summary.Total) + " passed"`: "the tree and its tally show it",
	`toastReason: "connection failed: " + why`:                 "one toast said it, and the header keeps saying it",
	`runSuite: "running tests…"`:                               "the section says it is running",
	`handleTestFileEdited: "saved " + filepath.Base(msg.path)`: "savedFileNote follows the run",
}

// TestNoSilentStatus guards against a message nobody sees: m.status is never
// drawn, so each text given to it has to reach the screen some other way.
func TestNoSilentStatus(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	fset := token.NewFileSet()
	var silent []string
	listed := map[string]int{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		require.NoError(t, err)
		silentStatus(f, func(key string, at token.Pos) {
			if _, ok := quietStatus[key]; ok {
				listed[key]++
				if listed[key] == 1 {
					return
				}
			}
			silent = append(silent, fset.Position(at).String()+"  "+key)
		})
	}
	assert.Empty(t, silent, "push it where it is set, in a statement that always runs (m.wbStatus does), or list it in quietStatus")
	for key := range quietStatus {
		assert.Positive(t, listed[key], "quietStatus lists %q, which is not there", key)
	}
}

func TestSilentStatusSeesEachShape(t *testing.T) {
	const push = `m.toasts.Push(toast.Info, m.status)`
	for name, tc := range map[string]struct {
		body   string
		silent int
	}{
		"pushed at once":                 {`m.status = "x"; return ` + push, 0},
		"pushed by the same words":       {`m.status = "x"; m.toasts.Push(toast.Info, "x")`, 0},
		"pushed after an enclosing if":   {`if a { m.status = "x" }; return ` + push, 0},
		"cleared":                        {`m.status = ""`, 0},
		"never read":                     {`m.status = "x"`, 1},
		"another branch pushes":          {`if !a { m.status = "x" } else { return ` + push + ` }`, 1},
		"pushed only sometimes":          {`m.status = "x"; if a { ` + push + ` }`, 1},
		"pushed only in a case":          {`m.status = "x"; switch { case a: ` + push + ` }`, 1},
		"returned past":                  {`m.status = "x"; if a { return nil }; return ` + push, 1},
		"only measured":                  {`m.status = "x"; return len(m.status)`, 1},
		"on a copy":                      {`mm := m; mm.status = "x"; return ` + push, 1},
		"through a pointer":              {`p := &m.status; *p = "x"; return ` + push, 1},
		"overwritten before the push":    {`m.status = "x"; m.status = "y"; return ` + push, 1},
		"the same words twice, unpushed": {`m.status = "x"; m.status = "x"`, 2},
	} {
		t.Run(name, func(t *testing.T) {
			src := "package p\nfunc f() any {" + tc.body + "}"
			f, err := parser.ParseFile(token.NewFileSet(), "f.go", src, 0)
			require.NoError(t, err)
			n := 0
			silentStatus(f, func(string, token.Pos) { n++ })
			assert.Equal(t, tc.silent, n)
		})
	}
}

// silentStatus calls report, with "func: expression", for each text given to
// the status of a Model (no other type here has that field) that is not sure to
// be pushed. It follows no control flow: what it can't tell is reported, as is
// a pointer to a status, which hides what is written through it.
func silentStatus(f *ast.File, report func(string, token.Pos)) {
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		say := func(what string, at token.Pos) { report(fn.Name.Name+": "+what, at) }
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if u, ok := n.(*ast.UnaryExpr); ok && u.Op == token.AND && isStatus(u.X) {
				say("&"+types.ExprString(u.X), u.Pos())
			}
			return true
		})
		unsaidStatus(fn.Body.List, nil, say)
	}
}

func isStatus(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "status"
}

// unsaidStatus calls report for each text given to a status that nothing is sure
// to push. outer holds what follows each enclosing statement, the nearest last.
func unsaidStatus(stmts []ast.Stmt, outer [][]ast.Stmt, report func(string, token.Pos)) {
	for i, s := range stmts {
		rest := append(slices.Clip(outer), stmts[i+1:])
		if as, ok := s.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
			for k, l := range as.Lhs {
				rhs := types.ExprString(as.Rhs[k])
				// The footer draws mutationStatus itself.
				if isStatus(l) && rhs != `""` && rhs != "m.mutationStatus" && !surelyPushed(rest, types.ExprString(l), rhs) {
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

// surelyPushed reports whether a statement that always runs next pushes the
// status, or the text it was given, before anything returns or replaces it.
func surelyPushed(follow [][]ast.Stmt, status, text string) bool {
	for _, stmts := range slices.Backward(follow) {
		for _, s := range stmts {
			if pushes(s, status, text) {
				return true
			}
			if leaves(s) || replaces(s, status) {
				return false
			}
		}
	}
	return false
}

// pushes reports whether s makes a toast of the status outside any block of its
// own, or of an else, either of which may not run.
func pushes(s ast.Stmt, status, text string) bool {
	found := false
	ast.Inspect(s, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BlockStmt, *ast.FuncLit:
			return false
		case *ast.IfStmt:
			if n != s { // an else if
				return false
			}
		case *ast.CallExpr:
			fun := types.ExprString(n.Fun)
			name := fun[strings.LastIndex(fun, ".")+1:]
			if strings.HasPrefix(name, "Push") || name == "offerUndo" || name == "offerAnother" {
				for _, a := range n.Args {
					got := types.ExprString(a)
					found = found || got == text || strings.HasPrefix(got, status)
				}
			}
		}
		return !found
	})
	return found
}

// leaves reports whether s can return or jump, past what comes after it.
func leaves(s ast.Stmt) bool {
	found := false
	ast.Inspect(s, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt, *ast.BranchStmt:
			found = true
		}
		return !found
	})
	return found
}

func replaces(s ast.Stmt, status string) bool {
	as, ok := s.(*ast.AssignStmt)
	return ok && as.Tok == token.ASSIGN && slices.ContainsFunc(as.Lhs, func(l ast.Expr) bool { return types.ExprString(l) == status })
}
