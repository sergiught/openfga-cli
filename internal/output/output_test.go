package output

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"syscall"
	"testing"
)

type epipeWriter struct{}

func (epipeWriter) Write([]byte) (int, error) { return 0, syscall.EPIPE }

// YAML must surface the underlying EPIPE (not yaml.v3's re-stringified copy) so a
// closed pipe (`| head`) is treated as a clean short read like the JSON path.
func TestYAMLPropagatesBrokenPipe(t *testing.T) {
	err := YAML(epipeWriter{}, []map[string]string{{"a": "b"}})
	if err == nil {
		t.Fatal("expected an error writing to a broken pipe")
	}
	if !errors.Is(err, syscall.EPIPE) {
		t.Fatalf("error chain must carry syscall.EPIPE, got %v", err)
	}
}

func TestPlainTableUnchangedAndStyledFramed(t *testing.T) {
	defer func() { Plain, Interactive = false, false }()

	var b bytes.Buffer
	Plain = true
	if err := Table(&b, []string{"A"}, [][]string{{"x"}}); err != nil {
		t.Fatal(err)
	}

	if b.String() != "x\n" {
		t.Fatalf("plain output changed: %q", b.String())
	}

	// Styled output to a terminal is framed with box-drawing.
	Plain, Interactive = false, true
	b.Reset()
	if err := Table(&b, []string{"A"}, [][]string{{"x"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "╭") {
		t.Fatal("styled table on a TTY should be framed")
	}

	// Styled output to a pipe (non-TTY) drops the frame so rows stay
	// grep/awk-friendly.
	Interactive = false
	b.Reset()
	if err := Table(&b, []string{"A"}, [][]string{{"x"}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "╭") {
		t.Fatalf("piped table should not be framed: %q", b.String())
	}
	if strings.Contains(b.String(), "─") {
		t.Fatalf("piped table should not contain box-drawing: %q", b.String())
	}
}

func TestPlainKeyValuesAreTabSeparated(t *testing.T) {
	defer func() { Plain = false }()
	Plain = true
	var b bytes.Buffer
	if err := KeyValues(&b, [][2]string{{"profile", "prod"}, {"store", "one\ttwo"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := b.String(), "profile\tprod\nstore\tone two\n"; got != want {
		t.Fatalf("plain key-values = %q, want %q", got, want)
	}
}

func TestPlainTableFieldsCannotInjectRecords(t *testing.T) {
	defer func() { Plain = false }()
	Plain = true
	var b bytes.Buffer
	rows := [][]string{{"user:anne", "line one\nline two", "tab\tvalue", "esc\x1b[31mred"}}
	if err := Table(&b, []string{"A", "B", "C", "D"}, rows); err != nil {
		t.Fatal(err)
	}
	if got, want := b.String(), "user:anne\tline one line two\ttab value\tescred\n"; got != want {
		t.Fatalf("plain table = %q, want one sanitized record %q", got, want)
	}
}

func TestHumanBlankLineDoesNotCreatePlainRecord(t *testing.T) {
	defer func() { Plain = false }()
	var b bytes.Buffer
	Plain = true
	if err := HumanBlankLine(&b); err != nil {
		t.Fatal(err)
	}
	if b.Len() != 0 {
		t.Fatalf("plain spacer created a record: %q", b.String())
	}

	Plain = false
	if err := HumanBlankLine(&b); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != "\n" {
		t.Fatalf("human spacer = %q, want a blank line", got)
	}
}

func TestJSONNilSliceSerializesAsEmptyArray(t *testing.T) {
	var b bytes.Buffer
	var empty []string // typed nil: would marshal to `null` without coercion
	if err := JSON(&b, empty); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(b.String()); got != "[]" {
		t.Fatalf("nil slice should serialize as [], got %q", got)
	}

	// A non-nil slice is untouched.
	b.Reset()
	if err := JSON(&b, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(b.String()); got != `[
  "x"
]` {
		t.Fatalf("non-nil slice should serialize normally, got %q", got)
	}
}

func TestYAMLMatchesJSONFieldNamesAndCoercesNilSlice(t *testing.T) {
	type payload struct {
		StoreID string `json:"store_id"`
		Count   int    `json:"count"`
	}

	var b bytes.Buffer
	if err := YAML(&b, payload{StoreID: "01ABC", Count: 3}); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	if !strings.Contains(got, "store_id: 01ABC") || !strings.Contains(got, "count: 3") {
		t.Fatalf("YAML should use the json struct tag names, got %q", got)
	}

	// A typed nil slice serializes as an empty YAML sequence, matching JSON's
	// [] coercion, rather than YAML's `null`/`~`.
	b.Reset()
	var empty []string
	if err := YAML(&b, empty); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(b.String()); got != "[]" {
		t.Fatalf("nil slice should serialize as [], got %q", got)
	}
}

func TestYAMLPreservesLargeIntegers(t *testing.T) {
	var b bytes.Buffer
	const n int64 = 9_007_199_254_740_993
	if err := YAML(&b, map[string]int64{"value": n}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(b.String()); got != "value: 9007199254740993" {
		t.Fatalf("large integer lost precision: %q", got)
	}
}

func TestSanitizeFieldRemovesTerminalControls(t *testing.T) {
	got := SanitizeField("safe\x1b]52;c;secret\a\nforged\x1b[31mred\x1b[0m\u009b31m")
	if got != "safeforgedred31m" {
		t.Fatalf("SanitizeField() = %q", got)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestTablePropagatesWriteErrors(t *testing.T) {
	want := fmt.Errorf("write failed")
	if err := Table(failingWriter{err: want}, []string{"A"}, [][]string{{"x"}}); !errors.Is(err, want) {
		t.Fatalf("Table() error = %v, want %v", err, want)
	}
}

func TestEmitPicksJSONOrYAML(t *testing.T) {
	v := map[string]string{"k": "v"}

	var jb bytes.Buffer
	if err := Emit(&jb, false, v); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(jb.String(), `"k": "v"`) {
		t.Fatalf("Emit(false, …) should produce JSON, got %q", jb.String())
	}

	var yb bytes.Buffer
	if err := Emit(&yb, true, v); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(yb.String()) != "k: v" {
		t.Fatalf("Emit(true, …) should produce YAML, got %q", yb.String())
	}
}

func TestWarnfAndNotefPrintDotAndMessage(t *testing.T) {
	Plain = false
	Quiet = false

	for _, tc := range []struct {
		name string
		fn   func(*bytes.Buffer)
	}{
		{"Warnf", func(b *bytes.Buffer) { Warnf(b, "heads up %d", 2) }},
		{"Notef", func(b *bytes.Buffer) { Notef(b, "heads up %d", 2) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			tc.fn(&b)
			if !strings.Contains(b.String(), "heads up 2") {
				t.Fatalf("%s output missing message: %q", tc.name, b.String())
			}
			if !strings.Contains(b.String(), "●") {
				t.Fatalf("%s output missing dot: %q", tc.name, b.String())
			}
		})
	}
}

func TestTrailingPadStripsSpacesBeforeReset(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"abc   ", "abc"},                             // no ANSI: plain trim
		{"abc", "abc"},                                // nothing to trim
		{"abc   \x1b[0m", "abc\x1b[0m"},               // padding before a reset
		{"\x1b[1mabc   \x1b[0m", "\x1b[1mabc\x1b[0m"}, // styled header cell
		{"abc \x1b[1m\x1b[0m", "abc\x1b[1m\x1b[0m"},   // multiple trailing sequences
	} {
		if got := trailingPad.ReplaceAllString(tc.in, "${1}"); got != tc.want {
			t.Errorf("trailingPad(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWarnfAndNotefSuppressedByQuiet(t *testing.T) {
	defer func(p, q bool) { Plain, Quiet = p, q }(Plain, Quiet)
	Plain = false
	Quiet = true

	var b bytes.Buffer
	Warnf(&b, "warn")
	Notef(&b, "note")
	if b.Len() != 0 {
		t.Fatalf("Warnf/Notef should be silent under Quiet, got %q", b.String())
	}
}

// Errorf and Hintf already sanitized; the success/info/warn/note printers did
// not, so a tuple or store name carrying escapes reached the terminal raw
// depending only on whether the operation happened to succeed. Every printer
// that renders interpolated text must sanitize it.
func TestStatusPrintersSanitizeInterpolatedText(t *testing.T) {
	defer func(p, q bool) { Plain, Quiet = p, q }(Plain, Quiet)
	Plain, Quiet = false, false

	// An OSC 52 clipboard-write sequence, a bidi override, and a bare control
	// character — none of which may reach the terminal.
	const hostile = "na\x1b]52;c;evil\ame\u202edeknil\x1b[31m"
	const want = "name<U+202E>deknil" // shown, so the name is not taken for another

	printers := map[string]func(io.Writer, string, ...any){
		"Successf": Successf,
		"Infof":    Infof,
		"Warnf":    Warnf,
		"Notef":    Notef,
		"Errorf":   Errorf,
		"Hintf":    Hintf,
	}
	for name, print := range printers {
		t.Run(name, func(t *testing.T) {
			var b bytes.Buffer
			print(&b, "wrote %s", hostile)
			got := b.String()
			if strings.Contains(got, "52;c;evil") {
				t.Errorf("%s leaked an OSC 52 clipboard write: %q", name, got)
			}
			if strings.ContainsRune(got, '\a') {
				t.Errorf("%s leaked a BEL: %q", name, got)
			}
			if strings.ContainsRune(got, '\u202e') {
				t.Errorf("%s leaked a bidi override: %q", name, got)
			}
			if !strings.Contains(got, want) {
				t.Errorf("%s = %q, want it to contain the sanitized %q", name, got, want)
			}
		})
	}
}

func TestErrorfNotSuppressedByQuiet(t *testing.T) {
	defer func(p, q bool) { Plain, Quiet = p, q }(Plain, Quiet)
	Plain = false
	Quiet = true

	var b bytes.Buffer
	Errorf(&b, "boom %d", 1)
	if !strings.Contains(b.String(), "boom 1") {
		t.Fatalf("Errorf output missing message under Quiet: %q", b.String())
	}
	if !strings.Contains(b.String(), "●") {
		t.Fatalf("Errorf output missing dot: %q", b.String())
	}
}

// The styled printers are handed values the command deliberately wrapped in
// style.Bold.Render, so sanitizing must not strip colour — an earlier version of
// this fix removed every escape and silently un-styled a dozen call sites.
// Colour survives; anything that can act on the terminal does not.
func TestStyledPrintersKeepDeliberateStylingButNotActions(t *testing.T) {
	defer func(p, q bool) { Plain, Quiet = p, q }(Plain, Quiet)
	Plain, Quiet = false, false

	const bold = "\x1b[1mnord\x1b[0m"
	for name, print := range map[string]func(io.Writer, string, ...any){
		"Successf": Successf,
		"Infof":    Infof,
		"Warnf":    Warnf,
		"Notef":    Notef,
	} {
		t.Run(name, func(t *testing.T) {
			var b bytes.Buffer
			print(&b, "theme set to %s", bold)
			if !strings.Contains(b.String(), "\x1b[1m") {
				t.Errorf("%s stripped the caller's own styling: %q", name, b.String())
			}

			// An OSC clipboard write and a cursor move must still go.
			b.Reset()
			print(&b, "wrote %s", "a\x1b]52;c;evil\x07b\x1b[2Jc")
			got := b.String()
			if strings.Contains(got, "52;c;evil") || strings.Contains(got, "\x1b[2J") {
				t.Errorf("%s leaked an actionable sequence: %q", name, got)
			}
			if !strings.Contains(got, "abc") {
				t.Errorf("%s dropped the visible text: %q", name, got)
			}
		})
	}
}

func withJSONL(t *testing.T) {
	t.Helper()
	JSONL = true
	t.Cleanup(func() { JSONL = false })
}

func TestJSONLArrayOneElementPerLine(t *testing.T) {
	withJSONL(t)
	var buf bytes.Buffer
	if err := JSON(&buf, []map[string]int{{"a": 1}, {"a": 2}}); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "{\"a\":1}\n{\"a\":2}\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestJSONLEmptyArrayWritesNothing(t *testing.T) {
	withJSONL(t)
	for name, v := range map[string]any{"empty": []int{}, "nil": []int(nil)} {
		var buf bytes.Buffer
		if err := JSON(&buf, v); err != nil {
			t.Fatal(err)
		}
		if buf.String() != "" {
			t.Errorf("%s: got %q, want nothing", name, buf.String())
		}
	}
}

func TestJSONLObjectIsOneLine(t *testing.T) {
	withJSONL(t)
	var buf bytes.Buffer
	if err := JSON(&buf, map[string]any{"a": []int{1, 2}}); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "{\"a\":[1,2]}\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCompactJSONIsOneLine(t *testing.T) {
	Compact = true
	t.Cleanup(func() { Compact = false })
	var b bytes.Buffer
	if err := JSON(&b, map[string]any{"a": 1, "b": []int{1, 2}}); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != "{\"a\":1,\"b\":[1,2]}\n" {
		t.Fatalf("got %q", got)
	}
}

func TestTerseSilencesChatterButNotWarnings(t *testing.T) {
	Terse = true
	t.Cleanup(func() { Terse = false })
	var b bytes.Buffer
	Successf(&b, "ok")
	Infof(&b, "info")
	Notef(&b, "note")
	Interactive = true
	t.Cleanup(func() { Interactive = false })
	Progressf(&b, "working")
	if b.Len() != 0 {
		t.Fatalf("Terse leaked output: %q", b.String())
	}
	Warnf(&b, "careful")
	Errorf(&b, "bad")
	if !strings.Contains(b.String(), "careful") || !strings.Contains(b.String(), "bad") {
		t.Fatalf("warnings/errors must survive Terse: %q", b.String())
	}
}
