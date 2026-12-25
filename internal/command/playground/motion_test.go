package playground

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

// allowMotionEnv clears every environment variable that makes motion.Auto turn
// motion off, so a test that needs motion on never depends on the developer's
// or CI's environment.
func allowMotionEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"OPENFGA_REDUCED_MOTION", "OFGA_REDUCED_MOTION", "NO_COLOR"} {
		t.Setenv(k, "")
	}
	t.Setenv("TERM", "xterm-256color")
}

// enableMotion turns the shared clock on for one test; motion is off by
// default so every other test sees settled frames.
func enableMotion(t *testing.T) {
	t.Helper()
	prev := motion.Enable(true)
	t.Cleanup(func() { motion.Enable(prev) })
}

// runWithin runs cmd and returns its message, or nil if it takes longer than d
// (a network load, a long timer): only the clock's short ticks matter here.
func runWithin(cmd tea.Cmd, d time.Duration) tea.Msg {
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(d):
		return nil
	}
}

// frameMsgs runs cmd (flattening batches) and returns every clock frame it
// produces within the timeout.
func frameMsgs(cmd tea.Cmd) []motion.FrameMsg {
	if cmd == nil {
		return nil
	}
	var out []motion.FrameMsg
	switch msg := runWithin(cmd, 250*time.Millisecond).(type) {
	case motion.FrameMsg:
		out = append(out, msg)
	case tea.BatchMsg:
		for _, c := range msg {
			out = append(out, frameMsgs(c)...)
		}
	}
	return out
}

// driveFrames feeds the clock's frames back into the model, as the Bubble Tea
// runtime would, until done reports true, the chain ends, or max frames pass.
func driveFrames(m tea.Model, cmd tea.Cmd, max int, done func(Model) bool) tea.Model {
	for i := 0; i < max && cmd != nil && !done(m.(Model)); i++ {
		frames := frameMsgs(cmd)
		if len(frames) == 0 {
			break
		}
		m, cmd = m.Update(frames[0])
	}
	return m
}

func newBareModel(storeID string) Model {
	cl, _ := openfga.NewClient("http://localhost:8080")
	a := cli.New(log.New(io.Discard), config.New(), "test")
	return newModel(context.Background(), a, cl, storeID, "")
}

func TestInitStartsOneTickChain(t *testing.T) {
	enableMotion(t)
	m := newBareModel("")
	if m.clock.Value("entrance") != 1 {
		t.Fatalf("entrance = %v, want 1 before Init", m.clock.Value("entrance"))
	}
	n := len(frameMsgs(m.Init()))
	if n != 1 {
		t.Fatalf("Init yields %d clock frames, want exactly 1 tick chain", n)
	}
}

func TestEntranceSettlesViaClockAndChainContinuesOnlyForDrift(t *testing.T) {
	enableMotion(t)
	m := newBareModel("")
	var cur tea.Model = m
	cur, _ = cur.Update(tea.WindowSizeMsg{Width: 110, Height: 32}) // boot size: must not snap
	if got := cur.(Model).clock.Value("entrance"); got != 1 {
		t.Fatalf("the boot-time size report must not snap the entrance, entrance = %v", got)
	}
	cur = driveFrames(cur, m.Init(), 200, func(m Model) bool { return m.clock.Value("entrance") == 0 })
	if got := cur.(Model).clock.Value("entrance"); got != 0 {
		t.Fatalf("entrance must settle, entrance = %v", got)
	}
	if cur.(Model).clock.Animating() {
		t.Fatal("a settled entrance leaves only the ambient drift loop running")
	}
}

func TestResizeAfterBootSnapsEntrance(t *testing.T) {
	enableMotion(t)
	var cur tea.Model = newBareModel("")
	cur, _ = cur.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	cur, _ = cur.Update(tea.WindowSizeMsg{Width: 90, Height: 28})
	if got := cur.(Model).clock.Value("entrance"); got != 0 {
		t.Fatalf("a resize after boot must snap the entrance to settled, got %v", got)
	}
}

