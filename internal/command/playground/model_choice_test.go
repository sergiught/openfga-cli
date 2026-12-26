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
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/oklog/ulid/v2"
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
		_, _ = io.WriteString(w, `{"authorization_model":`+body(s.ids[slices.Index(s.ids, id)])+`}`)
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

// pressReload presses r and waits for the model.
func pressReload(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	was := m.(Model).modelGen
	return pumpUntil(t, m, "the reload", func(m Model) bool { return m.modelGen > was && !m.sectionLoading(secModel) }, key("r"))
}

// openPicker presses m and waits for the list of versions.
func openPicker(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	was := m.(Model).modelsGen
	return pumpUntil(t, m, "the versions", func(m Model) bool { return m.modelsGen > was && len(m.models) > 0 }, key("m"))
}

func TestReloadKeepsTheChosenVersion(t *testing.T) {
	s := &versionStore{ids: []string{newModelID, oldModelID}}
	m := pressReload(t, modelChoice(t, s, oldModelID))
	got := plainView(m.(Model))
	if !strings.Contains(got, oldModelID+" (not latest)") || !strings.Contains(got, "type_01jf") {
		t.Errorf("r left the chosen version:\n%s", got)
	}
	if strings.Contains(got, "Opened a newer") {
		t.Errorf("nothing was opened:\n%s", got)
	}
}

// The latest version is saved in the profile like any other, and saved it is
// still followed.
func TestReloadFollowsTheLatest(t *testing.T) {
	s := &versionStore{ids: []string{oldModelID}}
	m := modelChoice(t, s, oldModelID)
	mm := m.(Model)
	mm.cli.Config.Set(mm.profile, config.Profile{APIURL: "http://saved.example", StoreID: "store-1", ModelID: oldModelID})

	m = pressReload(t, m)
	if got := plainView(m.(Model)); strings.Contains(got, "Opened a newer") || strings.Contains(got, "not latest") {
		t.Errorf("nothing newer was written:\n%s", got)
	}

	// Seeing the newer one in the picker and leaving it is not choosing the old.
	s.set("", newModelID, oldModelID)
	m = pump(t, openPicker(t, m), key("esc"))
	m = pressReload(t, m)
	written := localStamp(ulid.MustParseStrict(newModelID).Timestamp())
	got := plainView(m.(Model))
	for _, want := range []string{newModelID, "type_01jg", "Opened a newer model version, written", written} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "not latest") {
		t.Errorf("the newest is open:\n%s", got)
	}
	if p, _ := mm.cli.Config.Get(mm.profile); p.ModelID != newModelID {
		t.Errorf("the profile holds %q", p.ModelID)
	}
}

// The list on hand was read before the newer version was written, so it must
// not outvote what the load of the picked one was told.
func TestPickingSaysAVersionIsNoLongerLatest(t *testing.T) {
	s := &versionStore{ids: []string{oldModelID}}
	m := openPicker(t, modelChoice(t, s, oldModelID))
	s.set("", newModelID, oldModelID)
	was := m.(Model).modelGen
	m = pumpUntil(t, m, "the pick", func(m Model) bool { return m.modelGen > was && !m.sectionLoading(secModel) }, key("enter"))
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

func TestModelPickerShowsWhenEachWasWritten(t *testing.T) {
	written := func(n int) time.Time { return time.Date(2026, 3, 1, 12, 0, n, 0, time.UTC) }
	id := func(n int) string { return ulid.MustNew(ulid.Timestamp(written(n)), nil).String() }
	ids := make([]string, 0, 101)
	for n := 100; n >= 0; n-- {
		ids = append(ids, id(n))
	}

	for _, size := range [][2]int{{120, 36}, {40, 10}} {
		s := &versionStore{ids: ids[99:]} // the two oldest
		m := modelChoice(t, s, id(0))
		m, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = openPicker(t, m)
		got := plainView(m.(Model))
		if strings.Contains(got, "newest 100") {
			t.Errorf("%v: nothing was left out:\n%s", size, got)
		}
		if size[0] < 100 {
			continue
		}
		for _, want := range []string{localStamp(written(1)) + " · latest · schema 1.1", localStamp(written(0)) + " · open · schema 1.1"} {
			if !strings.Contains(got, want) {
				t.Errorf("want %q:\n%s", want, got)
			}
		}
	}

	for _, size := range [][2]int{{120, 36}, {40, 10}} {
		s := &versionStore{ids: ids}
		m := modelChoice(t, s, ids[0])
		m, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = openPicker(t, m)
		if got := plainView(m.(Model)); !strings.Contains(got, "the newest 100") || len(m.(Model).models) != 100 {
			t.Errorf("%v: %d versions listed:\n%s", size, len(m.(Model).models), got)
		}
	}
}
