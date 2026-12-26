package playground

import (
	"cmp"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

func profilesUI() sectionUI {
	return sectionUI{noun: "profile", actions: profileActions, body: profilesBody, panel: profilesPanel, keys: profilesKeys}
}

func profileActions() []action {
	return append([]action{
		detailTab,
		listRows("↑↓", "move"),
		{key: "enter", label: "switch", name: "Switch to the profile", words: "use", help: [2]string{"↵", "switch to profile"}, on: onSelected, at: inPanel, main: true, when: profileSwitchable},
		{key: "a", label: "add", name: "Add profile", words: "new create", help: [2]string{"a", "add"}, at: inTitle, main: true, anywhere: func(Model) bool { return true }},
		{key: "e", label: "edit", name: "Edit the profile", words: "change", help: [2]string{"e", "edit"}, on: onSelected, at: inPanel, when: profileEditable},
		{key: "d", label: "delete", name: "Remove the profile", words: "delete", help: [2]string{"d", "delete"}, on: onSelected, at: inPanel, danger: true, when: profileRemovable},
		filterRows("filter"),
	}, compactToggle(wide)...)
}

func profileEditable(m Model) bool { return !m.profileIsFixed() }

// profileRemovable is false where removing could only refuse.
func profileRemovable(m Model) bool {
	it, ok := m.profilesList.Selected()
	return profileEditable(m) && (!ok || it.ID != m.profile)
}

// profileSwitchable is false where switching would only say "already on".
func profileSwitchable(m Model) bool {
	it, ok := m.profilesList.Selected()
	return !ok || it.ID != m.profile || it.ID != m.ephemeralProfile && it.ID != m.cli.Config.Active
}

// profileTableMin is the narrowest list the Profiles and Stores tables stand
// in; below it their rows are drawn as title and description.
const profileTableMin = 58

// capName keeps one long name from taking the other columns' places: where the
// columns do not all fit in a list width cells wide, the one at name asks for
// two fifths of it at most, and for less where that keeps them all.
func capName(cols []uilist.Column, name, width int) []uilist.Column {
	others := 2 * len(cols) // the gaps, and the selection's gutter
	for i, c := range cols {
		if i != name {
			others += c.Min
		}
	}
	two := width * 2 / 5
	if asked := cols[name].Min; asked > two && others+asked > width {
		cols[name].Min = max(min(two, width-others), width/4, len("Name"))
	}
	return cols
}

// setProfileColumns sizes the table to what the rows hold.
func (m *Model) setProfileColumns(items []uilist.Item) {
	nameW, urlW, signW := len("Name"), len("API URL"), len("Sign-in")
	for _, it := range items {
		nameW = max(nameW, lipgloss.Width(it.Cells[1]))
		urlW = max(urlW, lipgloss.Width(it.Cells[2]))
		signW = max(signW, lipgloss.Width(it.Cells[3]))
	}
	m.profilesList.SetColumns(capName([]uilist.Column{
		{Min: 1, Tint: style.Green},
		{Title: "Name", Min: nameW, Weight: 1},
		{Title: "API URL", Min: min(urlW, 40), Weight: 2, Drop: 3, Tint: style.Muted, Lit: style.Fg},
		{Title: "Sign-in", Min: signW, Drop: 1, Tint: style.Muted},
		{Title: "Store", Min: 11, Drop: 2, Tint: style.Muted},
	}, 1, m.profilesList.Model.Width()))
}

// profileCells are a row's cells: the active mark, name, URL, sign-in method
// and store.
func profileCells(active bool, name, url, method, storeID string) []string {
	return []string{activeMark(active), name, url, cmp.Or(method, config.AuthNone), orDash(midElide(safeText(storeID)))}
}

func profilesBody(m Model, _, _ int) string { return m.profilesList.View() }

func profilesPanel(m Model, w, _ int) *shell.Panel {
	title, card := m.profilePreview()
	return textPanel(title, card, w)
}

func profilesKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	switch key {
	case "v":
		return handled(m.toggleCompact())
	case "enter":
		if it, ok := m.profilesList.Selected(); ok {
			// Hoisted: switchProfile reaches activateResolved, which renews
			// reqCtx. Losing that mutation would leave the model holding a
			// cancelled context — every later read would fail instantly and
			// staleCancel would drop it silently. See TUI-F8.
			cmd := m.switchProfile(it.ID)
			return handled(m, cmd)
		}
	case "a":
		return handled(m.enterForm(formAddProfile))
	case "e":
		if it, ok := m.profilesList.Selected(); ok {
			if it.ID == m.ephemeralProfile {
				cmd := m.wbStatus(toast.Info, "The "+it.ID+" profile ends when you quit, so it can't be edited.")
				return handled(m, cmd)
			}
			p, _ := m.cli.Config.Get(it.ID)
			auth := p.ResolvedAuth()
			m.profileEditName = it.ID
			m.profileAuthMethod = auth.Method
			if m.profileAuthMethod == "" {
				m.profileAuthMethod = config.AuthNone
			}
			nm, cmd := m.enterForm(formEditProfile)
			mm := nm.(Model)
			mm.form.SetValues(profileFormValues(false, p.APIURL, p.StoreID, p.ModelID, auth))
			return handled(mm, cmd)
		}
		return handled(m, nil)
	case "d":
		if it, ok := m.profilesList.Selected(); ok {
			id := it.ID
			if id == m.ephemeralProfile {
				m.status = "The " + id + " profile ends when you quit, so it can't be removed."
				return handled(m, m.toasts.Push(toast.Error, m.status))
			}
			if id == m.profile {
				m.status = "Can't remove the active profile " + id + ". Switch first."
				return handled(m, m.toasts.Push(toast.Error, m.status))
			}
			m.confirm = &confirmAction{
				title:   "Remove this profile?",
				action:  "Remove profile",
				subject: id,
				detail:  "Its saved credentials are deleted.",
				run: func(m *Model) tea.Cmd {
					prev, _ := m.cli.Config.Get(id)
					if err := m.cli.Config.Remove(id); err != nil {
						return m.toastErr("remove the profile", err)
					}
					saved, err := m.saveConfigWithSecretCleanup(id, true, prev.Auth.ConfiguredSecretFields()...)
					if err != nil {
						if saved {
							m.populateProfiles()
							m.status = "Profile removed, but saved credentials could not be deleted: " + err.Error()
							return m.toasts.Push(toast.Error, m.status)
						}
						// Roll back the in-memory removal so the profile list stays
						// consistent with what's actually on disk, and don't claim
						// success.
						m.cli.Config.Set(id, prev)
						return m.configSaveErrCmd(err)
					}
					m.populateProfiles()
					m.status = "Removed profile " + id + "."
					return m.toasts.Push(toast.Success, m.status)
				},
			}
		}
		return handled(m, nil)
	}
	return m, nil, false
}

// activeMark is the sign of the profile or store in use, nothing for another.
func activeMark(active bool) string {
	switch {
	case !active:
		return ""
	case icons.Current() == icons.ModeOff:
		return ">" // "*" is the seeded profile's badge
	}
	return "●"
}
