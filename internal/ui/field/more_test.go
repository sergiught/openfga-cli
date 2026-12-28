package field

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

func countedForm(height int) *Form {
	f := NewForm(New("One", ""), New("Two", ""), New("Three", ""), New("Four", ""), New("Five", ""))
	f.SetWidth(40)
	f.SetShort(true)
	f.CountHidden()
	f.SetHeight(height)
	return f
}

// shown is the labels on screen and what the "more" lines say is above and below.
func shown(rows []string) (labels []string, above, below int) {
	for _, r := range rows {
		var n int
		switch r = strings.TrimSpace(r); {
		case strings.HasPrefix(r, "↑"):
			_, _ = fmt.Sscanf(r, "↑ %d more", &above)
		case strings.HasPrefix(r, "↓"):
			_, _ = fmt.Sscanf(r, "↓ %d more", &n)
			below = n
		case r == "One" || r == "Two" || r == "Three" || r == "Four" || r == "Five":
			labels = append(labels, r)
		}
	}
	return labels, above, below
}

func TestEveryHiddenFieldIsCounted(t *testing.T) {
	names := []string{"One", "Two", "Three", "Four", "Five"}
	for h := 4; h < 10; h++ {
		f := countedForm(h)
		for i, name := range names {
			f.FocusIndex(i)
			rows := strings.Split(ansi.Strip(f.View()), "\n")
			labels, above, below := shown(rows)
			at := fmt.Sprintf("height %d, field %d:\n%s", h, i, strings.Join(rows, "\n"))
			assert.Len(t, rows, h, at)
			assert.Contains(t, labels, name, at)
			assert.Equal(t, len(names), above+len(labels)+below, at)
		}
	}
}

func TestTheWheelReachesBothEndsOfACountedForm(t *testing.T) {
	f := countedForm(6)
	f.View()
	f.Wheel(100)
	labels, above, below := shown(strings.Split(ansi.Strip(f.View()), "\n"))
	assert.Equal(t, "Five", labels[len(labels)-1])
	assert.Positive(t, above)
	assert.Zero(t, below)
	// The "more" line is no field's, and the row under it is the one drawn there.
	assert.Equal(t, -1, f.FieldAt(0))
	f.Wheel(-100)
	labels, above, _ = shown(strings.Split(ansi.Strip(f.View()), "\n"))
	assert.Equal(t, "One", labels[0])
	assert.Zero(t, above)
}

func TestFieldsSideBySideAreCountedOnce(t *testing.T) {
	f := NewForm(New("One", ""), New("Two", ""), New("Three", ""), New("Four", ""))
	f.SetRow(1, 1)
	f.SetWidth(40)
	f.CountHidden()
	f.SetHeight(4)
	f.Init()
	_, above, below := shown(strings.Split(ansi.Strip(f.View()), "\n"))
	assert.Equal(t, []int{0, 2}, []int{above, below})
	f.FocusIndex(3)
	_, above, below = shown(strings.Split(ansi.Strip(f.View()), "\n"))
	assert.Equal(t, []int{3, 0}, []int{above, below})
}
