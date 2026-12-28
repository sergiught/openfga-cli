package configcmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/picker"
)

// Probe caps: the wizard fetches at most this many stores/models to fill its
// pickers. Setup only needs enough to pick one; large deployments still work
// (a "more exist" note is shown) without paging the whole account.
const (
	storeProbeCap = 100
	modelProbeCap = 50
)

// issuerURLExample is the placeholder of the Token URL fields.
const issuerURLExample = "https://issuer/oauth/token"

// Sentinel picker values that select an action rather than a concrete ID.
// Empty string is used directly for "no store" / "always latest model".
const (
	valManual = "\x00manual"
	valNone   = ""
)

// step is one screen of the guided tour.
type step int

const (
	stepWelcome    step = iota
	stepConnection      // API URL
	stepAuthMethod      // pick none/api_token/client_credentials/private_key_jwt
	stepAuthDetails
	stepProbe // live connection test + store fetch
	stepStore // pick or type a store
	stepModel // pick or type a model
	stepReview
)

// The rows of the Review list, in the order they are drawn.
const (
	rowURL = iota
	rowSignIn
	rowStore
	rowModel
	rowSave
	rowCount
)

// wizardValues is what the tour collects and hands back to init.
type wizardValues struct {
	apiURL  string
	auth    config.Auth
	storeID string
	modelID string
	// withheld is the typed secret left out of the file, "" when there is none;
	// stored says the profile still points at the one the keyring holds.
	withheld string
	stored   bool
}

// wizardSeed pre-fills the tour from CLI flags, the resolved profile name and
// what an existing profile holds.
type wizardSeed struct {
	profile   string // display only; the CLI arg owns the profile name
	overwrite bool   // the profile already exists on disk; warn before saving
	apiURL    string // --api-url
	storeID   string // --store-id
	modelID   string // --model-id
	// extraHeaders are the --header flags: sent by the probe, never saved.
	extraHeaders []string

	// The rest is what the existing profile holds. It is tied to its server,
	// so it counts only while the API URL is still keptURL.
	existing  bool // the profile came from a config file
	keptURL   string
	keptStore string
	keptModel string
	headers   []string
	auth      config.Auth // as stored: a secret may be a keyring marker
	// live is auth with its secrets read, for the probe and never for saving;
	// liveErr says why they could not be read.
	live    config.Auth
	liveErr error
	// passed is the token or secret given for this run in place of a stored one.
	passed config.Overrides
	// resolve reads live, passed and liveErr anew.
	resolve func() (config.Auth, config.Overrides, error)
	// env is the sign-in the environment brings of its own.
	env config.Auth
}

// prober performs the wizard's live probes against a candidate connection.
// The real implementation builds an openfga client; tests supply a fake.
type prober interface {
	stores(ctx context.Context) ([]openfga.Store, error)
	models(ctx context.Context, storeID string) ([]openfga.AuthorizationModel, error)
}

// --- async messages ---

type storesMsg struct {
	attempt int // request it answers, to drop a stale response
	stores  []openfga.Store
	capped  bool
	err     error
}

type modelsMsg struct {
	attempt int // request it answers, to drop a stale response
	models  []openfga.AuthorizationModel
	err     error
}

// detour is the trip a Review row starts. It holds what Review showed, so esc
// on the trip's first step puts it back.
type detour struct {
	first      step // the step the row asked for
	values     wizardValues
	method     string
	authCursor int
	stores     []openfga.Store
	capped     bool
	probed     bool
	connErr    error
	envMethod  string
	warnings   []string
	// The sign-in step as it was: its form and the URL its cursor was set for.
	authForm    *field.Form
	authFormFor string
	authPickURL string
}

// wizardModel drives the guided `ofga init` tour.
type wizardModel struct {
	ctx     context.Context
	timeout time.Duration
	seed    wizardSeed

	// newProber builds a prober for a candidate connection; swapped in tests.
	newProber func(apiURL string, auth config.Auth, headers []string, timeout time.Duration) prober

	step          step
	width, height int
	values        wizardValues

	// The filter over the store or model list: typing while it takes text.
	typing bool
	query  string
	items  []picker.Item // that list before filtering
	held   *string       // the row a no-match took the cursor off, to go back to
	byHand bool          // the cursor was moved while filtering

	row  int     // Review's cursor
	trip *detour // nil unless a Review row was opened and Review not reached again

	connForm *field.Form    // API URL
	method   string         // chosen auth method
	authPick *picker.Picker // auth method chooser
	authForm *field.Form    // secret fields for the chosen method (nil for none)

	// The server the auth picker was last preset for, and the method and server
	// authForm was built for.
	authPickURL string
	authFormFor string

	spin spinner.Model

	// attempt numbers the probes and model loads; a reply carrying any other
	// number is about a server or store the user has since left.
	attempt int

	// probe state
	probed  bool
	stores  []openfga.Store
	capped  bool
	connErr error
	onward  bool // after a failed test, Next has the focus and not Retry

	// store step
	storePick   *picker.Picker
	storeManual bool
	storeForm   *field.Form

	// model step
	modelLoading bool
	models       []openfga.AuthorizationModel
	modelErr     error
	modelPick    *picker.Picker
	modelManual  bool
	modelForm    *field.Form

	// What the last view drew where, what the pointer is on, and whether it is
	// dragging the scrollbar.
	hits     hit.Map
	hover    string
	dragging bool
	guard    hit.Repeat

	// envMethod is the sign-in the environment brought to the last test in place
	// of "none".
	envMethod string

	// What the wizard opened with, and the question asked before leaving other
	// values behind: leave is which of its buttons has the focus.
	opened wizardValues
	asking bool
	leave  bool

	// save writes the profile. The wizard stays open until it has, so a refusal
	// costs no answers. saveErr is the last one, spare moves the focus among the
	// buttons offered for it, and after is a failure met once the file was written.
	save    func(wizardValues) error
	saveErr error
	spare   bool // "Save all but the secret" has the focus
	after   error

	// outcome
	done      bool
	cancelled bool

	// warnings are drawn under the steps that follow a request.
	warnings []string
	// startWarnings were raised before the program started, such as an unknown
	// theme. No later request repeats them, so they stay.
	startWarnings []string
}

