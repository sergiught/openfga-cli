package playground

import (
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/modeldiff"
	"github.com/sergiught/openfga-cli/internal/optimize"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// versionNoteRows is what the note under the picker's list takes: a blank row
// and two of words.
const versionNoteRows = 3

// versionChange is one thing that differs from the version before.
type versionChange struct {
	sign, name string
	removes    bool // something is gone, so it is red
}

// versionDiff is what a version changed, unread when either side cannot be.
type versionDiff struct {
	read    bool
	changes []versionChange
}

// pickedOpenVersion reports whether the picker is on the version on screen.
// While another one is on its way, picking this one is how to stay on it.
func (m Model) pickedOpenVersion() bool {
	it, ok := m.modelsList.Selected()
	return ok && it.Index < len(m.models) && m.models[it.Index].ID == m.modelID &&
		m.modelLoaded && !m.sectionLoading(secModel)
}

// versionNoteRoom is the rows the picker's list has over the note, 0 where
// there is no room for the note and still for the filter and two versions.
func (m Model) versionNoteRoom() int {
	// One row of buttons, whichever they are.
	_, h := m.sh.DialogRoom([]widget.Button{{Label: "Load"}}, "", false)
	// The filter's row and two per version.
	if h < versionNoteRows+5 {
		return 0
	}
	return h - versionNoteRows
}

// versionNote says what the highlighted version changed, in two rows however
// little there is to say, so that the box does not move from row to row.
func (m Model) versionNote() string {
	it, ok := m.modelsList.Selected()
	if !ok || it.Index >= len(m.models) {
		return "\n"
	}
	before := m.modelBefore
	switch {
	case it.Index+1 < len(m.models):
		before = &m.models[it.Index+1]
	case !m.modelsCapped:
		return viz.Fg(style.Muted, "The first version.") + "\n"
	}
	d := m.versionDiff(before, &m.models[it.Index])
	if !d.read {
		return "\n"
	}
	w, _ := m.sh.DialogSize()
	said := viz.Fg(style.Muted, "No type or relation changes.")
	if len(d.changes) > 0 {
		said = changesRow(d.changes, w)
	}
	return viz.Fg(style.Muted, "Since the version before:") + "\n" + said
}

// changesRow is as many of the changes as w holds, and a count of the rest.
func changesRow(changes []versionChange, w int) string {
	const gap = "  "
	row, used := "", 0
	cut, plainly := "…", icons.Current() == icons.ModeOff
	if plainly {
		cut = "..."
	}
	for i, c := range changes {
		sign, name := c.sign, c.name
		if plainly {
			// The minus and a schema change's arrow are not ASCII.
			sign, name = strings.ReplaceAll(sign, "−", "-"), strings.ReplaceAll(name, "→", "->")
		}
		word, rest := sign+" "+name, ""
		if left := len(changes) - i - 1; left > 0 {
			rest = gap + "+" + itoa(left) + " more"
		}
		fg := style.Fg
		if c.removes {
			fg = style.Red
		}
		need := lipgloss.Width(word) + len(rest)
		if i > 0 {
			need += len(gap)
		}
		if used+need > w {
			if i > 0 {
				return row + viz.Fg(style.Muted, gap+"+"+itoa(len(changes)-i)+" more")
			}
			// Not even one fits: it is cut, and the rest still counted.
			return viz.Fg(fg, ansi.Truncate(word, max(w-len(rest), 1), cut)) + viz.Fg(style.Muted, rest)
		}
		if i > 0 {
			row, used = row+gap, used+len(gap)
		}
		row, used = row+viz.Fg(fg, word), used+lipgloss.Width(word)
	}
	return row
}

// versionDiff compares a version with the one before it. It is kept, as the box
// is drawn far more often than a row is left.
func (m Model) versionDiff(before, after *openfga.AuthorizationModel) versionDiff {
	if before == nil {
		return versionDiff{}
	}
	if d, ok := m.versionDiffs[after.ID]; ok {
		return d
	}
	var d versionDiff
	was, errWas := transformer.TransformDSLToProto(modelToDSL(before))
	is, errIs := transformer.TransformDSLToProto(modelToDSL(after))
	if errWas == nil && errIs == nil {
		res := modeldiff.DiffShape(&optimize.Model{Proto: was}, &optimize.Model{Proto: is})
		d = versionDiff{read: true, changes: versionChanges(slices.Concat(res.Added, res.Changed, res.Breaking))}
	}
	if m.versionDiffs != nil {
		m.versionDiffs[after.ID] = d
	}
	return d
}

// versionChanges names each thing that differs once, what is new first and what
// is gone last.
func versionChanges(entries []modeldiff.Entry) []versionChange {
	var out []versionChange
	at := map[string]int{}
	for _, e := range entries {
		c := versionChange{sign: "~", removes: removesSomething(e.Kind)}
		switch {
		case e.Condition != "":
			c.name = "condition " + e.Condition
		case e.Relation != "":
			c.name = e.Type + "#" + e.Relation
		case e.Type != "":
			c.name = "type " + e.Type
		default:
			c.name = changeWords(e) // the schema version
		}
		switch e.Kind {
		case modeldiff.TypeAdded, modeldiff.RelationAdded, modeldiff.ConditionAdded:
			c.sign = "+"
		case modeldiff.TypeRemoved, modeldiff.RelationRemoved, modeldiff.ConditionRemoved:
			c.sign = "−"
		}
		c.name = safeText(c.name)
		if i, ok := at[c.name]; ok {
			out[i].removes = out[i].removes || c.removes
			continue
		}
		at[c.name] = len(out)
		out = append(out, c)
	}
	rank := map[string]int{"+": 0, "~": 1, "−": 2}
	slices.SortStableFunc(out, func(a, b versionChange) int { return rank[a.sign] - rank[b.sign] })
	return out
}

// changeWords is one difference between the models, in words.
func changeWords(e modeldiff.Entry) string {
	if e.Kind == modeldiff.RewriteChanged {
		return e.Type + "#" + e.Relation + " is defined differently"
	}
	return strings.ReplaceAll(e.Detail, "`", "")
}

// removesSomething reports whether a difference of this kind takes something
// away, so that it is drawn red.
func removesSomething(kind string) bool {
	switch kind {
	case modeldiff.TypeRemoved, modeldiff.RelationRemoved, modeldiff.DirectTypeRemoved, modeldiff.ConditionRemoved:
		return true
	}
	return false
}
