package profiles

import (
	"bytes"
	"io"
	"strings"
	"testing"

	charmlog "charm.land/log/v2"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestANewServerSaysWhatGoesWithIt(t *testing.T) {
	token := config.Auth{Method: config.AuthAPIToken, Token: "s3cret-token"}
	headers := []string{"X-Gate: s3cret-header"}
	for _, tc := range []struct {
		name, sub string
		args      []string
		auth      config.Auth
		headers   []string
		want      []string // nil: no word at all
	}{
		{"set, sign-in", "set", []string{"api_url", "https://new.example"}, token, nil,
			[]string{"API token", "new.example", "`ofga profiles unset auth`"}},
		{"set, headers", "set", []string{"api_url", "https://new.example"}, config.Auth{}, headers,
			[]string{"X-Gate", "new.example", "`ofga profiles unset headers`"}},
		{"set, both", "set", []string{"url", "https://old.example:8443"}, token, headers,
			[]string{"API token", "X-Gate", "old.example:8443", "`ofga profiles unset auth`", "`ofga profiles unset headers`"}},
		{"set, other scheme", "set", []string{"api_url", "http://old.example"}, token, nil, []string{"old.example"}},
		{"unset", "unset", []string{"api_url"}, token, nil,
			[]string{"API token", "localhost:8080", "`ofga profiles unset auth`"}},
		{"only the path", "set", []string{"api_url", "https://old.example/fga"}, token, headers, nil},
		{"the default port", "set", []string{"api_url", "https://OLD.example:443/"}, token, headers, nil},
		{"nothing stays", "set", []string{"api_url", "https://new.example"}, config.Auth{Method: config.AuthNone}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keyring.MockInit()
			configtest.Isolate(t)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Set("default", config.Profile{APIURL: "https://old.example", Auth: tc.auth, Headers: tc.headers})
			c := cli.New(charmlog.New(io.Discard), cfg, "test")
			c.JSON = true
			sub := subCmd(t, c, tc.sub)
			var out, errOut bytes.Buffer
			sub.SetOut(&out)
			sub.SetErr(&errOut)
			if err := sub.RunE(sub, tc.args); err != nil {
				t.Fatal(err)
			}
			said := errOut.String()
			if tc.want == nil && said != "" {
				t.Errorf("want silence, got %q", said)
			}
			for _, want := range tc.want {
				if !strings.Contains(said, want) {
					t.Errorf("no %q in %q", want, said)
				}
			}
			if strings.Contains(said, "s3cret") {
				t.Errorf("a secret in %q", said)
			}
			if !strings.HasPrefix(out.String(), "{") {
				t.Errorf("stdout is not JSON: %q", out.String())
			}
		})
	}
}
