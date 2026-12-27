package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// Row ids that are not files. Headings have no id: they are not choices.
const (
	newEventsID = "__new_events__"
	newBlankID  = "__new_blank__"
	// headingFilter is what a heading row matches a filter on, which is
	// nothing a person types.
	headingFilter = "\x00"
)

// startStep is what the start screen is waiting on from a child it opened.
type startStep int

const (
	stepIdle      startStep = iota
	stepBrowse              // the file browser, for a path
	stepFork                // the rule fork, for an Auth0 event
	stepNameAuth0           // a name for the file the fork's rules go in
	stepNameBlank           // a name for an empty mapping
)

// start is the root of the start screen: recent files, mapping files found in
// the working folder, and the two ways to begin a new one. It closes with the
// opened file, or with nothing to quit.
type start struct {
	s    *Session
	opts Options
	dir  string
	list *uilist.List
	step startStep
	// fork is the Auth0 rule fork in progress, kept so that esc on the file
	// name returns to the preview it came from.
	fork *ruleFork
	// recent is what the list was built from, so a missing file can be dropped
	// from the screen without re-reading the list.
	recent []string
	// rules and found are what scan read off the disk, so a resize can
	// re-title the rows without reading it again. rules has a recent file's
	// rule count, or no entry for a file that is not a mapping.
	rules map[string]int
	found []foundFile
	// width is what the recent rows were last fitted to.
	width int
}

func newStart(s *Session, opts Options) *start {
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	l := uilist.New()
	l.HideTitleBar()
	l.SetName("start")
	l.SetFilterPlaceholder("filter files")
	l.SetCompact(true)
	c := &start{s: s, opts: opts, dir: dir, list: l, recent: loadRecent(opts.RecentFile)}
	c.scan()
	c.fill()
	return c
}

// scan reads the recent files' rule counts and the mapping files in the
// working folder.
func (c *start) scan() {
	c.rules = map[string]int{}
	for _, p := range c.recent {
		if n, ok := mappingRules(p); ok {
			c.rules[p] = n
		}
	}
	c.found = findMappings(c.dir)
}

// fill builds the rows from what scan read. Everything that came off the disk
// is sanitized for display; Item.ID keeps the real path.
func (c *start) fill() {
	var items []uilist.Item
	heading := func(text string) {
		if len(items) > 0 {
			items = append(items, uilist.Item{Filter: headingFilter, Heading: true})
		}
		items = append(items, uilist.Item{TitleText: style.Faint.Render(text), Filter: headingFilter, Heading: true})
	}
	add := func(title, id string) {
		items = append(items, uilist.Item{TitleText: title, Filter: title, ID: id})
	}

	home, _ := os.UserHomeDir()
	seen := map[string]bool{}
	if len(c.recent) > 0 {
		heading("RECENT")
	}
	for _, p := range c.recent {
		seen[p] = true
		n, ok := c.rules[p]
		shown := recentPath(p, c.dir, home)
		// The filter matches the whole path, not the folders a narrow row drops.
		items = append(items, uilist.Item{
			TitleText: recentRow(shown, n, ok, c.width-rowChrome),
			Filter:    shown,
			ID:        p,
		})
	}

	var found []foundFile
	for _, f := range c.found {
		if abs := filepath.Join(c.dir, f.path); !seen[abs] {
			found = append(found, f)
		}
	}
	if len(found) > 0 {
		heading("FOUND HERE")
	}
	for _, f := range found {
		add(style.SanitizeTerminal(f.path)+"  "+mapping.Plural(f.rules, "rule"), filepath.Join(c.dir, f.path))
	}

	heading("NEW")
	add("New from Auth0 events", newEventsID)
	add("New blank mapping", newBlankID)

	for i := range items {
		items[i].Index = i
	}
	c.list.SetItems(items)
	c.skipHeading(1)
}

// rowChrome is the cells a list row spends on its left border and padding.
const rowChrome = 2

// recentPath is how a recent file is shown: from the working folder when it is
// inside it, from ~ when it is under the home folder, and absolute otherwise.
func recentPath(path, dir, home string) string {
	shown := path
	if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) {
		shown = rel
	} else if home != "" {
		if rel, err := filepath.Rel(home, path); err == nil && filepath.IsLocal(rel) {
			shown = filepath.Join("~", rel)
		}
	}
	return style.SanitizeTerminal(shown)
}

// recentRow is "path  N rules", or the path alone for a file that is not a
// mapping (it still opens, in load-error mode, which says why). A row wider
// than w drops the path's leading folders for "…", so the file's name and
// rule count stay on screen; w < 1 is no limit.
func recentRow(shown string, rules int, mapped bool, w int) string {
	suffix := ""
	if mapped {
		suffix = "  " + mapping.Plural(rules, "rule")
	}
	sep := string(filepath.Separator)
	segs := strings.Split(shown, sep)
	for i := 1; w > 0 && lipgloss.Width(shown+suffix) > w && i < len(segs); i++ {
		shown = "…" + sep + strings.Join(segs[i:], sep)
	}
	return shown + suffix
}

