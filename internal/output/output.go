// Package output renders command results either as a styled table/summary for
// humans or as indented JSON for machines (--json).
package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"gopkg.in/yaml.v3"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/style"
)

// Output mode toggles set from global flags before commands run.
var (
	// Quiet suppresses incidental success/info lines (-q/--quiet).
	Quiet bool
	// Plain renders tables as tab-separated, unstyled rows (--plain).
	Plain bool
	// Interactive is true when stdout is a terminal. When false (piped or
	// redirected), Table drops its box-drawing frame so the rows stay
	// grep/awk-friendly, mirroring how color is stripped for non-TTY output.
	Interactive bool
	// JSONL renders JSON as one compact value per line (-o jsonl): a top-level
	// array becomes one line per element.
	JSONL bool
	// Compact makes JSON write one compact line instead of indented output
	// (agent mode). JSONL keeps its own per-element behavior.
	Compact bool
	// Terse makes Successf, Infof, Notef and Progressf no-ops (agent mode).
	// Warnf, Errorf and Hintf are unaffected.
	Terse bool
)

// JSON writes v as indented JSON to w. A typed nil slice (e.g. `var x []T` with
// zero rows) marshals to `null`, which breaks scripts doing `… --json | jq '.[]'`
// or length checks on empty result sets, so it is coerced to an empty slice and
// serialized as [].
func JSON(w io.Writer, v any) error {
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Slice && rv.IsNil() {
		v = reflect.MakeSlice(rv.Type(), 0, 0).Interface()
	}
	if JSONL {
		return jsonLines(w, v)
	}
	enc := json.NewEncoder(w)
	if !Compact {
		enc.SetIndent("", "  ")
	}
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// jsonLines writes v compactly: each element of a top-level array on its own
// line (nothing for an empty or nil array), anything else as a single line.
func jsonLines(w io.Writer, v any) error {
	raw, err := compactJSON(v)
	if err != nil {
		return err
	}
	return writeRecords(w, raw)
}

// RawJSONLines writes the bytes of a JSON document as -o jsonl records, the way
// jsonLines renders a value. Working on the bytes rather than a decoded value
// keeps the document's numbers and key order exactly as they were.
func RawJSONLines(w io.Writer, data []byte) error {
	var buf bytes.Buffer
	if err := json.Compact(&buf, data); err != nil {
		return err
	}
	return writeRecords(w, buf.Bytes())
}

// writeRecords writes compact JSON as one line, or one line per element when it
// is an array.
func writeRecords(w io.Writer, raw []byte) error {
	// The input is already compact, so elements go out as-is.
	lines := []json.RawMessage{raw}
	if len(raw) > 0 && raw[0] == '[' {
		lines = nil
		if err := json.Unmarshal(raw, &lines); err != nil {
			return err
		}
	}
	var out bytes.Buffer
	for _, l := range lines {
		out.Write(l)
		out.WriteByte('\n')
	}
	_, err := w.Write(out.Bytes())
	return err
}

// jsonLine writes v as exactly one compact line, arrays included.
func jsonLine(w io.Writer, v any) error {
	raw, err := compactJSON(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(raw, '\n'))
	return err
}

// compactJSON encodes v on one line without HTML escaping.
func compactJSON(v any) ([]byte, error) {
	var enc bytes.Buffer
	e := json.NewEncoder(&enc)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(enc.Bytes()), nil
}

// YAML writes v as YAML to w. v is round-tripped through JSON first so field
// names and shapes match --json exactly (Go struct field names, json tags,
// and the same nil-slice-to-[] coercion as JSON), rather than diverging to
// yaml.v3's own default field-naming rules.
func YAML(w io.Writer, v any) error {
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Slice && rv.IsNil() {
		v = reflect.MakeSlice(rv.Type(), 0, 0).Interface()
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return err
	}
	node, err := yamlNode(generic)
	if err != nil {
		return err
	}
	// yaml.v3 re-stringifies write errors ("write error: "+err.Error()), dropping
	// the underlying syscall.EPIPE that clierr.IsIgnorableBrokenPipe relies on to
	// treat a closed pipe (`| head`) as a clean short read. Capture the real
	// error off the writer and return that instead, matching the JSON path.
	cw := &errCapturingWriter{w: w}
	enc := yaml.NewEncoder(cw)
	enc.SetIndent(2)
	defer func() { _ = enc.Close() }()
	if err := enc.Encode(node); err != nil {
		if cw.err != nil {
			return cw.err
		}
		return err
	}
	return nil
}

// errCapturingWriter remembers the first underlying write error so callers can
// inspect its (un-stringified) error chain.
type errCapturingWriter struct {
	w   io.Writer
	err error
}

func (e *errCapturingWriter) Write(p []byte) (int, error) {
	n, err := e.w.Write(p)
	if err != nil && e.err == nil {
		e.err = err
	}
	return n, err
}

func yamlNode(v any) (*yaml.Node, error) {
	switch value := v.(type) {
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(value)}, nil
	case string:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}, nil
	case json.Number:
		tag := "!!int"
		if strings.ContainsAny(value.String(), ".eE") {
			tag = "!!float"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value.String()}, nil
	case []any:
		node := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range value {
			child, err := yamlNode(item)
			if err != nil {
				return nil, err
			}
			node.Content = append(node.Content, child)
		}
		return node, nil
	case map[string]any:
		node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			child, err := yamlNode(value[key])
			if err != nil {
				return nil, err
			}
			node.Content = append(node.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
				child,
			)
		}
		return node, nil
	default:
		return nil, fmt.Errorf("convert JSON value %T to YAML", value)
	}
}

