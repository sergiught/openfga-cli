package playground

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// This file holds the full-panel takeover forms and the query form: entering
// them, rebuilding them per auth method, and advancing/submitting them. Split
// out of update.go to keep the message dispatch loop readable.
func (m Model) enterForm(kind formKind) (tea.Model, tea.Cmd) {
	busy := ""
	switch {
	case kind == formCreateStore && m.storeCreating:
		busy = "A store is still being created. Wait for it to finish."
	case kind == formWriteTuple && m.tupleMutating:
		busy = "A tuple change is still being sent. Wait for it to finish."
	case kind == formWriteAssertion && m.assertionsWriting:
		busy = "An assertion is still being saved. Wait for it to finish."
	}
	if busy != "" {
		m.status = busy
		cmd := m.toasts.Push(toast.Info, busy)
		return m, cmd
	}
	dw := m.formWidth(kind)
	m.formKind = kind
	focus := 0
	if kind == formWriteTuple {
		m.reask = nil // the check this form was offered for, if it was
	}
	if kind == formWriteAssertion {
		m.assertOf = nil // likewise
	}
	switch kind {
	case formCreateStore:
		m.form = buildCreateStoreForm(dw)
	case formWriteTuple:
		m.form = buildWriteTupleForm(dw, m.graph)
	case formTupleFilter:
		draft := m.tupleFilters.draft
		// What "/" did not find is what the server is to be asked for.
		if m.cutFindMissed() && !m.tupleFilters.applied.Active() {
			draft = findAsFilter(m.tuplesList.Model.FilterValue(), m.graph)
			if draft.Active() && draft.Object == "" {
				focus = 2 // the server needs an object
			}
		}
		m.form = buildTupleFilterForm(dw, draft, m.graph)
	case formWriteAssertion:
		m.form = buildWriteAssertionForm(dw, m.graph)
	case formAddProfile:
		m.profileTyped = map[string]string{}
		m.profileAuthMethod = config.AuthNone
		m.form = m.newProfileForm(true, m.profileAuthMethod, dw)
	case formEditProfile:
		// m.profileAuthMethod is set by the caller from the profile being edited.
		m.profileBase, _ = m.cli.Config.Get(m.profileEditName)
		m.profileTyped = map[string]string{}
		m.form = m.newProfileForm(false, m.profileAuthMethod, dw)
	}
	m.fitForm()
	cmd := m.form.Init()
	if focus > 0 {
		cmd = tea.Batch(cmd, m.form.FocusIndex(focus))
	}
	m.refreshFormSuggestions()
	return m, cmd
}

// refreshFormSuggestions gives the focused field of the Write Tuple, Add
// Assertion and Filter Tuples forms the completion Tuple Queries has: their user, relation and
// object fields sit where a check's do.
func (m *Model) refreshFormSuggestions() {
	if m.form == nil || (m.formKind != formWriteTuple && m.formKind != formWriteAssertion && m.formKind != formTupleFilter) {
		return
	}
	i := m.form.FocusedIndex()
	vals := m.form.Values()
	m.form.SetSuggestions(i, querySuggestions("check", i, vals, m.graph))
	m.form.SetSuggestionNotes(i, relationNotes("check", i, vals, m.graph))
}

// profileMethodIndex is the form-field index of the auth-method selector:
// after name+api_url+store_id+model_id when adding, after
// api_url+store_id+model_id when editing.
func (m Model) profileMethodIndex() int {
	if m.formKind == formAddProfile {
		return 4
	}
	return 3
}

// profileFormMethod reads the auth method currently selected in the profile form.
func (m Model) profileFormMethod() string {
	vals := m.form.Values()
	if i := m.profileMethodIndex(); i < len(vals) {
		return vals[i]
	}
	return ""
}

// rebuildProfileForm rebuilds the profile form for the newly-selected auth
// method, preserving name/api_url/method and keeping focus on the selector.
func (m *Model) rebuildProfileForm() tea.Cmd {
	add := m.formKind == formAddProfile
	vals, dirty := m.form.Values(), m.form.Dirty()
	method := m.profileFormMethod()
	// What was typed is kept by what it is, so that a look at another method
	// and back loses nothing.
	for i, key := range profileFieldKeys(add, m.profileAuthMethod) {
		m.profileTyped[key] = vals[i]
	}
	m.profileTyped["method"] = method
	m.form = m.newProfileForm(add, method, m.formWidth(m.formKind))
	m.fitForm()
	var pre []string
	for _, key := range profileFieldKeys(add, method) {
		pre = append(pre, m.profileTyped[key])
	}
	m.form.SetValues(pre)
	if dirty {
		m.form.MarkDirty()
	}
	m.profileAuthMethod = method
	return m.form.FocusIndex(m.profileMethodIndex())
}

