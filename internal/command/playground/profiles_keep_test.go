package playground

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// keepModel is a playground on cfg, in Profiles with name highlighted.
func keepModel(t *testing.T, cfg *config.Config, name string) tea.Model {
	t.Helper()
	cl, _ := openfga.NewClient("http://localhost:8080")
	var m tea.Model = newModel(context.Background(), cli.New(log.New(io.Discard), cfg, "test"), cl, "", "")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = m.Update(key("1"))
	m, _ = m.Update(key("enter"))
	list := m.(Model).profilesList
	for i, n := range cfg.ProfileNames() {
		if n == name {
			list.Model.Select(i)
		}
	}
	return m
}

// editModelID opens the form of a profile, types into Model ID and saves.
func editModelID(t *testing.T, m tea.Model) Model {
	t.Helper()
	m, _ = m.Update(key("e"))
	m, _ = m.Update(key("tab"))
	m, _ = m.Update(key("tab"))
	m = typeInto(m, "01NEW")
	m, _ = m.Update(ctrlS())
	return m.(Model)
}

// filled sets every field of v, a struct, to a value that is not zero, so that a
// field added later is covered without naming it here.
func filled(v reflect.Value) {
	for i := range v.NumField() {
		f, name := v.Field(i), v.Type().Field(i).Name
		switch f.Kind() {
		case reflect.String:
			f.SetString("x-" + name)
		case reflect.Slice:
			f.Set(reflect.ValueOf([]string{"x-" + name}))
		case reflect.Struct:
			filled(f)
		default:
			panic("teach filled about " + name)
		}
	}
}

func TestEditingAPrivateKeyProfileKeepsKeyIDAndScopes(t *testing.T) {
	for _, method := range []string{config.AuthPrivateKeyJWT, config.AuthClientCredentials, config.AuthAPIToken} {
		t.Run(method, func(t *testing.T) {
			keyring.MockInit()
			cfg, _ := loadIsolatedConfig(t)
			var p config.Profile
			filled(reflect.ValueOf(&p).Elem())
			p.APIURL, p.Auth.TokenURL, p.Auth.Method = "https://fga.example", "https://issuer.example/token", method
			cfg.Set("jwt", p)
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			want, _ := cfg.Get("jwt")
			editModelID(t, keepModel(t, cfg, "jwt"))

			onDisk, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			got, _ := onDisk.Get("jwt")
			if got.ModelID == want.ModelID {
				t.Fatalf("the edit was not saved: model_id %q", got.ModelID)
			}
			want.ModelID = got.ModelID
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("editing lost what the form does not show:\n got %+v\nwant %+v", got, want)
			}
		})
	}
}

// Moving a profile to another server takes nothing of the old one along.
func TestEditingTheAPIURLSendsNothingOldToTheNewServer(t *testing.T) {
	keyring.MockInit()
	cfg, _ := loadIsolatedConfig(t)
	old := config.Profile{
		APIURL: "https://old.example", StoreID: "01OLD", ModelID: "01OLDM", Headers: []string{"X-Key: k"},
		Auth: config.Auth{Method: config.AuthAPIToken, Token: "old-token"},
	}
	cfg.Set("prod", old)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	m := keepModel(t, cfg, "prod")
	m, _ = m.Update(key("e"))
	m = typeInto(m, ".evil") // the form opens on the end of API URL
	m, _ = m.Update(ctrlS())

	if v := ansi.Strip(m.(Model).View().Content); !strings.Contains(v, "Token required") {
		t.Fatalf("the old token must not follow to a new API URL:\n%s", v)
	}
	m, _ = m.Update(key("tab")) // the refused field is focused; type the new one
	m, _ = m.Update(key("shift+tab"))
	m = typeInto(m, "new-token")
	m, _ = m.Update(ctrlS())

	onDisk, _ := config.Load()
	got, _ := onDisk.Get("prod")
	if got.APIURL != "https://old.example.evil" {
		t.Fatalf("not saved: %+v", got)
	}
	if got.StoreID != "" || got.ModelID != "" || len(got.Headers) != 0 {
		t.Fatalf("old store, model or headers went to the new server: %+v", got)
	}
	if v := ansi.Strip(m.(Model).View().Content); !strings.Contains(v, "new server") {
		t.Fatalf("dropping them must be said:\n%s", v)
	}
}

