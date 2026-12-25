package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

const (
	minWidth, minHeight = 60, 16
	// noModel is the model label while none is chosen.
	noModel = "no model"
)

var paneNames = [paneCount]string{"Rules", "Check", "Tests", "Apply"}

// tooSmallView is the notice shown under the minimum size, wrapped on word
// boundaries so a narrow terminal still reads the size it asks for.
func tooSmallView(width, height int) string {
	msg := "terminal too small — need at least 60×16"
	if icons.Current() == icons.ModeOff {
		msg = "terminal too small - need at least 60x16"
	}
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center,
		style.Faint.Render(ansi.Wrap(msg, max(width, 1), "")))
}

func (w *workspace) View() string {
	if w.width < minWidth || w.height < minHeight {
		return tooSmallView(w.width, w.height)
	}
	w.sh.SetSidebar(w.nav())
	w.sh.SetBrand(w.opts.Version, w.opts.Server)
	w.sh.SetTop("", "", "")
	w.sh.SetTopBar(w.topBarPills())
	w.sh.SetPanel(nil)
	panel := w.sidePanel() // before the pane: it takes columns from it
	w.sh.SetMain(w.mainTitle(), w.mainBody())
	beside, _ := w.subtitle()
	w.sh.SetMainSubtitle(beside)
	w.sh.SetMainFilter(nil)
	if !w.paneHidden() && !w.covered() {
		w.sh.SetMainFilter(w.behind(w.active).Filter())
	}
	w.sh.SetMainActions(w.titleButtons())
	w.fillPanel(panel)
	keys := w.keys()
	_, tail := shell.SplitKeys(keys)
	acts := w.actions(keys)
	w.sh.SetActions(acts)
	w.sh.SetStatus(w.status(acts, tail))
	w.drawPalette()
	w.setDialog()
	w.sh.SetToast(w.toasts.View())
	w.sh.SetFocus(w.focus)
	return w.sh.View()
}

// mainSize is the room the active pane has under its header.
func (w *workspace) mainSize() (int, int) {
	// MainSize already leaves room for the collapsed nav strip.
	mw, mh := w.sh.ListSize()
	return mw, max(mh, 1)
}

// mainTitle is the breadcrumb of what is open in the active pane, after a dot
// when there are unsaved edits. The status bar says so too, but it cuts its
// left side first, and on a narrow terminal the keys leave it no room.
func (w *workspace) mainTitle() string {
	title := paneNames[w.active]
	st := w.behind(w.active)
	if titles := st.Titles(); len(titles) > 0 {
		title = icons.ASCII(strings.Join(titles, " › "))
	}
	// The count stands beside the title, where no short window drops it.
	var count string
	if c, ok := st.top().(counted); ok {
		if n := c.count(); n != "" {
			count = icons.ASCII(" · ") + n
		}
	}
	var dot string
	if w.dirty {
		dot = icons.ASCII("● ")
	}
	// Beside the preview the heading has the list's column only, and a count
	// has to fit beside the filter key: the front of a long breadcrumb goes,
	// never where the user is.
	if count != "" || w.active == paneRules && w.previewShown() {
		room, _ := w.mainSize()
		if count != "" && st.Filter() != nil {
			room -= filterKeyRoom
		}
		if over := lipgloss.Width(dot+title+count) - room; over > 0 {
			title = ansi.TruncateLeft(title, over+1, icons.ASCII("…"))
		}
	}
	return dot + title + count
}

// The frame's: under barRows the command bar is shortBarWidth cells in front
// of the status row.
const (
	// filterKeyRoom is what the heading's filter key takes, shrunk to "/".
	filterKeyRoom = 6

	barRows       = 24
	shortBarWidth = 4
)

// filterRoom is the width of the heading's filter field and the gap before it.
const filterRoom = 26

