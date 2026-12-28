package tui

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

// Store is one store the profile can read, as Apply offers it.
type Store struct{ ID, Name string }

// storeChoice is what choosing a store closes with. name is "" for an ID that
// was typed.
type storeChoice struct{ id, name string }

// storesMsg is the list of stores arriving. gen tells the list asked for from
// one whose dialog has since been closed.
type storesMsg struct {
	gen    int
	stores []Store
	err    error
}

// ModelIDPlaceholder stands in the resume command where the model ID of a
// chosen store goes, when it was never read.
const ModelIDPlaceholder = "MODEL_ID"

// maxStores caps the list; a store past it is typed by its ID. Options.Stores
// gives one more than this where there are more.
const maxStores = StoreListLimit - 1

// StoreListLimit is the most stores Options.Stores needs to give.
const StoreListLimit = 501

const (
	storeTitle = "Choose a store"
	storeFor   = "Apply uses it for this session; the profile stays as it is"
	// typeStoreRow is the ID of the row that asks for a store by its ID, which
	// no store can be.
	typeStoreRow = "type"
)

// storeWait is the dialog until the list arrives.
type storeWait struct {
	s       *Session
	gen     int
	current string // the store Apply uses now, "" for none
}

func (c *storeWait) Update(msg tea.Msg) (component, tea.Cmd) {
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		if m.String() == "esc" {
			c.s.post(doneMsg{})
		}
	case storesMsg:
		if m.gen != c.gen {
			return c, nil
		}
		if m.err != nil {
			f := newStoreForm(c.s, noListReason(m.err))
			return f, f.Init()
		}
		if len(m.stores) == 0 {
			return &noStores{s: c.s}, nil
		}
		return newStoreList(c.s, m.stores, c.current), nil
	}
	return c, nil
}

func (c *storeWait) View(width, _ int) string {
	return style.Subtitle.Width(width).Render("Listing the stores…")
}

func (c *storeWait) Keys() []string            { return []string{"esc cancel"} }
func (c *storeWait) heading() (string, string) { return storeTitle, storeFor }
func (c *storeWait) isDialog()                 {}

// noListReason says why there is no list, saying once that something could not
// be done.
func noListReason(err error) string {
	if rest, ok := strings.CutPrefix(err.Error(), "could not "); ok {
		return "Could not " + rest
	}
	return "Could not list the stores: " + err.Error()
}

// noStores is the dialog for a server that has none.
type noStores struct{ s *Session }

func (c *noStores) Update(msg tea.Msg) (component, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "esc" {
		c.s.post(doneMsg{})
	}
	return c, nil
}

func (c *noStores) View(width, _ int) string {
	return style.Subtitle.Width(width).Render(
		"The server has no store. Make one with ofga store create <name>, then choose again.")
}

func (c *noStores) Keys() []string            { return []string{"esc back"} }
func (c *noStores) heading() (string, string) { return storeTitle, storeFor }
func (c *noStores) isDialog()                 {}

// storeList offers the stores by name, and a row to type an ID instead.
type storeList struct {
	s     *Session
	more  bool // the server has stores that are not listed
	list  *uilist.List
	names map[string]string
}

func newStoreList(s *Session, stores []Store, current string) *storeList {
	c := &storeList{s: s, list: uilist.New(), names: map[string]string{}}
	c.list.SetName("stores")
	c.list.HideTitleBar()
	c.list.SetFilterPlaceholder("filter stores")
	c.more = len(stores) > maxStores
	stores = stores[:min(len(stores), maxStores)]
	// First, so it is in sight however many stores there are.
	items := make([]uilist.Item, 1, len(stores)+1)
	items[0] = uilist.Item{TitleText: "Type a store ID…", DescText: "for one not listed here",
		Filter: "type a store id", ID: typeStoreRow, Pinned: true}
	cursor := 1
	for _, st := range stores {
		if st.ID == current {
			cursor = len(items)
		}
		c.names[st.ID] = st.Name
		// Both come from the server.
		name, id := style.SanitizeTerminal(st.Name), style.SanitizeTerminal(st.ID)
		desc := id
		if st.ID == current {
			desc += " · in use"
		}
		items = append(items, uilist.Item{TitleText: name, DescText: desc, Filter: name + " " + id, ID: st.ID, Index: len(items)})
	}
	c.list.SetItems(items)
	c.list.SelectIndex(cursor)
	return c
}

