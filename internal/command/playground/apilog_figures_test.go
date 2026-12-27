package playground

import (
	"errors"
	"strings"
	"testing"
	"time"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// The header's figures speak for every call listed, not for the few drawn.
func TestLatencyFiguresAreOfAllTheCalls(t *testing.T) {
	ms := make([]float64, 40)
	for i := range ms {
		ms[i] = 2
	}
	ms[0] = 90
	figures := "median 2.0ms  max 90ms"
	got := ansi.Strip(latencySpark(calls(ms...), len("  "+figures)+8))
	assert.Equal(t, strings.Repeat("▁", 8)+"  "+figures, got)

	// Fewer than 8 bars say nothing.
	for _, room := range []int{0, 2, 7} {
		assert.Equal(t, figures, ansi.Strip(latencySpark(calls(ms...), len("  "+figures)+room)), "room for %d", room)
	}
}

func TestTimesHaveOneForm(t *testing.T) {
	for v, want := range map[float64]string{
		0.9: "0.9ms", 1: "1.0ms", 9.96: "10ms", 12: "12ms", 999.4: "999ms", 999.6: "1.0s", 1234: "1.2s",
	} {
		assert.Equal(t, want, millis(v))
	}

	e := request("GET", "/stores", 200)
	e.Elapsed, e.ServerQueryDuration = time.Millisecond, "3"
	m := logged(t, 150, 42, e)
	assert.Contains(t, seen(m), "200         1.0ms")
	assert.Contains(t, seen(m), "1.0ms  server 3ms")
}

// The request's details keep their four tabs on one row, down to the narrowest
// panel beside the list.
func TestRequestTabsStayOnOneRow(t *testing.T) {
	// The panel's content: at its narrowest, at 141 columns, over the list at
	// 60, and with room for the long names.
	for _, w := range []int{36, 38, 41, 42, 51, 73} {
		for active := range apiLogTabs {
			got := apiLogTabStrip(active, w)
			assert.NotContains(t, got, "\n", "width %d", w)
			assert.LessOrEqual(t, lipgloss.Width(got), w, "width %d", w)
		}
	}
	for _, w := range []int{130, 141, 160} {
		m := logged(t, w, 38, request("GET", "/stores", 200))
		var row string
		for _, l := range strings.Split(seen(m), "\n") {
			if strings.Contains(l, "Req h") || strings.Contains(l, "Sent head") {
				row = l
			}
		}
		require.NotEmpty(t, row, "at %d columns", w)
		assert.Regexp(t, "Resp h|Got head", row, "at %d columns:\n%s", w, seen(m))
	}
}

func TestTransportErrorWrapsBetweenWords(t *testing.T) {
	e := request("POST", "/stores/1/check", 0)
	e.Err = errors.New(`Post "http://localhost:8080/stores/1/check": dial tcp 127.0.0.1:8080: connect: connection refused`).Error()
	m := apiLogModel(e)
	m.apiLogTab = apiLogTabRespBody
	words := strings.Fields("transport error: " + e.Err)
	for w := 30; w <= 70; w++ {
		for _, row := range strings.Split(ansi.Strip(m.apiLogContent(e, w)), "\n") {
			assert.LessOrEqual(t, ansi.StringWidth(row), w)
			// Every piece of a row is a word, or ends or starts at a slash.
			for _, piece := range strings.Fields(row) {
				assert.True(t, wholeAt(words, piece), "width %d cuts a word: %q", w, row)
			}
		}
	}
}

// wholeAt is whether piece is one of the words, or a part of one cut only at
// its slashes.
func wholeAt(words []string, piece string) bool {
	for _, word := range words {
		for from := 0; ; {
			i := strings.Index(word[from:], piece)
			if i < 0 {
				break
			}
			start, end := from+i, from+i+len(piece)
			if (start == 0 || word[start-1] == '/') && (end == len(word) || word[end-1] == '/' || word[end] == '/') {
				return true
			}
			from = start + 1
		}
	}
	return false
}

func TestWrappedJSONLeavesNoCommaAlone(t *testing.T) {
	for n := 1; n <= 120; n++ {
		body := viz.JSON("  \"continuation_token\": \"" + strings.Repeat("x", n) + "\",")
		for _, w := range []int{20, 21, 36} {
			rows := strings.Split(ansi.Strip(wrapKeepIndent(body, w)), "\n")
			for _, row := range rows {
				// Nor with only the quote it closes.
				assert.NotContains(t, []string{",", `",`, `"`}, strings.TrimSpace(row), "value of %d at %d", n, w)
				assert.LessOrEqual(t, ansi.StringWidth(row), w)
			}
			// Nothing is lost on the way.
			var joined strings.Builder
			for _, row := range rows {
				joined.WriteString(strings.TrimPrefix(row, "  "))
			}
			assert.Equal(t, strings.TrimPrefix(ansi.Strip(body), "  "), joined.String())
		}
	}
}