func newWizard(ctx context.Context, timeout time.Duration, seed wizardSeed) *wizardModel {
	apiURL := seed.apiURL
	if apiURL == "" && seed.existing {
		apiURL = seed.keptURL
	}
	if apiURL == "" {
		apiURL = config.DefaultAPIURL
	}
	address := field.New("API URL", config.DefaultAPIURL).WithValidate(optionalURL(validateURL)).Masked(cli.RedactedURL)
	// Only a new profile takes an empty address as the default: on one that
	// exists it would change the server and drop the sign-in that goes with it.
	if seed.existing {
		address.WithSubmitCheck(validateURL)
	}
	connForm := field.NewForm(address)
	// The advice about an address must be read whole on a small terminal too.
	connForm.WrapErrors()
	connForm.SetName("url")

	sp := spinner.New(
		spinner.WithSpinner(spinner.Dot),
		spinner.WithStyle(lipgloss.NewStyle().Foreground(style.Primary)),
	)

	m := &wizardModel{
		startWarnings: client.TakeWarnings(),
		ctx:           ctx,
		timeout:       timeout,
		seed:          seed,
		newProber:     newClientProber,
		connForm:      connForm,
		authPick:      newAuthPicker(),
		spin:          sp,
	}
	m.values.apiURL = apiURL
	m.connForm.SetValues([]string{m.urlText(apiURL)})
	m.row = rowSave
	// An existing profile is already filled in, so it opens on Review. Nothing
	// is asked of the server until a row needs it.
	if seed.existing {
		m.step = stepReview
		if m.sameServer() {
			m.values.auth = seed.auth
		} else {
			m.row = rowSignIn // none carries over, so Enter must not save yet
		}
		m.values.storeID = m.defaultStore()
		m.values.modelID = m.defaultModel()
	}
	m.opened = m.values
	return m
}

func (m *wizardModel) Init() tea.Cmd { return nil }

func (m *wizardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.applyWidth()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case storesMsg:
		if msg.attempt != m.attempt {
			return m, nil
		}
		m.probed = true
		m.takeWarnings()
		m.stores, m.capped, m.connErr = msg.stores, msg.capped, msg.err
		// A Store or Model row asked for its step, not for the test; only a
		// failure is worth stopping on.
		if m.step == stepProbe && msg.err == nil && m.trip != nil && m.trip.first >= stepStore {
			return m, m.enter(m.trip.first)
		}
		return m, nil

	case modelsMsg:
		if msg.attempt != m.attempt {
			return m, nil
		}
		m.modelLoading = false
		m.takeWarnings()
		m.models, m.modelErr = msg.models, msg.err
		m.buildModelPicker()
		return m, nil

	case tea.KeyPressMsg:
		m.hover = ""
		return m.onKey(msg)

	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			return m, m.click(msg.X, msg.Y)
		}

	case tea.MouseMotionMsg:
		if m.dragging && msg.Button == tea.MouseLeft {
			// Past either end of the bar, the drag holds that end.
			if r, ok := m.hits.Find("scrollbar:list"); ok {
				m.scrollTo(msg.Y - r.Y)
			}
			return m, nil
		}
		m.hover = m.HoverAt(msg.X, msg.Y)

	case tea.MouseReleaseMsg:
		m.dragging = false

	case tea.MouseWheelMsg:
		m.wheel(msg)

	case tea.PasteMsg:
		if f := m.activeForm(); f != nil {
			return m, f.Update(msg)
		}
		if m.typing {
			m.typeFilter(list.OneLine(msg.Content))
		}
	}
	return m, nil
}

// HoverAt is the region on a cell; Hovered is the one lit.
func (m *wizardModel) HoverAt(x, y int) string {
	h, _ := m.hits.Press(x, y)
	return h.ID
}

func (m *wizardModel) Hovered() string { return m.hover }

// pressKeys is the key each pressable key sends.
var pressKeys = map[string]tea.KeyPressMsg{
	"enter":  {Code: tea.KeyEnter},
	"esc":    {Code: tea.KeyEsc},
	"tab":    {Code: tea.KeyTab},
	"r":      {Code: 'r', Text: "r"},
	"s":      {Code: 's', Text: "s"},
	"t":      {Code: 't', Text: "t"},
	"ctrl+s": {Code: 's', Mod: tea.ModCtrl},
	"ctrl+c": {Code: 'c', Mod: tea.ModCtrl},
	"/":      {Code: '/', Text: "/"},
	"y":      {Code: 'y', Text: "y"},
	"n":      {Code: 'n', Text: "n"},
}

// press sends key the way the keyboard would.
func (m *wizardModel) press(key string) tea.Cmd {
	_, cmd := m.onKey(pressKeys[key])
	return cmd
}

