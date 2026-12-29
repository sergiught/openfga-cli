package configcmd

import (
	"cmp"
	"errors"
	"fmt"
	"image/color"
	"net/http"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/logo"
	"github.com/sergiught/openfga-cli/internal/ui/picker"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// --- view ---

// stepInfo is the header copy for each phase of the tour.
type stepInfo struct {
	phase    int // 0-based index into tourPhases, -1 for the welcome screen
	title    string
	subtitle string
}

var tourPhases = []string{"Connect", "Sign-in", "Test", "Store", "Model", "Review"}

func (m *wizardModel) info() stepInfo {
	switch m.step {
	case stepWelcome:
		if m.asking {
			return stepInfo{-1, "Welcome", "Leave without saving?"}
		}
		return stepInfo{-1, "Welcome", "Let's connect the CLI to an OpenFGA server."}
	case stepConnection:
		return stepInfo{0, "Server", "Where does your OpenFGA API live?"}
	case stepAuthMethod:
		return stepInfo{1, "Sign-in", "How should the CLI authenticate?"}
	case stepAuthDetails:
		return stepInfo{1, "Sign-in", authTitle(m.method)}
	case stepProbe:
		return stepInfo{2, "Connection test", testSubtitle[m.testResult()]}
	case stepStore:
		if m.connErr == nil && len(m.stores) == 0 {
			return stepInfo{3, "Store", "You can go on without one."}
		}
		return stepInfo{3, "Store", "Pick the store to work in."}
	case stepModel:
		return stepInfo{4, "Model", "Pick an authorization model."}
	case stepReview:
		if m.asking {
			return stepInfo{5, "Review", "Leave without saving?"}
		}
		if m.saveErr != nil {
			return stepInfo{5, "Review", "Your answers are kept."}
		}
		// A profile opens here, so this line says the rows can be changed.
		if m.seed.existing {
			return stepInfo{5, "Review", "Choose a row to change it, or save."}
		}
		return stepInfo{5, "Review", "Save this profile?"}
	}
	return stepInfo{}
}

// testSubtitle is the Connection test's second line.
var testSubtitle = map[testResult]string{
	testNotRun:   "Checking we can reach the server.",
	testPassed:   "The server answered.",
	testNoAnswer: "The server did not answer.",
	testRefused:  "The sign-in was refused.",
	testNoSignIn: "The server asks you to sign in.",
	testFailed:   "The connection test failed.",
}

func authTitle(method string) string {
	switch method {
	case config.AuthAPIToken:
		return "Enter your API token."
	case config.AuthClientCredentials:
		return "Enter your OAuth2 client credentials."
	case config.AuthPrivateKeyJWT:
		return "Enter your private-key JWT details."
	}
	return ""
}

func (m *wizardModel) View() tea.View {
	v := tea.NewView(style.PaintScreen(m.viewString(), m.width, m.height))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	v.BackgroundColor = style.ViewBackground()
	// Text without a colour of its own must show on that background.
	if v.BackgroundColor != nil {
		v.ForegroundColor = style.Fg
	}
	return v
}

// viewString draws the screen and keeps the map of what can be pressed on it.
func (m *wizardModel) viewString() string {
	m.hits = hit.Map{}
	if m.width < 44 || m.height < 16 {
		msg := "Terminal too small. It needs 44x16."
		// Wrapped on word boundaries, so a narrow terminal still reads the size.
		return lipgloss.Place(max(m.width, 1), max(m.height, 1),
			lipgloss.Center, lipgloss.Center,
			style.Faint.Render(ansi.Wrap(msg, max(m.width, 1), "")))
	}

	info := m.info()
	cw := m.contentWidth()
	inner := cw - 2 // the card's interior, without border and padding

	titleLine := lipgloss.NewStyle().Bold(true).Render(style.Gradient(info.title))
	if m.seed.profile != "" {
		titleLine += "  " + style.Faint.Render("profile: "+m.seed.profile)
	}
	titleLine = ansi.Truncate(titleLine, inner, "…")
	if rest := inner - 1 - ansi.StringWidth(titleLine); rest > 0 {
		titleLine += " " + widget.BrandFiller(rest)
	}
	sub := style.Subtitle.Render(ansi.Wrap(info.subtitle, inner, ""))
	// The model list has no count row, so its filter takes the subtitle's, or
	// the title's where there is no subtitle.
	lastTitle := titleLine
	if m.step == stepModel && m.filtered() {
		sub = m.filterLine(inner)
		lastTitle = sub
	}
	head := titleLine + "\n" + sub
	warned := m.warnedLines(inner)

	name := style.Gradient("ofga")
	mark := lipgloss.JoinHorizontal(lipgloss.Center, strings.Join(logo.Mark(1), "\n"), "   ",
		name+"\n"+style.Faint.Render("set up the CLI"))
	// Header forms, richest first: the logo beside the name, the name on one
	// line, or neither. The card's size and top row depend on the terminal's size
	// alone, so nothing moves from one step to the next. A card taller than
	// planned grows downwards, and its body is windowed at the bottom edge.
	top, lead, room := m.frame(inner, mark, name)
	bs := m.buttons()
	row := widget.ButtonRow(bs, inner-2, 2)
	// Closer together before they wrap, which would move them up a row.
	if lipgloss.Height(row) > 1 {
		if tighter := widget.ButtonRow(bs, inner-2, 1); lipgloss.Height(tighter) == 1 {
			row = tighter
		}
	}
	buttons := lipgloss.NewStyle().Width(inner - 2).Align(lipgloss.Right).Render(row)
	room -= lipgloss.Height(buttons) - 1 // buttons that wrap take rows from the body
	var header string
	var rows int
	// The buttons stay where the tallest step puts them, so a shorter one is
	// padded out to it and a longer list is windowed to it.
	tall := room
	if lead != "" {
		title := lipgloss.Height(ansi.Wrap(authTitle(config.AuthClientCredentials), inner, ""))
		tall = min(strings.Count(lead, "\n")+2+title+tallest, room)
		if m.height >= logoRows {
			tall = min(tall, room-1) // the blank row under the buttons
		}
		// The logo welcomes. After that the name alone leaves its rows to the body.
		if m.step != stepWelcome {
			lead = name + "\n\n"
		}
		header = lead + head + "\n\n"
		rows = tall - strings.Count(header, "\n")
	} else {
		// With no name to keep in place, a tight card also gives up the blank
		// row, then the title: the subtitle repeats what the body says.
		natural := lipgloss.Height(m.stepBody(inner, 0)) + len(warned)
		for _, header = range []string{head + "\n\n", head + "\n", lastTitle + "\n"} {
			rows = room - strings.Count(header, "\n")
			if natural <= rows {
				break
			}
		}
	}
	body := m.warnedBody(inner, rows, warned)
	body += strings.Repeat("\n", max(rows-lipgloss.Height(body), 0))

	// The buttons take the row of the card's bottom padding, with a blank row
	// below and then one above when the card has them to spare.
	gap, end := "\n", ""
	switch spare := room - tall; {
	case spare > 1:
		gap, end = "\n\n", "\n"
	case spare == 1:
		end = "\n"
	}
	// Six columns of border and padding make the card cw + 4 wide.
	card := shell.Card(style.Blend(style.Primary, style.BgPanel, 0.25), inner+6, 2, "\n"+header+body+gap+buttons+end)

	block := strings.Repeat("\n", top) + hit.Area("panel", card) + "\n" + m.footer(info)
	out, hits := hit.Scan(lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Top, block),
		m.hover, style.HoverPaint)
	m.hits = hits
	return out
}

