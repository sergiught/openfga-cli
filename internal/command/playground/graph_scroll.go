package playground

import (
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

const (
	// graphLineStep is how many lines a single arrow keypress targets.
	graphLineStep = 3
	// graphColStep is how many columns a single left/right keypress pans.
	graphColStep = 6
)

// graphOpts is the diagram state handed to the renderer.
func (m *Model) graphOpts() fga.DiagramOptions {
	w, _ := m.sh.MainSize()
	return fga.DiagramOptions{
		Expanded: m.graphExpanded, Selected: m.graphSel, Width: w, ViewportHeight: m.graphBodyHeight(),
		FocusEdges: m.graphFocusEdges, Anim: m.graphAnim(), From: m.costFrom,
		Mark: func(k int, line string) string { return hit.Mark(cardID+strconv.Itoa(k), line) },
	}
}

// graphAnim is the diagram's current motion frame, or nil when nothing
// is in flight.
func (m *Model) graphAnim() *fga.DiagramAnim {
	if !motion.Enabled() || m.clock == nil || m.graphView != 0 {
		return nil
	}
	if m.clock.Linear("cards") >= 1 {
		return nil
	}
	p := m.clock.Linear("cards")
	return &fga.DiagramAnim{
		Reveal:     m.clock.Progress("cards"),
		CardReveal: func(k int) float64 { return motion.Stagger(p, k) },
	}
}

// graphAnimating reports whether a clock frame must re-render the graph.
func (m *Model) graphAnimating() bool {
	return m.section == secModel && m.graphView == 0 && len(m.graph.Types) > 0 && m.clock.Linear("cards") < 1
}

// renderGraph renders the model pane in the active view: the node-link
// diagram (default) or the weighted graph (toggled with `v`). The diagram path
// records card bounds for selection.
func (m *Model) renderGraph() string {
	m.graphDetailRows, m.graphWant = 0, nil
	if m.graphStale {
		m.graphBounds = nil
		header := ""
		if m.graphView == 0 {
			header = m.graph.DiagramHeader(m.graphOpts())
		}
		return m.pinGraphHeader(header + "\n\n" + style.Faint.Render("laying out the graph…"))
	}
	if m.graphView == 1 {
		m.graphBounds = nil
		if opts := m.graphOpts(); m.deferLayout(opts) {
			return m.pinGraphHeader(m.graphCache.HeldWeighted())
		}
		return m.pinGraphHeader(m.graph.RenderWeightedCached(m.graphCache, m.costFrom))
	}
	// The legend goes up first: its height is the layout's to know, and it
	// does not depend on the layout.
	m.pinGraphHeader(m.graph.DiagramHeader(m.graphOpts()) + "\n\n")
	opts := m.graphOpts()
	opts.Held = m.deferLayout(opts)
	out, bounds := m.graph.RenderDiagramCached(m.graphCache, opts)
	m.graphBounds = bounds
	body := m.pinGraphHeader(out)
	m.fitGraphDetail()
	pad := m.graphLead()
	for i := range m.graphBounds {
		m.graphBounds[i].Y += pad
	}
	return strings.Repeat("\n", pad) + body
}

// deferLayout reports whether a large model has to keep its old picture while
// the layout for opts is made off the loop, and notes that it is wanted.
func (m *Model) deferLayout(opts fga.DiagramOptions) bool {
	cost := m.graphView == 1
	if len(m.graph.Types) <= graphOffLoop || !m.graph.HeldView(m.graphCache, cost) || m.graph.Holds(m.graphCache, cost, opts) {
		return false
	}
	m.graphWant = &opts
	return true
}

// graphLead is the blank rows above the diagram: one shorter than its room sits
// in the middle of it, or where opening or closing a card leaves the title still.
func (m *Model) graphLead() int {
	room := max(0, m.graphVP.Height()-m.graphCache.Rows())
	if m.graphHeld {
		return min(max(0, m.graphTop-m.graphHeaderHeight()), room)
	}
	return room / 2
}

// fitGraphDetail takes rows off the bottom of the diagram for the selected
// type's definition. The layout still uses the whole body height, so cards keep
// their place as the selection moves.
func (m *Model) fitGraphDetail() {
	if m.graphDetailOf != m.graphSel {
		m.graphDetailOf, m.graphDetailTop = m.graphSel, 0
	}
	if m.cli.Config.DefinitionShown() {
		m.graphDetailRows = m.definitionHeight()
	}
	if m.graphDetailRows > 0 {
		card, _ := m.cardBounds(m.graphSel)
		avail, diagram := m.graphBodyHeight(), m.graphCache.Rows()
		// One row stays blank between the diagram and the panel, and one under
		// the panel: unless that row is what makes the diagram scroll, or what
		// cuts the selected card.
		blank := 1
		left := avail - m.graphDetailRows - 1
		if diagram < left || diagram > left && left > max(card.H, graphDetailMinGraph) {
			blank = 2
		}
		m.graphVP.SetHeight(avail - m.graphDetailRows - blank)
	}
}

// definitionHeight is the rows the selected type's definition has under the
// diagram, 0 with no room for it.
func (m *Model) definitionHeight() int {
	w, _ := m.sh.MainSize()
	// The settled height: a frame of the card rise leaves cards out or a row
	// low, and the panel must not move while it plays.
	card, _ := m.cardBounds(m.graphSel)
	lines, avail, diagram := len(m.graphDetail(w)), m.graphBodyHeight(), m.graphCache.Rows()
	// Room for the longest definition keeps the panel's height, and so the
	// cards, from moving with the selection.
	if lines > 0 {
		if longest := m.longestDefinition(w); avail-diagram-1 >= longest+definitionRows {
			lines = max(lines, longest)
		}
	}
	return graphDetailRows(lines, avail, diagram, card.H)
}

// toggleDefinition shows or hides the selected type's definition and remembers
// the choice.
func (m Model) toggleDefinition() (tea.Model, tea.Cmd) {
	word := "closed"
	if !m.cli.Config.DefinitionShown() {
		if word = "open"; m.definitionHeight() == 0 {
			return m, m.toasts.Push(toast.Info, "no room for the definition")
		}
	}
	m.cli.Config.Definition = word
	m.graphVP.SetContent(m.renderGraph())
	m.uncoverGraphCard()
	if err := m.saveConfig(); err != nil {
		return m, m.configSaveErrCmd(err)
	}
	return m, nil
}

// uncoverGraphCard scrolls up just enough for the whole selected card to show,
// as far as its title stays in view.
func (m *Model) uncoverGraphCard() {
	b, ok := m.cardBounds(m.graphSel)
	top := m.graphVP.YOffset()
	if ok {
		if bottom := b.Y + b.H - m.graphVP.Height(); bottom > top && b.Y > top {
			top = min(b.Y, bottom)
		}
	}
	// Also stops a scroll still heading for the card left.
	m.snapGraphTo(top)
}

// pinGraphHeader splits the legend (everything before the first blank line)
// off a rendered graph and returns the rest for the viewport. The legend is
// wrapped to the pane and drawn above the viewport, which shrinks to make
// room; card bounds shift up so they stay relative to the viewport content.
func (m *Model) pinGraphHeader(out string) string {
	header, body, ok := strings.Cut(out, "\n\n")
	if !ok {
		m.graphHeader = ""
		m.graphVP.SetHeight(m.graphBodyHeight())
		return out
	}
	removed := strings.Count(header, "\n") + 2
	// The cost view puts a note under its legend. The diagram's legend may
	// take a row per group, both of them legend.
	legend, note := header, ""
	if m.graphView == 1 {
		legend, note, _ = strings.Cut(header, "\n")
	}
	for i := range m.graphBounds {
		m.graphBounds[i].Y -= removed
	}
	w, _ := m.sh.MainSize()
	// Wrapped by legend item, in both views; fitGraphHeader trims what a short
	// pane cannot spare.
	// A note under the legend is a sentence, wrapped by word.
	m.graphHeader = fga.WrapLegend(legend, w)
	if _, h := m.sh.MainSize(); m.graphView == 1 && h < costShortRows && note != "" {
		// A short pane keeps its rows for the graph.
		m.graphHeader, note = style.Faint.Render(ansi.Truncate(fga.CostShort, w, "…")), ""
	}
	if note != "" {
		for line := range strings.SplitSeq(ansi.Wordwrap(ansi.Strip(note), w, ""), "\n") {
			m.graphHeader += "\n" + style.Faint.Render(line)
		}
	}
	m.fitGraphHeader(w)
	m.graphVP.SetHeight(m.graphBodyHeight())
	return body
}

// costShortRows is the pane height under which the cost view's legend is one
// short line.
const costShortRows = 20

// graphMinRows is the fewest rows the graph is left when the legend is
// pinned above it; a pane too short for that cuts the legend down instead.
const graphMinRows = 3

// fitGraphHeader keeps the pinned legend from taking the graph's rows in a
// short pane: when the full legend would leave the graph under graphMinRows,
// the legend is cut to one row ending in "…"; when even that leaves the graph
// too few rows, the legend is dropped.
func (m *Model) fitGraphHeader(w int) {
	_, h := m.sh.MainSize()
	if h-m.graphHeaderHeight() >= graphMinRows {
		return
	}
	// One legend row costs the row itself and the blank line under it.
	if h-3 < graphMinRows {
		m.graphHeader = ""
		return
	}
	flat := strings.Join(strings.Fields(strings.ReplaceAll(m.graphHeader, "\n", " ")), " ")
	m.graphHeader = ansi.Truncate(flat, w, "…")
}

// graphHeaderHeight is the lines the pinned legend takes, its blank
// separator line included.
func (m *Model) graphHeaderHeight() int {
	if m.graphHeader == "" {
		return 0
	}
	return strings.Count(m.graphHeader, "\n") + 2
}

// graphBodyHeight is the pane height left for the graph viewport below the
// pinned legend.
func (m *Model) graphBodyHeight() int {
	_, h := m.sh.MainSize()
	return max(1, h-m.graphHeaderHeight())
}

// graphIsSmall reports whether a model is small enough to open with every
// type's lines drawn.
func graphIsSmall(g fga.Graph) bool {
	rels := 0
	for _, t := range g.Types {
		rels += len(t.Relations)
	}
	return len(g.Types) <= 8 && rels <= 40
}

// initGraphState resets selection and expansion for the active view: small
// models open on the type that builds on the most others, large ones on the
// first with relations, and the weighted view carries no diagram state.
func (m *Model) initGraphState() {
	m.graphSel, m.graphExpanded, m.graphBounds, m.graphFocusEdges = "", nil, nil, false
	m.graphDetailOf, m.graphDetailTop, m.graphHeld, m.graphReveal = "", 0, false, graphPlace{}
	m.graphWidened = graphPlace{}
	m.costFrom = ""
	if m.graphView == 1 || len(m.graph.Types) == 0 {
		return
	}
	small := graphIsSmall(m.graph)
	m.graphExpanded = map[string]bool{}
	m.graphFocusEdges = !small
	for _, typ := range m.graph.CardOrder(m.graphOpts()) {
		if m.graphSel != "" && !m.hasRelations(typ) {
			continue
		}
		m.graphSel = typ
		if !small && m.hasRelations(typ) {
			break
		}
	}
}

// toggleGraphFocusEdges switches between drawing every edge and only the
// selected card's, keeping the view where it is.
func (m *Model) toggleGraphFocusEdges() {
	m.graphFocusEdges = !m.graphFocusEdges
	m.graphVP.SetContent(m.renderGraph())
}

// cardBounds finds the last-rendered bounds of typ.
func (m *Model) cardBounds(typ string) (fga.CardBounds, bool) {
	for _, b := range m.graphBounds {
		if b.Type == typ {
			return b, true
		}
	}
	return fga.CardBounds{}, false
}

// selectGraphCard moves the selection by delta in render order (wrapping),
// re-renders, and pans horizontally so the card is visible. The caller scrolls
// vertically to the returned bounds.
func (m *Model) selectGraphCard(delta int) fga.CardBounds {
	n := len(m.graphBounds)
	if n == 0 {
		return fga.CardBounds{}
	}
	idx, found := 0, false
	for i, b := range m.graphBounds {
		if b.Type == m.graphSel {
			idx, found = i, true
			break
		}
	}
	switch {
	case found:
		idx = ((idx+delta)%n + n) % n
	case delta > 0:
		idx = 0
	default:
		idx = n - 1
	}
	m.graphSel = m.graphBounds[idx].Type
	m.graphVP.SetContent(m.renderGraph())
	b, _ := m.cardBounds(m.graphSel)
	m.revealGraphColumns(b)
	return b
}

// openGraph puts a freshly rendered graph (body, already set as the viewport's
// content) at its starting position: on the selected card when there is one,
// else on the first row that draws something within the viewport's width,
// since the layout can leave the top-left of the canvas blank for a whole
// screenful. snapGraphTo clamps, so a graph that fits does not move.
func (m *Model) openGraph(body string) {
	m.resetGraphScroll()
	if m.graphView == 1 {
		b := m.graphCache.CostFirst()
		m.revealGraphColumns(b)
		// In the middle, so that its neighbours show around it.
		m.snapGraphTo(b.Y + b.H/2 - m.graphVP.Height()/2)
		return
	}
	if m.graphSel == "" {
		// The card rise draws cards a few at a time, so the first drawn row
		// of an in-flight frame is not where the settled diagram starts.
		if m.graphAnimating() {
			opts := m.graphOpts()
			opts.Anim = nil
			out, _ := m.graph.RenderDiagramCached(m.graphCache, opts)
			if _, rest, ok := strings.Cut(out, "\n\n"); ok {
				body = rest
			} else {
				body = out
			}
		}
		m.snapGraphTo(firstVisibleRow(body, m.graphVP.Width()))
		return
	}
	m.revealSelectedGraphCard()
}

// revealGraphColumns pans the viewport horizontally just enough to show b,
// keeping its left edge (and so its title) in view when b is wider than it.
func (m *Model) revealGraphColumns(b fga.CardBounds) {
	if x := m.graphVP.XOffset(); b.X < x {
		m.graphVP.SetXOffset(max(0, b.X-2))
	} else if w := m.graphVP.Width(); b.X+b.W > x+w {
		m.graphVP.SetXOffset(max(0, min(b.X+b.W-w+2, b.X-2)))
	}
}

// revealSelectedGraphCard moves the viewport, without animation, to the
// selected card when its title is off screen or the card is cut off. A large
// model opens on its first card, which can sit far below or right of the
// canvas origin.
func (m *Model) revealSelectedGraphCard() {
	b, ok := m.cardBounds(m.graphSel)
	if !ok {
		return
	}
	m.revealGraphColumns(b)
	// The type name sits in the card's top border, so the title row is b.Y.
	// A card cut off at the bottom moves up too, unless its title already is
	// the first row; one that fits in view leaves the viewport alone.
	top, rows := m.graphVP.YOffset(), m.graphVP.Height()
	if title := b.Y; title < top || title >= top+rows || (b.Y+b.H > top+rows && title != top) {
		m.snapGraphTo(b.Y)
	}
	m.uncoverGraphCard()
}

// keepGraphInView fixes up the scroll after a resize. The viewport clamps only
// the vertical offset when its content changes, so a diagram that now fits
// would stay cut off on the left. moved says the diagram was laid out anew, so
// the selected card may be off screen.
func (m *Model) keepGraphInView(moved bool) {
	m.graphVP.SetXOffset(m.graphVP.XOffset())
	b, ok := m.cardBounds(m.graphSel)
	if !moved || !ok {
		return
	}
	m.revealGraphColumns(b)
	if top := m.graphVP.YOffset(); b.Y < top || b.Y >= top+m.graphVP.Height() {
		m.snapGraphTo(b.Y)
	}
	m.uncoverGraphCard()
}

// hasRelations reports whether typ has relations to expand; leaf types
// render the same compact and expanded.
func (m *Model) hasRelations(typ string) bool {
	for _, t := range m.graph.Types {
		if t.Name == typ {
			return len(t.Relations) > 0
		}
	}
	return false
}

// toggleGraphCard expands or collapses the selected card, keeping its title on
// the same screen row.
func (m *Model) toggleGraphCard() {
	if !m.hasRelations(m.graphSel) {
		return
	}
	if m.graphExpanded == nil {
		m.graphExpanded = map[string]bool{}
	}
	m.graphExpanded[m.graphSel] = !m.graphExpanded[m.graphSel]
	m.redrawGraphAnchored()
}

// redrawGraphAnchored renders the diagram again with the selected card's title
// on the screen row it is on now, and its whole width on show: an opened card
// grows to the right.
func (m *Model) redrawGraphAnchored() {
	old, _ := m.cardBounds(m.graphSel)
	// The screen row counts the pinned legend above the viewport.
	row := m.graphHeaderHeight() + old.Y - m.graphVP.YOffset()
	body := m.renderGraph()
	if b, ok := m.cardBounds(m.graphSel); ok {
		m.graphTop = row - (b.Y - m.graphLead())
		m.graphHeld = true
		body = m.renderGraph()
	}
	m.graphVP.SetContent(body)
	// The diagram may have narrowed under the pan.
	m.graphVP.SetXOffset(m.graphVP.XOffset())
	if b, ok := m.cardBounds(m.graphSel); ok {
		m.snapGraphTo(max(0, m.graphHeaderHeight()+b.Y-row))
		m.revealGraphColumns(b)
	}
	if m.graphWant != nil {
		// Still the old picture: the width is shown when the new one lands.
		m.graphWidened = m.graphPlace()
	}
}

// toggleGraphAll collapses every card when all are expanded, else expands all.
func (m *Model) toggleGraphAll() {
	all := true
	for _, t := range m.graph.Types {
		if len(t.Relations) > 0 && !m.graphExpanded[t.Name] {
			all = false
			break
		}
	}
	if all {
		m.graphExpanded = map[string]bool{}
	} else {
		m.graphExpanded = fga.ExpandAll(m.graph)
	}
	m.graphVP.SetContent(m.renderGraph())
	m.graphVP.SetXOffset(m.graphVP.XOffset())
	if m.graphWant != nil {
		// Still the old picture: the view moves when the new one lands.
		m.graphReveal = m.graphPlace()
		return
	}
	m.revealAfterAll()
}

// revealAfterAll shows the selected card once every card has its new size.
// The columns move with them, so it can be outside the visible ones too.
func (m *Model) revealAfterAll() {
	m.graphReveal = graphPlace{}
	if b, ok := m.cardBounds(m.graphSel); ok {
		m.revealGraphColumns(b)
		m.snapGraphTo(b.Y)
	}
}

// graphPlace is where the person is on the diagram, or on their way to.
type graphPlace struct {
	sel      string
	row, col int
}

func (m *Model) graphPlace() graphPlace {
	return graphPlace{m.graphSel, int(math.Round(m.graphTarget)), m.graphVP.XOffset()}
}

// snapGraphTo jumps the vertical scroll to line y with no animation.
func (m *Model) snapGraphTo(y int) {
	y = min(max(0, y), m.graphMaxOffset())
	m.clock.Jump("graph", float64(y))
	m.graphTarget = float64(y)
	m.graphVP.SetYOffset(y)
}

// resetGraphScroll snaps the graph viewport back to the top-left with no motion.
func (m *Model) resetGraphScroll() {
	m.clock.Jump("graph", 0)
	m.graphTarget = 0
	m.graphVP.SetYOffset(0)
	m.graphVP.SetXOffset(0)
}

// graphMaxOffset is the furthest the graph viewport can scroll down.
func (m *Model) graphMaxOffset() int {
	maxOff := m.graphVP.TotalLineCount() - m.graphVP.Height()
	if maxOff < 0 {
		maxOff = 0
	}
	return maxOff
}

// panGraph shifts the graph viewport horizontally by cols (immediate).
func (m Model) panGraph(cols int) (tea.Model, tea.Cmd) {
	if cols >= 0 {
		m.graphVP.ScrollRight(cols)
	} else {
		m.graphVP.ScrollLeft(-cols)
	}
	return m, nil
}

// scrollGraph nudges the scroll target by delta lines (relative).
func (m Model) scrollGraph(delta int) (tea.Model, tea.Cmd) {
	return m.scrollGraphTo(m.graphTarget + float64(delta))
}

// scrollGraphTo sets an absolute scroll target (clamped) and ensures the
// animation loop is running. Repeated calls just retarget the in-flight spring.
func (m Model) scrollGraphTo(target float64) (tea.Model, tea.Cmd) {
	maxOff := float64(m.graphMaxOffset())
	if target < 0 {
		target = 0
	}
	if target > maxOff {
		target = maxOff
	}
	m.graphTarget = target
	// Repeated calls just retarget the in-flight spring; with motion off the
	// spring jumps, so apply it to the viewport now.
	cmd := m.clock.SetTarget("graph", target)
	m.graphVP.SetYOffset(int(math.Round(m.clock.Value("graph"))))
	return m, cmd
}

// firstVisibleRow is the first line of body that draws something within the
// first width columns, or failing that the first non-blank line. The weighted
// layout centres short columns vertically, so the top-left of its canvas can be
// empty for a whole screenful.
func firstVisibleRow(body string, width int) int {
	first := -1
	for i, line := range strings.Split(ansi.Strip(body), "\n") {
		r := []rune(line)
		if strings.TrimSpace(line) != "" && first < 0 {
			first = i
		}
		if len(r) > width {
			r = r[:width]
		}
		if strings.TrimSpace(string(r)) != "" {
			return i
		}
	}
	return max(first, 0)
}

// centreIfFits left-pads every line of body so a block narrower than width sits
// centred in it, and returns a wider block unchanged (it is shown left-aligned
// and scrolled from there).
func centreIfFits(body string, width int) string {
	lines := strings.Split(body, "\n")
	bw := 0
	for _, l := range lines {
		bw = max(bw, ansi.StringWidth(l))
	}
	pad := (width - bw) / 2
	if pad <= 0 {
		return body
	}
	prefix := strings.Repeat(" ", pad)
	for i, l := range lines {
		if l != "" {
			lines[i] = prefix + l
		}
	}
	return strings.Join(lines, "\n")
}

// rootScrollX is the horizontal offset that opens the tree on its root box (the
// top row of the body): centred in a pane of the given width while it fits
// whole (never past the left edge), or, for a box wider than the pane, with its
// left edge aligned to the pane's.
func rootScrollX(body string, width int) int {
	lead, end, ok := topExtent(body)
	switch {
	case !ok:
		return 0
	case end-lead > width:
		return lead
	}
	return max(min((lead+end)/2-width/2, lead), max(0, end-width))
}

// topExtent gives the columns the top row of body, the root box, spans.
func topExtent(body string) (lead, end int, ok bool) {
	var rows []string
	for _, l := range strings.Split(body, "\n") {
		if l = ansi.Strip(l); strings.TrimSpace(l) != "" {
			rows = append(rows, l)
		}
	}
	if len(rows) == 0 {
		return 0, 0, false
	}
	extent := func(l string) (int, int) {
		lead := len(l) - len(strings.TrimLeft(l, " "))
		return ansi.StringWidth(l[:lead]), ansi.StringWidth(l[:len(strings.TrimRight(l, " "))])
	}
	lead, end = extent(rows[0])
	return lead, end, true
}

// openingX is the offset a tree opens at: on its root, moved aside as far as
// the root stays whole when that brings the columns from..to into the pane too.
func openingX(body string, width, from, to int) int {
	x := rootScrollX(body, width)
	lead, end, ok := topExtent(body)
	if !ok || to <= from {
		return x
	}
	low, high := max(end-width, to-width, 0), min(lead, from)
	if low > high {
		return x
	}
	return min(max(x, low), high)
}