// subtitle is the active pane's subtitle: its first paragraph beside the title
// when it fits there, and what is left for the body. Beside the preview one
// that does not fit is dropped, so that it takes no rows from the component,
// unless that is a form: ? types a character there, and the line is the help.
func (w *workspace) subtitle() (beside, below string) {
	if w.paneHidden() {
		return "", ""
	}
	_, sub := w.behind(w.active).Heading()
	mw, _ := w.mainSize()
	narrowed := w.active == paneRules && w.previewShown()
	first, rest, _ := strings.Cut(sub, "\n\n")
	need := lipgloss.Width(w.mainTitle()) + 2 + lipgloss.Width(first)
	// The heading drops a subtitle that would crowd the filter field.
	if w.behind(w.active).Filter() != nil {
		need += filterRoom
	}
	// The buttons may push an explanation out of the heading, never a line
	// that says something else.
	if bs := w.titleButtons(); len(bs) > 0 && !w.explains() {
		need += 2 + lipgloss.Width(widget.ButtonRow(bs, w.width*4))
	}
	if strings.Contains(first, "\n") || need > mw {
		// Filtering types too, but its line takes no help's place, and the
		// list must not move when / is pressed.
		if st := w.stacks[paneRules]; narrowed && (!st.Typing() || st.Filtering()) {
			return "", ""
		}
		if w.explains() {
			return "", rest
		}
		return "", sub
	}
	return first, rest
}

// explains is whether the first paragraph of the subtitle only explains a
// list or sums it up, so a short heading can do without it. A form's is its
// help, and Apply's names the store.
func (w *workspace) explains() bool {
	switch st := w.behind(w.active); w.active {
	case paneRules:
		return st.Filter() != nil
	case paneTests:
		// Until the mapping compiles it says why there are no tests.
		c, ok := st.top().(*testList)
		return ok && c.res.Compiled
	}
	return false
}

func (w *workspace) mainBody() string {
	mw, mh := w.mainSize()
	return hit.Area("editor", lipgloss.Place(mw, mh, lipgloss.Left, lipgloss.Top, fitHeight(w.paneBody(w.active, mw, mh), mh)))
}

// paneBody is pane p's top component, under what of its subtitle does not fit
// beside the title.
func (w *workspace) paneBody(p pane, width, height int) string {
	if p == paneApply {
		if why := w.applyBlocked(); why != "" {
			return w.blockedSteps(width, why)
		}
	} else if w.loadErr != nil && p != paneCheck {
		return style.Subtitle.Width(width).Render(mustLoad)
	}
	head := w.paneHead(p, width)
	rows := max(height-rowsAbove(head), 1)
	return head + w.behind(p).View(width, rows)
}

// paneHead is what stands over pane p's component, ending in a newline when
// there is anything: the one place that says how many heading rows a pane has.
func (w *workspace) paneHead(p pane, width int) string {
	var head string
	if banner := w.readOnlyBanner(width); banner != "" {
		head = banner + "\n\n"
	}
	if _, below := w.subtitle(); below != "" {
		head += style.Subtitle.Width(width).Render(below) + "\n\n"
	}
	if p == paneApply && w.dirty {
		head += style.Warn.Width(width).Render(applyUnsaved) + "\n\n"
	}
	return head
}

// fitHeight cuts s to h lines. The shell pads the main pane but never cuts it,
// and a pane taller than its room would push the status bar off the screen.
func fitHeight(s string, h int) string {
	if lines := strings.Split(s, "\n"); len(lines) > h {
		return strings.Join(lines[:h], "\n")
	}
	return s
}

// topBarPills is the file and the model on the top bar, as pills after the
// badge. The notebook sidebar is only the nav and the status line only keys and
// a counter, so neither fits anywhere else. The model gets at most a third of
// what the badge leaves; the file keeps the rest, its path cut from the left.
func (w *workspace) topBarPills() shell.TopBar {
	ic := icons.I()
	room := w.width - 3 - w.sh.BadgeWidth()
	chrome := func(icon string) int { return 2 + lipgloss.Width(strings.TrimSpace(icon+" ")) + 1 }
	label := ansi.Truncate(style.SanitizeTerminal(w.model.label), max(room/3-chrome(ic.Model), 6), "…")
	modelW := lipgloss.Width(label) + chrome(ic.Model)
	file := shortPath(style.SanitizeTerminal(w.path), w.wd, w.home, max(room-modelW-1-chrome(ic.Tuple), 8))
	return shell.TopBar{
		Profile: shell.TopSeg{Icon: ic.Tuple, Text: file},
		Model:   shell.TopSeg{Icon: ic.Model, Text: label},
	}
}

