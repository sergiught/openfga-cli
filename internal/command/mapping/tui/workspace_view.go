package tui

import (
	"fmt"
	"path/filepath"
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
	msg := "Terminal too small. It needs 60x16."
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center,
		style.Faint.Render(ansi.Wrap(msg, max(width, 1), "")))
}

func (w *workspace) View() string {
	if w.width < minWidth || w.height < minHeight {
		return tooSmallView(w.width, w.height)
	}
	w.sh.SetSidebar(w.nav())
	w.sh.SetBrand(w.opts.Version, w.opts.Server)
	w.sh.SetTop("", "", w.count())
	w.sh.SetTopBar(w.topBar())
	w.sh.SetPanel(nil)
	panel := w.sidePanel() // before the pane: it takes columns from it
	w.sh.SetMain(w.mainTitle(), w.mainBody())
	// Inside a section, its name in the breadcrumb is the way back up.
	crumb := ""
	if w.behind(w.active).Depth() > 1 {
		crumb = paneNames[w.active]
	}
	w.sh.SetMainCrumb(crumb, "nav:"+strconv.Itoa(int(w.active)))
	beside, _ := w.subtitle()
	w.sh.SetMainSubtitle(beside)
	w.sh.SetMainFilter(nil)
	if !w.paneHidden() && !w.covered() {
		st := w.behind(w.active)
		w.sh.SetMainFilter(st.Filter())
		w.sh.SetMainFilterTyping(st.Filtering())
	}
	w.sh.SetMainActions(w.titleButtons())
	// The Add button underlines its key, so "a add" below would say it twice.
	w.sh.SetSaidByButton("add", "add tuple")
	w.fillPanel(panel)
	keys := w.keys()
	_, tail := shell.SplitKeys(keys)
	acts := w.actions(keys)
	w.sh.SetActions(acts)
	w.drawPalette() // before the status: it takes columns from it
	w.sh.SetStatus(w.status(acts, tail))
	w.setDialog()
	w.sh.SetToast(w.toasts.View())
	w.sh.SetMessage(w.toasts.Line())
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
		title = icons.ASCII(strings.Join(titles, " ▸ "))
	}
	var dot string
	if w.dirty {
		dot = icons.ASCII("● ")
	}
	// Beside the preview the heading has the list's column only, and a count
	// has to fit beside the filter key: the front of a long breadcrumb goes,
	// never where the user is.
	count := w.count()
	if count != "" || w.active == paneRules && w.previewShown() {
		room, _ := w.mainSize()
		if count != "" {
			room -= 2 + lipgloss.Width(count)
			if st.Filter() != nil {
				room -= filterKeyRoom
			}
		}
		if over := lipgloss.Width(dot+title) - room; over > 0 {
			title = ansi.TruncateLeft(title, over+1, icons.ASCII("…"))
		}
	}
	return dot + title
}

// count is how much the active pane's list holds, for beside its title.
func (w *workspace) count() string {
	if w.paneHidden() {
		return ""
	}
	if c, ok := w.behind(w.active).top().(counted); ok {
		return c.count()
	}
	return ""
}

// filterKeyRoom is what the heading's filter key takes, shrunk to "/".
const filterKeyRoom = 6

// filterRoom is the width of the heading's filter field and the gap before it.
const filterRoom = 32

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
	if n := w.count(); n != "" {
		need += 2 + lipgloss.Width(n)
	}
	// The heading drops a subtitle that would crowd the filter field.
	if w.behind(w.active).Filter() != nil {
		need += filterRoom
	}
	// The buttons may push an explanation out of the heading, never a line
	// that says something else.
	if bs := w.titleButtons(); len(bs) > 0 && !w.explains() {
		need += 2 + lipgloss.Width(widget.ButtonRow(bs, w.width*4, 1))
	}
	if strings.Contains(first, "\n") || need > mw {
		// Filtering types too, but its line takes no help's place, and the
		// list must not move when / is pressed.
		if st := w.stacks[paneRules]; narrowed && (!st.Typing() || st.Filtering()) {
			// A short form of the line may still stand beside the title.
			if b, ok := w.behind(w.active).top().(briefly); ok && need-lipgloss.Width(first)+lipgloss.Width(b.brief()) <= mw {
				return b.brief(), ""
			}
			return "", ""
		}
		if w.explains() {
			// A short form of the line may still stand beside the title.
			if b, ok := w.behind(w.active).top().(briefly); ok && !narrowed {
				return b.brief(), rest
			}
			return "", rest
		}
		return "", sub
	}
	// The buttons take their cells from a line that only explains, so its short
	// form stands where the long one would be pushed out.
	if b, ok := w.behind(w.active).top().(briefly); ok && w.explains() {
		if bs := w.titleButtons(); len(bs) > 0 && need+2+lipgloss.Width(widget.ButtonRow(bs, w.width*4, 1)) > mw {
			return b.brief(), rest
		}
	}
	return first, rest
}

