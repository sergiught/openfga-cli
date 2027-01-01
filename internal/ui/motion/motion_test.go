package motion

import (
	"math"
	"testing"
	"time"
)

func enableForTest(t *testing.T, on bool) {
	t.Helper()
	prev := Enable(on)
	t.Cleanup(func() { Enable(prev) })
}

func fakeNow(c *Clock) *time.Time {
	now := time.Unix(1000, 0)
	c.SetNow(func() time.Time { return now })
	return &now
}

func TestDisabledJumpsToEnd(t *testing.T) {
	enableForTest(t, false)
	c := NewClock()
	if cmd := c.SetTarget("x", 5); cmd != nil {
		t.Fatal("SetTarget should return nil when disabled")
	}
	if got := c.Value("x"); got != 5 {
		t.Fatalf("Value = %v, want 5", got)
	}
	if cmd := c.Play("t", time.Second); cmd != nil {
		t.Fatal("Play should return nil when disabled")
	}
	if got := c.Progress("t"); got != 1 {
		t.Fatalf("Progress = %v, want 1", got)
	}
	if got := c.Linear("t"); got != 1 {
		t.Fatalf("Linear = %v, want 1", got)
	}
	if cmd := c.StartLoop("l", time.Second); cmd != nil {
		t.Fatal("StartLoop should return nil when disabled")
	}
	if got := c.Phase("l"); got != 0 {
		t.Fatalf("Phase = %v, want 0", got)
	}
}

func TestUnknownIDs(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	if c.Value("nope") != 0 || c.Progress("nope") != 1 || c.Linear("nope") != 1 || c.Phase("nope") != 0 {
		t.Fatal("unknown ids should report 0/1/1/0")
	}
}

func TestSpringSettles(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	c.DefineSpring("x", 9, 0.55, 0.005)
	if cmd := c.SetTarget("x", 3); cmd == nil {
		t.Fatal("SetTarget should start the tick chain")
	}
	if !c.Animating() {
		t.Fatal("expected Animating after SetTarget")
	}
	maxV := 0.0
	frame := FrameMsg{clock: c.id}
	settledAt := -1
	for i := 0; i < 120; i++ {
		handled, cmd := c.Update(frame)
		if !handled {
			t.Fatal("own frame must be handled")
		}
		maxV = math.Max(maxV, c.Value("x"))
		if cmd == nil {
			settledAt = i
			break
		}
	}
	if settledAt < 0 {
		t.Fatal("spring did not settle within 120 frames")
	}
	if math.Abs(c.Value("x")-3) > 0.005 {
		t.Fatalf("Value = %v, want ~3", c.Value("x"))
	}
	if c.Animating() {
		t.Fatal("Animating should be false after settling")
	}
	if maxV <= 3 {
		t.Fatalf("expected overshoot, max = %v", maxV)
	}
}

func TestSetTargetUndefinedSpringUsesDefault(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	if cmd := c.SetTarget("auto", 1); cmd == nil {
		t.Fatal("expected tick cmd")
	}
	for i := 0; i < 200; i++ {
		if _, cmd := c.Update(FrameMsg{clock: c.id}); cmd == nil {
			break
		}
	}
	if c.Value("auto") != 1 || c.Animating() {
		t.Fatalf("default spring did not settle at 1: %v", c.Value("auto"))
	}
}

func TestJump(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	c.DefineSpring("x", 9, 0.55, 0.005)
	c.SetTarget("x", 3)
	c.Jump("x", 7)
	if c.Value("x") != 7 {
		t.Fatalf("Value = %v, want 7", c.Value("x"))
	}
	if c.Animating() {
		t.Fatal("Jump should settle the spring")
	}
}

func TestSetTargetRetargetsWithoutSecondChain(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	c.DefineSpring("x", 9, 0.55, 0.005)
	if c.SetTarget("x", 3) == nil {
		t.Fatal("first SetTarget should return a cmd")
	}
	if c.SetTarget("x", 4) != nil {
		t.Fatal("second SetTarget while animating must not start a second chain")
	}
}