func (m *wizardModel) click(x, y int) tea.Cmd {
	h, ok := m.hits.Press(x, y)
	// The rest of a double click must not act on the screen the first press
	// brought up, where the same ID may stand again.
	if m.guard.Stray(x, y, fmt.Sprint(m.step, m.asking, m.saveErr != nil, m.filtered(), h.ID), time.Now()) {
		return nil
	}
	if !ok {
		// A press outside the card takes the question away.
		if _, inside := m.hits.Area(x, y); m.asking && !inside {
			m.asking = false
		}
		return nil
	}
	if key, ok := strings.CutPrefix(h.ID, "key:"); ok {
		return m.press(key)
	}
	switch h.ID {
	case "do:next":
		m.onward = true
		return m.press("enter")
	case "do:save":
		m.row = rowSave
		return m.press("enter")
	case "scrollbar:list":
		m.dragging = true
		m.scrollTo(h.Y)
		return nil
	}
	if s, ok := strings.CutPrefix(h.ID, "row:review:"); ok {
		if row, err := strconv.Atoi(s); err == nil {
			m.row = row
			return m.press("enter")
		}
	}
	if p := m.shownList(); p != nil && p.Press(h) {
		m.typing = false // a pressed row is chosen, not just a filter closed
		return m.press("enter")
	}
	if f := m.activeForm(); f != nil {
		cmd, _ := f.Press(h)
		return cmd
	}
	return nil
}

// wheel scrolls the list or form of the card under the pointer.
func (m *wizardModel) wheel(msg tea.MouseWheelMsg) {
	rows := 3
	switch msg.Button {
	case tea.MouseWheelUp:
		rows = -rows
	case tea.MouseWheelDown:
	default:
		return
	}
	if _, ok := m.hits.Area(msg.X, msg.Y); !ok {
		return
	}
	if p := m.shownList(); p != nil {
		p.Wheel(rows)
	} else if f := m.activeForm(); f != nil {
		f.Wheel(rows)
	}
}

// shownList is the list of choices on screen, or nil.
func (m *wizardModel) shownList() *picker.Picker {
	switch {
	case m.step == stepAuthMethod:
		return m.authPick
	case m.step == stepStore && !m.storeManual:
		return m.storePick
	case m.step == stepModel && !m.modelManual && !m.modelLoading:
		return m.modelPick
	}
	return nil
}

// activeForm is the form taking text on the current step, or nil when the step
// shows a picker or no input.
func (m *wizardModel) activeForm() *field.Form {
	switch m.step {
	case stepConnection:
		return m.connForm
	case stepAuthDetails:
		return m.authForm
	case stepStore:
		if m.storeManual {
			return m.storeForm
		}
	case stepModel:
		if m.modelManual && !m.modelLoading {
			return m.modelForm
		}
	}
	return nil
}

func (m *wizardModel) onKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c":
		m.cancelled = true
		return m, tea.Quit
	}
	if m.asking {
		return m, m.answer(k.String())
	}
	if m.saveErr != nil {
		return m, m.afterRefusal(k.String())
	}
	switch k.String() {
	case "esc":
		if m.filtered() {
			m.clearFilter()
			return m, nil
		}
		return m, m.back()
	}

	switch m.step {
	case stepWelcome:
		if k.String() == "enter" {
			return m, m.enter(stepConnection)
		}
	case stepConnection:
		cmd := m.connForm.Update(k)
		if m.connForm.Completed() {
			m.values.apiURL = cmp.Or(strings.TrimSpace(m.connForm.Values()[0]), config.DefaultAPIURL)
			m.presetAuthPick()
			return m, m.enter(stepAuthMethod)
		}
		return m, cmd
	case stepAuthMethod:
		cmd, done := m.pickerKey(m.authPick, k)
		if !done {
			return m, cmd
		}
		m.method = m.authPick.Selected().Value
		if m.method == config.AuthNone {
			m.values.auth, _ = m.carried(config.AuthNone)
			return m, m.enter(stepProbe)
		}
		return m, m.enter(stepAuthDetails)
	case stepAuthDetails:
		cmd := m.authForm.Update(k)
		if m.authForm.Completed() {
			m.values.auth = m.enteredAuth()
			return m, m.enter(stepProbe)
		}
		return m, cmd
	case stepProbe:
		failed := m.probed && m.connErr != nil
		switch k.String() {
		case "tab", "shift+tab", "left", "right":
			m.onward = failed && !m.onward
		}
		if failed && (k.String() == "r" || k.String() == "enter" && !m.onward) {
			return m, m.enter(stepProbe)
		}
		if k.String() == "enter" && m.probed {
			if m.trip != nil && m.trip.first == stepModel {
				return m, m.enter(stepModel)
			}
			return m, m.enter(stepStore)
		}
	case stepStore:
		return m.onStoreKey(k)
	case stepModel:
		return m.onModelKey(k)
	case stepReview:
		switch k.String() {
		case "up", "k":
			m.row = (m.row + rowCount - 1) % rowCount
		case "down", "j":
			m.row = (m.row + 1) % rowCount
		case "enter":
			if m.row != rowSave {
				return m, m.openRow()
			}
			return m, m.commit(m.values)
		}
	}
	return m, nil
}

// answer takes a key for the question asked before leaving.
func (m *wizardModel) answer(key string) tea.Cmd {
	switch key {
	case "tab", "shift+tab", "left", "right":
		m.leave = !m.leave
		return nil
	case "enter":
		if !m.leave {
			m.asking = false
			return nil
		}
	case "y":
	case "n", "esc":
		m.asking = false
		return nil
	default:
		return nil
	}
	m.cancelled = true
	return tea.Quit
}

// openRow sets off from Review to the step that edits the chosen row. The
// tour's own steps then lead back to Review.
func (m *wizardModel) openRow() tea.Cmd {
	m.trip = &detour{
		values: m.values, method: m.method, authCursor: m.authPick.Cursor(),
		stores: m.stores, capped: m.capped, probed: m.probed, connErr: m.connErr,
		envMethod: m.envMethod, warnings: m.warnings,
		authForm: m.authForm, authFormFor: m.authFormFor, authPickURL: m.authPickURL,
	}
	// The sign-in steps start from today's values, not from an earlier trip's.
	m.authForm = nil
	switch m.row {
	case rowURL:
		m.trip.first = stepConnection
		m.connForm.SetValues([]string{m.urlText(m.values.apiURL)})
	case rowSignIn:
		m.trip.first = stepAuthMethod
		m.authPickURL = "" // open on today's method
		m.presetAuthPick()
	default:
		// A model belongs to a store, so without one the store comes first.
		m.trip.first = stepStore
		if m.row == rowModel && m.values.storeID != "" {
			m.trip.first = stepModel
		}
		m.method = cmp.Or(m.values.auth.Method, config.AuthNone)
		return m.enter(stepProbe)
	}
	return m.enter(m.trip.first)
}

