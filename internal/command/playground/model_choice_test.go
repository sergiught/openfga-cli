package playground

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// The versions of a store in these tests, a day apart.
const (
	oldModelID = "01JF0000000000000000000000"
	newModelID = "01JG0000000000000000000000"
)

// versionStore is a server holding the versions in ids, newest first. A version
// in broken is listed but cannot be read; "list" breaks the list itself.
type versionStore struct {
	mu     sync.Mutex
	ids    []string
	broken string
}

func (s *versionStore) set(broken string, ids ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broken, s.ids = broken, ids
}

func (s *versionStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	body := func(id string) string {
		return `{"id":"` + id + `","schema_version":"1.1","type_definitions":[{"type":"user"},{"type":"type_` + strings.ToLower(id[:4]) + `"}]}`
	}
	_, id, one := strings.Cut(r.URL.Path, "/authorization-models/")
	switch {
	case one && id == s.broken, !one && s.broken == "list":
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"code":"internal_error","message":"disk is on fire"}`)
	case one && slices.Contains(s.ids, id):
		_, _ = io.WriteString(w, `{"authorization_model":`+body(id)+`}`)
	case strings.HasSuffix(r.URL.Path, "/authorization-models"):
		all := make([]string, len(s.ids))
		for i, id := range s.ids {
			all[i] = body(id)
		}
		_, _ = io.WriteString(w, `{"authorization_models":[`+strings.Join(all, ",")+`]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"code":"undefined_endpoint"}`)
	}
}

// modelChoice is a playground on the Model section with the version `open` of
// s on screen.
func modelChoice(t *testing.T, s *versionStore, open string) tea.Model {
	t.Helper()
	configtest.Isolate(t)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL, openfga.WithHTTPClient(srv.Client()), openfga.WithRetry(openfga.RetryConfig{}))
	if err != nil {
		t.Fatal(err)
	}
	a := cli.New(log.New(io.Discard), config.New(), "test")
	var m tea.Model = newModel(context.Background(), a, cl, "store-1", open)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m = pumpUntil(t, m, "the model", func(m Model) bool { return m.modelLoaded },
		loadModelByIDCmd(context.Background(), cl, "store-1", open, m.(Model).modelGen)())
	mm := m.(Model)
	mm.section, mm.focus = secModel, shell.FocusPanel
	return mm
}

// openPicker presses m and waits for the list of versions.
func openPicker(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	was := m.(Model).modelsGen
	return pumpUntil(t, m, "the versions", func(m Model) bool { return m.modelsGen > was && len(m.models) > 0 }, key("m"))
}

func TestReloadKeepsTheChosenVersion(t *testing.T) {
	s := &versionStore{ids: []string{newModelID, oldModelID}}
	m := modelChoice(t, s, oldModelID)
	was := m.(Model).modelGen
	m = pumpUntil(t, m, "the reload", func(m Model) bool { return m.modelGen > was && !m.sectionLoading(secModel) }, key("r"))
	got := plainView(m.(Model))
	if !strings.Contains(got, oldModelID+" (not latest)") || !strings.Contains(got, "type_01jf") {
		t.Errorf("r left the chosen version:\n%s", got)
	}
}

// The list on hand was read before the newer version was written, so it must
// not outvote what the reload was told.
func TestReloadSaysAVersionIsNoLongerLatest(t *testing.T) {
	s := &versionStore{ids: []string{oldModelID}}
	m := modelChoice(t, s, oldModelID)
	m = openPicker(t, m)
	m = pump(t, m, key("esc"))
	s.set("", newModelID, oldModelID)
	was := m.(Model).modelGen
	m = pumpUntil(t, m, "the reload", func(m Model) bool { return m.modelGen > was && !m.sectionLoading(secModel) }, key("r"))
	if got := plainView(m.(Model)); !strings.Contains(got, oldModelID+" (not latest)") {
		t.Errorf("the top bar should say a newer version exists:\n%s", got)
	}
}

func TestAFailedPickKeepsTheGraph(t *testing.T) {
	s := &versionStore{ids: []string{newModelID, oldModelID}}
	m := modelChoice(t, s, newModelID)
	s.set(oldModelID, newModelID, oldModelID)
	m = openPicker(t, m)
	was := m.(Model).modelGen
	m = pumpUntil(t, m, "the failed pick", func(m Model) bool { return m.modelGen > was && !m.sectionLoading(secModel) },
		key("down"), key("enter"))
	got := plainView(m.(Model))
	for _, want := range []string{newModelID, "type_01jg", "disk is on fire"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q on screen:\n%s", want, got)
		}
	}
	if strings.Contains(got, oldModelID) || strings.Contains(got, "not latest") {
		t.Errorf("the version on screen changed:\n%s", got)
	}
}

// The graph kept after a failed read is no longer the store's newest once the
// editor has written over it, so the same text can be written again.
func TestAWriteWhoseReloadFailsCanStillBeUndone(t *testing.T) {
	s := &versionStore{ids: []string{oldModelID}}
	m := modelChoice(t, s, oldModelID)
	mm := m.(Model)
	s.set("list", newModelID, oldModelID)
	m = pumpUntil(t, m, "the reload", func(m Model) bool { return m.modelGen > mm.modelGen && !m.sectionLoading(secModel) },
		modelAppliedMsg{origin: mm.mutationOrigin(mm.storeID, mm.modelID, mm.modelApplyGen), modelID: newModelID})
	if got := m.(Model); !got.applyWouldWrite() || !strings.Contains(plainView(got), oldModelID+" (not latest)") {
		t.Errorf("the version on screen should count as older:\n%s", plainView(got))
	}
}