// skipHeading moves the cursor off a heading row, in direction dir, or the
// other way when it runs out of rows.
func (c *start) skipHeading(dir int) {
	for _, d := range []int{dir, -dir} {
		for {
			it, ok := c.list.Selected()
			if !ok || it.ID != "" || it.Filter != headingFilter {
				return
			}
			// Select does not clamp, so the ends are checked here.
			next := c.list.Model.Index() + d
			if next < 0 || next >= len(c.list.Model.VisibleItems()) {
				break
			}
			c.list.SelectIndex(next)
		}
	}
}

func (c *start) Update(msg tea.Msg) (component, tea.Cmd) {
	switch m := msg.(type) {
	case closedMsg:
		c.childClosed(m.result)
		return c, nil
	case tea.KeyPressMsg:
		return c, c.key(m)
	}
	return c, c.list.Update(msg)
}

func (c *start) key(k tea.KeyPressMsg) tea.Cmd {
	if c.list.SettingFilter() {
		return c.list.Update(k)
	}
	switch k.String() {
	case "esc":
		if c.list.FilterApplied() { // the first esc clears the filter, as in the playground
			c.list.ResetFilter()
			c.skipHeading(1)
			return nil
		}
		c.s.post(doneMsg{})
		return nil
	case "q", "ctrl+c":
		c.s.post(doneMsg{})
		return nil
	case "o":
		c.step = stepBrowse
		c.s.post(openMsg{c: newFileBrowse(c.s, "Open a mapping", c.dir, []string{".yaml", ".yml"})})
		return nil
	case "enter":
		it, ok := c.list.Selected()
		if !ok || it.Filter == headingFilter {
			return nil
		}
		switch it.ID {
		case newEventsID:
			c.step = stepFork
			c.fork = newRuleFork(c.s, false)
			c.s.post(openMsg{c: c.fork})
		case newBlankID:
			c.step = stepNameBlank
			c.s.post(openMsg{c: newNameFile(c.s, c.dir)})
		default:
			c.open(it.ID)
		}
		return nil
	}
	cmd := c.list.Update(k)
	switch k.String() {
	case "up", "k", "pgup", "home", "ctrl+u":
		c.skipHeading(-1)
	default:
		c.skipHeading(1)
	}
	return cmd
}

// open loads path and closes with it. A file that is gone is a toast and
// leaves the recent list; the YAML failing to parse is not an error here, the
// workspace opens in load-error mode and says why.
func (c *start) open(path string) {
	o, err := openPath(c.s.Ctx, path)
	if err != nil {
		// Named as its row names it, so a deep path does not fill the toast.
		home, _ := os.UserHomeDir()
		shown := recentPath(path, c.dir, home)
		text := fmt.Sprintf("could not open %s: %v", shown, err)
		if errors.Is(err, fs.ErrNotExist) {
			text = shown + " is gone"
		}
		c.s.post(toastMsg{text: style.SanitizeTerminal(text), err: true})
		if errors.Is(err, fs.ErrNotExist) {
			c.recent = slices.DeleteFunc(c.recent, func(p string) bool { return p == path })
			c.scan()
			c.fill()
		}
		return
	}
	// Best effort: the recent list is a convenience, as in loadRecent.
	_ = rememberRecent(c.opts.RecentFile, path)
	c.s.post(doneMsg{result: o})
}

// childClosed is a child the start screen opened going away, with what it
// chose or nothing.
func (c *start) childClosed(result any) {
	step := c.step
	c.step = stepIdle
	switch r := result.(type) {
	case string:
		switch step {
		case stepBrowse:
			c.open(r)
		case stepNameAuth0:
			d := *c.s.Doc
			*c.s.Doc = mapping.Document{}
			c.s.post(doneMsg{result: opened{path: r, doc: &d, auth0: true}})
		case stepNameBlank:
			c.s.post(doneMsg{result: opened{path: r, doc: &mapping.Document{Rules: []mapping.Rule{{}}}}})
		}
	case RuleAdded:
		c.step = stepNameAuth0
		c.s.post(openMsg{c: newNameFile(c.s, c.dir)})
	default:
		// Backed out of the fork or of the name: whatever the fork added goes
		// with it.
		*c.s.Doc = mapping.Document{}
		if step == stepNameAuth0 && c.fork != nil && c.fork.recipe != nil {
			// One step back from the name is the preview that was accepted.
			c.step = stepFork
			c.fork.resume = true
			c.s.post(openMsg{c: c.fork})
		}
	}
}