func (m Model) handleTakeoverForm(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" {
		if m.formKind == formWriteAssertion && m.assertOf != nil {
			m.saveSent = nil // given up
		}
		m.formKind = formNone
		m.dropKeptAssertion()
		return m, nil
	}
	if msg.String() == "tab" && m.form.HasCompletion() {
		return m.takeFormCompletion(msg)
	}
	// Expect is where an assertion ends: the context is extra, so enter saves
	// from there unless its fields were asked for.
	if msg.String() == "enter" && m.formKind == formWriteAssertion &&
		m.form.FocusedIndex() == expectField && m.form.Values()[4] != "true" {
		msg = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	}
	nm, cmd := m.advanceTakeoverForm(msg)
	if mm, ok := nm.(Model); ok {
		mm.refreshFormSuggestions()
		return mm, cmd
	}
	return nm, cmd
}

// syncTakeoverForm brings what follows from the form's values up to date after
// a key or a press changed them.
func (m *Model) syncTakeoverForm() tea.Cmd {
	// The profile form shows fields for the selected auth method; when the
	// method selector changes, rebuild the form for the new method.
	if (m.formKind == formAddProfile || m.formKind == formEditProfile) && !m.form.Completed() {
		if method := m.profileFormMethod(); method != m.profileAuthMethod {
			return m.rebuildProfileForm()
		}
	}
	if m.formKind == formWriteAssertion {
		syncAssertionContext(m.form)
	}
	return nil
}