// briefly is a component whose heading line has a short form, for a heading
// without the room for the long one.
type briefly interface{ brief() string }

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
		// Any edit changes it, so it is read at each draw.
		w.apply.saved = !w.dirty
	} else if w.loadErr != nil && p != paneCheck {
		return style.Subtitle.Width(width).Render(mustLoad) + "\n\n" + style.Failure.Width(width).Render(w.firstLoadError())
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
	if p == paneRules && w.fresh && w.stacks[p] != nil && len(w.stacks[p].items) == 1 {
		text := style.SanitizeTerminal(filepath.Base(w.path)) + " does not exist yet; it is created when you save"
		head += style.Warn.Width(width).Render(text) + "\n\n"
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

// topBar is the file and the model it is for. The model gets at most a third of
// what the badge leaves; the file keeps the rest, its path cut from the left.
func (w *workspace) topBar() shell.TopBar {
	between := 3 // " › "
	if icon := icons.I().Model; icon != "" {
		between += lipgloss.Width(icon) + 1
	}
	room := w.sh.TopBarRoom()
	label := ansi.Truncate(style.SanitizeTerminal(w.model.name()), max(room/3, 6), "…")
	file := shortPath(style.SanitizeTerminal(w.path), w.wd, w.home, max(room-lipgloss.Width(label)-between, 8))
	return shell.TopBar{File: file, Model: label}
}

// actions are the footer's actions: the open pane's own keys and, when no
// overlay or field has the keys, the workspace's that matter now. ? has them all.
func (w *workspace) actions(keys []string) []shell.Action {
	acts, _ := shell.SplitKeys(keys)
	if _, st := w.dialog(); st != nil || w.help || w.pal != nil || w.covered() || w.focus == shell.FocusSidebar || (!w.paneHidden() && w.loadErr == nil && w.stacks[w.active].Typing()) {
		return acts
	}
	if w.dirty && w.loadErr == nil {
		acts = append(acts, shell.Action{Key: "ctrl+s", Label: "save"})
	}
	// Open, the preview has its × to close it with.
	if w.active == paneRules && w.loadErr == nil && !w.previewShown() {
		acts = append(acts, shell.Action{Key: "v", Label: "show preview"})
	}
	return acts
}

func (w *workspace) nav() []shell.NavItem {
	ic := icons.I()
	// Not ic.Check for Check or Tests: a tick beside the name, or beside the
	// count on the narrow rail, would read as its verdict.
	glyphs := [paneCount]string{ic.Tuple, ic.Query, ic.Assert, ic.Change}
	badges := [paneCount]string{
		strconv.Itoa(len(w.doc.Rules)),
		checkBadge(w.counted(), w.sess.Index != nil && !w.sess.Quiet),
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
	st := shell.Status{Keys: keys}
	if w.busy > 0 {
		st.Spinner = w.spin.View()
	}
	st.Left = w.statusLeft(w.statusRoom(st, acts))
	return st
}

// statusMargin is the cells either side of the status row's hints, and hintGap
// what parts two of them where the row is short.
const statusMargin, hintGap = 3, 2

// statusRoom is the cells the row has for st.Left once the first action and the
// hints after it have theirs.
func (w *workspace) statusRoom(st shell.Status, acts []shell.Action) int {
	room := w.sh.StatusWidth() - statusMargin
	for _, k := range st.Keys {
		room -= lipgloss.Width(icons.ASCII(k)) + hintGap
	}
	if len(acts) > 0 {
		room -= lipgloss.Width(icons.ASCII(acts[0].Key+" "+acts[0].Label)) + hintGap
	}
	if st.Spinner != "" {
		room -= lipgloss.Width(st.Spinner) + 1
	}
	return room
}

// counted is the findings the badge and the status row count: not those about
// a new item still as it was added, which leaving it drops.
func (w *workspace) counted() []mapping.Finding {
	return slices.DeleteFunc(slices.Clone(w.findings), func(f mapping.Finding) bool {
		return w.sess.held(f.Field, f.Message) != ""
	})
}

// problems is the status row's count of findings, "" with none to say: the
// Check pane lists them.
func (w *workspace) problems() string {
	if n := len(w.counted()); n > 0 && w.active != paneCheck {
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
	helpScrollHint = "↑↓ scroll"
	helpCloseHint  = "esc close"
)

// helpKeys are the status hints while the help is open.
func (w *workspace) helpKeys() []string {
	dw, dh := w.helpSize()
	if len(w.helpLines(dw)) > dh { // the scroll keys only when something is out of view
		return []string{helpScrollHint, helpCloseHint}
	}
	return []string{helpCloseHint}
}

// keys are the hints for what has the keys now.
func (w *workspace) keys() []string {
	switch {
	case w.help:
		return w.helpKeys()
	case w.pal != nil:
		return []string{"↑↓ choose", "↵ run", "esc close"}
	}
	if _, st := w.dialog(); st != nil {
		return slices.Clone(st.Keys())
	}
	switch {
	case w.covered():
		return w.panelKeys()
	case w.focus == shell.FocusSidebar:
		return []string{"↑↓ move", "↵ open", "q quit", "? help"}
	case w.loadErr != nil || w.paneHidden():
		return w.paneKeys()
	}
	return slices.DeleteFunc(w.paneKeys(), func(k string) bool { return slices.Contains(quietHints, k) })
}

// quietHints work but have no place in the status row: the sidebar, the palette
// and ? have them.
var quietHints = []string{"esc sidebar", "t tests"}

// paneKeys are every hint the active pane has in the state it is in, the ones
// a narrow footer drops included.
func (w *workspace) paneKeys() []string { return w.keysOf(w.stacks[w.active]) }

// keysOf is paneKeys with st for the active pane's stack.
func (w *workspace) keysOf(st *Stack) []string {
	switch {
	case w.paneHidden() && w.loadErr != nil:
		return []string{"e editor", "esc sidebar", "? help"}
	case w.paneHidden() && w.active == paneApply && w.canChooseStore():
		return []string{"s store", "esc sidebar", "? help"}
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
	// Beside "p plan": a narrow footer drops hints from the end.
	if w.active == paneApply && st.Depth() == 1 && w.canChooseStore() {
		at := slices.Index(keys, "p plan") + 1
		if at == 0 {
			at = slices.Index(keys, "? help")
		}
		keys = slices.Insert(keys, at, "s store")
	}
	// Offered in the list deleted from, and first: a narrow footer drops hints
	// from the end, and this one does not last.
	if w.undoable() && holdsDeleted(st.top(), w.sess.undo) {
		keys = append([]string{undoHint}, keys...)
	}
	return keys
}

// helpWide is whether the help spans the terminal: below this width half of it
// is too narrow for a key and its words side by side.
func (w *workspace) helpWide() bool { return w.width < helpWideBelow }

const helpWideBelow = 80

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
			w.sh.SetWideDialog("Help", w.helpBody(hw, hh))
		} else {
			w.sh.SetDialog("Help", w.helpBody(hw, hh))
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

// helpBody is what is in front (its keys and what it explains), then the global
// keys, scrolled to helpOff.
func (w *workspace) helpBody(dw, dh int) string {
	lines := w.helpLines(dw)
	w.helpOff = min(w.helpOff, max(len(lines)-dh, 0))
	return scrolled(lines, w.helpOff, dh)
}

// helpLines is the help text wrapped to the dialog's interior.
func (w *workspace) helpLines(dw int) []string {
	keys, about := w.helpFront(dw)
	parts := []string{keys, style.Faint.Render("GLOBAL") + "\n" + shell.KeyTable(w.liveGlobalKeys(), dw),
		about, shell.MouseHelp(), w.sh.VersionsHelp()}
	body := strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "\n\n")
	// Measured as the dialog will wrap it, or the scroll would count rows that
	// are not the ones on screen.
	return strings.Split(lipgloss.NewStyle().Width(dw).Render(body), "\n")
}

// helpFront is the help of the overlay or else the pane, each part under its
// name: the keys it takes now, and what it explains, which comes after every
// key.
func (w *workspace) helpFront(dw int) (keys, about string) {
	st, name := w.stacks[w.active], paneNames[w.active]
	var hints []string
	if _, over := w.dialog(); over != nil {
		st = over
		hints = st.Keys()
	} else {
		hints = w.paneKeys()
	}
	title, text, explained := st.Help()
	if !explained {
		title, _ = st.Heading()
	}
	if title != "" {
		name = title
	}
	var rows [][2]string
	for _, k := range hints {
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
	if w.undoable() && !slices.Contains(hints, undoHint) {
		key, label := splitHint(undoHint)
		rows = append(rows, [2]string{key, label})
	}
	if len(rows) > 0 {
		keys = style.Faint.Render(strings.ToUpper(name)) + "\n" + shell.KeyTable(rows, dw)
	}
	if explained {
		about = style.Faint.Render("ABOUT "+strings.ToUpper(name)) + "\n" + icons.ASCII(text)
	}
	return keys, about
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