// actions are the footer's actions: the open pane's own keys and, when no
// overlay or field has the keys, the workspace's, which work in every pane.
func (w *workspace) actions(keys []string) []shell.Action {
	acts, _ := shell.SplitKeys(keys)
	if _, st := w.dialog(); st != nil || w.help || w.pal != nil || w.covered() || w.focus == shell.FocusSidebar || (!w.paneHidden() && w.loadErr == nil && w.stacks[w.active].Typing()) {
		return acts
	}
	globals := []shell.Action{{Key: "1-4", Label: "panes"}, {Key: "tab", Label: "next pane"}}
	if w.loadErr == nil {
		globals = append(globals, shell.Action{Key: "ctrl+s", Label: "save"})
	}
	// ctrl+t is the preview's: only where the preview shows and has a section
	// to switch to (see key).
	if w.focus == shell.FocusPanel && w.active == paneRules && w.previewShown() {
		if _, ok := w.preview.Switch(); ok {
			globals = append(globals, shell.Action{Key: "ctrl+t", Label: "file/event"})
		}
	}
	// Last, so a narrow row drops it first: ? and the palette have it too.
	if w.active == paneRules {
		label := strings.TrimPrefix(w.previewHint(), "v ")
		globals = append(globals, shell.Action{Key: "v", Label: label})
	}
	for _, g := range globals {
		if !slices.ContainsFunc(acts, func(a shell.Action) bool { return a.Key == g.Key }) {
			acts = append(acts, g)
		}
	}
	return acts
}

// counter is the status line's right-hand count for the open pane.
func (w *workspace) counter() string {
	switch w.active {
	case paneRules:
		return mapping.Plural(len(w.doc.Rules), "rule")
	case paneCheck:
		return mapping.Plural(len(w.findings), "problem")
	case paneTests:
		if w.tests.Compiled {
			return w.testsBadge() + " passed"
		}
	}
	return ""
}

func (w *workspace) nav() []shell.NavItem {
	ic := icons.I()
	// Not ic.Check for Check: a tick beside the name would read as its verdict.
	glyphs := [paneCount]string{ic.Tuple, ic.Query, ic.Assert, ic.Change}
	badges := [paneCount]string{
		strconv.Itoa(len(w.doc.Rules)),
		checkBadge(w.findings, w.sess.Index != nil),
		w.testsBadge(),
		w.applyBadge(),
	}
	items := make([]shell.NavItem, paneCount)
	for p := range paneCount {
		items[p] = shell.NavItem{
			Label: paneNames[p], Icon: glyphs[p], Badge: badges[p],
			Key: strconv.Itoa(int(p) + 1), Active: p == w.active,
		}
	}
	return items
}

// testsBadge is passed/total, or a dash until a run has something to count.
func (w *workspace) testsBadge() string {
	if !w.tests.Compiled {
		return "–"
	}
	passed := 0
	for _, o := range w.tests.Outcomes {
		if o.Passed {
			passed++
		}
	}
	return fmt.Sprintf("%d/%d", passed, len(w.tests.Outcomes))
}

func (w *workspace) status(acts []shell.Action, keys []string) shell.Status {
	st := shell.Status{Mode: strings.ToUpper(paneNames[w.active]), Position: w.counter(), Keys: keys}
	if w.busy > 0 {
		st.Spinner = w.spin.View()
	}
	// The position gives way to the findings: it only counts what is listed.
	if lipgloss.Width(w.problems()) > w.statusRoom(st, acts) {
		st.Position = ""
	}
	st.Left = w.statusLeft(w.statusRoom(st, acts))
	return st
}