// advanceTakeoverForm feeds any message to the takeover form and dispatches
// the resulting action once the form completes.
func (m Model) advanceTakeoverForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.form.Update(msg)
	if follow := m.syncTakeoverForm(); follow != nil {
		return m, follow
	}
	if m.form.Completed() {
		vals := m.form.Values()
		kind := m.formKind
		m.formKind = formNone
		resume := func(message string) (tea.Model, tea.Cmd) {
			m.formKind = kind
			m.form.Resume()
			m.setFormErr(upperFirst(message))
			return m, nil
		}
		switch kind {
		case formCreateStore:
			name := strings.TrimSpace(vals[0])
			if name == "" {
				return resume("Store name required")
			}
			m.storeDraft, m.storeDraftSection = vals, m.section
			m.beginLoad()
			m.storeCreating = true
			m.storeCreateGen++
			m.mutationStatus = "creating store " + name + "…"
			m.status = m.mutationStatus
			origin := m.mutationOrigin("", "", m.storeCreateGen)
			origin.storeName = name // said if the answer comes late
			return m, createStoreCmd(m.ctx, m.client, origin, name)
		case formWriteTuple:
			// An undo from the toast can have started since the form opened.
			if m.tupleMutating {
				return resume("A tuple change is still being sent. Wait for it to finish.")
			}
			if m.storeID == "" {
				return resume(m.noStoreReason())
			}
			key, err := tupleKeyFromDraft(vals)
			if err != nil {
				return resume(err.Error())
			}
			if at, misfit := m.tupleMisfit(key); misfit != "" {
				m.form.FocusIndex(at)
				// Not through resume: a misfit may start with a relation or a
				// type, which keeps its own case.
				next, cmd := resume("")
				form := next.(Model)
				form.setFormErr(misfit)
				return form, cmd
			}
			m.tupleDraft, m.tupleDraftSection = vals, m.section
			m.beginLoad()
			m.tupleMutating = true
			m.tupleMutationGen++
			m.pendingTupleSelect = fga.FormatTuple(key)
			m.mutationStatus = "writing tuple " + fga.FormatTuple(key) + "…"
			m.status = m.mutationStatus
			return m, writeTupleCmd(m.ctx, m.client,
				m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key, false)
		case formTupleFilter:
			f := tupleFilterFromForm(vals)
			if err := f.Validate(); err != nil {
				return resume(err.Error())
			}
			if m.storeID == "" {
				// The store can go away while the form is open (a delete landing
				// behind it); reading with no store id only yields an SDK error.
				// Digits type into the form, so it is left first.
				return resume("Select a store first (press esc, then 2).")
			}
			// The applied filter is deliberately left alone: it describes the
			// rows still on screen. The candidate becomes the wanted one — so a
			// reload racing this one can't drop it — and is adopted only once the
			// server answers (see the tuplesLoadedMsg handler).
			m.tupleFilters.request(f)
			m.beginLoad()
			m.tuplesGen++
			m.markLoading(secTuples)
			return m, m.tuplesReloadCmd()
		case formWriteAssertion:
			if m.storeID == "" {
				return resume(m.noStoreReason())
			}
			key, err := fga.ParseTuple(vals[0], vals[1], vals[2])
			if err != nil {
				return resume(err.Error())
			}
			// The open model has no say over one for another, which the server judges.
			if at, why := m.assertionMisfit(key); why != "" && (m.assertOf == nil || m.assertOf.modelID == m.modelID) {
				m.form.FocusIndex(at)
				next, cmd := resume("")
				form := next.(Model)
				form.setFormErr(why)
				return form, cmd
			}
			ctxJSON, ctxText := vals[5], vals[6]
			if vals[4] != "true" {
				ctxJSON, ctxText = "", "" // hidden, so not part of what is saved
			}
			ctxTuples, err := parseContextualTuples(ctxText)
			if err != nil {
				return resume(err.Error())
			}
			ctxMap, err := parseContextJSON(ctxJSON)
			if err != nil {
				return resume(err.Error())
			}
			a := openfga.Assertion{
				TupleKey:         openfga.CheckRequestTupleKey{User: key.User, Relation: key.Relation, Object: key.Object},
				Expectation:      vals[3] == "true",
				ContextualTuples: ctxTuples,
				Context:          ctxMap,
			}
			if m.assertOf != nil {
				cmd, refusal := m.submitSaveAssertion(a, vals)
				if refusal != "" {
					return resume(refusal)
				}
				return m, cmd
			}
			var list []openfga.Assertion
			if was := m.assertEditing; was != nil {
				if !m.assertAsNew {
					list = slices.Clone(m.assertions)
					i := indexAssertion(list, *was)
					if i < 0 {
						m.assertAsNew = true
						return resume(errEditGone.Error() + " " + saveAsNew)
					}
					list[i] = a
				}
				// a shares these tuples with list.
				if lost := keepConditions(ctxTuples, was.ContextualTuples); len(lost) > 0 {
					// The set itself: two losses can read the same.
					set, err := json.Marshal(lost)
					if err != nil {
						return resume(err.Error())
					}
					if string(set) != m.lossSaid {
						m.lossSaid = string(set)
						return resume(conditionsLost(lost))
					}
				}
			}
			m.beginLoad()
			m.assertionsWriting = true
			m.assertionWriteGen++
			m.assertOrderNext = list
			m.assertDraft, m.assertDraftOf, m.assertDraftAsNew = vals, m.assertEditing, m.assertAsNew
			m.pendingAssertionSelect = a.TupleKey.User + " " + a.TupleKey.Relation + " " + a.TupleKey.Object
			m.mutationStatus = "writing assertions…"
			m.status = m.mutationStatus
			if m.assertEditing == nil || m.assertAsNew {
				// To the model in the header, not the one the list was read from.
				return m, addAssertionCmd(m.ctx, m.client,
					m.mutationOrigin(m.storeID, cmp.Or(m.modelID, m.assertModelID), m.assertionWriteGen), a)
			}
			return m, changeAssertionCmd(m.ctx, m.client,
				m.mutationOrigin(m.storeID, m.assertModelID, m.assertionWriteGen), *m.assertEditing, &a)
		case formAddProfile:
			name, p := profileFromForm(true, vals)
			if name == "" {
				return resume("profile name required")
			}
			if _, exists := m.cli.Config.Get(name); exists {
				return resume("profile " + name + " already exists")
			}
			if m.ephemeralProfile != "" && name == m.ephemeralProfile {
				// Two rows with one ID: switching would always pick the
				// ephemeral one, and its guards would block editing the real one.
				return resume("profile name " + name + " is in use by this session")
			}
			if err := p.Auth.Validate(); err != nil {
				return resume(err.Error())
			}
			previousActive := m.cli.Config.Active
			m.cli.Config.Set(name, p)
			if err := m.saveConfig(); err != nil {
				// The profile only exists in memory now. Clear the active guard
				// while removing it, then restore the pre-form active name.
				m.cli.Config.Active = ""
				_ = m.cli.Config.Remove(name)
				m.cli.Config.Active = previousActive
				m.formKind = kind
				m.form.Resume()
				m.setFormErr(err.Error())
				return m, m.configSaveErrCmd(err)
			}
			m.populateProfiles()
			m.selectProfile(name)
			m.status = "created profile " + name
			return m, m.toasts.Push(toast.Success, m.status)
		case formEditProfile:
			name := m.profileEditName
			existing, ok := m.cli.Config.Get(name)
			if !ok {
				cmd := m.profileGone(name)
				return m, cmd
			}
			if m.changedElsewhere(existing) {
				m.formKind = kind
				m.rebaseProfileForm(existing)
				return m, nil
			}
			prev := existing
			_, p := profileFromForm(false, vals)
			prevAuth := existing.ResolvedAuth()
			// A new server gets nothing of the old one: no secret or other part
			// of the sign-in, and none of what onNewServer drops.
			dropped, sameKey := false, false
			if sameServer(p.APIURL, existing.APIURL) {
				p.Auth = editedAuth(prevAuth, p.Auth)
			} else {
				dropped = onNewServer(&existing, &p)
				if p.Auth.Method == config.AuthPrivateKeyJWT && prevAuth.Method == p.Auth.Method {
					// The key file is on screen while the new address is
					// typed; what describes it goes with it.
					if p.Auth.KeyFile != "" && p.Auth.KeyFile == prevAuth.KeyFile {
						p.Auth.KeyID, p.Auth.Scopes, sameKey = prevAuth.KeyID, prevAuth.Scopes, true
					}
				}
			}
			// A key held in the keyring can't be typed into the form, and is not
			// used for an address it was not given for.
			if p.Auth.Method == config.AuthPrivateKeyJWT && prevAuth.Method == p.Auth.Method &&
				prevAuth.PrivateKey != "" && p.Auth.PrivateKey == "" && p.Auth.KeyFile == "" {
				if !sameServer(p.APIURL, existing.APIURL) {
					return resume("the API URL changed, so the stored private key is not used there; name a Key file")
				}
				// The command keeps the key: who runs it names the new issuer
				// outright.
				return resume("the token URL changed, so the stored private key is not used there; " +
					"name a Key file, or run: ofga profiles set token_url URL --profile " + shellWord(safeText(name)))
			}
			if err := p.Auth.Validate(); err != nil {
				return resume(err.Error())
			}
			var cleanupFields []string
			if p.Auth.Method != prevAuth.Method {
				cleanupFields = prevAuth.ConfiguredSecretFields()
			} else if prevAuth.PrivateKey != "" && p.Auth.PrivateKey == "" {
				cleanupFields = []string{"private_key"}
			}
			// Replace connection (url + store/model) and auth from the form.
			existing.APIURL, existing.StoreID, existing.ModelID, existing.Auth =
				p.APIURL, p.StoreID, p.ModelID, p.Auth
			m.cli.Config.Set(name, existing)
			var activeResolved config.Resolved
			var activeClient *openfga.Client
			if name == m.profile {
				var err error
				activeResolved, activeClient, err = m.resolvedClient(name)
				if err != nil {
					m.cli.Config.Set(name, prev)
					return resume(err.Error())
				}
			}
			merges := m.cli.Config.Merges()
			saved, err := m.saveConfigWithSecretCleanup(name, false, cleanupFields...)
			var connectErr error
			if saved && name == m.profile {
				activeResolved, activeClient, connectErr = m.resolvedAfterSave(merges, activeResolved, activeClient)
			}
			if err != nil {
				if saved {
					m.refreshProfileRows()
					var reconnect tea.Cmd
					if connectErr != nil {
						reconnect = m.cannotConnectCmd(name, connectErr)
					} else if name == m.profile {
						reconnect = m.activateResolved(activeResolved, activeClient, "updated profile "+name)
					}
					m.status = "profile updated, but saved credentials could not be deleted: " + err.Error()
					return m, tea.Batch(reconnect, m.toasts.Push(toast.Error, m.status))
				}
				// Roll back to the profile as it was before this edit, so the
				// in-memory config matches what's actually on disk, and don't
				// claim success or reconnect with the unsaved edit.
				m.cli.Config.Set(name, prev)
				m.formKind = kind
				m.form.Resume()
				var clash *config.ConflictError
				if errors.As(err, &clash) {
					m.readAfterClash(err)
					current, ok := m.cli.Config.Get(name)
					if !ok {
						cmd := m.profileGone(name)
						return m, cmd
					}
					if m.changedElsewhere(current) {
						m.rebaseProfileForm(current)
						return m, nil
					}
				}
				m.setFormErr(err.Error())
				cmd := m.configSaveErrCmd(err)
				return m, cmd
			}
			m.refreshProfileRows()
			if connectErr != nil {
				cmd := m.cannotConnectCmd(name, connectErr)
				return m, cmd
			}
			said := "updated profile " + name
			if sameKey {
				said += "; it signs in at the new server with the same key file"
			}
			if dropped {
				said += "; the old headers, store and model were not taken to the new server"
			}
			// Editing the active profile changes the live connection — reconnect.
			if name == m.profile {
				// Hoisted for the same reason as the Profiles-section enter
				// handler: activateResolved renews reqCtx, and that mutation
				// must reach the returned model.
				cmd := m.activateResolved(activeResolved, activeClient, said)
				// The header's name does not change with a save, so the save is said.
				return m, tea.Batch(cmd, m.toasts.Push(toast.Success, said))
			}
			return m, m.wbStatus(toast.Success, said)
		}
	}
	return m, cmd
}

