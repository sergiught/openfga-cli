package configcmd

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/racetest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// region is where id is on the drawn screen.
func region(t *testing.T, m *wizardModel, id string) hit.Rect {
	t.Helper()
	view := m.viewString()
	r, ok := m.hits.Find(id)
	if !ok {
		t.Fatalf("no %q among %v\n%s", id, m.hits.IDs(), ansi.Strip(view))
	}
	return r
}

// press presses the middle of the region id, as a new press and not the rest
// of a double click.
func press(t *testing.T, m *wizardModel, id string) tea.Cmd {
	t.Helper()
	r := region(t, m, id)
	m.guard = hit.Repeat{}
	return clickAt(m, r.X+r.W/2, r.Y+r.H/2)
}

func clickAt(m *wizardModel, x, y int) tea.Cmd {
	_, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	return cmd
}

func drawn(m *wizardModel) string { return ansi.Strip(m.viewString()) }

func TestPressWalksTheTour(t *testing.T) {
	fake := hundredStores()
	m := newTestWizard(fake)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	press(t, m, "key:enter") // Begin
	press(t, m, "key:enter") // Next on the server
	if m.step != stepAuthMethod {
		t.Fatalf("step = %d\n%s", m.step, drawn(m))
	}
	press(t, m, "row:auth:3") // None, at once
	if m.step != stepProbe || m.method != config.AuthNone {
		t.Fatalf("step = %d method = %q", m.step, m.method)
	}
	out := drawn(m)
	if _, ok := m.hits.Find("key:enter"); ok || !strings.Contains(out, "Next") {
		t.Fatalf("Next must be drawn and dead while the test runs\n%s", out)
	}
	send(m, storesMsg{attempt: m.attempt, stores: fake.storeList})
	press(t, m, "key:enter")
	press(t, m, "row:store:1")
	if m.values.storeID != "01S001" || m.step != stepModel {
		t.Fatalf("store = %q step = %d", m.values.storeID, m.step)
	}
	drawn(m)
	if _, ok := m.hits.Find("key:enter"); ok {
		t.Fatal("Next can be pressed while models load")
	}
	send(m, modelsMsg{attempt: m.attempt, models: fake.modelList})
	press(t, m, "row:model:1")
	if m.values.modelID != "01MAAA" || m.step != stepReview {
		t.Fatalf("model = %q step = %d", m.values.modelID, m.step)
	}
	press(t, m, "key:esc") // Back
	if m.step != stepModel {
		t.Fatalf("Back: step = %d", m.step)
	}
	send(m, modelsMsg{attempt: m.attempt, models: fake.modelList})
	press(t, m, "key:enter")
	cmd := press(t, m, "do:save")
	if !m.done || cmd == nil {
		t.Fatalf("done = %v\n%s", m.done, drawn(m))
	}
}

func TestPressFieldsAndSubmitsAForm(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	press(t, m, "key:enter")
	press(t, m, "key:enter")
	press(t, m, "row:auth:1") // client credentials

	press(t, m, "field:auth:2")
	if got := m.authForm.FocusedLabel(); got != "Token URL" {
		t.Fatalf("focused %q\n%s", got, drawn(m))
	}
	press(t, m, "key:ctrl+s") // Next submits the whole form
	if m.step != stepAuthDetails || !strings.Contains(drawn(m), "Enter the client ID.") {
		t.Fatalf("step = %d\n%s", m.step, drawn(m))
	}
	for i, v := range []string{"id", "secret", "https://idp.example/token"} {
		press(t, m, "field:auth:"+[]string{"0", "1", "2"}[i])
		typeText(m, v)
	}
	press(t, m, "key:ctrl+s")
	if m.step != stepProbe || m.values.auth.ClientID != "id" || m.values.auth.TokenURL != "https://idp.example/token" {
		t.Fatalf("step = %d auth = %+v", m.step, m.values.auth)
	}
}

func TestPressPutsTheCaretInAField(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	press(t, m, "key:enter")
	typeText(m, "http://a.example")
	r := region(t, m, "field:url:0")
	clickAt(m, r.X+2, r.Y+r.H-1) // on the first letter of the URL
	typeText(m, "x")
	if got := m.connForm.Values()[0]; !strings.HasPrefix(got, "xhttp") {
		t.Fatalf("URL = %q", got)
	}
}