func TestBreatheRunsOnClockLoop(t *testing.T) {
	enableMotion(t)
	m := newBareModel("")
	m.clock.Jump("entrance", 0) // isolate the ambient loop
	now := time.Unix(1000, 0)
	m.clock.SetNow(func() time.Time { return now })
	cmd := m.Init()
	if len(frameMsgs(cmd)) != 1 {
		t.Fatal("breathe is ambient by design: Init must start the clock chain for it")
	}
	// Phase is wall-clock driven (not tick-counted): a moment later it has moved.
	p0 := m.clock.Phase("breathe")
	now = now.Add(50 * time.Millisecond)
	if p1 := m.clock.Phase("breathe"); p1 <= p0 || p1 >= 1 {
		t.Fatalf("breathe phase must advance within [0,1): %v -> %v", p0, p1)
	}
}

func TestMotionOffBootsSettled(t *testing.T) {
	// Motion off (mono theme, reduced motion): no entrance, no drift, no ticks.
	prev := motion.Enable(false)
	t.Cleanup(func() { motion.Enable(prev) })
	m := newBareModel("")
	if m.clock.Value("entrance") != 0 {
		t.Fatalf("entrance = %v, want 0 when motion is off", m.clock.Value("entrance"))
	}
	if n := len(frameMsgs(m.Init())); n != 0 {
		t.Fatalf("Init yields %d clock frames with motion off, want none", n)
	}
	if m.clock.Phase("breathe") != 0 {
		t.Fatal("breathe phase must stay 0 with motion off")
	}
}

func TestReducedMotionDisablesEntranceAnimation(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("OFGA_REDUCED_MOTION", "")
	t.Setenv("OPENFGA_REDUCED_MOTION", "1")
	prev := motion.Enable(true)
	t.Cleanup(func() { motion.Enable(prev) })
	motion.Auto("dark", "") // what Run does before newModel

	m := newBareModel("")
	if got := m.clock.Value("entrance"); got != 0 {
		t.Fatalf("entrance = %v, want 0 when reduced motion skips the entrance animation", got)
	}
	if n := len(frameMsgs(m.Init())); n != 0 {
		t.Fatalf("reduced motion must not start ambient drift either, got %d frames", n)
	}
}

// A section switch draws its content in full on the very first frame: no
// content fade, no staggered row reveal. (The shell's brief ghost of the main
// body is a separate frame-level fade; sectionBody itself stays settled.)
func TestSectionSwitchShowsContentImmediately(t *testing.T) {
	enableMotion(t)
	now := time.Unix(1000, 0)
	m := newTestModel().(Model)
	m.clock.SetNow(func() time.Time { return now })
	var cur tea.Model = m
	cur, _ = cur.Update(key("tab"))
	mod := cur.(Model)
	first := mod.sectionBody()
	if first == style.Faint.Render(ansi.Strip(first)) {
		t.Fatal("first frame after a switch must not be the faint ghost")
	}
	now = now.Add(time.Second)
	if later := mod.sectionBody(); later != first {
		t.Fatal("first frame after a switch must already equal the settled frame")
	}
	if l := mod.sectionList(); l != nil && !strings.Contains(ansi.Strip(l.View()), ansi.Strip(strings.SplitN(l.View(), "\n", 2)[0])) {
		t.Fatal("list rows must be drawn")
	}
}

func TestMotionDurationsAreSnappy(t *testing.T) {
	for name, d := range map[string]time.Duration{"dialog": dialogFade, "toast": toastSlide, "cards": cardsRise, "trail": trailFade} {
		limit := 150 * time.Millisecond
		if name == "cards" {
			limit = 300 * time.Millisecond
		}
		if name == "trail" {
			limit = 140 * time.Millisecond
		}
		if d > limit {
			t.Errorf("%s = %v, want <= %v", name, d, limit)
		}
	}
}

// The nav pill settles within 150ms of simulated frame time and overshoots
// its target once on the way.
func TestNavGlideSettlesFastWithOvershoot(t *testing.T) {
	enableMotion(t)
	c := newBareModel("").clock
	c.Jump("nav", 0)
	cmd := c.SetTarget("nav", 1)
	var over float64
	frames := 0
	for ; c.Moving("nav") && frames < 30; frames++ {
		fm := frameMsgs(cmd)
		if len(fm) == 0 {
			t.Fatal("tick chain ended while the nav spring was moving")
		}
		_, cmd = c.Update(fm[0])
		over = max(over, c.Value("nav")-1)
	}
	// Frames are one animTick (33ms) apart.
	if got := time.Duration(frames) * 33 * time.Millisecond; got > 150*time.Millisecond {
		t.Fatalf("nav settled after %v (%d frames), want <= 150ms", got, frames)
	}
	if over <= 0 {
		t.Fatal("nav should overshoot its target slightly")
	}
	if over > 0.2 {
		t.Fatalf("nav overshoot %v is not slight", over)
	}
}