func preserveProfileSecrets(next *config.Auth, previous config.Auth) {
	if next.Token == "" {
		next.Token = previous.Token
	}
	if next.ClientSecret == "" {
		next.ClientSecret = previous.ClientSecret
	}
	if next.PrivateKey == "" && (next.KeyFile == "" || next.KeyFile == previous.KeyFile) {
		next.PrivateKey = previous.PrivateKey
	}
	next.SecretRevision = previous.SecretRevision
}

func (m Model) handleQueryForm(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if nm, cmd, ok := m.tryKey(msg.String()); ok {
		return nm, cmd
	}
	m.tryAt = 0
	if nm, cmd, ok := m.buttonsKey(msg); ok {
		return nm, cmd
	}
	// Up from the first field goes on to the modes.
	if msg.String() == "up" && m.qform.FocusedIndex() == m.firstField() {
		m.leaveFields()
		m.qbtn = modeRow
		return m, nil
	}
	// Down from the last field goes on into the list under it.
	if msg.String() == "down" && m.onLastField() && m.listShown() {
		if i, ok := m.firstDrawn(); ok {
			return m.choose(i), nil
		}
	}
	switch msg.String() {
	case "esc":
		// First esc drops to the (non-editing) panel layer, where history /
		// resolution live; a second esc returns to the tab selection.
		m.editing, m.resTyped = false, false
		m.qform.Blur()
		m.showParkedTree()
		return m, nil
	case "ctrl+w":
		// Jump straight to the resolution tree for the last check, without first
		// dropping to the panel (esc then w). Plain "w" can't do this here — it is
		// a literal character for the query fields.
		if m.queryWhyReady() {
			// The fields keep the letters until the tree lands.
			m.beginLoad()
			m.resFromAssert, m.resTyped = false, true
			why := m.startWhy(m.modelID, m.result.vals[0], m.result.vals[1], m.result.vals[2], m.result.qctx)
			return m, why
		}
		m.status = m.whyRefusal("ctrl+w")
		return m, m.toasts.Push(toast.Info, m.status)
	case "tab":
		// tab takes a completion drawn after the cursor, like right at the end
		// of the text; otherwise the form moves on to the next field.
		if m.qform.HasGhost() {
			return m.takeQueryCompletion(msg)
		}
	case "pgup", "pgdown":
		m, _ = m.answerKey(msg.String())
		return m, nil
	}
	return m.advanceQueryForm(msg)
}

