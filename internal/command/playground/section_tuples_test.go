package playground

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var tupleSizes = [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}}

func someTuples() []openfga.Tuple {
	at := time.Now().Add(-3 * time.Minute)
	beth := tupleOn("user:beth", "document:roadmap")
	beth.Key.Relation = "writer"
	beth.Key.Condition = &openfga.RelationshipCondition{Name: "in_hours", Context: map[string]any{"tz": "UTC"}}
	beth.Timestamp = at
	anne := tupleOn("user:anne", "document:roadmap")
	anne.Timestamp = at
	return []openfga.Tuple{beth, anne}
}

// lineHolding is the first screen line that holds every part.
func lineHolding(screen string, parts ...string) string {
	for _, line := range strings.Split(screen, "\n") {
		if !slicesContainAll(line, parts) {
			continue
		}
		return line
	}
	return ""
}

func slicesContainAll(line string, parts []string) bool {
	for _, p := range parts {
		if !strings.Contains(line, p) {
			return false
		}
	}
	return true
}

// written is the write a command asks for, once it has been answered.
func writeAnswer(t *testing.T, cmd tea.Cmd) tupleWrittenMsg {
	t.Helper()
	require.NotNil(t, cmd)
	got := make(chan tupleWrittenMsg, 1)
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		switch msg := c().(type) {
		case tupleWrittenMsg:
			got <- msg
		case tea.BatchMsg:
			for _, c := range msg {
				if c != nil {
					go run(c)
				}
			}
		}
	}
	go run(cmd)
	select {
	case msg := <-got:
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was written")
		return tupleWrittenMsg{}
	}
}

// deleted deletes the selected tuple through its key and confirmation.
func deleted(t *testing.T, m Model) Model {
	t.Helper()
	m = press(t, m, "d")
	m, cmd := send(t, m, key("y"))
	m, _ = send(t, m, writeAnswer(t, cmd))
	return m
}

func TestTheTupleListIsATableWhereItHasRoom(t *testing.T) {
	m := sized(t, tuplesModel(t, &objectStub{}, 150, 42, someTuples()...), 150, 42)
	screen := seen(m)
	assert.NotEmpty(t, lineHolding(screen, "User", "Relation", "Object", "Written"), screen)
	assert.NotEmpty(t, lineHolding(screen, "user:anne", "viewer", "document:roadmap", "3m ago"), screen)
}

func TestTheTupleTableKeepsNamesAtEverySize(t *testing.T) {
	for _, size := range tupleSizes {
		m := sized(t, tuplesModel(t, &objectStub{}, size[0], size[1], someTuples()...), size[0], size[1])
		for _, compact := range []bool{false, true} {
			if m.compact != compact {
				m = press(t, m, "v")
			}
			screen := seen(m)
			for _, name := range []string{"user:beth", "user:anne", "document:roadmap", "writer"} {
				assert.Contains(t, screen, name, "at %v, compact %v", size, compact)
			}
			header := lineHolding(screen, "User", "Relation", "Object")
			assert.Equal(t, m.tuplesList.Model.Width() >= tupleTableFrom, header != "", "at %v, compact %v\n%s", size, compact, screen)
			if size[0] < tupleWrittenFrom {
				assert.NotContains(t, header, "Written", "at %v", size)
			}
		}
	}
}

func TestTheSelectedTupleStaysOnScreenWithAndWithoutThePanel(t *testing.T) {
	var many []openfga.Tuple
	for i := range 60 {
		many = append(many, tupleOn("user:u"+itoa(100+i), "document:a"))
	}
	for _, size := range tupleSizes {
		m := sized(t, tuplesModel(t, &objectStub{}, size[0], size[1], many...), size[0], size[1])
		m.tuplesList.SelectIndex(45)
		for range 3 {
			assert.Contains(t, seen(m), "user:u145", "at %v", size)
			m = press(t, m, "v")
		}
	}
}