func TestTweenProgress(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	now := fakeNow(c)
	if c.Play("t", 100*time.Millisecond) == nil {
		t.Fatal("Play should return a cmd")
	}
	*now = now.Add(50 * time.Millisecond)
	if got := c.Linear("t"); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("Linear = %v, want 0.5", got)
	}
	if got := c.Progress("t"); math.Abs(got-0.875) > 1e-9 {
		t.Fatalf("Progress = %v, want 0.875", got)
	}
	if _, cmd := c.Update(FrameMsg{clock: c.id}); cmd == nil {
		t.Fatal("tween still running; expected next tick")
	}
	*now = now.Add(50 * time.Millisecond)
	if got := c.Progress("t"); got != 1 {
		t.Fatalf("Progress = %v, want 1", got)
	}
	if _, cmd := c.Update(FrameMsg{clock: c.id}); cmd != nil {
		t.Fatal("finished tween should stop the chain")
	}
	if c.Animating() {
		t.Fatal("Animating should be false")
	}
}

func TestPlayRestarts(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	now := fakeNow(c)
	c.Play("t", 100*time.Millisecond)
	*now = now.Add(80 * time.Millisecond)
	if c.Play("t", 100*time.Millisecond) != nil {
		t.Fatal("restart while ticking must not start a second chain")
	}
	if got := c.Linear("t"); got != 0 {
		t.Fatalf("Linear after restart = %v, want 0", got)
	}
}

func TestTickIntervals(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	fakeNow(c)
	if c.tickInterval() != 0 {
		t.Fatal("idle clock should not tick")
	}
	c.StartLoop("l", time.Second)
	if got := c.tickInterval(); got != 66*time.Millisecond {
		t.Fatalf("loop-only interval = %v, want 66ms", got)
	}
	c.SetTarget("x", 1)
	if got := c.tickInterval(); got != 33*time.Millisecond {
		t.Fatalf("animating interval = %v, want 33ms", got)
	}
}

func TestLoopPhaseWraps(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	now := fakeNow(c)
	c.StartLoop("l", time.Second)
	*now = now.Add(1250 * time.Millisecond)
	if got := c.Phase("l"); math.Abs(got-0.25) > 1e-9 {
		t.Fatalf("Phase = %v, want 0.25", got)
	}
}

func TestClockIdleWhenOnlyStoppedLoops(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	fakeNow(c)
	if c.StartLoop("l", time.Second) == nil {
		t.Fatal("StartLoop should return a cmd")
	}
	if _, cmd := c.Update(FrameMsg{clock: c.id}); cmd == nil {
		t.Fatal("running loop should keep ticking")
	}
	c.StopLoop("l")
	if got := c.Phase("l"); got != 0 {
		t.Fatalf("stopped Phase = %v, want 0", got)
	}
	if _, cmd := c.Update(FrameMsg{clock: c.id}); cmd != nil {
		t.Fatal("clock should go idle once the loop stops")
	}
	if c.StartLoop("l", time.Second) == nil {
		t.Fatal("restarting after idle should start a new chain")
	}
}

func TestForeignFrameIgnored(t *testing.T) {
	enableForTest(t, true)
	a, b := NewClock(), NewClock()
	if handled, cmd := a.Update(FrameMsg{clock: b.id}); handled || cmd != nil {
		t.Fatal("foreign frame must be ignored")
	}
	if handled, _ := a.Update("other"); handled {
		t.Fatal("non-frame message must not be handled")
	}
}

func TestAutoRespectsReducedAndMono(t *testing.T) {
	enableForTest(t, false)
	t.Setenv("OPENFGA_REDUCED_MOTION", "1")
	Auto("aurora", "")
	if Enabled() {
		t.Fatal("reduced motion must disable")
	}
	t.Setenv("OPENFGA_REDUCED_MOTION", "")
	t.Setenv("OFGA_REDUCED_MOTION", "")
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	Auto("mono", "")
	if Enabled() {
		t.Fatal("mono theme must disable")
	}
	Auto("aurora", "")
	if !Enabled() {
		t.Fatal("aurora should enable")
	}
}