// enterRuns reports whether enter runs the query from the focused field: once
// every part is filled in, and on the last part or the context switch anyway.
// While the context fields show, also on the last of them; the question's own
// fields go on into them until one has text.
func (m Model) enterRuns() bool {
	n, i := queryFieldCount(queryModes[m.qmode]), m.qform.FocusedIndex()
	blank := func(v string) bool { return strings.TrimSpace(v) == "" }
	if m.qShowContext {
		if i >= n {
			return i == n+2
		}
		if v := m.qform.Values(); blank(v[n+1]) && blank(v[n+2]) {
			return false
		}
	}
	return i >= n || i == m.lastPart() || !slices.ContainsFunc(m.qform.Values()[:n], blank)
}

// fieldErrorAt is the field whose own error the panel repeats, and its value.
func (m Model) fieldErrorAt() (at int, value string) {
	at = m.result.field
	if m.result.ofField && at < len(m.qform.Values()) {
		value = m.qform.Values()[at]
	}
	return at, value
}

// syncQueryForm brings what follows from the query form's values up to date
// after a key or a press changed them, and reports whether it rebuilt the form.
// at and before are what fieldErrorAt gave before the change.
func (m *Model) syncQueryForm(at int, before string) (tea.Cmd, bool) {
	// Editing that field ends its error, so the panel's copy goes with it.
	if m.result.ofField && at < len(m.qform.Values()) && m.qform.Values()[at] != before {
		m.setResult(queryResultMsg{})
		m.hasResult, m.status = false, ""
	}
	mode := queryModes[m.qmode]
	// The context toggle sits right after the mode's input fields (index n);
	// flipping it reveals/hides the extra fields, so rebuild the form when it
	// changes, preserving the main fields and staying on the toggle.
	n := queryFieldCount(mode)
	if m.qform.Completed() {
		return nil, false
	}
	show := m.qform.Values()[n] == "true"
	if show == m.qShowContext {
		return nil, false
	}
	vals := m.qform.Values()
	carets := m.qform.Carets()
	if m.qShowContext && len(vals) >= n+3 {
		m.qCtxJSON, m.qCtxTuples = vals[n+1], vals[n+2]
	}
	m.qShowContext = show
	m.rebuildQueryForm()
	keep := append(vals[:n:n], vals[n])
	if show {
		keep = append(keep, m.qCtxJSON, m.qCtxTuples)
	}
	m.qform.SetValues(keep)
	m.qform.SetCarets(carets[:n])
	m.refreshQuerySuggestions()
	// Walking focus over the fields re-checks each one on blur, so an
	// error a field was showing survives the rebuild.
	for i := 0; i < len(keep); i++ {
		m.qform.FocusIndex(i)
	}
	return m.qform.FocusIndex(n), true
}

