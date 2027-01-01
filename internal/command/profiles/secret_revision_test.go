package profiles

import (
	"testing"

	"github.com/sergiught/openfga-cli/internal/config"
)

// Another program sees a new secret in the keyring by its revision, so a
// sign-in that keeps its secret keeps the revision.
func TestASignInThatKeepsItsSecretKeepsTheRevision(t *testing.T) {
	for _, method := range []string{config.AuthAPIToken, config.AuthClientCredentials, config.AuthPrivateKeyJWT} {
		if got := authForMethod(config.Auth{Method: method, SecretRevision: "r1"}, method).SecretRevision; got != "r1" {
			t.Errorf("%s: revision %q", method, got)
		}
	}
	if got := authForMethod(config.Auth{SecretRevision: "r1"}, config.AuthNone).SecretRevision; got != "" {
		t.Errorf("none: revision %q", got)
	}
}