func (c *storeList) pick(id, name string) { c.s.post(doneMsg{result: storeChoice{id: id, name: name}}) }

func (c *storeList) Update(msg tea.Msg) (component, tea.Cmd) {
	if m, ok := msg.(closedMsg); ok {
		// Back from typing: an ID is a choice, nothing leaves the list up.
		if ch, ok := m.result.(storeChoice); ok {
			c.pick(ch.id, ch.name)
		}
		return c, nil
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return c, c.list.Update(msg)
	}
	if c.list.SettingFilter() {
		return c, c.list.Update(k)
	}
	switch k.String() {
	case "esc":
		if !clearAppliedFilter(c.list) {
			c.s.post(doneMsg{})
		}
		return c, nil
	case "enter":
		if it, ok := c.list.Selected(); ok {
			if it.ID == typeStoreRow {
				form := newStoreForm(c.s, "")
				// An ID that was typed to filter for is not typed again.
				if id := strings.TrimSpace(c.list.Model.FilterValue()); client.ValidStoreID(id) {
					form.form.SetValues([]string{id})
				}
				c.s.post(openMsg{c: form})
			} else {
				c.pick(it.ID, c.names[it.ID])
			}
		}
		return c, nil
	}
	return c, c.list.Update(k)
}

func (c *storeList) isMenu()                 {}
func (c *storeList) shownList() *uilist.List { return c.list }
func (c *storeList) filtering() bool         { return c.list.SettingFilter() }
func (c *storeList) filterView(w int) string { return c.list.FilterView(w) }
func (c *storeList) heading() (string, string) {
	if c.more {
		return storeTitle, fmt.Sprintf("First %d stores. %s", maxStores, storeFor)
	}
	return storeTitle, storeFor
}
func (c *storeList) isDialog() {}

func (c *storeList) View(width, height int) string {
	// No taller than its rows: a few stores do not need the whole screen.
	_, rows := c.list.Counts()
	c.list.SetSize(width, min(height, 2*rows))
	return c.list.View()
}

func (c *storeList) Keys() []string {
	return listKeys(c.list, []string{"/ filter", "↵ use", "esc cancel"})
}

// storeForm takes a store ID by hand.
type storeForm struct {
	s    *Session
	why  string // why there is no list to pick from, "" when there is one
	form *field.Form
}

func newStoreForm(s *Session, why string) *storeForm {
	f := field.New("Store ID", "01ARZ3NDEKTSV4RRFFQ69G5FAV").WithValidate(func(v string) error {
		if !client.ValidStoreID(strings.TrimSpace(v)) {
			return errors.New("a store ID is a ULID of 26 characters")
		}
		return nil
	})
	c := &storeForm{s: s, why: why, form: field.NewForm(f)}
	c.form.SetName("f")
	return c
}

func (c *storeForm) Init() tea.Cmd { return c.form.Init() }

func (c *storeForm) Update(msg tea.Msg) (component, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "esc" {
		c.s.post(doneMsg{})
		return c, nil
	}
	cmd := c.form.Update(msg)
	if c.form.Completed() {
		c.s.post(doneMsg{result: storeChoice{id: strings.TrimSpace(c.form.Values()[0])}})
	}
	return c, cmd
}

func (c *storeForm) shownForm() *field.Form { return c.form }
func (c *storeForm) typing() bool           { return true }
func (c *storeForm) isDialog()              {}

func (c *storeForm) View(width, _ int) string {
	c.form.SetWidth(width)
	if c.why == "" {
		return c.form.View()
	}
	// The reason can quote what the server answered.
	why := style.Failure.Width(width).Render(strings.Join(sanitizedLines(c.why), "\n"))
	return why + "\n\n" + c.form.View()
}

func (c *storeForm) Keys() []string            { return []string{"↵ use", "esc back"} }
func (c *storeForm) heading() (string, string) { return storeTitle, storeFor }
