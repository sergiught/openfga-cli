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
	"github.com/sergiught/openfga-cli/internal/output"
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
			[]string{"API token", "new.example", "`ofga profiles unset auth --profile default`"}},
		{"set, headers", "set", []string{"api_url", "https://new.example"}, config.Auth{}, headers,
			[]string{"X-Gate", "new.example", "`ofga profiles unset headers --profile default`"}},
		{"set, both", "set", []string{"url", "https://old.example:8443"}, token, headers,
			[]string{"API token", "X-Gate", "old.example:8443", "`ofga profiles unset auth --profile default`", "`ofga profiles unset headers --profile default`"}},
		{"set, other scheme", "set", []string{"api_url", "http://old.example"}, token, nil, []string{"old.example"}},
		{"unset", "unset", []string{"api_url"}, token, nil,
			[]string{"API token", "localhost:8080", "`ofga profiles unset auth --profile default`"}},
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

// An address that can't be read may hold its password anywhere, and nothing can
// be sent to it, so there is nothing to say and nothing of it to print.
func TestAnUnreadableAddressIsNotNamed(t *testing.T) {
	for _, address := range []string{
		"http://admin:hunQ/terZ@new.example", "http://admin:hunQ terZ@new.example",
		"http://admin:hunQ#terZ@new.example", "http://admin:hunQ?terZ@new.example",
		"http://admin:hunQ%zzterZ@new.example", "http://admin:hunQ@terZ/x@new.example",
		"https://u:12/hunQterZ@new.example", "admin:hunQterZ@new.example",
		"new.example:8080",
	} {
		for _, flag := range []string{"", "json", "plain"} {
			for _, sub := range []string{"set", "unset"} {
				keyring.MockInit()
				configtest.Isolate(t)
				cfg, err := config.Load()
				if err != nil {
					t.Fatal(err)
				}
				old, args := "https://old.example", []string{"api_url", address}
				if sub == "unset" { // the address that can't be read is the old one
					old, args = address, []string{"api_url"}
				}
				cfg.Set("default", config.Profile{APIURL: old, Auth: config.Auth{Method: config.AuthAPIToken, Token: "t"}})
				c := cli.New(charmlog.New(io.Discard), cfg, "test")
				c.JSON = flag == "json"
				output.Plain = flag == "plain"
				t.Cleanup(func() { output.Plain = false })
				cmd := subCmd(t, c, sub)
				var said bytes.Buffer
				cmd.SetOut(&said)
				cmd.SetErr(&said)
				if err := cmd.RunE(cmd, args); err != nil {
					said.WriteString(err.Error())
				}
				for _, part := range []string{"hunQ", "terZ"} {
					if strings.Contains(said.String(), part) {
						t.Errorf("%s %q %s prints the password: %q", sub, address, flag, said.String())
					}
				}
				if sub == "set" && strings.Contains(said.String(), "now sent to") {
					t.Errorf("%s %q %s names no server: %q", sub, address, flag, said.String())
				}
			}
		}
	}
}

// The command named must act on this profile, whatever OPENFGA_PROFILE says.
func TestTheNoticeNamesTheProfileInItsCommands(t *testing.T) {
	for name, want := range map[string]string{"default": "--profile default`", "my dev": "--profile 'my dev'`"} {
		keyring.MockInit()
		configtest.Isolate(t)
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		cfg.Set(name, config.Profile{APIURL: "https://old.example", Headers: []string{"X-Gate: v"},
			Auth: config.Auth{Method: config.AuthAPIToken, Token: "t"}})
		cfg.Active = name
		c := cli.New(charmlog.New(io.Discard), cfg, "test")
		cmd := subCmd(t, c, "set")
		var errOut bytes.Buffer
		cmd.SetOut(io.Discard)
		cmd.SetErr(&errOut)
		if err := cmd.RunE(cmd, []string{"api_url", "https://new.example"}); err != nil {
			t.Fatal(err)
		}
		if got := errOut.String(); strings.Count(got, want) != 2 {
			t.Errorf("%q: want %q twice in %q", name, want, got)
		}
	}
}