// A choice that can't be written still holds for the session.
func TestSwitchingWorksWhenTheConfigCannotBeSaved(t *testing.T) {
	keyring.MockInit()
	cfg, _ := loadIsolatedConfig(t)
	cfg.Set("other", config.Profile{APIURL: "http://other.example:8080"})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	readOnly(t, filepath.Dir(cfg.Path()))

	m := keepModel(t, cfg, "other")
	m, _ = m.Update(key("enter"))

	got := m.(Model)
	if got.profile != "other" || got.apiURL != "http://other.example:8080" {
		t.Fatalf("the session did not switch: profile %q, url %q", got.profile, got.apiURL)
	}
	view := strings.Join(strings.Fields(ansi.Strip(got.View().Content)), " ")
	for _, want := range []string{"for this session", "not saved"} {
		if !strings.Contains(view, want) {
			t.Fatalf("want %q on screen:\n%s", want, ansi.Strip(got.View().Content))
		}
	}
	if cfg.Active != "default" {
		t.Fatalf("memory says %q is active, the file says default", cfg.Active)
	}
}

// Opening stores on a file that can't be written says so once, not every time.
func TestAStoreChoiceThatCannotBeSavedIsSaidOnce(t *testing.T) {
	keyring.MockInit()
	cfg, _ := loadIsolatedConfig(t)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	readOnly(t, filepath.Dir(cfg.Path()))

	m := keepModel(t, cfg, "default").(Model)
	m.toasts = toast.New() // the setup's enter said it was on that profile already
	m.selectStore(openfga.Store{ID: "01A", Name: "a"})
	m.selectStore(openfga.Store{ID: "01B", Name: "b"})
	if n := len(m.toasts.Levels()); n != 1 {
		t.Fatalf("want one warning, got %d", n)
	}
}

func readOnly(t *testing.T, dir string) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
}

// Without a keyring a token written in the file stops every save, not the switch.
func TestSwitchingWorksWithoutAKeyringForAPlainTextToken(t *testing.T) {
	keyring.MockInitWithError(errors.New("no secret service"))
	t.Cleanup(keyring.MockInit)
	cfg, _ := loadIsolatedConfig(t)
	cfg.Set("other", config.Profile{
		APIURL: "http://other.example:8080", Auth: config.Auth{Method: config.AuthAPIToken, Token: "plain"},
	})

	m := keepModel(t, cfg, "other")
	m, _ = m.Update(key("enter"))

	if got := m.(Model); got.profile != "other" {
		t.Fatalf("the session did not switch: %q\n%s", got.profile, ansi.Strip(got.View().Content))
	}
}

// Someone else's edit of the file is kept, ours is added to it, and where both
// changed one thing the file is read again, so the next save works.
func TestTheProfileFormWorksOnAConfigChangedElsewhere(t *testing.T) {
	keyring.MockInit()
	cfg, _ := loadIsolatedConfig(t)
	cfg.Set("prod", config.Profile{APIURL: "https://prod.example"})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	m := keepModel(t, cfg, "prod")

	elsewhere, _ := config.Load()
	elsewhere.Set("staging", config.Profile{APIURL: "https://staging.example"})
	elsewhere.Set("prod", config.Profile{APIURL: "https://prod.example", StoreID: "01STORE", ModelID: "01THEIRS"})
	if err := elsewhere.Save(); err != nil {
		t.Fatal(err)
	}

	got := editModelID(t, m)
	view := strings.Join(strings.Fields(ansi.Strip(got.View().Content)), " ")
	if !strings.Contains(view, "Model ID was changed") {
		t.Fatalf("want the clash named:\n%s", ansi.Strip(got.View().Content))
	}
	if _, ok := cfg.Get("staging"); !ok {
		t.Fatal("the file should have been read again")
	}
	// Saving again, having been told, writes ours.
	next, _ := got.Update(key("enter")) // closes the message
	next, _ = next.Update(ctrlS())
	onDisk, _ := config.Load()
	p, _ := onDisk.Get("prod")
	if _, ok := onDisk.Get("staging"); !ok || p.ModelID != "01NEW" || p.StoreID != "" {
		t.Fatalf("second save: %+v, %v\n%s", p, onDisk.ProfileNames(), ansi.Strip(next.(Model).View().Content))
	}
}