func (c *start) View(width, height int) string {
	if width != c.width {
		// The recent rows are fitted to the width, so a new one re-titles
		// them, keeping the cursor on its row.
		c.width = width
		it, ok := c.list.Selected()
		c.fill()
		if ok && it.ID != "" {
			c.list.SelectID(it.ID)
		}
	}
	c.list.SetSize(width, max(height, 1))
	return fitHeight(c.list.View(), max(height, 1))
}

func (c *start) shownList() *uilist.List { return c.list }

func (c *start) Keys() []string {
	if c.filtering() {
		// o types a letter here, enter keeps the filter and esc clears it.
		return listKeys(c.list, nil)
	}
	if c.list.FilterApplied() {
		return []string{"↑↓ move", "↵ open", "o browse", "/ filter", "esc clear filter"}
	}
	return []string{"↑↓ move", "↵ open", "o browse", "/ filter", "q quit"}
}

func (c *start) heading() (string, string) {
	return "Mappings", "open a mapping file, or start a new one"
}

func (c *start) filtering() bool { return c.list.SettingFilter() }

func (c *start) filterView(w int) string { return c.list.FilterView(w) }

// startScreen hosts start and the components it opens: the program until a
// file is chosen.
type startScreen struct {
	opts    Options
	st      *Stack
	sh      *shell.Shell
	toasts  toast.Model
	width   int
	height  int
	help    bool
	helpOff int // how far the help is scrolled
	guard   hit.Repeat
	drag    string // the scrollbar held, "" for none
	hover   string // the region under the pointer

	// chosen is what the screen closed with, and quit says it closed with
	// nothing; App reads chosen, and tea.Quit ends the program for quit.
	chosen *opened
	quit   bool
}

func newStartScreen(ctx context.Context, opts Options) *startScreen {
	s := NewSession(ctx, &mapping.Document{}, nil)
	return &startScreen{opts: opts, st: newStack(s, newStart(s, opts)), sh: shell.New(), toasts: toast.New()}
}

func (h *startScreen) Init() tea.Cmd { return h.st.Init() }

func (h *startScreen) Update(msg tea.Msg) tea.Cmd {
	toastCmd := h.toasts.Update(msg)
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		h.width, h.height = m.Width, m.Height
		h.sh.SetSize(m.Width, m.Height)
		h.toasts.SetWidth(m.Width)
		return toastCmd
	case tea.KeyPressMsg:
		h.setHover("")
		// ctrl+c quits from anywhere, whatever child has the keys.
		if m.String() == "ctrl+c" {
			h.quit = true
			return tea.Quit
		}
		if h.help {
			_, dh := h.helpSize()
			h.help, h.helpOff = helpScroll(m.String(), h.helpOff, helpPage(dh))
			return toastCmd
		}
		if m.String() == "?" && !h.st.Typing() {
			h.help, h.helpOff = true, 0
			h.setHover("")
			return toastCmd
		}
	case tea.MouseClickMsg:
		return tea.Batch(toastCmd, h.press(m))
	case tea.MouseWheelMsg:
		h.wheel(m)
		return toastCmd
	case tea.MouseMotionMsg:
		h.motion(m)
		return toastCmd
	case tea.MouseReleaseMsg:
		h.drag = ""
		return toastCmd
	}
	cmd, out := h.st.Update(msg)
	return tea.Batch(toastCmd, h.finish(cmd, out))
}

// finish acts on what the stack settled and returned.
func (h *startScreen) finish(cmd tea.Cmd, out Outcome) tea.Cmd {
	cmds := []tea.Cmd{cmd}
	for _, t := range out.Toasts {
		lvl := toast.Info
		if t.Err {
			lvl = toast.Error
		}
		cmds = append(cmds, h.toasts.Push(lvl, t.Text))
	}
	// There is no model on this screen to show: say so instead of leaving the
	// recipe's m key looking dead.
	if slices.Contains(out.Requests, any(RequestModel)) {
		cmds = append(cmds, h.toasts.Push(toast.Info, "the model is chosen once a mapping is open"))
	}
	if out.Closed {
		if o, ok := out.Result.(opened); ok {
			h.chosen = &o
		} else {
			h.quit = true
			cmds = append(cmds, tea.Quit)
		}
	}
	return tea.Batch(cmds...)
}

