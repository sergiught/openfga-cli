// Package motion is the TUIs' shared animation clock: springs, eased tweens
// and ambient loops driven by a single tick chain per program.
//
// Motion is off by default. While disabled every animation reports its end
// state (springs jump, tweens read 1, loops read phase 0) and no tick is ever
// scheduled, so callers need no special cases. Production entry points call
// Auto once at startup.
package motion

import (
	"math"
	"os"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/harmonica"
)

const (
	fps         = 30
	animTick    = 33 * time.Millisecond // a spring or tween is unsettled
	ambientTick = 66 * time.Millisecond // only ambient loops are running

	defaultFreq    = 9.0
	defaultDamping = 0.55
	defaultEps     = 0.02
)

var (
	enabled     atomic.Bool
	nextClockID atomic.Uint64
)

// Enable turns motion on or off and returns the previous setting.
func Enable(on bool) (prev bool) { return enabled.Swap(on) }

// Enabled reports whether motion is on.
func Enabled() bool { return enabled.Load() }

// reduced reports whether ambient animation should be suppressed: an explicit
// opt-out, or an environment that makes constant repaints costly or ugly
// (dumb terminal, NO_COLOR). This lets users on SSH or battery stop the
// perpetual repaint that animation would otherwise cause.
func reduced() bool {
	// Accept both the canonical OPENFGA_-prefixed name and the legacy OFGA_ one
	// (kept for compatibility) so the opt-out matches every other env var.
	return os.Getenv("OPENFGA_REDUCED_MOTION") != "" ||
		os.Getenv("OFGA_REDUCED_MOTION") != "" ||
		os.Getenv("NO_COLOR") != "" ||
		os.Getenv("TERM") == "dumb"
}

// Auto enables motion unless the environment asks for reduced motion, the
// theme is "mono", or the config's motion setting (configured) is "off".
func Auto(themeName, configured string) {
	Enable(!reduced() && themeName != "mono" && configured != "off")
}

// FrameMsg is the clock's tick. Frames carry the id of the clock that
// scheduled them; any other clock ignores them.
type FrameMsg struct{ clock uint64 }

type spring struct {
	s                harmonica.Spring
	pos, vel, target float64
	eps              float64
	settled          bool
}

type tween struct {
	start time.Time
	d     time.Duration
}

type loop struct {
	start  time.Time
	period time.Duration
}

// Clock owns all animation state for one program.
type Clock struct {
	id      uint64
	now     func() time.Time
	ticking bool
	springs map[string]*spring
	tweens  map[string]*tween
	loops   map[string]*loop
}

// NewClock returns an idle clock.
func NewClock() *Clock {
	return &Clock{
		id:      nextClockID.Add(1),
		now:     time.Now,
		springs: map[string]*spring{},
		tweens:  map[string]*tween{},
		loops:   map[string]*loop{},
	}
}

// Now is the clock's current time (the test hook's time source when set).
func (c *Clock) Now() time.Time { return c.now() }

// SetNow replaces the time source (a test hook).
func (c *Clock) SetNow(f func() time.Time) { c.now = f }

// DefineSpring registers a spring at 30 fps. eps is the settle threshold for
// both the distance to the target and the velocity.
func (c *Clock) DefineSpring(id string, freq, damping, eps float64) {
	s := c.springs[id]
	if s == nil {
		s = &spring{settled: true}
		c.springs[id] = s
	}
	s.s = harmonica.NewSpring(harmonica.FPS(fps), freq, damping)
	s.eps = eps
}

// SetTarget moves a spring toward target. A spring never defined uses freq 9,
// damping 0.55, eps 0.02. When motion is disabled it jumps instead. It returns
// the tick command only if the clock was idle.
func (c *Clock) SetTarget(id string, target float64) tea.Cmd {
	if !Enabled() {
		c.Jump(id, target)
		return nil
	}
	s := c.spring(id)
	s.target = target
	s.settled = false
	return c.start()
}

// Jump sets a spring's value and settles it there.
func (c *Clock) Jump(id string, v float64) {
	s := c.spring(id)
	s.pos, s.vel, s.target, s.settled = v, 0, v, true
}

// Value is a spring's current position (0 for an unknown id).
func (c *Clock) Value(id string) float64 {
	if s := c.springs[id]; s != nil {
		return s.pos
	}
	return 0
}

// Moving reports whether a spring exists and is still unsettled; it is false
// for unknown ids.
func (c *Clock) Moving(id string) bool {
	s := c.springs[id]
	return s != nil && !s.settled
}

func (c *Clock) spring(id string) *spring {
	if s := c.springs[id]; s != nil {
		return s
	}
	c.DefineSpring(id, defaultFreq, defaultDamping, defaultEps)
	return c.springs[id]
}

