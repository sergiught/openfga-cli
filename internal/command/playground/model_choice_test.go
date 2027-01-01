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
	case one && !slices.Contains(s.ids, id):
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"code":"authorization_model_not_found","message":"no such version"}`)
	case one:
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
	mm.apiURL, mm.profileURL = "http://saved.example", "http://saved.example"
	mm.cli.Config.Set(mm.profile, config.Profile{APIURL: mm.apiURL, StoreID: "store-1", ModelID: oldModelID})
	m = mm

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
	const olderID = "01HG0000000000000000000000"
	s := &versionStore{ids: []string{oldModelID, olderID}}
	m := openPicker(t, modelChoice(t, s, oldModelID))
	s.set("", newModelID, oldModelID, olderID)
	m, _ = m.Update(key("down"))
	was := m.(Model).modelGen
	m = pumpUntil(t, m, "the pick", func(m Model) bool { return m.modelGen > was && !m.sectionLoading(secModel) }, key("enter"))
	if got := plainView(m.(Model)); !strings.Contains(got, olderID+" (not latest)") {
		t.Errorf("the top bar should say a newer version exists:\n%s", got)
	}
}

// answeredOn is m after a check of user and a list of assertions for the version
// on screen have landed.
func answeredOn(t *testing.T, m tea.Model, user string) tea.Model {
	t.Helper()
	mm := m.(Model)
	m = pump(t, m, queryResultMsg{storeID: mm.storeID, modelID: mm.modelID, gen: mm.queryGen, mode: "check", badge: true, ok: true,
		vals: [3]string{user, "viewer", "document:plan"}})
	return pump(t, m, assertionsLoadedMsg{storeID: mm.storeID, modelID: mm.modelID, gen: mm.assertLoadGen, assertions: []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:asserted", Relation: "viewer", Object: "document:plan"}, Expectation: true},
	}})
}

// kept is what the Tuple Queries and Assertions sections draw.
func kept(m tea.Model) string {
	mm := m.(Model)
	mm.section = secQuery
	got := plainView(mm)
	mm.section = secAssertions
	return got + plainView(mm)
}

// pick opens the picker, moves down to the older version and presses enter,
// leaving the load it asks for to the caller.
func pick(t *testing.T, m tea.Model) (tea.Model, tea.Cmd) {
	t.Helper()
	m = pump(t, openPicker(t, m), key("down"))
	return m.Update(key("enter"))
}

func TestAFailedPickKeepsTheGraph(t *testing.T) {
	s := &versionStore{ids: []string{newModelID, oldModelID}}
	m := answeredOn(t, modelChoice(t, s, newModelID), "user:anne")
	s.set(oldModelID, newModelID, oldModelID)
	m, cmd := pick(t, m)
	m = land(t, m, cmd)
	got := plainView(m.(Model))
	for _, want := range []string{newModelID, "type_01jg", "disk is on fire"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q on screen:\n%s", want, got)
		}
	}
	if strings.Contains(got, oldModelID) || strings.Contains(got, "not latest") {
		t.Errorf("the version on screen changed:\n%s", got)
	}
	for _, want := range []string{"ALLOWED", "user:anne", "user:asserted"} {
		if !strings.Contains(kept(m), want) {
			t.Errorf("a failed pick lost %q:\n%s", want, kept(m))
		}
	}
	if len(m.(Model).history) != 1 {
		t.Errorf("history: %v", m.(Model).history)
	}
}

func TestAPickClearsTheAnswersOnceTheVersionHasLoaded(t *testing.T) {
	s := &versionStore{ids: []string{newModelID, oldModelID}}
	m := modelChoice(t, s, newModelID)
	was := m.(Model)
	m, cmd := pick(t, m)
	// An answer for the version still on screen lands before the picked one.
	m = answeredOn(t, m, "user:between")
	if !strings.Contains(kept(m), "user:between") {
		t.Fatalf("the answer is for the version on screen:\n%s", kept(m))
	}
	m = land(t, m, cmd)
	// And one asked of the old version lands after it.
	m = pump(t, m, queryResultMsg{storeID: was.storeID, modelID: newModelID, gen: m.(Model).queryGen, mode: "check", badge: true, ok: true,
		vals: [3]string{"user:late", "viewer", "document:plan"}})
	for _, gone := range []string{"ALLOWED", "user:between", "user:late", "user:asserted"} {
		if strings.Contains(kept(m), gone) {
			t.Errorf("%q is from the version left:\n%s", gone, kept(m))
		}
	}
	if len(m.(Model).history) != 0 {
		t.Errorf("history: %v", m.(Model).history)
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
		for _, want := range []string{"latest · " + localStamp(written(1)) + " · schema 1.1", "open now · " + localStamp(written(0)) + " · schema 1.1"} {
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

func TestModelPickerKeepsTheMarksWhenNarrow(t *testing.T) {
	s := &versionStore{ids: []string{newModelID, oldModelID}}
	for _, open := range []struct{ id, marks string }{{newModelID, "latest · open now · "}, {oldModelID, "open now · "}} {
		m, _ := modelChoice(t, s, open.id).Update(tea.WindowSizeMsg{Width: 40, Height: 10})
		m = openPicker(t, m)
		if open.id == oldModelID {
			m = pump(t, m, key("down"))
		}
		if got := plainView(m.(Model)); !strings.Contains(got, open.marks) {
			t.Errorf("want %q whole:\n%s", open.marks, got)
		}
	}
}

// land runs the load a pick asked for, until it is in.
func land(t *testing.T, m tea.Model, cmd tea.Cmd) tea.Model {
	t.Helper()
	return drive(t, m, nil, cmd, "the picked version", func(m Model) bool { return !m.sectionLoading(secModel) })
}

func TestAFailedPickNamesTheVersion(t *testing.T) {
	s := &versionStore{ids: []string{newModelID, oldModelID}}
	m := modelChoice(t, s, newModelID)
	s.set(oldModelID, newModelID, oldModelID)
	m, cmd := pick(t, m)
	m = land(t, m, cmd)
	written := localStamp(ulid.MustParseStrict(oldModelID).Timestamp())
	for _, want := range []string{"Could not open the model version written", written, "still open", "disk is on fire"} {
		if got := flat(m.(Model)); !strings.Contains(got, want) {
			t.Errorf("want %q:\n%s", want, plainView(m.(Model)))
		}
	}
}

// A version the store does not know is no reason to open another once one is on
// screen.
func TestAVersionNotFoundKeepsTheScreen(t *testing.T) {
	for name, ask := range map[string]func(*testing.T, *versionStore) tea.Model{
		"a pick": func(t *testing.T, s *versionStore) tea.Model {
			m := answeredOn(t, modelChoice(t, s, newModelID), "user:anne")
			m = pump(t, openPicker(t, m), key("down"))
			s.set("", newModelID)
			m, cmd := m.Update(key("enter"))
			return land(t, m, cmd)
		},
		"r": func(t *testing.T, s *versionStore) tea.Model {
			m := answeredOn(t, modelChoice(t, s, oldModelID), "user:anne")
			s.set("", newModelID)
			return pressReload(t, m)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := ask(t, &versionStore{ids: []string{newModelID, oldModelID}})
			onScreen := "type_01jg"
			if name == "r" {
				onScreen = "type_01jf"
			}
			got := plainView(m.(Model))
			if !strings.Contains(got, onScreen) || !strings.Contains(strings.ToLower(toastWords(m.(Model))), "no such version") {
				t.Errorf("want %q kept and the reason said:\n%s", onScreen, got)
			}
			if !strings.Contains(kept(m), "user:anne") {
				t.Errorf("the answers are gone:\n%s", kept(m))
			}
		})
	}
}

func TestAPickSaysWhichVersionIsLoading(t *testing.T) {
	s := &versionStore{ids: []string{newModelID, oldModelID}}
	m, cmd := pick(t, modelChoice(t, s, newModelID))
	want := "Loading the model version written " + localStamp(ulid.MustParseStrict(oldModelID).Timestamp())
	if got := flat(m.(Model)); !strings.Contains(got, want) {
		t.Errorf("want %q:\n%s", want, plainView(m.(Model)))
	}
	m = land(t, m, cmd)
	if got := flat(m.(Model)); strings.Contains(got, "Loading the model") {
		t.Errorf("it has loaded:\n%s", plainView(m.(Model)))
	}
}

// The editor opened during a load would hold the old text against the new
// version, and ctrl+s would write it back.
func TestEditWaitsForTheModelToLoad(t *testing.T) {
	s := &versionStore{ids: []string{newModelID, oldModelID}}
	m, cmd := pick(t, modelChoice(t, s, newModelID))
	m, _ = m.Update(key("e"))
	if m.(Model).editorOpen || !strings.Contains(flat(m.(Model)), "The model is still loading. e edits it once it has.") {
		t.Errorf("e should be refused, and say so:\n%s", plainView(m.(Model)))
	}
	m = land(t, m, cmd)
	m, _ = m.Update(key("e"))
	if !m.(Model).editorOpen {
		t.Errorf("e after the load:\n%s", plainView(m.(Model)))
	}
}

// A list cut at the newest 100 does not hold an old open version, and still
// says there are newer ones.
func TestACutListSaysAnOldVersionIsNotLatest(t *testing.T) {
	id := func(n int) string {
		return ulid.MustNew(ulid.Timestamp(time.Date(2026, 3, 1, 12, 0, n, 0, time.UTC)), nil).String()
	}
	s := &versionStore{ids: []string{id(0)}}
	m := modelChoice(t, s, id(0))
	ids := make([]string, 0, 101)
	for n := 100; n >= 0; n-- {
		ids = append(ids, id(n))
	}
	s.set("", ids...)
	m = pump(t, openPicker(t, m), key("esc"))
	if got := plainView(m.(Model)); !strings.Contains(got, id(0)+" (not latest)") {
		t.Errorf("100 newer versions are listed:\n%s", got)
	}

	// One written since the list was asked for is not in it either.
	s = &versionStore{ids: []string{id(101)}}
	m = modelChoice(t, s, id(101))
	mm := m.(Model)
	listed := make([]openfga.AuthorizationModel, 100)
	for i := range listed {
		listed[i] = openfga.AuthorizationModel{ID: id(100 - i), SchemaVersion: "1.1"}
	}
	m, _ = m.Update(modelsListedMsg{storeID: mm.storeID, gen: mm.modelsGen, models: listed, capped: true})
	if got := plainView(m.(Model)); strings.Contains(got, "not latest") {
		t.Errorf("it is newer than every one listed:\n%s", got)
	}
}
