// Package hit knows what is drawn where. A view wraps what can be pressed or
// scrolled in a marker of no width that carries a name; Scan takes the markers
// out of the finished text and returns the cells each name covers. What was cut
// off or scrolled away left no marker, so it cannot be pressed.
package hit

import (
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"
)

// The markers are CSI sequences no terminal defines. They start with a number
// picked at launch, so text from a server cannot hold one.
var (
	lead = "\x1b[" + strconv.Itoa(10000+rand.IntN(50000)) //nolint:gosec // not a secret, only unlikely to be met
	end  = lead + "z"
)

type name struct {
	id   string
	area bool
}

var (
	mu      sync.RWMutex
	names   []name
	numbers = map[name]int{}
)

func number(n name) int {
	mu.RLock()
	i, ok := numbers[n]
	mu.RUnlock()
	if ok {
		return i
	}
	mu.Lock()
	defer mu.Unlock()
	if i, ok = numbers[n]; !ok {
		i = len(names)
		names = append(names, n)
		numbers[n] = i
	}
	return i
}

// Mark makes every line of s pressable under id. IDs are kept for the life of
// the program: build them from positions, never from text a server sent.
func Mark(id, s string) string { return wrap(name{id: id}, s) }

// Area marks s as a place that scrolls, drags or takes the focus. What is
// pressable inside it wins, and it never lights up under the pointer.
func Area(id, s string) string { return wrap(name{id: id, area: true}, s) }

func wrap(n name, s string) string {
	if n.id == "" || s == "" {
		return s
	}
	start := lead + ";" + strconv.Itoa(number(n)) + "z"
	var b strings.Builder
	b.Grow(len(s) + (strings.Count(s, "\n")+1)*(len(start)+len(end)))
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(start)
		b.WriteString(line)
		b.WriteString(end)
	}
	return b.String()
}

// Has reports whether s holds a marked region called id.
func Has(s, id string) bool {
	return strings.Contains(s, lead+";"+strconv.Itoa(number(name{id: id}))+"z")
}

// HasArea reports whether s holds an area called id.
func HasArea(s, id string) bool {
	return strings.Contains(s, lead+";"+strconv.Itoa(number(name{id: id, area: true}))+"z")
}

// Strip removes the markers from s.
func Strip(s string) string {
	clean, _ := Scan(s, "", nil)
	return clean
}

// Hit is a press inside a region: its ID and the cell, counted from the
// region's top left.
type Hit struct {
	ID   string
	X, Y int
}

// Rect is a block of cells.
type Rect struct{ X, Y, W, H int }

type span struct {
	name
	x0, x1 int // x1 is the first cell after it
}

// layer is one block of text with its regions. On a layer above another, a cell
// inside the box belongs to it, marked or not.
type layer struct {
	x, y, w, h int
	rows       [][]span
}

func (l layer) covers(x, y int) bool {
	return x >= l.x && x < l.x+l.w && y >= l.y && y < l.y+l.h
}

// at returns the innermost span of the wanted kind on a cell: a nested region
// opens after the one around it.
func (l layer) at(x, y int, area bool) (span, bool) {
	row := y - l.y
	if row < 0 || row >= len(l.rows) {
		return span{}, false
	}
	for i := len(l.rows[row]) - 1; i >= 0; i-- {
		if s := l.rows[row][i]; s.area == area && x-l.x >= s.x0 && x-l.x < s.x1 {
			return s, true
		}
	}
	return span{}, false
}

// continues reports whether the region of s also holds the row y.
func (l layer) continues(s span, y int) bool {
	row := y - l.y
	if row < 0 || row >= len(l.rows) {
		return false
	}
	return slices.ContainsFunc(l.rows[row], func(o span) bool { return o.name == s.name && o.x0 == s.x0 })
}

// Map is what a finished frame has where, layer over layer.
type Map struct{ layers []layer }

// Scan removes the markers from s and maps the regions they held. The parts of
// the region hover are passed through paint, with the line up to them.
func Scan(s, hover string, paint func(before, part string) string) (string, Map) {
	lines := strings.Split(s, "\n")
	l := layer{w: math.MaxInt32, h: math.MaxInt32, rows: make([][]span, len(lines))}
	for i, line := range lines {
		if strings.Contains(line, lead) {
			lines[i], l.rows[i] = scanLine(line, hover, paint)
		}
	}
	return strings.Join(lines, "\n"), Map{layers: []layer{l}}
}