// buttons is the row at the foot of the card. Each sends the key it shows.
func (m *wizardModel) buttons() []widget.Button {
	if m.asking {
		return []widget.Button{
			{Label: "Stay", Key: "n", Focused: !m.leave},
			{Label: "Leave", Key: "y", Main: true, Focused: m.leave},
		}
	}
	if m.saveErr != nil {
		return m.refusalButtons()
	}
	back := widget.Button{Label: "Back", Key: "esc"}
	next := widget.Button{Label: "Next", Key: "enter", Main: true}
	if m.filtered() {
		back.Label = "Clear"
	}
	switch m.step {
	case stepWelcome:
		back.Label, next.Label = "Cancel", "Begin"
		return []widget.Button{next, back} // the main button comes before Cancel
	case stepProbe:
		next.Disabled = !m.probed
		if m.probed && m.connErr != nil {
			// Enter presses the button with the focus, so Next has its own ID.
			next.ID, next.Main, next.Focused = "do:next", m.onward, m.onward
			retry := widget.Button{Label: "Retry", Key: "r", Main: !m.onward, Focused: !m.onward}
			return []widget.Button{back, retry, next}
		}
	case stepStore, stepModel:
		if m.filtered() && m.typing {
			if _, n := m.matching(); n == 0 {
				next.Label = "Done"
			}
		}
		next.Disabled = m.step == stepModel && m.modelLoading
	case stepReview:
		// No row saves: the cursor rests on the button itself.
		save := widget.Button{ID: "do:save", Label: "Save", Main: true, Focused: m.row == rowSave}
		if m.seed.overwrite && !m.sameServer() {
			save.Label = "Overwrite"
		}
		if m.seed.existing {
			back.Label = "Cancel"
			return []widget.Button{save, back}
		}
		return []widget.Button{back, save}
	}
	// On a form of several fields enter only walks them, so Next submits it.
	if f := m.activeForm(); f != nil {
		if _, of := f.Position(); of > 1 {
			next.ID, next.Key = "key:ctrl+s", ""
		}
	}
	return []widget.Button{back, next}
}

