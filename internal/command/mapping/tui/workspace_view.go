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
)

const (
	minWidth, minHeight = 60, 16
	// previewMin is the main width from which the preview sits beside the
	// Rules stack. Below it the editor needs every column.
	previewMin    = 100
	previewGutter = 2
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
	w.sh.SetMainDetail("", 0) // mainBody names the preview when it draws it
	w.sh.SetMain(w.mainTitle(), w.mainBody())
	beside, _ := w.subtitle()
	w.sh.SetMainSubtitle(beside)
	w.sh.SetMainFilter(nil)
	if !w.paneHidden() {
		w.sh.SetMainFilter(w.stacks[w.active].Filter())
	}
	keys := w.keys()
	_, tail := shell.SplitKeys(keys)
	acts := w.actions(keys)
	w.sh.SetActions(acts)
	w.sh.SetStatus(w.status(acts, tail))
	// Mappings has no command palette, so the bar takes no press.
	w.sh.SetCommandBar(shell.CommandBar{Dim: true})
	w.setDialog()
	w.sh.SetToast(w.toasts.View())
	w.sh.SetFocus(w.focus)
	return w.sh.View()
}

// mainSize is the room the active pane has under its header.
func (w *workspace) mainSize() (int, int) {
	// MainSize already leaves room for the collapsed nav strip.
	mw, mh := w.sh.MainSize()
	return mw, max(mh, 1)
}

// previewShown is whether the Rules pane has room for the preview beside its
// stack. A dialog on top is a question about the stack, so it has the pane.
func (w *workspace) previewShown() bool {
	mw, _ := w.mainSize()
	return mw >= previewMin && !w.stacks[paneRules].Dialog()
}

// editorWidth is the width of the Rules stack when the preview is beside it.
func editorWidth(mw int) int { return min(max(mw/2-2, 32), 72) }

// mainTitle is the breadcrumb of what is open in the active pane, after a dot
// when there are unsaved edits. The status bar says so too, but it cuts its
// left side first, and on a narrow terminal the keys leave it no room.
func (w *workspace) mainTitle() string {
	title := paneNames[w.active]
	if titles := w.stacks[w.active].Titles(); len(titles) > 0 {
		title = icons.ASCII(strings.Join(titles, " › "))
	}
	var dot string
	if w.dirty {
		dot = icons.ASCII("● ")
	}
	// Beside the preview the heading has the list's column only: the front of
	// a long breadcrumb goes, never where the user is.
	if w.active == paneRules && w.previewShown() {
		mw, _ := w.mainSize()
		if over := lipgloss.Width(dot+title) - editorWidth(mw); over > 0 {
			title = ansi.TruncateLeft(title, over+1, icons.ASCII("…"))
		}
	}
	return dot + title
}