// urlText is what the URL field holds for url. A new profile on the default
// leaves it empty, under the placeholder that names it: text already there
// would have the typed address added to it.
func (m *wizardModel) urlText(url string) string {
	if !m.seed.existing && url == config.DefaultAPIURL {
		return ""
	}
	return url
}

// leavesTrip reports whether esc on the current step goes back to Review: it is
// the row's own step, or the connection test run to get there. Manual entry
// over a list goes back to the list first.
func (m *wizardModel) leavesTrip() bool {
	switch {
	case m.trip == nil:
		return false
	case m.step == stepProbe:
		return m.trip.first >= stepStore
	case m.step == stepStore && m.storeManual && m.storePick != nil,
		m.step == stepModel && m.modelManual && m.connErr == nil:
		return false
	}
	return m.step == m.trip.first
}

// undoTrip returns to Review as it was before the row was opened.
func (m *wizardModel) undoTrip() {
	t := m.trip
	m.trip = nil
	m.attempt++ // drop whatever is still in flight
	m.values, m.method = t.values, t.method
	m.stores, m.capped, m.probed, m.connErr = t.stores, t.capped, t.probed, t.connErr
	m.envMethod, m.warnings = t.envMethod, t.warnings
	m.connForm.SetValues([]string{m.urlText(t.values.apiURL)})
	m.authPick.SetCursor(t.authCursor)
	m.authForm, m.authFormFor, m.authPickURL = t.authForm, t.authFormFor, t.authPickURL
	m.modelLoading = false
	m.step = stepReview
}

func (m *wizardModel) onStoreKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.storeManual {
		cmd := m.storeForm.Update(k)
		if m.storeForm.Completed() {
			m.values.storeID = strings.TrimSpace(m.storeForm.Values()[0])
			return m, m.afterStore()
		}
		return m, cmd
	}
	cmd, done := m.listKey(m.storePick, k)
	if !done {
		return m, cmd
	}
	sel := m.storePick.Selected()
	m.clearFilter() // manual entry comes back to the whole list
	switch sel.Value {
	case valManual:
		m.storeManual = true
		return m, m.storeForm.Init()
	case valNone:
		m.values.storeID = ""
		return m, m.enter(stepReview) // no store → nothing to pin a model against
	default:
		m.values.storeID = sel.Value
		return m, m.afterStore()
	}
}

func (m *wizardModel) onModelKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.modelLoading {
		return m, nil
	}
	if m.modelManual {
		cmd := m.modelForm.Update(k)
		if m.modelForm.Completed() {
			m.values.modelID = strings.TrimSpace(m.modelForm.Values()[0])
			return m, m.enter(stepReview)
		}
		return m, cmd
	}
	cmd, done := m.listKey(m.modelPick, k)
	if !done {
		return m, cmd
	}
	sel := m.modelPick.Selected()
	m.clearFilter()
	switch sel.Value {
	case valManual:
		m.modelManual = true
		return m, m.modelForm.Init()
	default:
		// valNone ("") means "always latest"; a concrete ID pins that model.
		m.values.modelID = sel.Value
		return m, m.enter(stepReview)
	}
}

// afterStore moves on from a chosen store: list its models when connected,
// otherwise fall through to review (offline setups pin manually or not at all).
func (m *wizardModel) afterStore() tea.Cmd {
	if m.values.storeID == "" {
		return m.enter(stepReview)
	}
	if m.connErr != nil {
		// No live connection: let the user type a model id, or skip.
		return m.enter(stepModel)
	}
	return m.enter(stepModel)
}

// enter transitions to step s and returns the command that starts it.
func (m *wizardModel) enter(s step) tea.Cmd {
	m.typing, m.query = false, "" // a list is shown whole when its step opens
	m.held, m.byHand = nil, false
	m.step = s
	switch s {
	case stepConnection:
		m.connForm.Resume() // a form submitted on the way forward ignores keys until reopened
		return m.connForm.Init()

	case stepAuthDetails:
		// Rebuilding would put the starting values back over typed ones. A new
		// profile's form goes with the sign-in it stands for: after None there is
		// nothing left that a blank field could keep.
		built := m.method + " " + trimURL(m.values.apiURL)
		holds := m.seed.existing || m.trip != nil || m.values.auth.Method == m.method
		if m.authForm != nil && m.authFormFor == built && holds {
			m.authForm.Resume()
		} else {
			m.authForm, m.authFormFor = m.newAuthForm(), built
			m.authForm.SetName("auth")
		}
		m.applyWidth()
		return m.authForm.Init()

	case stepProbe:
		// The keyring may have been unlocked since it could not be read.
		if m.seed.liveErr != nil {
			m.seed.live, m.seed.passed, m.seed.liveErr = m.seed.resolve()
		}
		m.probed, m.connErr, m.capped, m.onward = false, nil, false, false
		m.stores, m.models, m.modelErr = nil, nil, nil
		return tea.Batch(m.spin.Tick, m.probeStores())

	case stepStore:
		m.buildStoreStep()
		if m.storeManual {
			return m.storeForm.Init()
		}
		return nil

	case stepModel:
		// An abandoned load is never answered, so stop waiting for it.
		m.modelManual, m.modelLoading = false, false
		m.modelForm = field.NewForm(
			field.New("Authorization Model ID", "leave blank for latest"),
		)
		m.modelForm.SetName("model")
		if id := m.defaultModel(); id != "" {
			m.modelForm.SetValues([]string{id})
		}
		m.applyWidth()
		if m.connErr != nil {
			// Can't list models offline; go straight to manual entry.
			m.modelManual = true
			return m.modelForm.Init()
		}
		m.modelLoading = true
		m.models, m.modelErr = nil, nil
		return tea.Batch(m.spin.Tick, m.probeModels(m.values.storeID))

	case stepReview:
		if m.values.storeID == "" {
			// A model picked for an earlier store goes; one the profile holds
			// without a store stays.
			t, _ := m.today()
			if t.storeID != "" {
				t.modelID = ""
			}
			m.values.modelID = t.modelID
		}
		m.trip, m.row = nil, rowSave
	}
	return nil
}

