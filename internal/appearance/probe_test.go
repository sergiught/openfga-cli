package appearance

import (
	"bytes"
	"os"
	"testing"
	"time"
)

func probeWith(t *testing.T, reply string, timeout time.Duration) (bool, string) {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pr.Close(); _ = pw.Close() })
	if reply != "" {
		if _, err := pw.WriteString(reply); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	light, _ := probeReply(pr, &out, timeout)
	return light, out.String()
}

func TestProbeReply(t *testing.T) {
	const da1 = "\x1b[?62;c"
	cases := []struct {
		name  string
		reply string
		light bool
	}{
		{"osc only light", "\x1b]11;rgb:ffff/ffff/ffff\a", true},
		{"da1 only is dark", da1, false},
		{"osc then da1 light", "\x1b]11;rgb:ffff/ffff/ffff\x1b\\" + da1, true},
		{"osc then da1 dark", "\x1b]11;rgb:0000/0000/0000\a" + da1, false},
		{"short hex digits", "\x1b]11;rgb:f/f/f\a" + da1, true},
		{"two digit hex", "\x1b]11;rgb:1e/1e/2e\a" + da1, false},
		{"malformed", "\x1b]11;rgb:zz/ff/ff\a" + da1, false},
		{"garbage", "hello", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, out := probeWith(t, tc.reply, 200*time.Millisecond)
			if got != tc.light {
				t.Fatalf("light = %v, want %v", got, tc.light)
			}
			if out != osc11Query {
				t.Fatalf("query = %q, want %q", out, osc11Query)
			}
		})
	}
}

func TestProbeLightBackgroundStopsAtDA1(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pr.Close() }()
	defer func() { _ = pw.Close() }()
	_, _ = pw.WriteString("\x1b]11;rgb:ffff/ffff/ffff\a\x1b[?1;c")
	start := time.Now()
	if light, _ := probeReply(pr, &bytes.Buffer{}, 10*time.Second); !light {
		t.Fatal("want light")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("waited %v after DA1", d)
	}
}

func TestProbeLightBackgroundSilence(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pr.Close() }()
	defer func() { _ = pw.Close() }()
	start := time.Now()
	if light, _ := probeReply(pr, &bytes.Buffer{}, probeTimeout); light {
		t.Fatal("silence must be dark")
	}
	if d := time.Since(start); d > 5*time.Second { // a busy machine is late
		t.Fatalf("silence took %v", d)
	}
}

func TestProbeLightBackgroundSplitReply(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pr.Close() }()
	defer func() { _ = pw.Close() }()
	go func() {
		_, _ = pw.WriteString("\x1b]11;rgb:ffff/ff")
		time.Sleep(30 * time.Millisecond)
		_, _ = pw.WriteString("ff/ffff\a\x1b[?62")
		time.Sleep(30 * time.Millisecond)
		_, _ = pw.WriteString(";c")
	}()
	if light, _ := probeReply(pr, &bytes.Buffer{}, time.Second); !light {
		t.Fatal("split reply must still parse as light")
	}
}