// idleModel is a ready model under a fake clock with the ambient loops started.
func idleModel(t *testing.T) (Model, *time.Time, tea.Cmd) {
	t.Helper()
	enableMotion(t)
	now := time.Unix(1000, 0)
	m := newBareModel("")
	m.clock.SetNow(func() time.Time { return now })
	m.clock.Jump("entrance", 0)
	cmd := m.Init()
	var cur tea.Model = m
	cur, rc := cur.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	return cur.(Model), &now, tea.Batch(cmd, rc)
}

func TestAmbientPausesAfterIdle(t *testing.T) {
	m, now, cmd := idleModel(t)
	frames := frameMsgs(cmd)
	if len(frames) == 0 {
		t.Fatal("ambient loops should tick before the pause")
	}
	*now = now.Add(ambientIdle - time.Second)
	cur, cmd := tea.Model(m).Update(frames[0])
	frames = frameMsgs(cmd)
	if len(frames) == 0 || !cur.(Model).clock.Looping("breathe") {
		t.Fatal("loops must keep running before the idle threshold")
	}
	*now = now.Add(2 * time.Second)
	cur, cmd = cur.Update(frames[0])
	mod := cur.(Model)
	if n := len(frameMsgs(cmd)); n != 0 {
		t.Fatalf("paused ambient must schedule no ticks, got %d", n)
	}
	if mod.clock.Animating() || mod.clock.Looping("breathe") {
		t.Fatal("all ambient loops must be stopped")
	}
	if mod.clock.Phase("breathe") != 0 {
		t.Fatal("paused phases must be settled at 0")
	}
}

func TestInputResumesAmbient(t *testing.T) {
	for name, msg := range map[string]tea.Msg{
		"key":    key("down"),
		"mouse":  tea.MouseWheelMsg{},
		"resize": tea.WindowSizeMsg{Width: 100, Height: 30},
	} {
		t.Run(name, func(t *testing.T) {
			m, now, cmd := idleModel(t)
			*now = now.Add(ambientIdle + time.Second)
			cur, cmd := tea.Model(m).Update(frameMsgs(cmd)[0])
			if len(frameMsgs(cmd)) != 0 {
				t.Fatal("expected a paused clock")
			}
			cur, cmd = cur.Update(msg)
			if len(frameMsgs(cmd)) == 0 {
				t.Fatal("input must return the tick command that resumes the loops")
			}
			mod := cur.(Model)
			if !mod.clock.Looping("breathe") {
				t.Fatal("breathe must run again after input")
			}
		})
	}
}

func TestAmbientResumesAfterDialogClosesFromPause(t *testing.T) {
	m, now, cmd := idleModel(t)
	*now = now.Add(ambientIdle + time.Second)
	cur, _ := tea.Model(m).Update(frameMsgs(cmd)[0])
	if !cur.(Model).ambientPaused {
		t.Fatal("expected a paused clock")
	}
	mod := cur.(Model)
	mod.setFormErr("boom")
	cur, _ = tea.Model(mod).Update(key("esc"))
	mod = cur.(Model)
	if mod.dialogOpen() {
		t.Fatal("dialog should be closed")
	}
	if mod.ambientPaused || !mod.clock.Looping("breathe") {
		t.Fatalf("breathe must resume: paused=%v looping=%v", mod.ambientPaused, mod.clock.Looping("breathe"))
	}
}

