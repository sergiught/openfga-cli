package playground

import (
	"math"
	"net/http"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// rateWaitCap is the longest the SDK waits before it tries again after a 429,
// however long the server asked for.
const rateWaitCap = 30 * time.Second

// rateTickMsg redraws the countdown of a rate limit.
type rateTickMsg struct{}

// noteRateLimit reads the attempts made since the last look: the API server's
// latest answer says whether it is limiting us. The token server's answers and
// attempts that got none say nothing about that.
func (m *Model) noteRateLimit() tea.Cmd {
	if m.recorder == nil {
		return nil
	}
	entries, seen := m.recorder.Since(m.apiSeen)
	m.apiSeen = seen
	api := urlOrigin(m.activeAPIURL())
	for _, e := range entries {
		switch {
		case e.Status == 0 || urlOrigin(e.URL) != api:
		case e.Status == http.StatusTooManyRequests:
			// Turned away is still an answer.
			m.answered = true
			m.rateLimitedUntil = m.clock.Now().Add(m.retryWait(e.RespHeaders.Get("Retry-After")))
		default:
			m.rateLimitedUntil = time.Time{}
		}
	}
	if m.rateTicking || m.rateLeft() <= 0 {
		return nil
	}
	m.rateTicking = true
	return rateTick()
}

// retryWait is how long the SDK waits on a Retry-After header, in seconds or as
// a date, and 0 when the header gives no time.
func (m Model) retryWait(header string) time.Duration {
	var wait time.Duration
	if secs, err := strconv.Atoi(header); err == nil {
		wait = time.Duration(min(secs, int(rateWaitCap/time.Second))) * time.Second
	} else if at, err := http.ParseTime(header); err == nil {
		wait = at.Sub(m.clock.Now())
	}
	return max(min(wait, rateWaitCap), 0)
}

// rateLeft is what is left of the wait.
func (m Model) rateLeft() time.Duration {
	if m.rateLimitedUntil.IsZero() {
		return 0
	}
	return m.rateLimitedUntil.Sub(m.clock.Now())
}

// rateTick is its own timer, as the motion clock is off with reduced motion.
func rateTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return rateTickMsg{} })
}

// rateWords is what stands for a loading line's words while rate limited.
func (m Model) rateWords() string {
	const words = "rate limited, trying again"
	if left := m.rateLeft(); left > 0 {
		return words + " in " + strconv.Itoa(int(math.Ceil(left.Seconds()))) + " s"
	}
	return words
}

// loadingLine is the spinner and what is being waited for, at most w wide.
func (m Model) loadingLine(words string, w int) string {
	if !m.rateLimitedUntil.IsZero() {
		words = m.rateWords()
	}
	return ansi.Wrap(m.spinner.View()+" "+words, max(w, 1), "")
}
