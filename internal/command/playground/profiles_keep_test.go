package playground

import (
	"context"
	"io"
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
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