func (h *startScreen) View() string {
	if h.width < minWidth || h.height < minHeight {
		return tooSmallView(h.width, h.height)
	}
	h.sh.SetSidebar(nil)
	h.sh.SetBrand(h.opts.Version, h.opts.Server)
	h.sh.SetMain(icons.ASCII(strings.Join(h.st.Titles(), " ▸ ")), h.body())
	beside, _ := h.subtitle()
	h.sh.SetMainSubtitle(beside)
	h.sh.SetMainFilter(h.st.Filter())
	h.sh.SetMainFilterTyping(h.st.Filtering())
	keys := h.st.Keys()
	if !h.st.Typing() {
		keys = append(keys, "? help")
	}
	if h.help {
		keys = []string{helpCloseHint}
	}
	h.sh.SetStatus(shell.Status{Keys: keys})
	h.sh.SetDialog("", "")
	if h.help {
		hw, hh := h.helpSize()
		if h.width < helpWideBelow {
			h.sh.SetWideDialog("Help", h.helpBody(hw, hh))
		} else {
			h.sh.SetDialog("Help", h.helpBody(hw, hh))
		}
		h.sh.SetDialogButtons(helpButtons)
	}
	h.sh.SetToast(h.toasts.View())
	h.sh.SetMessage(h.toasts.Line())
	h.sh.SetFocus(shell.FocusPanel)
	return h.sh.View()
}

func (h *startScreen) body() string {
	mw, mh := h.sh.MainSize() // already leaves room for the collapsed nav strip
	mh = max(mh, 1)
	head := h.head(mw, mh)
	rows := max(mh-rowsAbove(head), 1)
	return hit.Area("editor", lipgloss.Place(mw, mh, lipgloss.Left, lipgloss.Top, fitHeight(head+h.st.View(mw, rows), mh)))
}

// helpSize is the interior of the help dialog.
func (h *startScreen) helpSize() (int, int) {
	return h.sh.DialogRoom(helpButtons, "", h.width < helpWideBelow)
}

// helpBody is what ? shows on the start screen: the keys of the step under it,
// then what it explains, scrolled to helpOff.
func (h *startScreen) helpBody(dw, dh int) string {
	var lines []string
	hints := h.st.Keys()
	if h.st.Filter() != nil {
		hints = append(hints, "ctrl+d/u half a page")
	}
	for _, hint := range append(hints, "ctrl+c quit") {
		key, label := splitHint(hint)
		if key != "?" {
			lines = append(lines, icons.ASCII(fmt.Sprintf("%-10s%s", key, label)))
		}
	}
	body := strings.Join(lines, "\n")
	if title, text, ok := h.st.Help(); ok {
		body += "\n\n" + style.Faint.Render(strings.ToUpper(title)) + "\n" + icons.ASCII(text)
	}
	body += "\n\n" + shell.MouseHelp()
	lines = strings.Split(lipgloss.NewStyle().Width(dw).Render(body), "\n")
	h.helpOff = min(h.helpOff, max(len(lines)-dh, 0))
	return scrolled(lines, h.helpOff, dh)
}

// subtitle is the component's, beside the title when it is one line that fits
// there and above the component otherwise.
func (h *startScreen) subtitle() (beside, below string) {
	_, sub := h.st.Heading()
	mw, _ := h.sh.MainSize()
	need := lipgloss.Width(strings.Join(h.st.Titles(), " ▸ ")) + 2 + lipgloss.Width(sub)
	if h.st.Filter() != nil {
		need += filterRoom
	}
	if strings.Contains(sub, "\n") || need > mw {
		return "", sub
	}
	return sub, ""
}

// head is what stands above the component.
func (h *startScreen) head(mw, mh int) string {
	var head string
	if _, sub := h.subtitle(); sub != "" {
		head = style.Subtitle.Width(mw).Render(sub) + "\n\n"
	}
	if h.st.Depth() == 1 {
		head += startIntro(mw, mh-rowsAbove(head)-startListRows)
	}
	return head
}

// startListRows is what the files and the two ways to begin keep under the
// introduction.
const startListRows = 8

// startIntro says what a mapping is, for someone who has never seen one, as
// far as room rows allow: the example goes first, and a pane too short for
// both sentences keeps the first.
func startIntro(width, room int) string {
	wrap := style.Subtitle.Width(max(width, 1))
	const what = `A mapping turns events, such as "user joined org", into tuples.`
	first := wrap.Render(what)
	both := wrap.Render(what + " Each rule says which events it takes and what they write.")
	// In the colours the preview shows a file and its tuples in.
	arrow := style.Faint.Render(icons.ASCII(" → "))
	example := "user joined org" + arrow + style.Key.Render("rule") + arrow +
		paintPart(style.TupleUser, "user:anne") + " " + paintPart(style.TupleRelation, "member") +
		" " + paintPart(style.TupleObject, "org:acme")
	for _, parts := range [][]string{{both, example}, {both}, {first}} {
		if len(parts) == 2 && lipgloss.Width(example) > width {
			continue
		}
		intro := strings.Join(parts, "\n\n")
		if lipgloss.Height(intro)+1 <= room {
			return intro + "\n\n"
		}
	}
	return ""
}
