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
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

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

func TestDriftRunsOnClockLoop(t *testing.T) {
	enableMotion(t)
	m := newBareModel("")
	m.clock.Jump("entrance", 0) // isolate the ambient loop
	cmd := m.Init()
	if len(frameMsgs(cmd)) != 1 {
		t.Fatal("drift is ambient by design: Init must start the clock chain for it")
	}
	// Phase is wall-clock driven (not tick-counted): a moment later it has moved.
	p0 := m.clock.Phase("drift")
	time.Sleep(50 * time.Millisecond)
	if p1 := m.clock.Phase("drift"); p1 <= p0 || p1 >= 1 {
		t.Fatalf("drift phase must advance within [0,1): %v -> %v", p0, p1)
	}
}

func TestMotionOffBootsSettled(t *testing.T) {
	// Motion is off by default (mono theme, reduced motion): no entrance, no drift, no ticks.
	m := newBareModel("")
	if m.clock.Value("entrance") != 0 {
		t.Fatalf("entrance = %v, want 0 when motion is off", m.clock.Value("entrance"))
	}
	if n := len(frameMsgs(m.Init())); n != 0 {
		t.Fatalf("Init yields %d clock frames with motion off, want none", n)
	}
	if m.clock.Phase("drift") != 0 {
		t.Fatal("drift phase must stay 0 with motion off")
	}
}

func TestReducedMotionDisablesEntranceAnimation(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("OFGA_REDUCED_MOTION", "")
	t.Setenv("OPENFGA_REDUCED_MOTION", "1")
	prev := motion.Enable(true)
	t.Cleanup(func() { motion.Enable(prev) })
	motion.Auto("dark") // what Run does before newModel

	m := newBareModel("")
	if got := m.clock.Value("entrance"); got != 0 {
		t.Fatalf("entrance = %v, want 0 when reduced motion skips the entrance animation", got)
	}
	if n := len(frameMsgs(m.Init())); n != 0 {
		t.Fatalf("reduced motion must not start ambient drift either, got %d frames", n)
	}
}

func TestSectionSwitchFadesViaClock(t *testing.T) {
	enableMotion(t)
	now := time.Unix(1000, 0)
	m := newTestModel().(Model)
	m.clock.SetNow(func() time.Time { return now })
	var cur tea.Model = m
	cur, cmd := cur.Update(key("tab"))
	if cmd == nil {
		t.Fatal("section switch should return a command (the clock tick)")
	}
	mod := cur.(Model)
	if mod.clock.Linear("section") != 0 {
		t.Fatalf("section tween should start at 0, got %v", mod.clock.Linear("section"))
	}
	at := func(p time.Duration) string {
		now = time.Unix(1000, 0).Add(p)
		return mod.sectionBody()
	}
	normal := at(sectionFade)
	if mod.clock.Progress("section") != 1 {
		t.Fatalf("progress after the tween = %v, want 1", mod.clock.Progress("section"))
	}
	ghost := style.Faint.Render(ansi.Strip(normal))
	if got := at(0); got != ghost {
		t.Error("body at progress 0 should be the faint ghost frame")
	}
	if p := mod.clock.Progress("section"); p >= 0.35 {
		t.Fatalf("progress at 0 = %v, want < 0.35", p)
	}
	if got := at(40 * time.Millisecond); got != ghost { // progress ~0.27 < 0.35
		t.Error("body should still be the ghost frame early in the tween")
	}
	// Past the 0.35 threshold the frame is the real one again.
	if got := at(100 * time.Millisecond); got != normal {
		t.Error("body should be the normal frame once progress passes 0.35")
	}
}

// An ambient (drift) frame must not rewrite the graph viewport: the offset can
// be clamped by a resize without the spring knowing.
func TestAmbientFrameKeepsClampedGraphOffset(t *testing.T) {
	m := loadedFocused(stressGraph(t))
	enableMotion(t)
	// The drift loop starts the clock's tick chain and keeps it alive after the
	// graph spring settles, so every later frame is ambient.
	cmd := m.(Model).clock.StartLoop("drift", 10*time.Second)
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