func TestFtpURLIsRefusedAtItsField(t *testing.T) {
	cfg, _ := loadIsolatedConfig(t)
	m := keepModel(t, cfg, "default")
	m, _ = m.Update(key("a"))
	m = typeInto(m, "x")
	m, _ = m.Update(key("tab"))
	m = typeInto(m, "ftp://x.local")
	m, _ = m.Update(key("tab"))

	if v := ansi.Strip(m.(Model).View().Content); !strings.Contains(v, "Write one address, like http://localhost:8080") {
		t.Fatalf("ftp should be refused at API URL:\n%s", v)
	}
}

func TestCyclingSignInKeepsTypedText(t *testing.T) {
	cfg, _ := loadIsolatedConfig(t)
	m := keepModel(t, cfg, "default")
	m, _ = m.Update(key("a"))
	for range 4 {
		m, _ = m.Update(key("tab"))
	}
	m, _ = m.Update(key("right")) // api_token
	m, _ = m.Update(key("right")) // client_credentials
	m, _ = m.Update(key("tab"))
	m = typeInto(m, "my-client")
	m, _ = m.Update(key("shift+tab"))
	m, _ = m.Update(key("right")) // private_key_jwt
	m, _ = m.Update(key("right")) // none
	m, _ = m.Update(key("right")) // api_token
	m, _ = m.Update(key("right")) // client_credentials

	if v := ansi.Strip(m.(Model).View().Content); !strings.Contains(v, "my-client") {
		t.Fatalf("the typed client id is gone:\n%s", v)
	}
}

func TestMissingTokenIsShownAtItsField(t *testing.T) {
	cfg, _ := loadIsolatedConfig(t)
	m := keepModel(t, cfg, "default")
	m, _ = m.Update(key("a"))
	m = typeInto(m, "x")
	for range 4 {
		m, _ = m.Update(key("tab"))
	}
	m, _ = m.Update(key("right"))
	m, _ = m.Update(ctrlS())

	got := m.(Model)
	if v := ansi.Strip(got.View().Content); got.formErr != "" || !strings.Contains(v, "Token required") {
		t.Fatalf("want it at the field, not in a dialog (%q):\n%s", got.formErr, v)
	}
}

func TestNewProfileIsSelected(t *testing.T) {
	cfg, _ := loadIsolatedConfig(t)
	m := keepModel(t, cfg, "default")
	m, _ = m.Update(key("a"))
	m = typeInto(m, "zeta")
	m, _ = m.Update(ctrlS())

	if it, ok := m.(Model).profilesList.Selected(); !ok || it.ID != "zeta" {
		t.Fatalf("selected %+v, want zeta", it)
	}
}

// The name in the header does not change, so a save has to be said.
func TestSavingTheActiveProfileIsConfirmed(t *testing.T) {
	configtest.Isolate(t)
	cfg := config.New()
	cfg.Set("default", config.Profile{APIURL: "http://localhost:8080"})
	cfg.Active = "default"
	_ = cli.New(log.New(io.Discard), cfg, "test")
	m := keepModel(t, cfg, "default").(Model)
	m.toasts = toast.New() // the setup's enter said its own
	tm, _ := m.Update(key("e"))
	tm, _ = tm.Update(ctrlS())
	assert.Contains(t, spaced(plainView(tm.(Model))), "Updated profile default")
	assert.Len(t, tm.(Model).toasts.Levels(), 1, "once")
}