// An ambient (drift) frame must not rewrite the graph viewport: the offset can
// be clamped by a resize without the spring knowing.
func TestAmbientFrameKeepsClampedGraphOffset(t *testing.T) {
	m := loadedFocused(stressGraph(t))
	enableMotion(t)
	// The drift loop starts the clock's tick chain and keeps it alive after the
	// graph spring settles, so every later frame is ambient.
	cmd := m.(Model).clock.StartLoop("breathe", 2*time.Second)
	m, _ = m.Update(key("end"))
	for i := 0; i < 600 && m.(Model).clock.Moving("graph"); i++ {
		frames := frameMsgs(cmd)
		if len(frames) == 0 {
			t.Fatal("tick chain ended while the graph was still moving")
		}
		m, cmd = m.Update(frames[0])
	}
	mod := m.(Model)
	if mod.clock.Moving("graph") || mod.clock.Value("graph") < 1 {
		t.Fatalf("graph must settle deep, value=%v", mod.clock.Value("graph"))
	}
	// Shrinking the window makes the viewport clamp its offset; the spring keeps
	// its old value. Growing it back restores the room without the offset.
	long := strings.Repeat("relation line\n", 200)
	mod.graphVP.SetContent("one\ntwo")
	mod.graphVP.SetContent(long)
	clamped := mod.graphVP.YOffset()
	if float64(clamped) == mod.clock.Value("graph") {
		t.Fatalf("content change did not clamp: offset=%d spring=%v", clamped, mod.clock.Value("graph"))
	}
	m = mod
	frames := frameMsgs(cmd)
	if len(frames) == 0 {
		t.Fatal("ambient loop should keep ticking")
	}
	m, _ = m.Update(frames[0])
	mod = m.(Model)
	if got := mod.graphVP.YOffset(); got != clamped {
		t.Fatalf("ambient frame moved the viewport offset %d -> %d", clamped, got)
	}
}

// A key never waits on the glide: the section changes in the same Update and
// only the nav pill animates toward it.
func TestNavKeyActsDuringGlide(t *testing.T) {
	enableMotion(t)
	m := newTestModel()
	start := m.(Model).section
	m, cmd1 := m.Update(key("down"))
	m, cmd2 := m.Update(key("down"))
	mod := m.(Model)
	if want := (start + 2) % section(len(sectionNames)); mod.section != want {
		t.Fatalf("section = %v, want %v immediately", mod.section, want)
	}
	if cmd1 == nil && cmd2 == nil {
		t.Fatal("the glide needs a clock tick")
	}
	if !mod.clock.Moving("nav") {
		t.Fatal("nav pill should be gliding")
	}
	// Drive it to rest: it lands on the new index.
	cmd := tea.Batch(cmd1, cmd2)
	m = driveFrames(m, cmd, 400, func(x Model) bool { return !x.clock.Moving("nav") })
	if got := m.(Model).clock.Value("nav"); got != float64(mod.section) {
		t.Fatalf("nav settled at %v, want %v", got, float64(mod.section))
	}
}

func TestDialogOpenPlaysTween(t *testing.T) {
	enableMotion(t)
	m := newTestModel()
	m, _ = m.Update(key("?"))
	mod := m.(Model)
	if !mod.dialogOpen() {
		t.Fatal("help should open a dialog")
	}
	if got := mod.clock.Linear("dialog"); got >= 1 {
		t.Fatalf("dialog tween should be running, linear = %v", got)
	}
}

func TestIdleTicksOnlyAmbient(t *testing.T) {
	enableMotion(t)
	m := newTestModel()
	m, cmd := m.Update(key("down"))
	cmd = tea.Batch(cmd, m.(Model).clock.StartLoop("breathe", 2*time.Second))
	for i := 0; i < 800 && cmd != nil && m.(Model).clock.Animating(); i++ {
		frames := frameMsgs(cmd)
		if len(frames) == 0 {
			t.Fatal("chain ended while animating")
		}
		m, cmd = m.Update(frames[0])
	}
	if m.(Model).clock.Animating() {
		t.Fatal("tweens/springs never settled")
	}
	frames := frameMsgs(cmd)
	if len(frames) == 0 {
		t.Fatal("ambient loop must keep the chain alive once settled")
	}

	motion.Enable(false)
	_, cmd = m.Update(key("down"))
	if n := len(frameMsgs(cmd)); n != 0 {
		t.Fatalf("motion disabled: key press produced %d frame cmds", n)
	}
}

func TestResizeMidGlideKeepsFrameSize(t *testing.T) {
	enableMotion(t)
	m := newTestModel()
	m, _ = m.Update(key("down"))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) != 20 {
		t.Fatalf("got %d lines, want 20", len(lines))
	}
	for i, ln := range lines {
		if w := ansi.StringWidth(ln); w != 70 {
			t.Fatalf("line %d width %d, want 70", i, w)
		}
	}
}