// statusRoom is the cells the row has for st.Left once the chip, the position,
// the first action and the hints at the far end have theirs.
func (w *workspace) statusRoom(st shell.Status, acts []shell.Action) int {
	room := w.width - lipgloss.Width(style.Badge(st.Mode, style.Primary)) - 5
	if w.height < barRows {
		room -= shortBarWidth
	}
	room -= lipgloss.Width(icons.ASCII(strings.Join(st.Keys, " · ")))
	if st.Position != "" {
		room -= lipgloss.Width(st.Position) + 2
	}
	if len(acts) > 0 {
		room -= lipgloss.Width(icons.ASCII(acts[0].Key+" "+acts[0].Label)) + 2
	}
	if st.Spinner != "" {
		room -= lipgloss.Width(st.Spinner) + 1
	}
	return room
}

// problems is the status row's count of findings, "" with none to say: the
// Check pane's own count sits on the right of the row.
func (w *workspace) problems() string {
	if n := len(w.findings); n > 0 && w.active != paneCheck {
		return mapping.Plural(n, "problem")
	}
	return ""
}

// statusLeft is as many whole parts as fit in room cells, the ones that matter
// most first.
func (w *workspace) statusLeft(room int) string {
	var parts []string
	add := func(part string) {
		if lipgloss.Width(strings.Join(append(parts, part), " · ")) <= room {
			parts = append(parts, part)
		}
	}
	if p := w.problems(); p != "" {
		add(p)
	}
	// The rail has no badges, so what they say stands here. The help's scroll
	// and close keys need the row to themselves.
	if w.sh.SidebarShown() != shell.SidebarOpen && !w.help {
		if b := w.testsBadge(); b != "–" && b != "0/0" && w.active != paneTests {
			add("tests " + b)
		}
		if b := w.applyBadge(); b != "–" {
			add("apply " + b)
		}
	}
	if w.dirty {
		add(icons.ASCII("● unsaved"))
	}
	return strings.Join(parts, " · ")
}

const (
	helpScrollHint = "↑↓ pgup/pgdn scroll"
	helpCloseHint  = "? / esc / q / ↵ close"
)

// helpKeys are the status hints while the help is open: the same words as the
// playground's, the scroll hint going first and the close hint shortened to
// "esc close" only when the row is too narrow for it.
func (w *workspace) helpKeys() []string {
	dw, dh := w.helpSize()
	options := [][]string{{helpCloseHint}}
	if len(w.helpLines(dw)) > max(dh-1, 1) { // the scroll keys only when something is out of view
		options = [][]string{{helpScrollHint, helpCloseHint}, {helpCloseHint}}
	}
	for _, keys := range options {
		if len(w.fitKeys(slices.Clone(keys))) == len(keys) {
			return keys
		}
	}
	return []string{"esc close"}
}

// keys are the hints for what has the keys now.
func (w *workspace) keys() []string {
	switch {
	case w.help:
		return w.helpKeys()
	case w.pal != nil:
		return []string{"↑↓ move", "↵ choose", "esc close"}
	}
	if _, st := w.dialog(); st != nil {
		return w.fitKeys(slices.Clone(st.Keys()))
	}
	switch {
	case w.covered():
		return w.panelKeys()
	case w.focus == shell.FocusSidebar:
		return []string{"↑↓ move", "↵ open", "q quit", "? help"}
	case w.loadErr != nil || w.paneHidden():
		return w.paneKeys()
	}
	return w.fitKeys(w.paneKeys())
}

// paneKeys are every hint the active pane has in the state it is in, the ones
// a narrow footer drops included.
func (w *workspace) paneKeys() []string { return w.keysOf(w.stacks[w.active]) }

