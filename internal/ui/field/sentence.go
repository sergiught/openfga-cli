package field

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// SetSentence draws the first len(widths) fields on one line, each widths[i]
// wide under its centred label, with words[i] before field i and the last word
// after them. One row under the line holds what there is to say of them. nil
// widths stacks the fields again. order, when given, names the fields in the
// order the line draws them, which tab and enter then follow; words and widths
// go by place.
func (f *Form) SetSentence(words []string, widths []int, order ...int) {
	f.words, f.widths, f.order = words, widths, nil
	if widths != nil {
		f.order = order
	}
	// A field of the line is too narrow to list its candidates in.
	for i, fl := range f.fields {
		fl.below = i < len(widths)
	}
	f.resize()
}

// SetAfter is what ends the line of SetSentence, after its last word.
func (f *Form) SetAfter(s string) { f.after = s }

// sentence is the rows of SetSentence's fields: labels, line and note row.
func (f *Form) sentence() (block []string, owner []int) {
	var head, line strings.Builder
	say := lipgloss.NewStyle().Foreground(style.Muted)
	for p, w := range f.widths {
		i := f.fieldAt(p)
		fl := f.fields[i]
		focused := i == f.focus && !f.completed && !f.blurred
		labelSt := say.Width(w).Align(lipgloss.Center)
		if focused {
			labelSt = labelSt.Bold(true).Foreground(style.Primary)
		}
		word := f.words[p]
		head.WriteString(strings.Repeat(" ", lipgloss.Width(word)))
		line.WriteString(say.Render(word))
		value := strings.TrimRight(fl.inputView(focused), "\n")
		// The label and the input are both the field's to press.
		head.WriteString(hit.Mark(f.id("field", i), labelSt.Render(fl.label)))
		box := fl.box(value, w, focused)[0]
		line.WriteString(hit.Mark(f.id("field", i), box+strings.Repeat(" ", max(w-lipgloss.Width(box), 0))))
	}
	line.WriteString(say.Render(f.words[len(f.widths)]) + f.after)
	at := min(f.focus, len(f.widths)-1)
	block, owner = []string{head.String(), line.String(), f.sentenceNote()}, []int{at, at, at}
	if f.focus < len(f.widths) && f.listsOverSwitch(len(f.widths)-1) {
		block, owner = append(block, ""), append(owner, at)
	}
	return block, owner
}

// sentenceNote is the focused field's error, else its completions, else the
// error another field of the line still has.
func (f *Form) sentenceNote() string {
	if f.focus < len(f.fields) && !f.blurred && !f.completed {
		fl := f.fields[f.focus]
		if fl.err != "" {
			return f.errRow(fl.err)
		}
		if m := fl.matchesLine(max(f.width-2, 0)); m != "" && f.offers {
			return "  " + m
		}
	}
	for i := range f.widths {
		if fl := f.fields[i]; fl.err != "" {
			if i == f.focus {
				return f.errRow(fl.err)
			}
			return f.errRow(fl.label + ": " + fl.err)
		}
	}
	return ""
}