func TestEnableReturnsPrevious(t *testing.T) {
	enableForTest(t, false)
	if Enable(true) != false || Enable(false) != true {
		t.Fatal("Enable must return the previous value")
	}
}

func TestStagger(t *testing.T) {
	if Stagger(0, 0) != 0 {
		t.Fatal("Stagger(0,0) != 0")
	}
	if Stagger(1, 0) != 1 || Stagger(1, 20) != 1 {
		t.Fatal("Stagger(1,*) != 1")
	}
	if Stagger(0.2, 0) <= Stagger(0.2, 3) {
		t.Fatal("earlier items should lead later ones")
	}
	for _, p := range []float64{0.3, 0.6, 0.9} {
		if Stagger(p, 6) != Stagger(p, 50) {
			t.Fatalf("items >= 6 should share item 6's curve at p=%v", p)
		}
	}
	if Stagger(-1, 0) != 0 || Stagger(2, 0) != 1 {
		t.Fatal("p should be clamped")
	}
}

func TestMoving(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	if c.Moving("nope") {
		t.Fatal("unknown id must not be moving")
	}
	c.DefineSpring("x", 8, 1, 0.5)
	if c.Moving("x") {
		t.Fatal("defined but untargeted spring must not be moving")
	}
	c.SetTarget("x", 10)
	if !c.Moving("x") {
		t.Fatal("targeted spring must be moving")
	}
	c.Jump("x", 10)
	if c.Moving("x") {
		t.Fatal("jumped spring is settled")
	}
}

func TestAutoRespectsConfigOff(t *testing.T) {
	enableForTest(t, true)
	t.Setenv("OPENFGA_REDUCED_MOTION", "")
	t.Setenv("OFGA_REDUCED_MOTION", "")
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	Auto("aurora", "off")
	if Enabled() {
		t.Fatal("config motion=off must disable")
	}
	Auto("aurora", "")
	if !Enabled() {
		t.Fatal("empty config should leave motion on")
	}
}

func TestClockRequestsNoFramesWhenDisabled(t *testing.T) {
	prev := Enable(true)
	t.Cleanup(func() { Enable(prev) })
	c := NewClock()
	if c.StartLoop("breathe", time.Second) == nil {
		t.Fatal("setup: an enabled loop must start the clock")
	}
	Enable(false)
	if handled, cmd := c.Update(FrameMsg{clock: c.id}); !handled || cmd != nil {
		t.Fatalf("disabled clock must stop: handled=%v cmd=%v", handled, cmd != nil)
	}
	if c.start() != nil {
		t.Fatal("a disabled clock with nothing unsettled must not tick")
	}
}

// Turning motion off ends what is moving at the next frame, however long it had
// left, and the clock stops.
func TestTurningMotionOffStopsTheClock(t *testing.T) {
	enableForTest(t, true)
	c := NewClock()
	fakeNow(c)
	c.SetTarget("x", 5)
	c.Play("t", time.Hour)
	c.StartLoop("l", time.Second)
	Enable(false)
	if handled, cmd := c.Update(FrameMsg{clock: c.id}); !handled || cmd != nil {
		t.Fatalf("handled %v, next frame %v; want the clock to stop", handled, cmd != nil)
	}
	if c.Animating() || c.Moving("x") || c.Playing("t") || c.Value("x") != 5 {
		t.Errorf("animating %v, moving %v, playing %v, value %v", c.Animating(), c.Moving("x"), c.Playing("t"), c.Value("x"))
	}
	Enable(true)
	if c.SetTarget("x", 1) == nil {
		t.Error("the clock does not start again")
	}
}