// logoRows is the terminal height from which the first step shows the logo.
const logoRows = 30

// tallest is the rows of the tallest step's body, the OAuth form.
var tallest = lipgloss.Height(buildAuthForm(config.AuthClientCredentials, "").View())

// frame places the card: the rows above it, what the header holds above the
// title ("" when there is no room for the name), and the rows left for the
// header and body. It plans for the tallest step, the OAuth form; from
// logoRows up it plans for the logo, which only the first step draws.
func (m *wizardModel) frame(inner int, mark, name string) (top int, lead string, room int) {
	// Rows around them: card border and padding (4) and the footer (1).
	const chrome = 5
	// Its title, subtitle and the blank row under them.
	head := 2 + lipgloss.Height(ansi.Wrap(authTitle(config.AuthClientCredentials), inner, ""))
	switch {
	case m.height >= logoRows && lipgloss.Width(mark) <= inner:
		lead = mark + "\n\n"
	case lipgloss.Width(name) <= inner && strings.Count(name+"\n\n", "\n")+head+tallest+chrome <= m.height:
		lead = name + "\n\n"
	}
	if lead != "" {
		// The header's rows are what stays still.
		top = max((m.height-strings.Count(lead, "\n")-head-tallest-chrome)/2, 0)
	}
	return top, lead, m.height - top - chrome
}

// unbounded is the row budget that never windows a body.
const unbounded = 1 << 20

// stepBody renders the interactive content for the current step in at most
// rows rows (0 means as many as it needs).
func (m *wizardModel) stepBody(cw, rows int) string {
	if rows <= 0 {
		rows = unbounded
	}
	if m.asking {
		lost := "Your changes to this profile are discarded."
		if !m.seed.existing {
			lost = "Your answers are discarded."
		}
		return clampRows(lipgloss.NewStyle().Foreground(style.Muted).Width(cw).Render(lost), rows)
	}
	switch m.step {
	case stepWelcome:
		const intro = "This quick tour sets up a connection profile: the server address, how " +
			"to authenticate, and an optional default store and model."
		const outro = "Answers are saved to your CLI config. Secrets go to the OS keyring where available."
		paras := lipgloss.NewStyle().Foreground(style.Muted).Width(cw)
		body := paras.Render(intro + "\n\n" + outro)
		if lipgloss.Height(body) > rows {
			body = paras.Render(intro + "\n" + outro) // a tight card drops the blank row between them
		}
		if m.seed.overwrite {
			text := "⚠ Profile \"" + m.seed.profile + "\" already exists — finishing will overwrite it."
			warn := lipgloss.NewStyle().Foreground(style.Amber).Width(cw).Render(text)
			return clampRows(warn+"\n\n"+body, rows)
		}
		return clampRows(body, rows)
	case stepConnection:
		return m.formView(m.connForm, rows)
	case stepAuthMethod:
		return m.listView(m.authPick, cw, rows)
	case stepAuthDetails:
		return m.formView(m.authForm, rows)
	case stepProbe:
		return clampRows(m.probeBody(cw, rows), rows)
	case stepStore:
		return m.storeBody(cw, rows)
	case stepModel:
		return m.modelBody(cw, rows)
	case stepReview:
		if m.saveErr != nil {
			return m.refusalBody(cw, rows)
		}
		return clampRows(m.reviewBody(cw), rows)
	}
	return ""
}