// advanceQueryForm feeds any message to the query form and runs the selected
// query once the form completes.
func (m Model) advanceQueryForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Whether this key tries to submit, read before the form moves focus. The
	// context switch follows the last part, so the form is told to submit where
	// enter would only move on to it.
	submitting := false
	if k, ok := msg.(tea.KeyPressMsg); ok {
		if k.String() == "enter" && m.enterRuns() {
			k = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
			msg = k
		}
		submitting = k.String() == "ctrl+s" || k.String() == "ctrl+enter"
	}
	at, before := m.fieldErrorAt()
	held := m.qform.Values()
	cmd := m.qform.Update(msg)
	// Only a change of the text can have added a second value to it. A cursor
	// key and a submit leave it as it is.
	if i := m.qform.FocusedIndex(); i < len(held) && m.qform.Values()[i] != held[i] {
		// Typing adds to what the field got the focus with, a paste to what it
		// held just before.
		kept := held[i]
		if _, typed := msg.(tea.KeyPressMsg); typed {
			kept = m.qform.AtFocus(i)
		}
		m.unjoin(kept)
	}
	m.noteEdits(held)
	if follow, rebuilt := m.syncQueryForm(at, before); rebuilt {
		return m, follow
	}
	// A submit the form's own validation blocked leaves its message in the
	// persistent result panel too, so it outlives the form collapsing on esc.
	if submitting && !m.qform.Completed() {
		if e := m.qform.FocusedError(); e != "" {
			m.setQueryError(e)
			m.result.ofField, m.result.field = true, m.qform.FocusedIndex()
			return m, cmd
		}
	}
	if m.qform.Completed() {
		mode := queryModes[m.qmode]
		n := queryFieldCount(mode)
		vals := m.qform.Values()
		a := strings.TrimSpace(vals[0])
		b := strings.TrimSpace(vals[1])
		var c string
		if n == 3 {
			c = strings.TrimSpace(vals[2])
		}
		qctx, cerr := m.formContext(vals, n)
		// The form is re-filled with the values just asked, so changing one part
		// and running again doesn't mean retyping the others.
		carets := m.qform.Carets()
		focus := m.qform.FocusedIndex()
		m.rebuildQueryForm()
		m.qform.SetValues(vals)
		// refuse shows why nothing was sent and leaves the keyboard on the field
		// at fault.
		refuse := func(at int, msg string) (tea.Model, tea.Cmd) {
			cmd := m.qform.FocusIndex(at)
			m.qform.SetCarets(carets)
			m.refreshQuerySuggestions()
			m.setQueryError(msg)
			return m, cmd
		}
		if cerr != nil {
			at := n + 2
			if _, err := parseContextJSON(vals[n+1]); err != nil {
				at = n + 1
			}
			return refuse(at, upperFirst(cerr.Error()))
		}
		// The first blank one as the question reads.
		order := m.sentenceOrder()
		if order == nil {
			order = []int{0, 1, 2}[:n]
		}
		if i := slices.IndexFunc(order, func(i int) bool { return strings.TrimSpace(vals[i]) == "" }); i >= 0 {
			return refuse(order[i], requiredQueryFields(mode, m.graph))
		}
		if mode == "list-relations" && m.knownNoModel() {
			m.qform.FocusIndex(focus)
			m.qform.SetCarets(carets)
			m.refreshQuerySuggestions()
			m.refuseNoModel()
			return m, nil
		}
		if at, why := m.questionMisfit(mode, b, c); why != "" {
			return refuse(at, why)
		}
		// list-relations tests every relation on the object's type; resolve them
		// from the model up front so a missing or relationless type surfaces as a
		// query error instead of an empty run.
		var rels []string
		if mode == "list-relations" {
			var rerr error
			if rels, rerr = m.graph.RelationsForObject(b); rerr != nil {
				return refuse(1, upperFirst(rerr.Error()))
			}
		}
		// The focus is kept for when the user comes back to the fields.
		m.qform.FocusIndex(focus)
		m.qform.SetCarets(carets)
		m.refreshQuerySuggestions()
		send := m.sendQuery(mode, [3]string{a, b, c}, rels, qctx)
		m.leaveFields()
		return m, send
	}
	return m, cmd
}