func TestUndoWritesTheDeletedTupleBackWithItsCondition(t *testing.T) {
	for name, undo := range map[string]func(t *testing.T, m Model) (Model, tea.Cmd){
		"key": func(t *testing.T, m Model) (Model, tea.Cmd) { return send(t, m, key("u")) },
		"toast": func(t *testing.T, m Model) (Model, tea.Cmd) {
			x, y := regionAt(t, m, "do:undo-tuple")
			return send(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		},
		"palette": func(t *testing.T, m Model) (Model, tea.Cmd) {
			for _, c := range m.sectionCommands() {
				if strings.HasPrefix(c.title, "Undo") {
					nm, cmd := c.run(m)
					return nm.(Model), cmd
				}
			}
			t.Fatal("the palette does not offer it")
			return m, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &objectStub{}
			m := deleted(t, sized(t, tuplesModel(t, s, 150, 42, someTuples()...), 150, 42))
			assert.Contains(t, seen(m), "Undo  u")
			m, cmd := undo(t, m)
			m, _ = send(t, m, writeAnswer(t, cmd))
			sent := s.requests()
			last := sent[len(sent)-1]
			for _, want := range []string{`"writes"`, `"user:beth"`, `"writer"`, `"in_hours"`, `"tz":"UTC"`} {
				assert.Contains(t, last, want)
			}
			assert.Nil(t, m.deletedTuple, "one step only")
			assert.NotContains(t, seen(m), "Undo  u")
		})
	}
}

func TestARefusedUndoSaysWhyAndIsOfferedOnlyIfItCouldWork(t *testing.T) {
	for status, offered := range map[int]bool{400: false, 503: true} {
		m := deleted(t, sized(t, tuplesModel(t, &objectStub{}, 150, 42, someTuples()...), 150, 42))
		m, _ = send(t, m, key("u"))
		m, _ = send(t, m, tupleWrittenMsg{
			origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen),
			err: &openfga.ErrorResponse{Code: "refused", Message: "the store said no",
				Response: &http.Response{StatusCode: status, Request: &http.Request{URL: &url.URL{}}}},
		})
		assert.Contains(t, seen(m), "the store", "%d", status)
		assert.Equal(t, offered, m.deletedTuple != nil, "%d", status)
	}
}

func TestSwitchingStoreDropsTheUndo(t *testing.T) {
	m := deleted(t, sized(t, tuplesModel(t, &objectStub{}, 150, 42, someTuples()...), 150, 42))
	m.selectStore(openfga.Store{ID: "another", Name: "another"})
	assert.Nil(t, m.deletedTuple)
	assert.NotContains(t, seen(m), "Undo  u")
}

func TestTheServerFilterIsAChipThatClearsIt(t *testing.T) {
	for _, size := range tupleSizes {
		m := sized(t, tuplesModel(t, &objectStub{}, size[0], size[1], someTuples()...), size[0], size[1])
		m.tupleFilters.applied = tupleFilter{Object: "document:roadmap"}
		screen := seen(m)
		title := lineHolding(screen, "Tuples", "× F")
		require.NotEmpty(t, title, "at %v\n%s", size, screen)
		assert.NotContains(t, screen, "▸ filter", "at %v", size)
		m = clickID(t, m, "key:F")
		assert.False(t, m.tupleFilters.wanted.Active(), "at %v", size)
		assert.True(t, m.loading, "at %v: the tuples are read again", size)
	}
}

func TestPanelRowsSelectTheTupleTheyName(t *testing.T) {
	tuples := someTuples()
	s := &objectStub{users: []string{"user:anne", "user:ghost"}}
	m := sized(t, tuplesModel(t, s, 150, 42, tuples...), 150, 42)
	for i := range tuples {
		tuples[i].Key.Relation = "viewer"
	}
	m = readObject(t, m)
	seen(m)
	ids := regionIDs(m)
	assert.Contains(t, ids, "do:tuple:1", "anne's tuple is loaded")
	assert.NotContains(t, ids, "do:tuple:0", "the selected one and unloaded ones are not links")
	m = clickID(t, m, "do:tuple:1")
	k, _ := m.selectedTuple()
	assert.Equal(t, "user:anne", k.User)
}