func TestPressReviewRows(t *testing.T) {
	configtest.Isolate(t)
	for id, want := range map[string]step{
		"row:review:0": stepConnection,
		"row:review:1": stepAuthMethod,
		"row:review:2": stepProbe,
	} {
		m, _, _ := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		press(t, m, id)
		if m.step != want {
			t.Errorf("%s: step = %d, want %d", id, m.step, want)
		}
	}
	for _, id := range []string{"do:save"} {
		m, _, _ := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		send(m, key("down")) // on a row: Save still saves
		press(t, m, id)
		if !m.done {
			t.Errorf("%s did not save", id)
		}
	}
}

func TestPressOnNothingDoesNothing(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	drawn(m)
	clickAt(m, 0, 0)
	r := region(t, m, "key:enter")
	m.Update(tea.MouseClickMsg{X: r.X + r.W/2, Y: r.Y + r.H/2, Button: tea.MouseRight})
	if m.step != stepWelcome || m.cancelled {
		t.Fatalf("step = %d cancelled = %v", m.step, m.cancelled)
	}
}

// changedReview is an existing profile's Review after the store was changed.
func changedReview(t *testing.T) *wizardModel {
	t.Helper()
	configtest.Isolate(t)
	m, _, fake := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	send(m, reply(t, press(t, m, "row:review:2")))
	send(m, key("up")) // from the kept store to the first one
	enterToReview(t, m, fake)
	if m.values.storeID == m.opened.storeID {
		t.Fatalf("store unchanged: %q", m.values.storeID)
	}
	return m
}

// typedURL is a new profile's Welcome after an address was typed and not
// submitted.
func typedURL(t *testing.T) *wizardModel {
	t.Helper()
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	send(m, key("enter"))
	typeText(m, "https://fga.example")
	send(m, key("esc"))
	return m
}