func scanLine(line, hover string, paint func(before, part string) string) (string, []span) {
	type opened struct{ span, from int }
	var (
		out   strings.Builder
		spans []span
		stack []opened
		x     int
	)
	out.Grow(len(line))
	closeTop := func() {
		o := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		s := &spans[o.span]
		s.x1 = x
		if paint == nil || hover == "" || s.id != hover || s.area || s.x1 == s.x0 {
			return
		}
		done := out.String()
		before, part := done[:o.from], done[o.from:]
		out.Reset()
		out.Grow(len(line))
		out.WriteString(before)
		out.WriteString(paint(before, part))
	}
	for {
		at := strings.Index(line, lead)
		if at < 0 {
			break
		}
		out.WriteString(line[:at])
		x += ansi.StringWidth(line[:at])
		line = line[at+len(lead):]
		stop := strings.IndexByte(line, 'z')
		if stop < 0 {
			break
		}
		arg := line[:stop]
		line = line[stop+1:]
		if arg == "" {
			if len(stack) > 0 {
				closeTop()
			}
			continue
		}
		n, ok := lookup(arg)
		if !ok {
			continue
		}
		stack = append(stack, opened{span: len(spans), from: out.Len()})
		spans = append(spans, span{name: n, x0: x})
	}
	out.WriteString(line)
	if len(stack) > 0 {
		x += ansi.StringWidth(line)
	}
	for len(stack) > 0 {
		closeTop()
	}
	return out.String(), spans
}

func lookup(arg string) (name, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(arg, ";"))
	if err != nil {
		return name{}, false
	}
	mu.RLock()
	defer mu.RUnlock()
	if n < 0 || n >= len(names) {
		return name{}, false
	}
	return names[n], true
}

// Cover is one region of w by h cells, to put between a dialog and the screen
// behind it.
func Cover(id string, w, h int) Map {
	l := layer{w: w, h: h, rows: make([][]span, h)}
	for i := range l.rows {
		l.rows[i] = []span{{name: name{id: id}, x1: w}}
	}
	return Map{layers: []layer{l}}
}

// Over puts top on m with its corner at x, y. Nothing under its w by h box can
// be reached any more.
func (m Map) Over(top Map, x, y, w, h int) Map {
	layers := make([]layer, 0, len(m.layers)+len(top.layers))
	layers = append(layers, m.layers...)
	for i, l := range top.layers {
		l.x += x
		l.y += y
		if i == 0 {
			l.w, l.h = w, h
		}
		layers = append(layers, l)
	}
	return Map{layers: layers}
}

// Press returns what a press on a cell means.
func (m Map) Press(x, y int) (Hit, bool) { return m.at(x, y, false) }

// Area returns the area around a cell, for the wheel, a drag or the focus.
func (m Map) Area(x, y int) (Hit, bool) { return m.at(x, y, true) }

func (m Map) at(x, y int, area bool) (Hit, bool) {
	for i := len(m.layers) - 1; i >= 0; i-- {
		l := m.layers[i]
		if !l.covers(x, y) {
			continue
		}
		s, ok := l.at(x, y, area)
		if !ok {
			return Hit{}, false
		}
		top := y
		for l.continues(s, top-1) {
			top--
		}
		return Hit{ID: s.id, X: x - l.x - s.x0, Y: y - top}, true
	}
	return Hit{}, false
}

// Find returns the first block of cells on which id answers.
func (m Map) Find(id string) (Rect, bool) {
	for i := len(m.layers) - 1; i >= 0; i-- {
		l := m.layers[i]
		for row, spans := range l.rows {
			for _, s := range spans {
				if s.id != id {
					continue
				}
				if r, ok := m.reachable(l, s, row); ok {
					return r, true
				}
			}
		}
	}
	return Rect{}, false
}

// reachable is the part of s, from row down, on which a press finds s.
func (m Map) reachable(l layer, s span, row int) (Rect, bool) {
	answers := func(x, y int) bool {
		h, ok := m.at(x, y, s.area)
		return ok && h.ID == s.id
	}
	y := l.y + row
	x0, x1 := l.x+s.x0, l.x+s.x1
	for x0 < x1 && !answers(x0, y) {
		x0++
	}
	if x0 == x1 {
		return Rect{}, false
	}
	r := Rect{X: x0, Y: y, H: 1}
	for x := x0; x < x1 && answers(x, y); x++ {
		r.W++
	}
	for answers(x0, y+r.H) {
		r.H++
	}
	return r, true
}

// IDs lists what can be pressed, in the order it was drawn.
func (m Map) IDs() []string {
	var ids []string
	seen := map[string]bool{}
	for _, l := range m.layers {
		for row, spans := range l.rows {
			for _, s := range spans {
				if s.area || seen[s.id] {
					continue
				}
				if _, ok := m.reachable(l, s, row); ok {
					seen[s.id] = true
					ids = append(ids, s.id)
				}
			}
		}
	}
	return ids
}