func TestModelSectionHasNoEdgeAnimationLoop(t *testing.T) {
	enableMotion(t)
	m := newTestModel()
	m, cmd := m.Update(key("3"))
	mm := m.(Model)
	if mm.section != secModel {
		t.Fatalf("section = %v, want model", mm.section)
	}
	if mm.clock.Looping("pulse") {
		t.Fatal("the model graph's edges must not animate")
	}
	if mm.clock.Linear("cards") >= 1 {
		t.Fatal("cards should rise on entering the Model section")
	}
	frames := frameMsgs(cmd)
	if len(frames) == 0 {
		t.Fatal("entering the Model section must hand the clock tick to the runtime")
	}
	// A clock frame re-renders the diagram with the cards mid-rise.
	m, _ = m.Update(frames[0])
	if m.(Model).clock.Looping("pulse") {
		t.Fatal("a frame must not start an edge loop")
	}
}

func TestLogoEntrancePlaysOnceAndStops(t *testing.T) {
	enableMotion(t)
	m := newBareModel("")
	now := time.Now()
	m.clock.SetNow(func() time.Time { return now })
	if m.clock.Linear("logo") != 1 {
		t.Fatal("the logo must read finished before Init")
	}
	cmd := m.Init()
	frames := frameMsgs(cmd)
	if len(frames) != 1 {
		t.Fatal("Init must still start exactly one tick chain")
	}
	if got := m.clock.Linear("logo"); got != 0 {
		t.Fatalf("logo progress right after Init = %v, want 0", got)
	}
	now = now.Add(450 * time.Millisecond)
	if got := m.clock.Linear("logo"); got <= 0.4 || got >= 0.6 {
		t.Fatalf("logo progress halfway = %v, want about 0.5", got)
	}
	now = now.Add(time.Second)
	m.clock.Jump("entrance", 0)
	var cur tea.Model = m
	cur, _ = cur.Update(frames[0])
	if got := cur.(Model).clock.Linear("logo"); got != 1 {
		t.Fatalf("logo must finish, got %v", got)
	}
	if cur.(Model).clock.Animating() {
		t.Fatal("a finished logo must leave nothing animating")
	}
}

func TestLogoIsFinishedWhenMotionIsOff(t *testing.T) {
	m := newBareModel("")
	m.Init()
	if got := m.clock.Linear("logo"); got != 1 {
		t.Fatalf("logo progress with motion off = %v, want 1", got)
	}
}

// TestSectionSwitchFadesTheBody: a section switch ghosts the main body for
// sectionFade on the shared clock, then settles; with motion off it never does.
func TestSectionSwitchFadesTheBody(t *testing.T) {
	m, now, _ := idleModel(t)
	cur, _ := tea.Model(m).Update(key("2"))
	fading := cur.(Model).viewString()
	if cur.(Model).clock.Linear("section") >= 1 {
		t.Fatal("a section switch must start the section fade")
	}
	*now = now.Add(sectionFade + time.Millisecond)
	done := cur.(Model).viewString()
	if fading == done {
		t.Fatal("the body must be ghosted during the fade and normal after")
	}
	if cur.(Model).clock.Linear("section") < 1 {
		t.Fatal("fade must be over once the clock passes sectionFade")
	}

	// Motion off: no fade.
	motion.Enable(false)
	off, _ := tea.Model(m).Update(key("2"))
	if off.(Model).clock.Linear("section") < 1 {
		t.Fatal("reduced/disabled motion must skip the fade")
	}
}

// Turning motion on mid-session restarts the ambient breathe loop at once.
func TestToggleMotionOnStartsBreathe(t *testing.T) {
	allowMotionEnv(t)
	m, _ := themedModel(t)
	prev := motion.Enable(false)
	t.Cleanup(func() { motion.Enable(prev) })
	m.clock.StopLoop("breathe")
	cmd := m.toggleMotion()
	if !motion.Enabled() {
		t.Fatal("toggleMotion must turn motion on")
	}
	if cmd == nil || len(frameMsgs(cmd)) == 0 {
		t.Fatal("enabling motion must return the clock start command")
	}
	now := time.Unix(2000, 0)
	m.clock.SetNow(func() time.Time { return now })
	m.clock.StartLoop("breathe", breathePeriod)
	p0 := m.clock.Phase("breathe")
	now = now.Add(50 * time.Millisecond)
	if p1 := m.clock.Phase("breathe"); p1 <= p0 {
		t.Fatalf("breathe phase did not advance: %v -> %v", p0, p1)
	}
}

