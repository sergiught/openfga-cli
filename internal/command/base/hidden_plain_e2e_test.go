package base

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A script feeds what it reads back in, so --plain and --json carry no marks
// for hidden characters: plain drops the ones it always dropped, JSON has all.
func TestMachineOutputCarriesNoMarks(t *testing.T) {
	const name = "an\u200bn\u200de\u00ad"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"stores":[{"id":"01HXXXXXXXXXXXXXXXXXXXXXXX","name":"` + name +
			`","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}],"continuation_token":""}`))
	}))
	defer srv.Close()

	run := func(flag string) string {
		cmd := exec.Command(ofgaBin(t), "stores", "list", flag)
		cmd.Env = []string{
			"OPENFGA_CONFIG=" + filepath.Join(t.TempDir(), "config.toml"),
			"PATH=" + os.Getenv("PATH"), "OPENFGA_AGENT_MODE=0", "OPENFGA_API_URL=" + srv.URL,
		}
		out, err := cmd.Output()
		require.NoError(t, err)
		return string(out)
	}
	plain := run("--plain")
	assert.Contains(t, plain, "\tann\u200de\u00ad\t")
	assert.NotContains(t, plain, "<U+")
	asJSON := run("--json")
	assert.Contains(t, asJSON, name)
	assert.NotContains(t, asJSON, "<U+")
}