// Emit writes v as YAML when asYAML is set, otherwise as JSON. Commands that
// support --json also support the parallel --output yaml (or -o yaml) via
// this helper, so the two structured formats never need separate branches.
func Emit(w io.Writer, asYAML bool, v any) error {
	// --jq replaces the rendering entirely: the filter's results are the output,
	// in jq's own form, so it composes the same way whether the command would
	// otherwise have printed JSON or YAML.
	if JQ != "" {
		return applyJQ(w, v)
	}
	if asYAML {
		return YAML(w, v)
	}
	return JSON(w, v)
}

// trailingPad matches end-of-line padding spaces that may sit before any
// trailing ANSI SGR/reset sequences (lipgloss appends a reset at end-of-line).
// Replacing with the captured sequences drops the spaces but keeps the codes.
var trailingPad = regexp.MustCompile(" +((?:\x1b\\[[0-9;]*m)*)$")

// Table renders a simple, aligned table with a styled header. Columns are
// sized to their widest cell. It is intentionally dependency-light so it can be
// used from any command. In Plain mode it emits tab-separated, unstyled rows
// for grep/awk pipelines.
func Table(w io.Writer, headers []string, rows [][]string) error {
	if Plain {
		for _, row := range rows {
			fields := make([]string, len(row))
			for i, field := range row {
				fields[i] = PlainField(field)
			}
			if _, err := fmt.Fprintln(w, strings.Join(fields, "\t")); err != nil {
				return err
			}
		}
		return nil
	}
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = lipgloss.Width(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) {
				if cw := lipgloss.Width(cell); cw > widths[i] {
					widths[i] = cw
				}
			}
		}
	}

	cell := func(s string, i int) string {
		pad := widths[i] - lipgloss.Width(s)
		if pad < 0 {
			pad = 0
		}
		return s + strings.Repeat(" ", pad)
	}

	var buf strings.Builder

	// Header.
	var hb strings.Builder
	bold := lipgloss.NewStyle().Bold(true).Foreground(style.Primary)
	for i, h := range headers {
		if i > 0 {
			hb.WriteString("   ")
		}
		hb.WriteString(bold.Render(cell(h, i)))
	}
	fmt.Fprintln(&buf, hb.String())

	// Keep redirected output free of box-drawing. --plain remains the
	// headerless, tab-separated mode for machine pipelines.
	if Interactive {
		var rb strings.Builder
		for i := range headers {
			if i > 0 {
				rb.WriteString("   ")
			}
			rb.WriteString(style.Faint.Render(strings.Repeat("─", widths[i])))
		}
		fmt.Fprintln(&buf, rb.String())
	}

	// Rows.
	for _, row := range rows {
		var b strings.Builder
		for i := range headers {
			val := ""
			if i < len(row) {
				val = row[i]
			}
			if i > 0 {
				b.WriteString("   ")
			}
			b.WriteString(cell(val, i))
		}
		fmt.Fprintln(&buf, b.String())
	}

	if style.Active.Name == "mono" || !Interactive {
		// No right border to align to here, so the last column's fill is just
		// trailing whitespace — strip it per line to keep redirected output
		// clean. Styled lines (e.g. the header) end with a lipgloss reset, so
		// the padding sits before the escape sequence and a plain TrimRight
		// would miss it; trailingPad removes the spaces but keeps the reset.
		lines := strings.Split(buf.String(), "\n")
		for i, ln := range lines {
			lines[i] = trailingPad.ReplaceAllString(ln, "${1}")
		}
		_, err := io.WriteString(w, strings.Join(lines, "\n"))
		return err
	}

	_, err := fmt.Fprintln(w, lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(style.Faintc).
		Padding(0, 1).
		Render(strings.TrimRight(buf.String(), "\n")))
	return err
}

