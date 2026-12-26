package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The parser's words quote the file, which holds secrets.
func TestAConfigThatCannotBeReadIsNotQuoted(t *testing.T) {
	for _, line := range []string{
		"client_secret = 0123456789",
		"client_secret = \"abc\nSECRETTAIL =",
		"client_secret = 12_34__5",
		"client_secret = 1.2.3",
		"client_secret = 99999999999999999999",
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte("[profiles.p.auth]\n"+line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := LoadFrom(path)
		if err != nil {
			t.Fatal(err)
		}
		if c.LoadErr() == nil {
			t.Fatalf("%q was read", line)
		}
		msg := strings.ReplaceAll(c.LoadErr().Error(), path, "")
		for _, secret := range []string{"0123", "SECRETTAIL", "abc", "12_34", "1.2.3", "9999"} {
			if strings.Contains(msg, secret) {
				t.Fatalf("%q quoted in %q", secret, msg)
			}
		}
		if !strings.Contains(msg, "line ") || !strings.Contains(msg, "column ") {
			t.Fatalf("want the place: %q", msg)
		}
	}
}