// Play (re)starts a 0 to 1 tween lasting d.
func (c *Clock) Play(id string, d time.Duration) tea.Cmd {
	if !Enabled() || d <= 0 {
		delete(c.tweens, id)
		return nil
	}
	c.tweens[id] = &tween{start: c.now(), d: d}
	return c.start()
}

// Linear is a tween's un-eased progress in [0,1]. It is 1 for unknown or
// finished tweens and when motion is disabled.
func (c *Clock) Linear(id string) float64 {
	t := c.tweens[id]
	if t == nil || !Enabled() {
		return 1
	}
	return clamp01(float64(c.now().Sub(t.start)) / float64(t.d))
}

// Playing reports whether the tween exists: it was played and the clock has
// not yet retired it, even if its time is already up.
func (c *Clock) Playing(id string) bool { return c.tweens[id] != nil }

// Progress is the ease-out-cubic of Linear.
func (c *Clock) Progress(id string) float64 { return easeOutCubic(c.Linear(id)) }

// StartLoop starts (or restarts) an ambient loop with the given period.
func (c *Clock) StartLoop(id string, period time.Duration) tea.Cmd {
	if !Enabled() || period <= 0 {
		return nil
	}
	c.loops[id] = &loop{start: c.now(), period: period}
	return c.start()
}

// StopLoop stops a loop; the clock goes idle on its next frame if nothing
// else animates.
func (c *Clock) StopLoop(id string) { delete(c.loops, id) }

// Looping reports whether the loop is running (always false when disabled).
func (c *Clock) Looping(id string) bool { return Enabled() && c.loops[id] != nil }

// Phase is a running loop's position in [0,1), or 0 when disabled or stopped.
func (c *Clock) Phase(id string) float64 {
	l := c.loops[id]
	if l == nil || !Enabled() {
		return 0
	}
	p := float64(c.now().Sub(l.start)%l.period) / float64(l.period)
	return clamp01(p)
}

// Animating reports whether any spring or tween is unsettled.
func (c *Clock) Animating() bool {
	for _, s := range c.springs {
		if !s.settled {
			return true
		}
	}
	return len(c.tweens) > 0
}

// Update handles the clock's own FrameMsg: it advances springs one step,
// retires finished tweens and returns the next tick, or nil once nothing
// animates. With motion turned off since the last frame, all of it ends here.
func (c *Clock) Update(msg tea.Msg) (handled bool, cmd tea.Cmd) {
	f, ok := msg.(FrameMsg)
	if !ok || f.clock != c.id {
		return false, nil
	}
	for _, s := range c.springs {
		if s.settled {
			continue
		}
		s.pos, s.vel = s.s.Update(s.pos, s.vel, s.target)
		if !Enabled() || math.Abs(s.target-s.pos) < s.eps && math.Abs(s.vel) < s.eps {
			s.pos, s.vel, s.settled = s.target, 0, true
		}
	}
	now := c.now()
	for id, t := range c.tweens {
		if !Enabled() || now.Sub(t.start) >= t.d {
			delete(c.tweens, id)
		}
	}
	c.ticking = false
	return true, c.start()
}

// tickInterval is the delay before the next frame, or 0 when the clock
// should stop: nothing is unsettled and no ambient loop may run (motion off
// leaves any loop defined but silent).
func (c *Clock) tickInterval() time.Duration {
	switch {
	case c.Animating():
		return animTick
	case len(c.loops) > 0 && Enabled():
		return ambientTick
	}
	return 0
}

// start returns a tick command unless a chain is already running or there is
// nothing to animate.
func (c *Clock) start() tea.Cmd {
	if c.ticking {
		return nil
	}
	d := c.tickInterval()
	if d == 0 {
		return nil
	}
	c.ticking = true
	id := c.id
	return tea.Tick(d, func(time.Time) tea.Msg { return FrameMsg{clock: id} })
}

// Stagger is the eased progress of item i in a 300ms reveal. Item i starts at
// min(i,6)*30ms and lasts 120ms. p is the reveal tween's linear progress
// (Clock.Linear); p >= 1 always yields 1 so the final frame lands settled.
func Stagger(p float64, i int) float64 {
	p = clamp01(p)
	if p >= 1 {
		return 1
	}
	i = min(max(i, 0), 6)
	start := float64(i) * 30
	return easeOutCubic(clamp01((p*300 - start) / 120))
}

func easeOutCubic(t float64) float64 { u := 1 - t; return 1 - u*u*u }

func clamp01(v float64) float64 { return math.Min(1, math.Max(0, v)) }