// questionMisfit is the part of mode's question that the model does not have,
// and the field it is in, or "". It could only come back as an error. With no
// model loaded there is nothing to judge it by.
func (m Model) questionMisfit(mode, relation, object string) (int, string) {
	if mode == "list-relations" || len(m.graph.Types) == 0 {
		return 0, ""
	}
	// list-objects asks for a bare type.
	typ, _, _ := strings.Cut(object, ":")
	has, err := m.graph.RelationsForObject(typ + ":")
	if err != nil {
		return 2, upperFirst(err.Error())
	}
	if !slices.Contains(has, relation) {
		return 1, noRelation(typ, relation, has)
	}
	return 0, ""
}

// sendQuery starts mode's query. Who has the letters is the caller's: the user
// sending it frees them, asking again after a write does not.
func (m *Model) sendQuery(mode string, vals [3]string, relations []string, qctx queryCtx) tea.Cmd {
	m.walk = nil
	m.beginLoad()
	m.queryGen++
	m.noteAsked(mode)
	m.resFromAssert = false
	if mode == "check" {
		m.assertExplain = false // this question takes over the result
		m.cancelPath()
		m.cancelWhy()
	}
	m.queryPendingGen = m.queryGen
	// Its own context, so that esc can stop it; list-relations asks once per
	// relation, the other modes once.
	m.queryStop()
	m.queryReq, m.queryCancel = context.WithCancel(m.reqCtx)
	m.querySince, m.queryPendingOne = m.clock.Now(), mode != "list-relations"
	m.status = "running " + mode + "…"
	return m.queryCmd(mode, vals, relations, qctx, m.queryGen)
}

// rerunHistory replays a recorded query: switches to its mode, refills the
// query form with its values, and dispatches the same run command enter
// uses on form completion. It takes the entry rather than an index into
// m.history because that slice is renumbered by every result that lands.
func (m Model) rerunHistory(h histEntry) (tea.Model, tea.Cmd) {
	m.setQueryMode(queryModeIndex(h.mode))
	// The form shows what was run: the entry's own context, on when it had any.
	m.qCtxJSON, m.qCtxTuples = formatContextJSON(h.qctx.context), formatContextualTuples(h.qctx.contextual)
	m.qShowContext = m.qCtxJSON != "" || m.qCtxTuples != ""
	return m.fillAndSend(h.mode, h.vals, h.qctx)
}

// checkTuple asks, in Tuple Queries, whether k's user has its relation on its
// object.
func (m Model) checkTuple(k openfga.TupleKey) (tea.Model, tea.Cmd) {
	// A tree that arrived while off screen answers an older question, and would
	// open over this one.
	m.modeKept[0].tree, m.modeKept[0].cut = nil, false
	return m.askAbout("check", [3]string{k.User, k.Relation, k.Object})
}