// formView windows f into rows rows.
func (m *wizardModel) formView(f *field.Form, rows int) string {
	f.SetHeight(rows)
	return f.View()
}

// clampRows keeps the first rows rows of s.
func clampRows(s string, rows int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= rows {
		return s
	}
	return strings.Join(lines[:max(rows, 1)], "\n")
}

// reasonOf is what went wrong, without the "METHOD URL:" a refusal starts with:
// the URL can hold a password. Other errors quote addresses too, so whatever
// is left is redacted.
func reasonOf(err error) string {
	var refusal *openfga.ErrorResponse
	if errors.As(err, &refusal) {
		code := refusal.StatusCode()
		return apilog.RedactText(fmt.Sprintf("%d %s", code, cmp.Or(refusal.Message, refusal.Code, http.StatusText(code))))
	}
	return apilog.RedactText(err.Error())
}

func (m *wizardModel) probeBody(cw, rows int) string {
	host := cli.RedactedURL(m.values.apiURL)
	if !m.probed {
		return m.spin.View() + " " + style.Value.Render(ansi.Truncate("Connecting to "+host+" …", max(cw-ansi.StringWidth(m.spin.View())-1, 1), "…"))
	}
	if m.connErr != nil {
		return failedProbe(m.connErr, cmp.Or(m.envMethod, m.values.auth.Method), max(cw, 1), rows)
	}
	n := len(m.stores)
	msg := fmt.Sprintf("✓ Connected · %d store%s found", n, plural(n))
	if m.capped {
		msg = fmt.Sprintf("✓ Connected · showing first %d stores", n)
	}
	return style.Success.Render(ansi.Truncate(msg, max(cw, 1), "…"))
}

// failedProbe is the test's failure: its cause, the raw reason and that setup
// can go on. A tight card cuts the reason, then the sentence, then the blank row.
func failedProbe(err error, method string, cw, rows int) string {
	name, sentence := causeOf(err, method)
	if sentence == testSubtitle[testNoAnswer] || sentence == testSubtitle[testNoSignIn] {
		sentence = "" // the step's second line says it
	}
	head := []string{style.Failure.Render(ansi.Truncate("✗ "+name, cw, "…"))}
	warn := strings.Split(style.Warn.Render(ansi.Wrap("That's OK — you can finish setup and fix the connection later.", cw, "")), "\n")
	why := reasonOf(err)
	if sentence != "" {
		said := strings.Split(style.Value.Render(ansi.Wrap(sentence, cw, "")), "\n")
		if len(head)+len(said)+len(warn) <= rows {
			head = append(head, said...)
			// The sentence has said it already.
			if errors.Is(err, client.ErrNotOpenFGA) {
				why = ""
			}
		}
	}
	var reason []string
	if why != "" {
		reason = strings.Split(ansi.Wrap(why, cw, ""), "\n")
	}
	room := max(rows-len(head)-len(warn)-1, 0)
	if room < len(reason) {
		reason = reason[:room]
		if room > 0 {
			reason[room-1] = ansi.Truncate(style.SanitizeTerminal(reason[room-1])+" …", cw, "…")
		}
	}
	for i, l := range reason {
		reason[i] = lipgloss.NewStyle().Foreground(style.Muted).Render(style.SanitizeTerminal(l))
	}
	out := append(head, reason...)
	if len(out)+1+len(warn) <= rows {
		out = append(out, "")
	}
	return clampRows(strings.Join(append(out, warn...), "\n"), rows)
}