func TestLeavingANewProfileAsks(t *testing.T) {
	const url = "https://fga.example"
	submitted := func(m *wizardModel) {
		send(m, key("enter"))
		typeText(m, url)
		send(m, key("enter"))
	}
	for name, tc := range map[string]struct {
		do   func(m *wizardModel)
		asks bool
	}{
		"nothing entered":        {func(*wizardModel) {}, false},
		"looked at the next one": {func(m *wizardModel) { send(m, key("enter")); send(m, key("enter")) }, false},
		"typed address":          {func(m *wizardModel) { send(m, key("enter")); typeText(m, url) }, true},
		"typed and taken out": {func(m *wizardModel) {
			send(m, key("enter"))
			typeText(m, "x")
			send(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		}, false},
		"submitted address": {submitted, true},
		"typed token": {func(m *wizardModel) {
			send(m, key("enter"))
			send(m, key("enter"))
			m.authPick.SetCursor(0)
			send(m, key("enter"))
			typeText(m, "tok")
		}, true},
		"chosen store": {func(m *wizardModel) {
			toStep := fitSteps()["review"]
			toStep(m)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestWizard(&fakeProber{})
			m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			tc.do(m)
			for range 20 {
				if m.step == stepWelcome {
					break
				}
				send(m, key("esc"))
			}
			if m.step != stepWelcome || m.cancelled {
				t.Fatalf("step = %d cancelled = %v", m.step, m.cancelled)
			}
			send(m, key("esc"))
			if m.asking != tc.asks || m.cancelled == tc.asks {
				t.Fatalf("asking = %v cancelled = %v", m.asking, m.cancelled)
			}
			if !tc.asks {
				return
			}
			out := drawn(m)
			for _, want := range []string{"Leave without saving?", "Your answers are discarded."} {
				if !strings.Contains(out, want) {
					t.Fatalf("no %q:\n%s", want, out)
				}
			}
			send(m, key("n"))
			if m.asking || m.cancelled || m.step != stepWelcome {
				t.Fatalf("stay: asking = %v cancelled = %v", m.asking, m.cancelled)
			}
			send(m, key("esc"))
			send(m, key("y"))
			if !m.cancelled {
				t.Fatal("y did not leave")
			}
		})
	}

	m := typedURL(t)
	send(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if !m.cancelled {
		t.Fatal("ctrl+c asked")
	}
}

func TestLeavingAChangedReviewAsks(t *testing.T) {
	m := changedReview(t)
	for name, answer := range map[string]func(){
		"n":             func() { send(m, key("n")) },
		"esc":           func() { send(m, key("esc")) },
		"enter":         func() { send(m, key("enter")) }, // opens on Stay
		"press Stay":    func() { press(t, m, "key:n") },
		"press outside": func() { drawn(m); clickAt(m, 0, 0) },
	} {
		press(t, m, "key:esc")
		out := drawn(m)
		if !m.asking || m.cancelled || !strings.Contains(out, "Leave without saving?") {
			t.Fatalf("%s: not asked\n%s", name, out)
		}
		answer()
		if m.asking || m.cancelled || m.done || m.step != stepReview {
			t.Fatalf("%s: asking=%v cancelled=%v done=%v", name, m.asking, m.cancelled, m.done)
		}
	}

	press(t, m, "key:esc")
	drawn(m)
	r := region(t, m, "panel")
	clickAt(m, r.X+1, r.Y+1) // inside the card, on nothing
	if !m.asking {
		t.Fatal("a press on the card's blank answered the question")
	}
}

func TestLeavingAChangedReview(t *testing.T) {
	for name, answer := range map[string]func(t *testing.T, m *wizardModel){
		"y":         func(_ *testing.T, m *wizardModel) { send(m, key("y")) },
		"press":     func(t *testing.T, m *wizardModel) { press(t, m, "key:y") },
		"tab enter": func(_ *testing.T, m *wizardModel) { send(m, tea.KeyPressMsg{Code: tea.KeyTab}); send(m, key("enter")) },
	} {
		t.Run(name, func(t *testing.T) {
			m := changedReview(t)
			send(m, key("esc"))
			answer(t, m)
			if !m.cancelled || m.done {
				t.Fatalf("cancelled=%v done=%v", m.cancelled, m.done)
			}
		})
	}
}

func TestWheelScrollsTheListWithoutMovingTheSelection(t *testing.T) {
	m := toStoreList(t, hundredStores(), 100, 30)
	before := drawn(m)
	r := region(t, m, "row:store:0")
	m.Update(tea.MouseWheelMsg{X: r.X, Y: r.Y, Button: tea.MouseWheelDown})
	after := drawn(m)
	if after == before || m.storePick.Cursor() != 0 || strings.Contains(after, "team-0 ") {
		t.Fatalf("cursor = %d\n%s", m.storePick.Cursor(), after)
	}
	m.Update(tea.MouseWheelMsg{X: 0, Y: 0, Button: tea.MouseWheelUp}) // beside the card
	if drawn(m) != after {
		t.Fatal("the wheel scrolled from outside the card")
	}
	send(m, key("down"))
	if out := drawn(m); !strings.Contains(out, "▎ team-1") {
		t.Fatalf("the selection did not come back\n%s", out)
	}
}

// A card with no room for its header is measured before it is drawn.
func TestTheListScrollsInATightCard(t *testing.T) {
	m := toStoreList(t, hundredStores(), 44, 16)
	r := region(t, m, "row:store:0")
	m.Update(tea.MouseWheelMsg{X: r.X, Y: r.Y, Button: tea.MouseWheelDown})
	if out := drawn(m); strings.Contains(out, "team-0 ") {
		t.Fatalf("the wheel did not scroll\n%s", out)
	}
	r = region(t, m, "scrollbar:list")
	clickAt(m, r.X, r.Y+r.H-1)
	if out := drawn(m); !strings.Contains(out, "Skip — no store yet") {
		t.Fatalf("not at the end\n%s", out)
	}
}

func TestScrollbarJumpsAndDrags(t *testing.T) {
	m := toStoreList(t, hundredStores(), 100, 30)
	r := region(t, m, "scrollbar:list")
	clickAt(m, r.X, r.Y+r.H-1)
	if out := drawn(m); !strings.Contains(out, "Skip — no store yet") {
		t.Fatalf("not at the end\n%s", out)
	}
	m.Update(tea.MouseMotionMsg{X: r.X, Y: 0, Button: tea.MouseLeft})
	if out := drawn(m); !strings.Contains(out, "team-0") || m.storePick.Cursor() != 0 {
		t.Fatalf("not dragged to the top\n%s", out)
	}
	m.Update(tea.MouseReleaseMsg{X: r.X, Y: 0, Button: tea.MouseLeft})
	out := drawn(m)
	m.Update(tea.MouseMotionMsg{X: r.X, Y: r.Y + r.H - 1, Button: tea.MouseLeft})
	if drawn(m) != out {
		t.Fatal("still dragging after release")
	}
}

func TestPressWhileFiltering(t *testing.T) {
	m := toStoreList(t, hundredStores(), 100, 30)
	press(t, m, "key:/")
	typeText(m, "zzzz")
	if out := drawn(m); !strings.Contains(out, "Done") || !strings.Contains(out, "Clear") {
		t.Fatalf("buttons while nothing matches\n%s", out)
	}
	press(t, m, "row:store:0") // "Enter a store ID manually"
	if !m.storeManual {
		t.Fatalf("not chosen\n%s", drawn(m))
	}
	press(t, m, "key:esc")
	press(t, m, "key:/")
	typeText(m, "alpha")
	press(t, m, "key:esc") // Clear
	if m.filtered() || m.step != stepStore {
		t.Fatalf("filtered = %v step = %d", m.filtered(), m.step)
	}
}

func TestPointerLightsWhatItIsOn(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if got := m.View().MouseMode; got != tea.MouseModeAllMotion {
		t.Fatalf("mouse mode = %v", got)
	}
	r := region(t, m, "key:enter")
	plain := m.viewString()
	move := tea.MouseMotionMsg{X: r.X, Y: r.Y}
	if hit.Filter(m, move) == nil {
		t.Fatal("a move onto a button was dropped")
	}
	m.Update(move)
	if m.Hovered() != "key:enter" || m.viewString() == plain {
		t.Fatalf("hovered = %q", m.Hovered())
	}
	if hit.Filter(m, move) != nil {
		t.Fatal("a move on the same thing passed")
	}
	send(m, key("x"))
	if m.Hovered() != "" || m.viewString() != plain {
		t.Fatalf("a key left %q lit", m.Hovered())
	}
}

var markerRe = regexp.MustCompile(`\x1b\[\d{4,}`)

// Every screen keeps its way back and stays inside the window, with no marker.
func TestWizardButtonsAtEverySize(t *testing.T) {
	racetest.SkipSweep(t)
	steps := lookSteps()
	steps = append(steps, lookStep{"asking", func(t *testing.T, w, h int) *wizardModel {
		m := changedReview(t)
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		send(m, key("esc"))
		return m
	}})
	steps = append(steps, lookStep{"asking on welcome", func(t *testing.T, w, h int) *wizardModel {
		m := typedURL(t)
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		send(m, key("esc"))
		return m
	}})
	for _, glyphs := range []bool{true, false} {
		for _, sz := range [][2]int{{44, 16}, {60, 20}, {100, 30}, {200, 60}} {
			for _, s := range steps {
				t.Run(s.name, func(t *testing.T) {
					if !glyphs {
						glyphsOff(t)
					}
					configtest.Isolate(t)
					m := s.open(t, sz[0], sz[1])
					view := m.viewString()
					if markerRe.MatchString(view) {
						t.Fatal("a marker is left in the view")
					}
					for i, l := range strings.Split(view, "\n") {
						if w := ansi.StringWidth(l); w > sz[0] {
							t.Errorf("%v row %d is %d cells", sz, i, w)
						}
					}
					panel := region(t, m, "panel")
					for _, btn := range m.buttons() {
						if btn.Disabled {
							continue
						}
						id := btn.ID
						if id == "" {
							id = "key:" + btn.Key
						}
						// The first region of an ID is the button, if it is drawn.
						r, ok := m.hits.Find(id)
						if !ok || r.Y >= panel.Y+panel.H-1 || r.Y >= sz[1] {
							t.Errorf("%v glyphs=%v: no %s button in the card\n%s", sz, glyphs, btn.Label, ansi.Strip(view))
						}
					}
				})
			}
		}
	}
}

// Opening the rows of Review and keeping what they held changes nothing, so
// there is nothing to ask about.
func TestLeavingAReviewOpenedAndKeptDoesNotAsk(t *testing.T) {
	configtest.Isolate(t)
	for _, auth := range []config.Auth{
		{},
		{Method: config.AuthAPIToken, Token: "stored"},
		{Method: config.AuthClientCredentials, ClientID: "id", ClientSecret: "s", TokenURL: "https://idp.example/token"},
		{Method: config.AuthClientCredentials, ClientID: "id", ClientSecret: "s", TokenURL: "https://idp.example/token", Scopes: []string{}},
	} {
		m, _, fake := existingWizard(t, profileCLI(t, oldProfile(auth)))
		openRow(t, m, rowSignIn)
		send(m, key("enter")) // the method it has
		if m.step == stepAuthDetails {
			send(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		}
		enterToReview(t, m, fake)
		send(m, key("esc"))
		if m.asking || !m.cancelled {
			t.Errorf("%+v: asked about %+v", m.opened.auth, m.values.auth)
		}
	}
}

// doubleClick presses the middle of the region id twice, keeping the guard.
func doubleClick(t *testing.T, m *wizardModel, id string) {
	t.Helper()
	r := region(t, m, id)
	m.guard = hit.Repeat{}
	clickAt(m, r.X+r.W/2, r.Y+r.H/2)
	drawn(m)
	clickAt(m, r.X+r.W/2, r.Y+r.H/2)
}

func TestDoubleClickDoesNotActOnTheNextScreen(t *testing.T) {
	t.Run("model row does not save", func(t *testing.T) {
		fake := hundredStores()
		fake.modelList = append(fake.modelList, fake.modelList[0])
		m := toStoreList(t, fake, 100, 30)
		press(t, m, "row:store:1")
		send(m, modelsMsg{attempt: m.attempt, models: fake.modelList})
		doubleClick(t, m, "row:model:2")
		if m.step != stepReview || m.done {
			t.Fatalf("step = %d done = %v\n%s", m.step, m.done, drawn(m))
		}
	})
	t.Run("Next on the URL step does not choose a method", func(t *testing.T) {
		m := newTestWizard(&fakeProber{})
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		press(t, m, "key:enter")
		doubleClick(t, m, "key:enter")
		if m.step != stepAuthMethod {
			t.Fatalf("step = %d method = %q", m.step, m.method)
		}
	})
	t.Run("Next after the probe does not choose a store", func(t *testing.T) {
		fake := hundredStores()
		m := newTestWizard(fake)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		press(t, m, "key:enter")
		press(t, m, "key:enter")
		press(t, m, "row:auth:3")
		send(m, storesMsg{attempt: m.attempt, stores: fake.storeList})
		doubleClick(t, m, "key:enter")
		if m.step != stepStore || m.values.storeID != "" {
			t.Fatalf("step = %d store = %q", m.step, m.values.storeID)
		}
	})
	t.Run("Clear keeps the list", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 100, 30)
		m.query = "store"
		m.typing = true
		doubleClick(t, m, "key:esc")
		if m.step != stepStore || m.filtered() {
			t.Fatalf("step = %d filtered = %v", m.step, m.filtered())
		}
	})
}

// Every hint of the status row but the arrows stands for a key it can send.
func TestEveryFooterKeyCanBePressed(t *testing.T) {
	steps := lookSteps()
	steps = append(steps, lookStep{"asking", func(t *testing.T, w, h int) *wizardModel {
		m := changedReview(t)
		send(m, key("esc"))
		return m
	}})
	steps = append(steps, lookStep{"asking on welcome", func(t *testing.T, w, h int) *wizardModel {
		m := typedURL(t)
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		send(m, key("esc"))
		return m
	}})
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			configtest.Isolate(t)
			m := s.open(t, 100, 30)
			drawn(m)
			for _, id := range m.hits.IDs() {
				if k, ok := strings.CutPrefix(id, "key:"); ok {
					if _, ok := pressKeys[k]; !ok {
						t.Errorf("%s sends nothing", id)
					}
				}
			}
			for _, h := range m.keys() {
				if strings.HasPrefix(ansi.Strip(h), "↑↓") {
					continue
				}
				if pressable(h) == h {
					t.Errorf("%q cannot be pressed", ansi.Strip(h))
				}
			}
		})
	}
}

