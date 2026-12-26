package modeltest

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A banned user being denied shows the ban's own tuple granting "banned", so
// that relation's branch is tested, not only the "but not" that names it.
func TestCoverageBanTestedByDenialCountsTheBan(t *testing.T) {
	dir := t.TempDir()
	model := "model\n  schema 1.1\n\ntype user\n\ntype document\n  relations\n" +
		"    define editor: [user]\n" +
		"    define banned: [user]\n" +
		"    define viewer: editor but not banned\n"
	if err := os.WriteFile(filepath.Join(dir, "model.fga"), []byte(model), 0o600); err != nil {
		t.Fatal(err)
	}
	testFile := "model: ./model.fga\n" +
		"tests:\n" +
		"  - name: ban\n" +
		"    tuples:\n" +
		"      - user:anne editor document:1\n" +
		"      - user:anne banned document:1\n" +
		"    check:\n" +
		"      - user: user:anne\n        object: document:1\n        assertions:\n          viewer: false\n"
	tp := filepath.Join(dir, "t.test.yaml")
	if err := os.WriteFile(tp, []byte(testFile), 0o600); err != nil {
		t.Fatal(err)
	}
	ws, err := LoadWorkspace(tp)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := NewEmbeddedEngine(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = eng.Close() }()

	res, err := Run(context.Background(), ws, Options{Engine: eng, Coverage: true})
	if err != nil {
		t.Fatal(err)
	}
	rc := findRelCov(res.Coverage, "document", "banned")
	if rc == nil || rc.Covered != 1 || rc.Total != 1 {
		t.Fatalf("banned should be 1/1 covered, got %+v", rc)
	}
}