func (m *wizardModel) storeBody(cw, rows int) string {
	if m.storeManual {
		body := m.formView(m.storeForm, rows)
		if m.connErr != nil {
			warn := style.Warn.Render(ansi.Truncate("Not connected — enter a store ID or leave blank.", cw, "…"))
			// The note is only worth the rows the form leaves; the form is
			// windowed to what is left after it.
			if rows >= 4 {
				body = warn + "\n\n" + m.formView(m.storeForm, rows-2)
			}
		}
		return body
	}
	head := lipgloss.NewStyle().Foreground(style.Faintc).Render(
		fmt.Sprintf("%d store%s available", len(m.stores), plural(len(m.stores))))
	switch {
	case len(m.stores) == 0:
		head = lipgloss.NewStyle().Foreground(style.Muted).Render("This server has no stores yet.")
	case m.filtered():
		head = m.filterLine(cw)
	}
	if rows < unbounded && rows >= 4 {
		return head + "\n\n" + m.listView(m.storePick, cw, rows-2)
	}
	return m.listView(m.storePick, cw, rows)
}

func (m *wizardModel) modelBody(cw, rows int) string {
	if m.modelLoading {
		return m.spin.View() + " " + style.Value.Render("Loading models …")
	}
	if m.modelManual {
		if m.modelErr != nil && rows >= 4 {
			warn := style.Warn.Render(ansi.Truncate("Couldn't list models — enter an ID or leave blank.", cw, "…"))
			return warn + "\n\n" + m.formView(m.modelForm, rows-2)
		}
		return m.formView(m.modelForm, rows)
	}
	if len(m.models) == 0 && rows >= 4 {
		note := lipgloss.NewStyle().Foreground(style.Muted).Render("This store has no models yet.")
		if m.modelErr != nil {
			note = style.Warn.Render(ansi.Truncate("Couldn't list models: "+style.SanitizeTerminal(reasonOf(m.modelErr)), cw, "…"))
		}
		return note + "\n\n" + m.listView(m.modelPick, cw, rows-2)
	}
	return m.listView(m.modelPick, cw, rows)
}