// unsaved reports whether leaving now would lose an answer. On the way back to
// Welcome the forms still hold what was typed and not submitted.
func (m *wizardModel) unsaved() bool {
	if !reflect.DeepEqual(m.values, m.opened) {
		return true
	}
	if m.step != stepWelcome {
		return false
	}
	typed := strings.TrimSpace(m.connForm.Values()[0])
	if cmp.Or(typed, config.DefaultAPIURL) != m.opened.apiURL {
		return true
	}
	return m.authForm != nil && strings.TrimSpace(strings.Join(m.authForm.Values(), "")) != ""
}

// quit leaves the wizard, asking first when that would lose an answer.
func (m *wizardModel) quit() tea.Cmd {
	if m.unsaved() {
		m.asking, m.leave, m.hover = true, false, ""
		return nil
	}
	m.cancelled = true
	return tea.Quit
}

// back steps one screen toward the start; on the welcome screen it leaves.
func (m *wizardModel) back() tea.Cmd {
	if m.leavesTrip() {
		m.undoTrip()
		return nil
	}
	switch m.step {
	case stepWelcome:
		return m.quit()
	case stepConnection:
		m.step = stepWelcome
	case stepAuthMethod:
		return m.enter(stepConnection)
	case stepAuthDetails:
		m.step = stepAuthMethod
	case stepProbe:
		m.attempt++ // the server may be about to change
		// Back from the probe returns to auth (its method chooser or details).
		if m.method == "" || m.method == config.AuthNone {
			m.step = stepAuthMethod
		} else {
			return m.enter(stepAuthDetails)
		}
	case stepStore:
		if m.storeManual && m.storePick != nil {
			m.storeManual = false // back out of manual entry into the picker
			return nil
		}
		return m.enter(stepProbe)
	case stepModel:
		if m.modelManual && m.connErr == nil {
			m.modelManual = false
			return nil
		}
		m.attempt++ // the store may be about to change
		return m.enter(stepStore)
	case stepReview:
		// An existing profile starts here, so there is nowhere to go back to.
		if m.seed.existing {
			return m.quit()
		}
		// Return to wherever review was reached from.
		if m.values.storeID == "" {
			return m.enter(stepStore)
		}
		return m.enter(stepModel)
	}
	return nil
}

// pickerKey routes a key to a picker, reporting whether it was selected.
func (m *wizardModel) pickerKey(p *picker.Picker, k tea.KeyPressMsg) (tea.Cmd, bool) {
	s := k.String()
	return nil, !p.Key(s) && (s == "enter" || s == "space")
}

// takeWarnings keeps what the client of the latest request had to say. The
// card has no toasts, so a line under the step says it.
func (m *wizardModel) takeWarnings() {
	if w := client.TakeWarnings(); len(w) > 0 {
		m.warnings = w
	}
}

// --- async command builders ---

func (m *wizardModel) probeStores() tea.Cmd {
	pr := m.prober()
	ctx := m.ctx
	m.attempt++
	m.warnings = nil
	attempt := m.attempt
	return func() tea.Msg {
		stores, err := pr.stores(ctx)
		capped := false
		if len(stores) > storeProbeCap {
			stores, capped = stores[:storeProbeCap], true
		}
		return storesMsg{attempt: attempt, stores: stores, capped: capped, err: err}
	}
}

func (m *wizardModel) probeModels(storeID string) tea.Cmd {
	pr := m.prober()
	ctx := m.ctx
	m.attempt++
	attempt := m.attempt
	return func() tea.Msg {
		models, err := pr.models(ctx, storeID)
		if len(models) > modelProbeCap {
			models = models[:modelProbeCap]
		}
		return modelsMsg{attempt: attempt, models: models, err: err}
	}
}

// --- step builders ---

func (m *wizardModel) buildStoreStep() {
	m.storeManual = false
	m.storeForm = field.NewForm(field.New("Store ID", "leave blank to skip"))
	m.storeForm.SetName("store")
	def := m.defaultStore()
	if def != "" {
		m.storeForm.SetValues([]string{def})
	}
	if m.connErr != nil {
		// Nothing is known of the stores — go straight to manual entry.
		m.storeManual = true
		m.storePick = nil // one built for an earlier server must not come back
		m.applyWidth()
		return
	}
	items := make([]picker.Item, 0, len(m.stores)+2)
	for _, s := range m.stores {
		items = append(items, picker.Item{
			Title: style.SanitizeValue(s.Name), Desc: style.SanitizeValue(s.ID), Value: s.ID,
		})
	}
	manual := picker.Item{Title: "Enter a store ID manually", Value: valManual}
	unlisted := 0 // where a default that is not listed goes
	if len(m.stores) == 0 {
		// Going on is all there is to do here, so it comes first.
		items = append(items,
			picker.Item{Title: "Continue without a store", Desc: "later: ofga stores create", Value: valNone},
			manual,
		)
		unlisted = 1
	} else {
		items = append(items, manual, picker.Item{Title: "Skip — no store yet", Value: valNone})
	}
	// The default must be on the list, or Enter would change the store.
	if def != "" && !slices.ContainsFunc(items, func(it picker.Item) bool { return it.Value == def }) {
		items = slices.Insert(items, unlisted, picker.Item{Title: "Unlisted store", Desc: style.SanitizeValue(def), Value: def})
	}
	m.items, m.storePick = items, newList("store", items)
	// Pre-select the flag's or the profile's store; a profile saved with no
	// store starts on Skip.
	if _, today := m.today(); def != "" || today || m.sameServer() {
		for i, it := range items {
			if it.Value == def {
				m.storePick.SetCursor(i)
			}
		}
	}
	m.applyWidth()
}