// whoCanAccess asks who else has k's relation on its object: the users of the
// type k's user is.
func (m Model) whoCanAccess(k openfga.TupleKey) (tea.Model, tea.Cmd) {
	return m.askAbout("list-users", [3]string{typeFromID("User type", k.User), k.Relation, k.Object})
}

// askAbout goes to Tuple Queries and runs mode's question with vals, and esc
// goes back. The question goes out without context; what was typed under
// Context stays for the next time it is switched on.
func (m Model) askAbout(mode string, vals [3]string) (tea.Model, tea.Cmd) {
	from := m.section
	nm, enter := m.gotoSection(secQuery)
	m = nm.(Model)
	m.checkedFrom = from
	m.askPlainly(mode)
	nm, send := m.fillAndSend(mode, vals, queryCtx{})
	return nm, tea.Batch(enter, send)
}

// askPlainly turns to mode with the context switch off. What was typed under it
// is kept for when it is switched on again.
func (m *Model) askPlainly(mode string) {
	m.setQueryMode(queryModeIndex(mode))
	if held, n := m.qform.Values(), queryFieldCount(mode); m.qShowContext && len(held) >= n+3 {
		m.qCtxJSON, m.qCtxTuples = held[n+1], held[n+2]
	}
	m.qShowContext = false
}

// fillAndSend fills mode's form, which must be the one shown, with vals and the
// context fields as m has them, and runs the query with qctx.
func (m Model) fillAndSend(mode string, values [3]string, qctx queryCtx) (tea.Model, tea.Cmd) {
	focus := m.qform.FocusedIndex()
	m.rebuildQueryForm()
	vals := append([]string{}, values[:queryFieldCount(mode)]...)
	if m.qShowContext {
		vals = append(vals, "true", m.qCtxJSON, m.qCtxTuples)
	}
	m.qform.SetValues(vals)
	m.qform.FocusIndex(focus)
	if !m.editing {
		m.qform.Blur()
	}
	m.refreshQuerySuggestions()
	// A recorded question or a tuple can be older than the model.
	if _, why := m.questionMisfit(mode, values[1], values[2]); why != "" {
		m.setQueryError(why)
		return m, nil
	}
	var rels []string
	if mode == "list-relations" {
		if m.knownNoModel() {
			m.refuseNoModel()
			return m, nil
		}
		_, _, object := queryParts(mode, values)
		var err error
		if rels, err = m.graph.RelationsForObject(object); err != nil {
			m.setQueryError(err.Error())
			return m, nil
		}
	}
	// Carry the recorded ABAC context + contextual tuples into the rerun so an
	// ABAC verdict resolves the same way it did originally; dropping them would
	// silently flip an ALLOWED result to DENIED.
	send := m.sendQuery(mode, values, rels, qctx)
	m.leaveFields()
	return m, send
}

// queryCmd runs mode's query with vals, which are in the form's order.
// relations are the ones list-relations tests.
func (m Model) queryCmd(mode string, vals [3]string, relations []string, qctx queryCtx, gen int) tea.Cmd {
	user, relation, object := queryParts(mode, vals)
	ctx := m.queryReq
	if ctx == nil {
		ctx = m.reqCtx
	}
	// The log marks the requests with gen, so that the answer can find them.
	ctx = apilog.WithTag(ctx, gen)
	switch mode {
	case "check":
		return checkCmd(ctx, m.client, m.storeID, m.modelID, user, relation, object, qctx, gen)
	case "list-objects":
		return listObjectsCmd(ctx, m.client, m.storeID, m.modelID, object, relation, user, qctx, gen)
	case "list-users":
		return listUsersCmd(ctx, m.client, m.storeID, m.modelID, object, relation, user, qctx, gen)
	case "list-relations":
		return listRelationsCmd(ctx, m.client, m.storeID, m.modelID, user, object, relations, qctx, gen)
	}
	return nil
}

// upperFirst starts s with a capital. Only for a message whose first word is
// ours: a name that comes first keeps its case.
func upperFirst(s string) string {
	if s == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// requiredQueryFields is the message for a submit with a mode's required
// fields empty. It names the mode's own field labels, so list objects asks for
// an object type, not an object it has no field for.
func requiredQueryFields(mode string, g fga.Graph) string {
	labels, _ := queryLabels(mode, g)
	names := make([]string, 0, 3)
	for _, l := range labels[:queryFieldCount(mode)] {
		names = append(names, strings.ToLower(l))
	}
	last := len(names) - 1
	return upperFirst(strings.Join(names[:last], ", ") + " and " + names[last] + " are required")
}