func (m *wizardModel) reviewBody(cw int) string {
	rows := [][2]string{
		{"API URL", cli.RedactedURL(m.values.apiURL)},
		{"Sign-in", authSummary(m.values.auth)},
		{"Store", m.storeLabel()},
		{"Model", modelSummary(m.values.modelID)},
	}
	// The last place to catch a mistyped address.
	unreached := ""
	if m.testResult() == testNoAnswer {
		unreached = "  not reached"
	}
	// line draws one row of the list, with the picker's cursor on the chosen one.
	line := func(row int, label, value string) string {
		mark, key := "  ", lipgloss.NewStyle().Foreground(style.Muted).Width(10)
		if row == m.row {
			mark = lipgloss.NewStyle().Foreground(style.Primary).Render(icons.Bar() + " ")
			key = key.Bold(true).Foreground(style.Fg)
		}
		s := mark + key.UnsetWidth().Render(label)
		if value != "" {
			note := ""
			if row == rowURL {
				note = unreached
			}
			s = mark + key.Render(label) + "  " + style.Value.Render(picker.Clamp(value, cw-14-len(note))) +
				style.Warn.Render(note)
		}
		if row < 0 {
			return s
		}
		var tint color.Color // none but on the chosen row
		if row == m.row {
			tint = style.SelectionTint(true)
		}
		return hit.Mark("row:review:"+strconv.Itoa(row), style.ReadableRows(s, cw, tint))
	}
	var b strings.Builder
	for i, r := range rows {
		// Values come from the config file and the server.
		b.WriteString(line(i, r[0], style.SanitizeTerminal(r[1])) + "\n")
	}
	// Headers are kept or dropped with the server; there is no step to open.
	if n := len(m.seed.headers); n > 0 && m.sameServer() {
		b.WriteString(line(-1, "Headers", fmt.Sprintf("%d kept", n)) + "\n")
	}
	if m.seed.overwrite {
		text := "⚠ This replaces the existing \"" + m.seed.profile + "\" profile."
		switch {
		case m.sameServer():
			text = "⚠ This updates the existing \"" + m.seed.profile + "\" profile."
		case m.seed.existing:
			text = "⚠ New API URL: nothing is carried over from the old \"" + m.seed.profile + "\" profile."
		}
		b.WriteString("\n" + lipgloss.NewStyle().Foreground(style.Amber).Width(cw).Render(text))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// fitHints is a list's key hints. On a narrow card the move hint goes, so that
// the footer does not cut esc off the end.
func (m *wizardModel) fitHints(move string, rest ...string) []string {
	all := append([]string{move}, rest...)
	if lipgloss.Width(strings.Join(all, " ")) > m.contentWidth()+2 {
		return rest
	}
	return all
}

// footer lays out the progress dots and the key hints in the card's width.
// When they do not fit it drops the "n of 6" text, then the dots, then the
// trailing key hints (after tightening the spacing), and cuts the last hint
// with an ellipsis only as a last resort.
func (m *wizardModel) footer(info stepInfo) string {
	avail := m.contentWidth() + 2
	hints := m.keys()
	for i, h := range hints {
		hints[i] = pressable(h)
	}
	// With nothing before them the keys start where the card's text does.
	if info.phase >= 0 && m.dots(info.phase, true) == "" {
		// Padded as wide as the other footers, or it would be centred.
		keys := strings.Join(hints, "   ")
		if gap := avail - 1 - lipgloss.Width(keys); gap >= 0 {
			return "   " + keys + strings.Repeat(" ", gap)
		}
	}
	for _, dots := range []string{m.dots(info.phase, true), m.dots(info.phase, false), ""} {
		for n := len(hints); n >= 1; n-- {
			if n < len(hints) && dots != "" {
				continue // shorten the hints only once the dots are gone
			}
			// The dots start where the card's text does, inside its border and padding.
			indent := 2
			if dots != "" {
				indent = 3
			}
			// A single space between hints is the last squeeze before one goes.
			seps := []string{"   ", "  ", " "}
			if dots != "" {
				seps = seps[:2]
			}
			for _, sep := range seps {
				keys := strings.Join(hints[:n], sep)
				gap := avail + 2 - indent - lipgloss.Width(dots) - lipgloss.Width(keys)
				if gap >= 2 || (dots == "" && gap >= 0) {
					return strings.Repeat(" ", indent) + dots + strings.Repeat(" ", gap) + keys
				}
			}
		}
	}
	return "  " + ansi.Truncate(hints[0], avail, "…")
}

// pressable marks a footer hint that stands for one key.
func pressable(hint string) string {
	shown, _, _ := strings.Cut(ansi.Strip(hint), " ")
	for key := range pressKeys {
		if shown == widget.KeyName(key) {
			return hit.Mark("key:"+key, hint)
		}
	}
	return hint
}

func (m *wizardModel) dots(active int, label bool) string {
	if active < 0 {
		return ""
	}
	// An existing profile does not walk the phases, so dots would show some as
	// done that never ran.
	if m.seed.existing {
		if m.step == stepReview {
			return "" // the heading already says it
		}
		return lipgloss.NewStyle().Foreground(style.Faintc).Render(tourPhases[active])
	}
	var parts []string
	on, off := icons.ASCII("●"), icons.ASCII("○")
	for i := range tourPhases {
		switch {
		case i == active:
			parts = append(parts, lipgloss.NewStyle().Foreground(style.Primary).Render(on))
		case i < active:
			parts = append(parts, lipgloss.NewStyle().Foreground(style.Muted).Render(on))
		default:
			parts = append(parts, lipgloss.NewStyle().Foreground(style.Faintc).Render(off))
		}
	}
	dots := strings.Join(parts, " ")
	if !label {
		return dots
	}
	return dots + lipgloss.NewStyle().Foreground(style.Faintc).Render(
		fmt.Sprintf(" %d of %d", active+1, len(tourPhases)))
}

// keys is the step's key hints, primary one first.
func (m *wizardModel) keys() []string {
	// hint colours a key and its label as the other programs' footers do.
	hint := func(key, label string) string {
		return lipgloss.NewStyle().Foreground(style.Primary).Render(icons.ASCII(key)) + " " +
			lipgloss.NewStyle().Foreground(style.Muted).Render(label)
	}
	if m.asking {
		return []string{hint("y", "leave"), hint("n", "stay")}
	}
	if m.saveErr != nil {
		return m.refusalKeys(hint)
	}
	switch m.step {
	case stepWelcome:
		return []string{hint("↵", "begin"), hint("esc", "cancel")}
	case stepAuthMethod, stepStore, stepModel:
		if (m.step == stepStore && m.storeManual) || (m.step == stepModel && m.modelManual) {
			return []string{hint("↵", "next"), hint("esc", "back")}
		}
		if m.step == stepModel && m.modelLoading {
			return []string{hint("esc", "back")}
		}
		move, pick, back := hint("↑↓", "move"), hint("↵", "select"), hint("esc", "back")
		if m.list() == nil {
			return []string{move, pick, back}
		}
		filter, clearIt := hint("/", "filter"), hint("esc", "clear")
		if m.typing {
			if _, n := m.matching(); n == 0 {
				return []string{hint("↵", "done"), clearIt}
			}
			return m.fitHints(move, pick, clearIt)
		}
		if m.query != "" {
			return m.fitHints(move, pick, clearIt, filter)
		}
		return m.fitHints(move, pick, filter, back)
	case stepProbe:
		if !m.probed {
			return []string{hint("esc", "back")}
		}
		if m.connErr != nil {
			enter, tab := "retry", "next"
			if m.onward {
				enter, tab = "continue", "retry"
			}
			return []string{hint("↵", enter), hint("tab", tab), hint("esc", "back")}
		}
		return []string{hint("↵", "continue"), hint("esc", "back")}
	case stepReview:
		enter, esc := "edit", "back"
		if m.row == rowSave {
			enter = "save"
			if m.seed.overwrite && !m.sameServer() {
				enter = "overwrite"
			}
		}
		if m.seed.existing {
			esc = "cancel"
		}
		// The arrows go through the rows and on to Save, never between the two
		// buttons: esc is the other one.
		return []string{hint("↵", enter), hint("↑↓", "rows"), hint("esc", esc)}
	default:
		if f := m.activeForm(); f != nil {
			if _, of := f.Position(); of > 1 {
				return []string{hint("tab", "next"), hint("↵", "continue"), hint("esc", "back")}
			}
		}
		return []string{hint("↵", "next"), hint("esc", "back")}
	}
}

// --- small helpers ---

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// storeLabel renders the chosen store for review, adding its name when the ID
// came from the fetched list.
func (m *wizardModel) storeLabel() string {
	if m.values.storeID == "" {
		return "—"
	}
	for _, s := range m.stores {
		if s.ID == m.values.storeID && s.Name != "" {
			return style.SanitizeTerminal(s.Name + " · " + s.ID)
		}
	}
	return m.values.storeID
}

func authSummary(a config.Auth) string {
	switch a.Method {
	case config.AuthAPIToken:
		return "API token"
	case config.AuthClientCredentials:
		return "OAuth2 client credentials"
	case config.AuthPrivateKeyJWT:
		return "Private-key JWT"
	default:
		return "None"
	}
}

func modelSummary(id string) string {
	if id == "" {
		return "latest"
	}
	return id
}

// warnedLines is what goes under a step's body: that the environment's sign-in
// is used instead of None, then the client's warnings, each starting on its own
// row.
func (m *wizardModel) warnedLines(width int) []string {
	if m.step < stepProbe {
		return nil
	}
	var notes, out []string
	if m.envMethod != "" {
		notes = []string{"your environment holds a sign-in, and commands use it instead of None."}
	}
	for _, w := range slices.Concat(notes, m.startWarnings, m.warnings) {
		w = strings.ToUpper(w[:1]) + w[1:]
		out = append(out, strings.Split(ansi.Wrap(style.SanitizeTerminal(w), max(width, 1), ""), "\n")...)
	}
	return out
}

// warnedBody is the step's body over the warnings, in at most rows rows. Where
// both do not fit, the warnings are cut before they take the body's half.
func (m *wizardModel) warnedBody(cw, rows int, warned []string) string {
	keep := min(lipgloss.Height(m.stepBody(cw, 0)), (rows+1)/2)
	if room := max(rows-keep, 0); len(warned) > room {
		warned = warned[:room]
		if room > 0 {
			warned[room-1] = ansi.Truncate(warned[room-1]+" …", cw, "…")
		}
	}
	body := m.stepBody(cw, max(rows-len(warned), 1))
	for _, l := range warned {
		body += "\n" + style.Warn.Render(l)
	}
	return body
}
