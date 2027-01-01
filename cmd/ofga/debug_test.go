package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// The test runs itself as the program: main ends the process.
func TestDebugLogHidesSecrets(t *testing.T) {
	if os.Getenv("OFGA_TEST_MAIN") == "1" {
		os.Args = []string{"ofga", "-d", "stores", "list"}
		main()
		return
	}
	configtest.Isolate(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestDebugLogHidesSecrets$")
	cmd.Env = append(os.Environ(), "OFGA_TEST_MAIN=1", "OPENFGA_API_URL=http://127.0.0.1:1",
		"OPENFGA_CLIENT_ID=id", "OPENFGA_CLIENT_SECRET=s",
		"OPENFGA_TOKEN_URL=http://127.0.0.1:1/token?client_secret=DSEC")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "command failed") {
		t.Fatalf("no failed command to log: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "DSEC") {
		t.Fatalf("secret printed:\n%s", out)
	}
}