func (m *wizardModel) buildModelPicker() {
	items := []picker.Item{
		{Title: "Always use the latest model", Desc: "don't pin; follow the store's newest model", Value: valNone},
	}
	for i, mod := range m.models {
		desc := mod.SchemaVersion
		if i == 0 {
			desc = "latest · schema " + mod.SchemaVersion
		}
		items = append(items, picker.Item{
			Title: style.SanitizeValue(mod.ID), Desc: style.SanitizeValue(desc), Value: mod.ID,
		})
	}
	def := m.defaultModel()
	if def != "" && !slices.ContainsFunc(items, func(it picker.Item) bool { return it.Value == def }) {
		items = append(items, picker.Item{Title: style.SanitizeValue(def), Desc: "not in the list", Value: def})
	}
	items = append(items, picker.Item{Title: "Enter a model ID manually", Value: valManual})
	m.items, m.modelPick = items, newList("model", items)
	if def != "" {
		for i, it := range items {
			if it.Value == def {
				m.modelPick.SetCursor(i)
			}
		}
	}
	m.applyWidth()
}

// contentWidth is the inner width available to a step's content, clamped so the
// card stays readable on both narrow and very wide terminals.
func (m *wizardModel) contentWidth() int {
	w := m.width - 12
	if w > 64 {
		w = 64
	}
	if w < 32 {
		w = 32
	}
	return w
}

// applyWidth sizes every active form to the card's content width.
func (m *wizardModel) applyWidth() {
	w := m.contentWidth() - 2 // the card's interior
	for _, f := range []*field.Form{m.connForm, m.authForm, m.storeForm, m.modelForm} {
		if f != nil {
			f.SetWidth(w)
		}
	}
}

// --- what an existing profile keeps ---

func trimURL(u string) string { return strings.TrimSuffix(strings.TrimSpace(u), "/") }

// sameServer reports whether two API URLs name one server. A profile without a
// URL uses the default one.
func sameServer(a, b string) bool {
	return trimURL(cmp.Or(a, config.DefaultAPIURL)) == trimURL(cmp.Or(b, config.DefaultAPIURL))
}

// sameServer reports whether the profile's headers, store, model and sign-in
// still apply to the API URL as it stands now.
func (m *wizardModel) sameServer() bool {
	return m.seed.existing && sameServer(m.values.apiURL, m.seed.keptURL)
}

// keeps reports whether choosing method carries the profile's sign-in over.
func (m *wizardModel) keeps(method string) bool {
	return m.sameServer() && cmp.Or(m.seed.auth.Method, config.AuthNone) == method
}

// today is what Review showed when a row was opened. It holds only for the
// server it was shown for.
func (m *wizardModel) today() (wizardValues, bool) {
	if m.trip == nil || !sameServer(m.values.apiURL, m.trip.values.apiURL) {
		return wizardValues{}, false
	}
	return m.trip.values, true
}

// carried is the sign-in a choice of method starts from: today's, else the
// profile's. Back on a new profile's own form, it is the one already entered,
// so that a secret left blank stays.
func (m *wizardModel) carried(method string) (config.Auth, bool) {
	if t, ok := m.today(); ok && cmp.Or(t.auth.Method, config.AuthNone) == method {
		return t.auth, true
	}
	if m.keeps(method) {
		return m.seed.auth, true
	}
	if m.trip == nil && m.values.auth.Method == method && m.authFormFor == method+" "+trimURL(m.values.apiURL) {
		return m.values.auth, true
	}
	return config.Auth{}, false
}

func (m *wizardModel) defaultStore() string {
	if t, ok := m.today(); ok {
		return t.storeID
	}
	if m.seed.storeID == "" && m.sameServer() {
		return m.seed.keptStore
	}
	return m.seed.storeID
}

// defaultModel drops the profile's model once another store is chosen.
func (m *wizardModel) defaultModel() string {
	if t, ok := m.today(); ok && m.values.storeID == t.storeID {
		return t.modelID
	}
	if m.seed.modelID == "" && m.sameServer() && m.values.storeID == m.seed.keptStore {
		return m.seed.keptModel
	}
	return m.seed.modelID
}

// presetAuthPick puts the cursor on today's method or the profile's each time the
// server changes. With neither it starts on None for a local server, unless the
// environment brings a sign-in, and on the first method otherwise.
func (m *wizardModel) presetAuthPick() {
	url := trimURL(m.values.apiURL)
	if m.authPickURL == url {
		return
	}
	m.authPickURL = url
	method := ""
	if t, ok := m.today(); ok {
		method = cmp.Or(t.auth.Method, config.AuthNone)
	} else if m.sameServer() {
		method = cmp.Or(m.seed.auth.Method, config.AuthNone)
	} else if cmp.Or(m.seed.env.Method, config.AuthNone) == config.AuthNone && localServer(url) {
		method = config.AuthNone
	}
	m.authPick.SetCursor(max(slices.IndexFunc(authItems(), func(it picker.Item) bool { return it.Value == method }), 0))
}