func TestPressTabHintGoesToTheNextField(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	press(t, m, "key:enter")
	press(t, m, "key:enter")
	press(t, m, "row:auth:1")
	was := m.authForm.FocusedLabel()
	press(t, m, "key:tab")
	if got := m.authForm.FocusedLabel(); got == was {
		t.Fatalf("still on %q", got)
	}
}

// A long list pages and jumps by key, while a filter is being typed too, where
// letters are text.
func TestTheListPagesByKey(t *testing.T) {
	m := toStoreList(t, hundredStores(), 100, 30)
	last := m.storePick.Len() - 1
	steps := func(keys map[string]int, order ...string) {
		t.Helper()
		for _, k := range order {
			if send(m, key(k)); m.storePick.Cursor() != keys[k] {
				t.Fatalf("%s: cursor = %d, want %d", k, m.storePick.Cursor(), keys[k])
			}
		}
	}
	steps(map[string]int{"pgdown": 10, "pgup": 0, "end": last, "home": 0, "G": last, "g": 0},
		"pgdown", "pgup", "end", "home", "G", "g")
	if m.step != stepStore {
		t.Fatalf("step = %d", m.step)
	}
	send(m, key("/"))
	typeText(m, "team")
	last = m.storePick.Len() - 1
	steps(map[string]int{"pgdown": 10, "pgup": 0, "end": last, "home": 0}, "pgdown", "pgup", "end", "home")
	typeText(m, "g")
	if m.query != "teamg" {
		t.Fatalf("query = %q", m.query)
	}
}