// keysOf is paneKeys with st for the active pane's stack.
func (w *workspace) keysOf(st *Stack) []string {
	switch {
	case w.paneHidden() && w.loadErr != nil:
		return []string{"e editor", "esc sidebar", "? help"}
	case w.paneHidden():
		return []string{"esc sidebar", "? help"}
	case w.loadErr != nil && !st.Typing(): // only Check is not hidden
		if st.FilterApplied() {
			return []string{"e editor", "/ filter", "esc clear filter", "? help"}
		}
		return []string{"e editor", "/ filter", "esc sidebar", "? help"}
	}
	keys := slices.Clone(st.Keys())
	// While a field takes text, esc and ? are the field's.
	if st.Typing() {
		return keys
	}
	// esc at the top of a pane is the workspace's, whatever the root calls it
	// (the rules hub says quit), except while Apply plans: then it cancels.
	if st.Depth() == 1 && !w.planningShown() {
		for i, k := range keys {
			if strings.HasPrefix(k, "esc ") && k != "esc clear filter" {
				keys[i] = "esc sidebar"
			}
		}
	}
	if !slices.Contains(keys, "? help") {
		keys = append(keys, "? help")
	}
	// Offered in the list deleted from, and first: a narrow footer drops hints
	// from the end, and this one does not last.
	if r, ok := st.top().(restorer); ok && w.undoable() {
		if l, _ := r.restored(w.sess.undo); l != nil {
			keys = append([]string{undoHint}, keys...)
		}
	}
	return keys
}

// fitKeys drops whole hints from the end until the keycaps fit what the status
// row has beside its chip, so none is cut mid-word. "? help" and the esc
// hints go last: they are how the user finds the rest and gets out.
func (w *workspace) fitKeys(keys []string) []string {
	room := w.width - lipgloss.Width(style.Badge(strings.ToUpper(paneNames[w.active]), style.Primary)) - 3
	if w.height < barRows {
		room -= shortBarWidth
	}
	// The help's keys are the last on the row: the position and the problem
	// count keep their places before them.
	if w.help {
		for _, taken := range []string{w.counter(), w.problems()} {
			if taken != "" {
				room -= lipgloss.Width(taken) + 2
			}
		}
	}
	width := func() int {
		n := 0
		for _, k := range keys {
			n += lipgloss.Width(style.Keycap(icons.ASCII(k))) + 1
		}
		return n
	}
	for i := len(keys) - 1; i >= 0 && width() > room; i-- {
		if keys[i] != "? help" && !strings.HasPrefix(keys[i], "esc ") {
			keys = slices.Delete(keys, i, i+1)
		}
	}
	// Still too wide: the esc hints are given up too, the last one standing.
	for i := len(keys) - 1; i > 0 && width() > room; i-- {
		if keys[i] != "? help" {
			keys = slices.Delete(keys, i, i+1)
		}
	}
	return keys
}

// helpWide is whether the help spans the terminal: below this width half of it
// is too narrow for a key and its words side by side.
func (w *workspace) helpWide() bool { return w.width < 80 }

// helpSize is the interior of the help dialog.
func (w *workspace) helpSize() (int, int) {
	return w.sh.DialogRoom(helpButtons, "", w.helpWide())
}

var helpButtons = []widget.Button{{Label: "Close", Key: "esc", Main: true}}

func (w *workspace) setDialog() {
	switch {
	case w.help:
		hw, hh := w.helpSize()
		if w.helpWide() {
			w.sh.SetWideDialog("Keys", w.helpBody(hw, hh))
		} else {
			w.sh.SetDialog("Keys", w.helpBody(hw, hh))
		}
		w.sh.SetDialogButtons(helpButtons)
	default:
		if _, st := w.dialog(); st != nil {
			w.setStackDialog(st)
			return
		}
		w.sh.SetDialog("", "")
	}
}

