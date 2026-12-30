package playground

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/openfga-cli/internal/config"
)

// savedProfile is a config on disk holding prod beside the active default.
func savedProfile(t *testing.T, p config.Profile) *config.Config {
	t.Helper()
	keyring.MockInit()
	cfg, _ := loadIsolatedConfig(t)
	cfg.Set("prod", p)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// otherProgram changes the file behind the playground's back.
func otherProgram(t *testing.T, change func(*config.Config)) {
	t.Helper()
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	change(c)
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
}

func theirProd(change func(*config.Profile)) func(*config.Config) {
	return func(c *config.Config) {
		p, _ := c.Get("prod")
		change(&p)
		c.Set("prod", p)
	}
}

func onDisk(t *testing.T) config.Profile {
	t.Helper()
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := c.Get("prod")
	return p
}

// flatScreen is the screen as one line of words, without the dialog's borders.
func flatScreen(m tea.Model) string {
	v := ansi.Strip(m.(Model).View().Content)
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ", "▎", " ").Replace(v)), " ")
}

// retype opens prod's form and replaces the field tabs down with text.
func retype(m tea.Model, tabs int, text string) tea.Model {
	m, _ = m.Update(key("e"))
	for range tabs {
		m, _ = m.Update(key("tab"))
	}
	for range 60 {
		m, _ = m.Update(key("backspace"))
	}
	return typeInto(m, text)
}

func TestAMergedSaveShowsInTheList(t *testing.T) {
	cfg := savedProfile(t, config.Profile{APIURL: config.DefaultAPIURL})
	m := keepModel(t, cfg, "prod").(Model)
	otherProgram(t, func(c *config.Config) { c.Set("staging", config.Profile{APIURL: "https://staging.example"}) })

	m.selectStore(openfga.Store{ID: "01A", Name: "a"})

	if v := flatScreen(m); !strings.Contains(v, "staging.example") {
		t.Fatalf("the list holds old values:\n%s", ansi.Strip(m.View().Content))
	}
}

// The session stays on the server it connected to. Its ids belong to no other.
func TestAChoiceIsNotWrittenToAProfileThatPointsElsewhere(t *testing.T) {
	for _, silently := range []bool{false, true} {
		cfg := savedProfile(t, config.Profile{APIURL: "http://a.example"})
		if err := cfg.Use("prod"); err != nil {
			t.Fatal(err)
		}
		if err := cfg.Save(); err != nil {
			t.Fatal(err)
		}
		m := keepModel(t, cfg, "prod").(Model)
		otherProgram(t, theirProd(func(p *config.Profile) { p.APIURL = "http://b.example" }))
		if silently {
			m.cli.Config.Theme = "nord"
			if err := m.saveConfig(); err != nil {
				t.Fatal(err)
			}
		} else {
			m.selectStore(openfga.Store{ID: "01OFA", Name: "a"})
		}
		before := len(m.toasts.Levels())
		m.selectStore(openfga.Store{ID: "02OFA", Name: "b"})
		m.selectStore(openfga.Store{ID: "03OFA", Name: "c"})
		nm, _ := m.Update(modelLoadedMsg{storeID: m.storeID, modelID: "01MODELOFA", gen: m.modelGen})
		m = nm.(Model)

		if p := onDisk(t); p.StoreID != "" || p.ModelID != "" || p.APIURL != "http://b.example" {
			t.Fatalf("silently=%v: ids of one server beside another's URL: %+v", silently, p)
		}
		if n := len(m.toasts.Levels()) - before; n != 1 {
			t.Fatalf("silently=%v: want it said once, got %d", silently, n)
		}
		if v := flatScreen(m); !strings.Contains(v, "was not remembered") {
			t.Fatalf("silently=%v:\n%s", silently, ansi.Strip(m.View().Content))
		}
	}
}

// A stored secret is not sent to a token URL it was not given for.
func TestChangingTheTokenURLAsksForTheSecretAgain(t *testing.T) {
	a := config.Auth{Method: config.AuthClientCredentials, ClientID: "c", ClientSecret: "s1", TokenURL: "https://i.example/t"}
	cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example", Auth: a})
	m := retype(keepModel(t, cfg, "prod"), 6, "https://elsewhere.example/t")
	m, _ = m.Update(ctrlS())

	if v := flatScreen(m); !strings.Contains(v, "the token URL changed") {
		t.Fatalf("want it said at the field:\n%s", ansi.Strip(m.(Model).View().Content))
	}
	if got := onDisk(t).Auth.TokenURL; got != a.TokenURL {
		t.Fatalf("saved all the same: %q", got)
	}
}

func TestMovingAKeyFileProfileKeepsItsKeyIDAndScopes(t *testing.T) {
	a := config.Auth{Method: config.AuthPrivateKeyJWT, ClientID: "c", TokenURL: "https://i.example/t", KeyFile: "/k.pem", KeyID: "kid", Scopes: []string{"s"}}
	cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example", Auth: a})
	m := retype(keepModel(t, cfg, "prod"), 0, "https://new.example")
	m, _ = m.Update(ctrlS())

	if got := onDisk(t); got.APIURL != "https://new.example" || !reflect.DeepEqual(got.Auth, a) {
		t.Fatalf("%+v", got)
	}
	if v := flatScreen(m); !strings.Contains(v, "same key file") {
		t.Fatalf("want it said:\n%s", ansi.Strip(m.(Model).View().Content))
	}
}

func TestMovingAKeyringKeyProfileSaysWhy(t *testing.T) {
	a := config.Auth{Method: config.AuthPrivateKeyJWT, ClientID: "c", TokenURL: "https://i.example/t", PrivateKey: "PEMSECRET"}
	cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example", Auth: a})
	m := retype(keepModel(t, cfg, "prod"), 0, "https://new.example")
	m, _ = m.Update(ctrlS())

	v := flatScreen(m)
	for _, want := range []string{"API URL changed", "Key file"} {
		if !strings.Contains(m.(Model).formErr, want) {
			t.Fatalf("want %q in %q", want, m.(Model).formErr)
		}
	}
	if strings.Contains(v, "PEMSECRET") || onDisk(t).APIURL != "https://prod.example" {
		t.Fatalf("%s", v)
	}
}

// An address another program saved is shown without what may be a secret in it.
func TestAClashShowsNoSecretOfTheOtherAddress(t *testing.T) {
	for _, theirs := range []string{
		"https://user:SECRET@new.example", "https://SECRET@new.example",
		"https://new.example?api_key=SECRET", "https://user:SECRET%zz@new.example", "user:SECRET@new.example",
	} {
		t.Run(theirs, func(t *testing.T) {
			cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example"})
			m := retype(keepModel(t, cfg, "prod"), 0, "https://mine.example")
			otherProgram(t, theirProd(func(p *config.Profile) { p.APIURL = theirs }))
			m, _ = m.Update(ctrlS())
			said := m.(Model).formErr
			if !strings.Contains(said, "API URL was changed by another program to") {
				t.Fatalf("want the change said, got %q", said)
			}
			if strings.Contains(said+flatScreen(m), "SECRET") {
				t.Fatalf("the secret is shown: %q", said)
			}
		})
	}
}

// After a clash the form holds their values and what the person changed, so a
// second save replaces only that.
func TestASecondSaveReplacesOnlyWhatWasChangedHere(t *testing.T) {
	a := config.Auth{Method: config.AuthClientCredentials, ClientID: "old", ClientSecret: "s1", TokenURL: "https://old.example/t"}
	cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example", Auth: a})
	m := keepModel(t, cfg, "prod")
	otherProgram(t, theirProd(func(p *config.Profile) {
		p.StoreID, p.ModelID, p.Auth.ClientID, p.Auth.TokenURL = "THEIRSTORE", "THEIRMODEL", "new-client", "https://new.example/t"
	}))
	m = editModelID(t, m)

	msg := m.(Model).formErr
	for _, want := range []string{"Model ID was changed by another program to THEIRMODEL", "Store ID", "Client ID", "Token URL"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("want %q in %q", want, msg)
		}
	}
	if v := flatScreen(m); !strings.Contains(v, "Model ID was changed by") {
		t.Fatalf("want it on screen:\n%s", ansi.Strip(m.(Model).View().Content))
	}
	m, _ = m.Update(key("enter")) // closes the message
	m, _ = m.Update(ctrlS())
	p := onDisk(t)
	if p.ModelID != "01NEW" || p.StoreID != "" || p.Auth.ClientID != "new-client" || p.Auth.TokenURL != "https://new.example/t" {
		t.Fatalf("their values did not survive: %+v\n%s", p, ansi.Strip(m.(Model).View().Content))
	}
}