// The frame's: under barRows the command bar is shortBarWidth cells in front
// of the status row.
const (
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
	_, sub := w.stacks[w.active].Heading()
	mw, _ := w.mainSize()
	narrowed := w.active == paneRules && w.previewShown()
	if narrowed {
		mw = editorWidth(mw)
	}
	first, rest, _ := strings.Cut(sub, "\n\n")
	need := lipgloss.Width(w.mainTitle()) + 2 + lipgloss.Width(first)
	// The heading drops a subtitle that would crowd the filter field.
	if w.stacks[w.active].Filter() != nil {
		need += filterRoom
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
	switch st := w.stacks[w.active]; w.active {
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
	if w.active == paneRules && w.previewShown() {
		ew := editorWidth(mw)
		editor := hit.Area("editor", lipgloss.Place(ew+previewGutter, mh, lipgloss.Left, lipgloss.Top, fitHeight(w.paneBody(paneRules, ew, mh), mh)))
		preview := hit.Area("scroll:preview", lipgloss.Place(mw-ew-previewGutter, mh, lipgloss.Left, lipgloss.Top, w.preview.View(mw-ew-previewGutter, mh)))
		title, notes := w.preview.Heading()
		w.sh.SetMainDetail(title, ew)
		w.sh.SetMainDetailNotes(notes...)
		return fitHeight(lipgloss.JoinHorizontal(lipgloss.Top, editor, preview), mh)
	}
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
	return head + w.stacks[p].View(width, rows)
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
	if w.help || w.overlay != nil || w.focus == shell.FocusSidebar || (!w.paneHidden() && w.loadErr == nil && w.stacks[w.active].Typing()) {
		return acts
	}
	globals := []shell.Action{{Key: "1-4", Label: "panes"}, {Key: "tab", Label: "next pane"}}
	if w.loadErr == nil {
		globals = append(globals, shell.Action{Key: "ctrl+s", Label: "save"})
	}
	// ctrl+t is the preview's: only where the preview shows and has a section
	// to switch to (see key).
	if w.overlay == nil && w.focus == shell.FocusPanel && w.active == paneRules && w.previewShown() {
		if _, ok := w.preview.Switch(); ok {
			globals = append(globals, shell.Action{Key: "ctrl+t", Label: "file/event"})
		}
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
	case w.overlay != nil:
		return w.fitKeys(slices.Clone(w.overlay.Keys()))
	case w.focus == shell.FocusSidebar:
		return []string{"↑↓ move", "↵ open", "q quit", "? help"}
	case w.loadErr != nil || w.paneHidden():
		return w.paneKeys()
	}
	return w.fitKeys(w.paneKeys())
}

// paneKeys are every hint the active pane has in the state it is in, the ones
// a narrow footer drops included.
func (w *workspace) paneKeys() []string {
	switch {
	case w.loadErr != nil:
		if w.active == paneCheck {
			return []string{"e editor", "/ filter", "? help"}
		}
		return []string{"e editor", "? help"}
	case w.paneHidden():
		return []string{"? help"}
	}
	st := w.stacks[w.active]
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

const (
	// maxChipRoom is the most the model chip is allowed to claim from the keys:
	// a longer label is cut by the shell.
	maxChipRoom = 14
	// chipChrome is what the chip costs besides its label: padding, caps, a gap.
	chipChrome = 8
)

// fitKeys drops whole hints from the end until the keycaps leave room for the
// model chip, so the status bar never cuts one mid-word. "? help" and the esc
// hints go last: they are how the user finds the rest and gets out.
func (w *workspace) fitKeys(keys []string) []string {
	room := w.width - min(lipgloss.Width(w.model.label), maxChipRoom) - chipChrome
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
	if w.helpWide() {
		return w.sh.WideDialogSize()
	}
	return w.sh.DialogSize()
}

func (w *workspace) setDialog() {
	dw, dh := w.sh.DialogSize()
	switch {
	case w.help:
		hw, hh := w.helpSize()
		if w.helpWide() {
			w.sh.SetWideDialog("Keys", w.helpBody(hw, hh))
		} else {
			w.sh.SetDialog("Keys", w.helpBody(hw, hh))
		}
	case w.overlay != nil:
		title, _ := w.overlay.Heading()
		body := w.overlayBody(dw, dh)
		if w.overlayAlarms() {
			w.sh.SetDialog(title, body, style.Red)
		} else {
			w.sh.SetDialog(title, body)
		}
	default:
		w.sh.SetDialog("", "")
	}
}

// overlayAlarms is whether the overlay asks about losing something, which the
// dialog marks in red.
func (w *workspace) overlayAlarms() bool {
	switch w.overlay.top().(type) {
	case *quitPrompt, *confirm:
		return true
	}
	return false
}

// overlayBody is the overlay's subtitle, its top component, and its keys.
// DialogSize's height leaves a row for the keys line, so the component gets
// the rest less the blank row above that line.
func (w *workspace) overlayBody(dw, dh int) string {
	head, keys, rows := w.overlayLayout(dw, dh)
	return head + w.overlay.View(dw, rows) + "\n\n" + keys
}

// overlayLayout is what stands above and under the overlay's component in its
// dialog, and the rows that are left for it.
func (w *workspace) overlayLayout(dw, dh int) (head, keys string, rows int) {
	st := w.overlay
	if _, sub := st.Heading(); sub != "" {
		head = style.Subtitle.Width(dw).Render(sub) + "\n\n"
	}
	// A hint that does not fit goes on a second row, not out of the dialog:
	// esc cancel is the way out. The extra row comes off the component's room.
	keys = wrapKeys(st.Keys(), dw)
	if w.kept {
		keys = style.Faint.Render(ansi.Truncate("esc discards what you typed", dw, "…"))
	}
	rows = max(dh-lipgloss.Height(head)-strings.Count(keys, "\n"), 1)
	return head, keys, rows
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

// wrapKeys is the hints wrapped between actions to width, none dropped.
func wrapKeys(keys []string, width int) string {
	keys = slices.Clone(keys)
	for i, k := range keys {
		keys[i] = icons.ASCII(k)
	}
	return style.Faint.Render(shell.WrapHint(strings.Join(keys, " · "), width))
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
	if w.overlay != nil {
		st = w.overlay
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
// name several keys: "n / esc / enter cancel".
func splitHint(hint string) (key, label string) {
	key, label, _ = strings.Cut(hint, " ")
	for strings.HasPrefix(label, "/ ") {
		next, rest, _ := strings.Cut(label[2:], " ")
		key, label = key+" / "+next, rest
	}
	return key, label
}
