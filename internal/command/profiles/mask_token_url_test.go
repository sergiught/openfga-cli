package profiles

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/config"
)

func TestMaskProfileHidesTheTokenURLSecretOnACopy(t *testing.T) {
	const raw = "https://issuer/token?client_secret=QSEC"
	p := config.Profile{APIURL: "http://h", Auth: config.Auth{Method: config.AuthClientCredentials, TokenURL: raw}}
	b, err := json.Marshal(maskProfile(p))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "QSEC") || !strings.Contains(string(b), "client_secret=******") {
		t.Fatalf("masked = %s", b)
	}
	if p.Auth.TokenURL != raw {
		t.Fatalf("the stored URL changed: %q", p.Auth.TokenURL)
	}
}