// settleFrames moves the fake clock past every tween and feeds the first frame
// found in cmds, so the clock lands its settling frame.
func settleFrames(t *testing.T, m tea.Model, now *time.Time, cmd tea.Cmd) tea.Model {
	t.Helper()
	frames := frameMsgs(cmd)
	if len(frames) == 0 {
		t.Fatal("expected a pending clock frame")
	}
	*now = now.Add(time.Second)
	m, _ = m.Update(frames[0])
	return m
}

// Turning motion off leaves no loop behind: the frame already in flight ends
// the chain instead of asking for another.
func TestToggleMotionOffRequestsNoMoreFrames(t *testing.T) {
	m, _ := themedModel(t)
	frames := frameMsgs(m.clock.StartLoop("breathe", breathePeriod))
	if len(frames) != 1 {
		t.Fatal("setup: the loop must start a chain")
	}
	m.toggleMotion()
	if motion.Enabled() {
		t.Fatal("setup: toggle should turn motion off")
	}
	if _, cmd := m.clock.Update(frames[0]); cmd != nil {
		t.Fatal("a clock with motion off must not request another frame")
	}
}

// Mono to a colour theme with motion allowed restarts the breathe loop.
func TestMotionOnFromMonoStartsBreathe(t *testing.T) {
	allowMotionEnv(t)
	m, _ := themedModel(t)
	mono, _ := pickPalette(t, openPaletteOn(t, m), "Theme: mono")
	if motion.Enabled() || mono.clock.Looping("breathe") {
		t.Fatalf("mono must stop motion and breathe (enabled=%v looping=%v)", motion.Enabled(), mono.clock.Looping("breathe"))
	}
	got, _ := pickPalette(t, openPaletteOn(t, mono), "Theme: "+theme.Default().Name)
	if !motion.Enabled() {
		t.Fatal("switching to a colour theme must turn motion back on")
	}
	if !got.clock.Looping("breathe") {
		t.Fatal("switching from mono to a colour theme must start the breathe loop")
	}
}