// A secret typed for one server does not follow the profile to the server
// another program named.
func TestATypedSecretIsDroppedWhenTheURLMovedElsewhere(t *testing.T) {
	a := config.Auth{Method: config.AuthAPIToken, Token: "t1"}
	cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example", Auth: a})
	m := retype(keepModel(t, cfg, "prod"), 4, "typed-for-prod")
	otherProgram(t, theirProd(func(p *config.Profile) { p.APIURL = "https://moved.example" }))
	m, _ = m.Update(ctrlS())
	m, _ = m.Update(key("enter"))
	m.Update(ctrlS())

	got, _ := config.Load()
	r, err := got.Resolve(config.Overrides{Profile: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Auth.Token != "t1" || r.APIURL != "https://moved.example" {
		t.Fatalf("token %q at %q", r.Auth.Token, r.APIURL)
	}
}

func TestEditingAProfileRemovedElsewhereSaysSo(t *testing.T) {
	cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example"})
	m := keepModel(t, cfg, "prod")
	otherProgram(t, func(c *config.Config) { _ = c.Remove("prod") })
	got := editModelID(t, m)

	if v := flatScreen(got); got.formKind != formNone || !strings.Contains(v, "was removed by another") {
		t.Fatalf("the edit vanished silently:\n%s", ansi.Strip(got.View().Content))
	}
}

// The key in the keyring signs for the token URL it was given for.
func TestMovingTheTokenURLDoesNotTakeTheKeyringKeyAlong(t *testing.T) {
	a := config.Auth{Method: config.AuthPrivateKeyJWT, ClientID: "c", TokenURL: "https://i.example/t", PrivateKey: "PEMSECRET"}
	cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example", Auth: a})
	m := retype(keepModel(t, cfg, "prod"), 5, "https://elsewhere.example/t")
	m, _ = m.Update(ctrlS())

	for _, want := range []string{"token URL changed", "Key file"} {
		if !strings.Contains(m.(Model).formErr, want) {
			t.Fatalf("want %q in %q", want, m.(Model).formErr)
		}
	}
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if v := flatScreen(nm); !strings.Contains(v, "ofga profiles set token_url URL --profile prod") {
		t.Fatalf("want the command on screen:\n%s", ansi.Strip(nm.(Model).View().Content))
	}
	if got := onDisk(t).Auth.TokenURL; got != a.TokenURL {
		t.Fatalf("saved all the same: %q", got)
	}
}

// A model id means nothing without its store.
func TestASecondSaveKeepsTheStoreAndModelTogether(t *testing.T) {
	cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example", StoreID: "01STORE", ModelID: "01OLD"})
	m := keepModel(t, cfg, "prod")
	otherProgram(t, theirProd(func(p *config.Profile) { p.StoreID = "THEIRSTORE" }))
	m = retype(m, 2, "01NEW")
	m, _ = m.Update(ctrlS())

	msg := m.(Model).formErr
	for _, want := range []string{"Store ID was changed by another program to THEIRSTORE", "Save again to put back store 01STORE with your model."} {
		if !strings.Contains(msg, want) {
			t.Fatalf("want %q in %q", want, msg)
		}
	}
	m, _ = m.Update(key("enter"))
	m.Update(ctrlS())
	if p := onDisk(t); p.StoreID != "01STORE" || p.ModelID != "01NEW" {
		t.Fatalf("a model under another store: %+v", p)
	}
}

func TestASignInMethodChangedElsewhereSaysWhatWasDropped(t *testing.T) {
	a := config.Auth{Method: config.AuthClientCredentials, ClientID: "c", ClientSecret: "s1", TokenURL: "https://i.example/t"}
	cfg := savedProfile(t, config.Profile{APIURL: "https://prod.example", Auth: a})
	m := retype(keepModel(t, cfg, "prod"), 5, "typed-secret")
	otherProgram(t, theirProd(func(p *config.Profile) {
		p.Auth = config.Auth{Method: config.AuthAPIToken, Token: "theirs"}
	}))
	m, _ = m.Update(ctrlS())

	msg := m.(Model).formErr
	for _, want := range []string{"Client secret", "type it again"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("want %q in %q", want, msg)
		}
	}
	if strings.Contains(msg, "keep your change") || strings.Contains(msg, "typed-secret") {
		t.Fatalf("%q", msg)
	}
}