// KeyValues renders an aligned key/value block (used for "get" style output).
func KeyValues(w io.Writer, pairs [][2]string) error {
	if Plain {
		for _, p := range pairs {
			if _, err := fmt.Fprintf(w, "%s\t%s\n", PlainField(p[0]), PlainField(p[1])); err != nil {
				return err
			}
		}
		return nil
	}
	width := 0
	for _, p := range pairs {
		if lipgloss.Width(p[0]) > width {
			width = lipgloss.Width(p[0])
		}
	}
	for _, p := range pairs {
		pad := strings.Repeat(" ", width-lipgloss.Width(p[0]))
		if _, err := fmt.Fprintf(w, "%s%s  %s\n",
			style.Key.Render(SanitizeField(p[0])), pad, style.Value.Render(SanitizeField(p[1]))); err != nil {
			return err
		}
	}
	return nil
}

// PlainField makes one value safe to embed in a tab-separated, newline-delimited
// plain-output record without changing structured JSON or YAML data.
func PlainField(s string) string {
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return style.StripTerminal(s)
}

// HumanBlankLine preserves a visual separator in human output without
// introducing an empty record in --plain output.
func HumanBlankLine(w io.Writer) error {
	if Plain {
		return nil
	}
	_, err := fmt.Fprintln(w)
	return err
}

// Successf prints a success line with a green dot (suppressed in Quiet/Plain).
func Successf(w io.Writer, format string, a ...any) {
	if Quiet || Plain || Terse {
		return
	}
	dot := lipgloss.NewStyle().Foreground(style.Green).Render(style.IconDot)
	_, _ = fmt.Fprintf(w, "%s %s\n", dot, sanitizeStyled(fmt.Sprintf(format, a...)))
}

// Infof prints a muted informational line with a primary-colored dot
// (suppressed in Quiet/Plain).
func Infof(w io.Writer, format string, a ...any) {
	if Quiet || Plain || Terse {
		return
	}
	dot := lipgloss.NewStyle().Foreground(style.Primary).Render(style.IconDot)
	_, _ = fmt.Fprintf(w, "%s %s\n", dot, sanitizeStyled(fmt.Sprintf(format, a...)))
}

// Warnf prints a warning line with an amber dot (suppressed in Quiet/Plain).
func Warnf(w io.Writer, format string, a ...any) {
	if Quiet || Plain {
		return
	}
	dot := lipgloss.NewStyle().Foreground(style.Amber).Render(style.IconDot)
	_, _ = fmt.Fprintf(w, "%s %s\n", dot, sanitizeStyled(apilog.RedactText(fmt.Sprintf(format, a...))))
}

// Notef prints a neutral, faint note line with a faint dot (suppressed in
// Quiet/Plain).
func Notef(w io.Writer, format string, a ...any) {
	if Quiet || Plain || Terse {
		return
	}
	dot := lipgloss.NewStyle().Foreground(style.Faintc).Render(style.IconDot)
	_, _ = fmt.Fprintf(w, "%s %s\n", dot, style.Faint.Render(sanitizeStyled(fmt.Sprintf(format, a...))))
}

// Progressf prints transient progress only for an interactive human session,
// keeping redirected and machine-readable command output quiet.
func Progressf(w io.Writer, format string, a ...any) {
	if Quiet || Plain || Terse || !Interactive {
		return
	}
	Infof(w, format, a...)
}

// Errorf prints an error line with a red dot, with the secrets of any address
// it quotes hidden, as Warnf and Hintf do. Unlike Successf/Infof it is
// never suppressed by Quiet — errors must always reach the user.
func Errorf(w io.Writer, format string, a ...any) {
	dot := lipgloss.NewStyle().Foreground(style.Red).Render(style.IconDot)
	_, _ = fmt.Fprintf(w, "%s %s\n", dot, sanitizeText(apilog.RedactText(fmt.Sprintf(format, a...))))
}

// Hintf writes a faint, indented follow-up line (e.g. a "try this next" hint
// after an error). Rendered on stderr by callers; not suppressed by --quiet so
// remediation guidance always shows.
func Hintf(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, "  %s\n", style.Faint.Render(sanitizeText(apilog.RedactText(fmt.Sprintf(format, a...)))))
}

// Title prints a bold violet title line.
func Title(w io.Writer, s string) {
	_, _ = fmt.Fprintln(w, style.Title.Render(SanitizeField(s)))
}

// SanitizeField removes terminal control characters from untrusted values
// before they are embedded in human-readable output. Structured output must
// keep the original data, so callers apply this only at terminal render sites.
func SanitizeField(s string) string {
	return style.SanitizeValue(s)
}

func sanitizeText(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = style.SanitizeTerminal(lines[i])
	}
	return strings.Join(lines, "\n")
}

// sanitizeStyled is sanitizeText for lines the CLI composes and styles itself.
// It keeps colour/weight sequences (the caller wraps values in
// style.Bold.Render on purpose) while still removing anything that can act on
// the terminal, plus control characters and bidi overrides.
func sanitizeStyled(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = style.SanitizeTerminalKeepSGR(lines[i])
	}
	return strings.Join(lines, "\n")
}