// keysLine is the hints on one line. A hint that does not fit is dropped whole,
// last first, rather than cut mid-word; the first is cut only when alone.
func keysLine(keys []string, width int) string {
	keys = slices.Clone(keys)
	for i, k := range keys {
		keys[i] = icons.ASCII(k)
	}
	for len(keys) > 1 && lipgloss.Width(strings.Join(keys, " · ")) > width {
		keys = keys[:len(keys)-1]
	}
	return style.Faint.Render(ansi.Truncate(strings.Join(keys, " · "), width, "…"))
}

// helpBody is what is in front (its keys and what it explains), then the global
// keys, scrolled to helpOff.
func (w *workspace) helpBody(dw, dh int) string {
	lines := w.helpLines(dw)
	rows := max(dh-1, 1)
	w.helpOff = min(w.helpOff, max(len(lines)-rows, 0))
	hint := []string{helpCloseHint}
	if len(lines) > rows {
		hint = []string{helpScrollHint, helpCloseHint}
	}
	if lipgloss.Width(icons.ASCII(strings.Join(hint, " · "))) > dw {
		hint = hint[len(hint)-1:] // the scroll hint goes before the way out
	}
	if lipgloss.Width(icons.ASCII(hint[0])) > dw {
		hint = []string{"esc close"}
	}
	return scrolled(lines, w.helpOff, rows) + "\n\n" + keysLine(hint, dw)
}

// helpLines is the help text wrapped to the dialog's interior.
func (w *workspace) helpLines(dw int) []string {
	body := style.Faint.Render("GLOBAL") + "\n" + shell.KeyTable(globalKeys, dw) + "\n\n" + w.sh.VersionsHelp()
	if front := w.helpFront(dw); front != "" {
		body = front + "\n\n" + body
	}
	// Measured as the dialog will wrap it, or the scroll would count rows that
	// are not the ones on screen.
	return strings.Split(lipgloss.NewStyle().Width(dw).Render(body), "\n")
}

// helpFront is the help's first section, for the overlay or else the pane: its
// name, the keys it takes now and what it explains.
func (w *workspace) helpFront(dw int) string {
	st, name := w.stacks[w.active], paneNames[w.active]
	var keys []string
	if _, over := w.dialog(); over != nil {
		st = over
		keys = st.Keys()
	} else {
		keys = w.paneKeys()
	}
	title, text, explained := st.Help()
	if !explained {
		title, _ = st.Heading()
	}
	if title != "" {
		name = title
	}
	var rows [][2]string
	for _, k := range keys {
		// Keys GLOBAL already lists with the same meaning.
		if k == "? help" || k == "esc back" || k == "esc sidebar" {
			continue
		}
		key, label := splitHint(k)
		if label != "" {
			rows = append(rows, [2]string{key, label})
		}
	}
	// u works away from the list it is offered in, so the help says so there too.
	if w.undoable() && !slices.Contains(keys, undoHint) {
		key, label := splitHint(undoHint)
		rows = append(rows, [2]string{key, label})
	}
	var parts []string
	if len(rows) > 0 {
		parts = append(parts, shell.KeyTable(rows, dw))
	}
	if explained {
		parts = append(parts, icons.ASCII(text))
	}
	if len(parts) == 0 {
		return ""
	}
	return style.Faint.Render(strings.ToUpper(name)) + "\n" + strings.Join(parts, "\n\n")
}

// scrolled is h lines of lines from off, a marker replacing the first or last
// line when there is more that way.
func scrolled(lines []string, off, h int) string {
	lines = lines[off:]
	if off > 0 {
		lines[0] = moreMark("↑", off+1)
	}
	if len(lines) > h {
		hidden := len(lines) - h + 1
		lines = lines[:h]
		lines[h-1] = moreMark("↓", hidden)
	}
	return strings.Join(lines, "\n")
}

// splitHint cuts a hint into the keys it names and what they do. A key part can
// name several keys: "n / esc cancel".
func splitHint(hint string) (key, label string) {
	key, label, _ = strings.Cut(hint, " ")
	for strings.HasPrefix(label, "/ ") {
		next, rest, _ := strings.Cut(label[2:], " ")
		key, label = key+" / "+next, rest
	}
	return key, label
}
