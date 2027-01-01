package configtest

import (
	"os"
	"testing"
)

func TestIsolateClearsAgentEnv(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("OPENFGA_AGENT_MODE", "1")
	Isolate(t)
	for _, k := range []string{"CLAUDECODE", "OPENFGA_AGENT_MODE"} {
		if v := os.Getenv(k); v != "" {
			t.Errorf("%s = %q after Isolate, want empty", k, v)
		}
	}
}

func TestIsolateClearsConnectionEnv(t *testing.T) {
	for _, k := range connectionEnv {
		t.Setenv(k, "hostile")
	}
	Isolate(t)
	for _, k := range connectionEnv {
		if v := os.Getenv(k); v != "" {
			t.Errorf("%s = %q after Isolate, want empty", k, v)
		}
	}
}

func TestIsolateClearsNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	Isolate(t)
	if v := os.Getenv("NO_COLOR"); v != "" {
		t.Errorf("NO_COLOR = %q after Isolate, want empty", v)
	}
}