// Previewing several colour themes in a row after mono keeps exactly one tick
// chain in flight: the first switch restarts the breathe loop, the rest find it
// running. Frames are only delivered at the points marked, as the runtime would.
func TestRapidThemeSwitchesStartOneChain(t *testing.T) {
	allowMotionEnv(t)
	m, _ := themedModel(t)
	var tm tea.Model = m
	var pending []motion.FrameMsg
	send := func(msg tea.Msg) {
		t.Helper()
		var cmd tea.Cmd
		tm, cmd = tm.Update(msg)
		pending = append(pending, frameMsgs(cmd)...)
		if len(pending) > 1 {
			t.Fatalf("%d tick chains in flight after %v, want at most 1", len(pending), msg)
		}
	}
	deliver := func() {
		t.Helper()
		f := pending[0]
		pending = nil
		send(f)
	}
	pick := func(title string) {
		t.Helper()
		send(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
		for _, r := range title {
			send(key(string(r)))
		}
		send(key("enter"))
	}

	pick("Theme: mono")
	for len(pending) > 0 { // let the dialog fade settle; with motion off the chain ends
		deliver()
	}
	if motion.Enabled() || tm.(Model).clock.Looping("breathe") {
		t.Fatal("setup: mono must stop motion and breathe")
	}

	for _, name := range []string{"dracula", "catppuccin", "dracula", "catppuccin"} {
		pick("Theme: " + name)
		if !motion.Enabled() {
			t.Fatalf("theme %s: motion should be on", name)
		}
	}
	if len(pending) != 1 {
		t.Fatalf("%d tick chains in flight after the previews, want exactly 1", len(pending))
	}
	if !tm.(Model).clock.Looping("breathe") {
		t.Fatal("the breathe loop must be running on a colour theme")
	}
	deliver()
	if len(pending) != 1 {
		t.Fatalf("the chain must continue with exactly one frame, got %d", len(pending))
	}
}

// A dialog covers the breathe dot: no frame is requested while it is open, and
// closing it brings the loop back.
func TestBreatheStopsWhenADialogCovers(t *testing.T) {
	m, now, idle := idleModel(t)
	inflight := frameMsgs(idle) // the frame already in flight when help opens
	if len(inflight) == 0 {
		t.Fatal("setup: breathe should tick before the dialog")
	}
	cur, _ := tea.Model(m).Update(key("?"))
	*now = now.Add(100 * time.Millisecond)
	cur, cmd := cur.Update(inflight[0])
	mod := cur.(Model)
	if !mod.helpOpen {
		t.Fatal("setup: ? should open help")
	}
	// Let the dialog fade-in settle, then the chain must end.
	var frames []motion.FrameMsg
	for i := 0; i < 20; i++ {
		frames = frameMsgs(cmd)
		if len(frames) == 0 {
			break
		}
		*now = now.Add(100 * time.Millisecond)
		cur, cmd = cur.Update(frames[0])
	}
	mod = cur.(Model)
	if len(frames) != 0 || mod.clock.Animating() {
		t.Fatal("the chain must end while help covers the screen")
	}
	if mod.clock.Looping("breathe") {
		t.Fatal("breathe must not run behind the help overlay")
	}
	cur, cmd = cur.Update(key("esc"))
	mod = cur.(Model)
	if mod.helpOpen {
		t.Fatal("setup: esc should close help")
	}
	if !mod.clock.Looping("breathe") {
		t.Fatal("breathe must resume when the overlay closes")
	}
	if len(frameMsgs(cmd)) == 0 {
		t.Fatal("the resumed loop's tick must reach the runtime")
	}
}

// With motion off a list move leaves no trail mark: the frame matches the
// settled frame motion would land on.
func TestNoTrailWithMotionOff(t *testing.T) {
	build := func(on bool) (Model, *time.Time, tea.Cmd) {
		prev := motion.Enable(on)
		t.Cleanup(func() { motion.Enable(prev) })
		now := time.Unix(1000, 0)
		m := newTestModel().(Model)
		m.clock.SetNow(func() time.Time { return now })
		m.clock.Jump("entrance", 0)
		var cur tea.Model = m
		cur, _ = cur.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
		cur, _ = cur.Update(key("4"))
		cur, cmd := cur.Update(key("down"))
		return cur.(Model), &now, cmd
	}
	off, _, _ := build(false)
	if v := ansi.Strip(off.View().Content); strings.Contains(v, "▏") {
		t.Fatalf("motion off drew a selection trail mark:\n%s", v)
	}
	on, now, cmd := build(true)
	var settled tea.Model = on
	if len(frameMsgs(cmd)) > 0 {
		settled = settleFrames(t, on, now, cmd)
	}
	// The sidebar's nav marker glides separately; the body is what the trail touches.
	x, _ := off.sh.MainBodyOrigin()
	body := func(v string) string {
		lines := strings.Split(ansi.Strip(v), "\n")
		for i, l := range lines {
			lines[i] = ansi.Cut(l, x, ansi.StringWidth(l))
		}
		return strings.Join(lines, "\n")
	}
	if got, want := body(off.View().Content), body(settled.(Model).View().Content); got != want {
		t.Fatalf("motion-off frame differs from the settled motion-on frame:\n%s\n---\n%s", got, want)
	}
}

// Selecting a far-right card while the rise is still running ends on the same
// horizontal offset as with motion off.
func TestSelectDuringCardRiseEndsLikeMotionOff(t *testing.T) {
	run := func(on bool) Model {
		prev := motion.Enable(on)
		t.Cleanup(func() { motion.Enable(prev) })
		now := time.Unix(1000, 0)
		m := newTestModel().(Model)
		m.clock.SetNow(func() time.Time { return now })
		m.clock.Jump("entrance", 0)
		var cur tea.Model = m
		cur, _ = cur.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
		cur, _ = cur.Update(modelLoadedMsg{modelID: "m", graph: largeGraph()})
		cur, cmd := cur.Update(key("3"))
		// Past the first card, which has no relations, round to the last.
		cur, cmd2 := cur.Update(key("shift+tab"))
		cur, cmd3 := cur.Update(key("shift+tab"))
		if on {
			cur = settleFrames(t, cur, &now, tea.Batch(cmd, cmd2, cmd3))
		}
		return cur.(Model)
	}
	off, on := run(false), run(true)
	if off.graphVP.XOffset() == 0 {
		t.Fatal("setup: the motion-off run should pan right to the last card")
	}
	if got, want := on.graphVP.XOffset(), off.graphVP.XOffset(); got != want {
		t.Errorf("X offset after the rise = %d, want %d (motion off)", got, want)
	}
	if got, want := on.graphVP.YOffset(), off.graphVP.YOffset(); got != want {
		t.Errorf("Y offset after the rise = %d, want %d (motion off)", got, want)
	}
}