// newAuthForm builds the form for the chosen method, filled from the sign-in
// that carries over. Secrets are never put into a field: a blank one keeps the
// secret it had.
func (m *wizardModel) newAuthForm() *field.Form {
	kept, ok := m.carried(m.method)
	if !ok {
		return buildAuthForm(m.method, "")
	}
	live := m.seed.live
	stored := m.keeps(m.method) && kept.Token == m.seed.auth.Token &&
		kept.ClientSecret == m.seed.auth.ClientSecret && kept.PrivateKey == m.seed.auth.PrivateKey
	hint := func(secret, fromEnv, what string) string {
		switch {
		case secret != "" && stored:
			return "blank keeps the stored " + what
		case secret != "":
			return "blank keeps the entered " + what
		case fromEnv != "":
			return "blank uses the environment"
		}
		return ""
	}
	var f *field.Form
	var values []string
	switch m.method {
	case config.AuthAPIToken:
		f = buildAuthForm(m.method, hint(kept.Token, live.Token, "one"))
		values = []string{""}
	case config.AuthClientCredentials:
		f = buildAuthForm(m.method, hint(kept.ClientSecret, live.ClientSecret, "one"))
		values = []string{kept.ClientID, "", kept.TokenURL, kept.Audience, strings.Join(kept.Scopes, " ")}
	case config.AuthPrivateKeyJWT:
		// The secret here is a key held in the profile; a path is not one.
		f = buildAuthForm(m.method, hint(kept.PrivateKey, "", "key"))
		values = []string{kept.ClientID, kept.TokenURL, kept.KeyFile, kept.APIAudience}
	default:
		return buildAuthForm(m.method, "")
	}
	f.SetValues(values)
	return f
}

// enteredAuth is the sign-in the auth form describes. When an earlier one
// carries over, the form is laid over it, so what the form does not show stays.
func (m *wizardModel) enteredAuth() config.Auth {
	in := assembleAuth(m.method, m.authForm.Values())
	out, ok := m.carried(m.method)
	if !ok {
		return in
	}
	switch m.method {
	case config.AuthAPIToken:
		out.Token = cmp.Or(in.Token, out.Token)
	case config.AuthClientCredentials:
		out.ClientID, out.TokenURL, out.Audience = in.ClientID, in.TokenURL, in.Audience
		out.ClientSecret = cmp.Or(in.ClientSecret, out.ClientSecret)
		if !slices.Equal(in.Scopes, out.Scopes) {
			out.Scopes = in.Scopes
		}
	case config.AuthPrivateKeyJWT:
		out.ClientID, out.TokenURL, out.APIAudience = in.ClientID, in.TokenURL, in.APIAudience
		if in.KeyFile != "" && in.KeyFile != out.KeyFile {
			out.PrivateKey = "" // a new key file replaces the stored key
		}
		out.KeyFile = in.KeyFile
	}
	return out
}

// localServer reports whether the API URL points at this machine.
func localServer(apiURL string) bool {
	u, err := url.Parse(apiURL)
	return err == nil && client.LocalHost(u.Hostname())
}

// prober connects to the server as it stands now. Only on the profile's own
// server are its headers sent and its untouched secrets read. The sign-in is the
// one the commands will use: what the environment holds wins over what was
// typed, and over "none".
func (m *wizardModel) prober() prober {
	m.envMethod = ""
	auth, headers := m.values.auth, m.seed.extraHeaders
	if m.sameServer() {
		headers = append(slices.Clone(m.seed.headers), headers...)
	}
	var passed config.Overrides
	if m.keeps(cmp.Or(auth.Method, config.AuthNone)) {
		kept, live := m.seed.auth, m.seed.live
		untouched := auth.Token == kept.Token && auth.ClientSecret == kept.ClientSecret &&
			auth.PrivateKey == kept.PrivateKey
		if untouched && m.seed.liveErr != nil {
			return failedProber{m.seed.liveErr}
		}
		if auth.Token == kept.Token {
			auth.Token, passed.APIToken = live.Token, m.seed.passed.APIToken
		}
		if auth.ClientSecret == kept.ClientSecret {
			auth.ClientSecret, passed.ClientSecret = live.ClientSecret, m.seed.passed.ClientSecret
		}
		if auth.PrivateKey == kept.PrivateKey && auth.KeyFile == kept.KeyFile {
			auth.PrivateKey, auth.KeyFile = live.PrivateKey, live.KeyFile
			passed.PrivateKey = m.seed.passed.PrivateKey
		}
	}
	auth, err := commandSignIn(auth, passed)
	if err != nil {
		return failedProber{err}
	}
	if cmp.Or(m.values.auth.Method, config.AuthNone) == config.AuthNone && auth.Method != config.AuthNone {
		m.envMethod = auth.Method
	}
	return m.newProber(m.values.apiURL, auth, headers, m.timeout)
}

// failedProber reports why a connection could not even be tried.
type failedProber struct{ err error }

func (p failedProber) stores(context.Context) ([]openfga.Store, error) { return nil, p.err }

func (p failedProber) models(context.Context, string) ([]openfga.AuthorizationModel, error) {
	return nil, p.err
}

// --- real prober ---

type clientProber struct {
	apiURL  string
	auth    config.Auth
	headers []string
	timeout time.Duration
}

func newClientProber(apiURL string, auth config.Auth, headers []string, timeout time.Duration) prober {
	return clientProber{apiURL: apiURL, auth: auth, headers: headers, timeout: timeout}
}

func (p clientProber) client(storeID string) (*openfga.Client, error) {
	return client.New(
		config.Resolved{APIURL: p.apiURL, Auth: p.auth, StoreID: storeID, Headers: p.headers},
		client.WithTimeout(p.timeout),
	)
}

func (p clientProber) stores(ctx context.Context) ([]openfga.Store, error) {
	cl, err := p.client("")
	if err != nil {
		return nil, err
	}
	var out []openfga.Store
	for st, err := range client.AllStores(ctx, cl) {
		if err != nil {
			return out, err
		}
		out = append(out, st)
		if len(out) > storeProbeCap {
			break
		}
	}
	return out, nil
}

func (p clientProber) models(ctx context.Context, storeID string) ([]openfga.AuthorizationModel, error) {
	cl, err := p.client(storeID)
	if err != nil {
		return nil, err
	}
	var out []openfga.AuthorizationModel
	for mod, err := range cl.AuthorizationModels.All(ctx, nil, openfga.WithStore(storeID)) {
		if err != nil {
			return out, err
		}
		out = append(out, mod)
		if len(out) > modelProbeCap {
			break
		}
	}
	return out, nil
}

// --- auth form assembly ---

func newAuthPicker() *picker.Picker { return newList("auth", authItems()) }

// newList is a picker whose rows can be pressed.
func newList(name string, items []picker.Item) *picker.Picker {
	p := picker.New(items)
	p.Tint = true
	p.SetName(name)
	return p
}

func authItems() []picker.Item {
	return []picker.Item{
		{Title: "API token", Desc: "a static bearer token (OPENFGA_API_TOKEN)", Value: config.AuthAPIToken},
		{Title: "OAuth2 client credentials", Desc: "client id + secret exchanged for a token", Value: config.AuthClientCredentials},
		{Title: "Private-key JWT", Desc: "signed assertion (client id + PEM key)", Value: config.AuthPrivateKeyJWT},
		{Title: "None", Desc: "no authentication (local / dev servers)", Value: config.AuthNone},
	}
}

// buildAuthForm returns the secret-field form for a method (never called for
// none). A keepHint says the secret field may stay blank, and what that means.
func buildAuthForm(method, keepHint string) *field.Form {
	secret := func(label, what string) *field.Field {
		if keepHint != "" {
			return field.New(label, keepHint).Secret()
		}
		return field.New(label, "required").Secret().WithSubmitCheck(required(what))
	}
	keyFile := field.New("Key file", "path to a PEM signing key").WithSubmitCheck(required("Enter the key file path."))
	if keepHint != "" {
		keyFile = field.New("Key file", keepHint)
	}
	switch method {
	case config.AuthAPIToken:
		return stayingForm(
			secret("API token", "Enter the API token."),
		)
	case config.AuthClientCredentials:
		return stayingForm(
			field.New("Client ID", "required").WithSubmitCheck(required("Enter the client ID.")),
			secret("Client secret", "Enter the client secret."),
			field.New("Token URL", issuerURLExample).WithValidate(optionalURL(validateTokenURL)).WithSubmitCheck(validateTokenURL).Masked(cli.RedactedURL),
			field.New("API audience", "optional"),
			field.New("Scopes", "optional, space-separated"),
		)
	case config.AuthPrivateKeyJWT:
		return stayingForm(
			field.New("Client ID", "required").WithSubmitCheck(required("Enter the client ID.")),
			field.New("Token URL", issuerURLExample).WithValidate(optionalURL(validateTokenURL)).WithSubmitCheck(validateTokenURL).Masked(cli.RedactedURL),
			keyFile,
			field.New("API audience", "optional"),
		)
	}
	return field.NewForm()
}

// stayingForm is a form where enter does not walk past a field that must be
// filled.
func stayingForm(fields ...*field.Field) *field.Form {
	f := field.NewForm(fields...)
	f.StayOnEmpty = true
	return f
}

// assembleAuth folds a form's values back into an Auth, in the field order
// buildAuthForm laid out.
func assembleAuth(method string, vals []string) config.Auth {
	get := func(i int) string {
		if i < len(vals) {
			return strings.TrimSpace(vals[i])
		}
		return ""
	}
	switch method {
	case config.AuthAPIToken:
		return config.Auth{Method: config.AuthAPIToken, Token: get(0)}
	case config.AuthClientCredentials:
		return config.Auth{
			Method:       config.AuthClientCredentials,
			ClientID:     get(0),
			ClientSecret: get(1),
			TokenURL:     get(2),
			Audience:     get(3),
			Scopes:       splitScopes(get(4)),
		}
	case config.AuthPrivateKeyJWT:
		return config.Auth{
			Method:      config.AuthPrivateKeyJWT,
			ClientID:    get(0),
			TokenURL:    get(1),
			KeyFile:     get(2),
			APIAudience: get(3),
		}
	}
	return config.Auth{}
}

func splitScopes(s string) []string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return nil
	}
	return f
}

// --- field validators ---

// required refuses a blank field with says, the sentence shown under it.
func required(says string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New(says)
		}
		return nil
	}
}

// optionalURL runs check only once something is typed, so tabbing past an
// empty field never nags. A field that must be filled adds the check as its
// submit check too.
func optionalURL(check func(string) error) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		return check(s)
	}
}

func validateURL(s string) error { return checkURL(s, config.DefaultAPIURL) }

func validateTokenURL(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("Enter the token URL.") //nolint:staticcheck // shown under the field as a sentence
	}
	return checkURL(s, issuerURLExample)
}

// checkURL quotes example, an address of the kind the field asks for.
func checkURL(s, example string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return errors.New("enter a URL")
	}
	if !strings.Contains(s, "://") {
		return errors.New("Start the address with https:// or http://") //nolint:staticcheck // shown under the field as a sentence
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("Write one address, like " + example) //nolint:staticcheck // shown under the field as a sentence
	}
	return nil
}
