package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/modeltest"
)

const (
	pickFirst = `model
  schema 1.1

type user

type folder
  relations
    define owner: [user]

type document
  relations
    define viewer: [user]
`
	pickSecond = `model
  schema 1.1

type user

type folder
  relations
    define owner: [user]

type document
  relations
    define viewer: [user, user:*]
`
	pickThird = `model
  schema 1.1

type billing

type user

type folder

type document
  relations
    define viewer: [user]
`
)

// modelVersion is the model in dsl under id.
func modelVersion(t *testing.T, id, dsl string) openfga.AuthorizationModel {
	t.Helper()
	lm, err := modeltest.LoadModelBytes([]byte(dsl))
	require.NoError(t, err)
	lm.SDK.ID = id
	return *lm.SDK
}

// picking is the picker open over the versions, newest first, with the one
// named open on screen.
func picking(t *testing.T, w, h int, open string, capped bool, before *openfga.AuthorizationModel, versions ...openfga.AuthorizationModel) Model {
	t.Helper()
	m := switched(t)
	m = feed(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	m = feed(t, m, modelLoadedMsg{gen: m.modelGen, modelID: open, dsl: pickThird, older: true})
	m = press(t, m, "m")
	return feed(t, m, modelsListedMsg{storeID: m.storeID, gen: m.modelsGen, models: versions, capped: capped, before: before})
}

func threeVersions(t *testing.T) []openfga.AuthorizationModel {
	t.Helper()
	return []openfga.AuthorizationModel{modelVersion(t, "v3", pickThird), modelVersion(t, "v2", pickSecond), modelVersion(t, "v1", pickFirst)}
}

// noted is the box's text from the note on, on one line.
func noted(m Model) string {
	box := strings.Join(boxText(m), "\n")
	_, note, found := strings.Cut(box, "Since the version before:")
	if !found {
		return ""
	}
	note, _, _ = strings.Cut(note, "Load")
	return strings.Join(strings.Fields(note), " ")
}

func TestPickerSaysWhatAVersionChanged(t *testing.T) {
	m := picking(t, 141, 38, "v2", false, nil, threeVersions(t)...)

	assert.Contains(t, noted(m), "+ type billing ~ document#viewer − folder#owner")

	m = press(t, m, "down")
	assert.Contains(t, noted(m), "~ document#viewer")
	assert.NotContains(t, noted(m), "billing")

	m = press(t, m, "down")
	assert.Contains(t, strings.Join(boxText(m), "\n"), "The first version.")
	assert.Empty(t, noted(m))
}

func TestPickerCountsTheChangesThatDoNotFit(t *testing.T) {
	m := picking(t, 48, 24, "v2", false, nil, threeVersions(t)...)

	got := noted(m)
	assert.Contains(t, got, "+ type billing")
	assert.Regexp(t, `\+\d more`, got)
	assert.NotContains(t, got, "folder#owner")
}

func TestPickerStaysInPlaceFromRowToRow(t *testing.T) {
	m := picking(t, 141, 38, "v2", false, nil, threeVersions(t)...)
	was := len(boxText(m))
	for range 2 {
		m = press(t, m, "down")
		assert.Len(t, boxText(m), was)
	}
}

func TestPickerComparesTheLastListedWithTheOneBeyond(t *testing.T) {
	v := threeVersions(t)
	m := picking(t, 141, 38, "v3", true, &v[2], v[0], v[1])

	m = press(t, m, "down")

	assert.Contains(t, noted(m), "~ document#viewer")
	assert.NotContains(t, plainView(m), "The first version.")
}

func TestLoadingTheVersionsKeepsTheOneBeyondTheList(t *testing.T) {
	ids := make([]string, modelsDisplayCap+1)
	for i := range ids {
		ids[i] = "01JF" + strings.Repeat("0", 18) + itoa(1000+modelsDisplayCap-i)
	}
	m := modelChoice(t, &versionStore{ids: ids}, ids[0])
	m = openPicker(t, m)
	for range modelsDisplayCap - 1 {
		m, _ = m.Update(key("down"))
	}

	got := strings.Join(boxText(m.(Model)), "\n")
	assert.Contains(t, got, "Since the version before:")
	assert.NotContains(t, got, "The first version.")
}

func TestPickerSaysNothingAboutAVersionItCannotRead(t *testing.T) {
	m := picking(t, 141, 38, "v2", false, nil, openfga.AuthorizationModel{ID: "v3"}, modelVersion(t, "v2", pickSecond))

	got := strings.Join(boxText(m), "\n")
	assert.NotContains(t, got, "Since the version before:")
	assert.NotContains(t, got, "reading")
}

func TestPickerOffersNoLoadForTheOpenVersion(t *testing.T) {
	m := picking(t, 141, 38, "v3", false, nil, threeVersions(t)...)

	box := strings.Join(boxText(m), "\n")
	assert.Contains(t, box, "open now")
	assert.NotContains(t, box, "Load")
	assert.Contains(t, box, "Close")
	assert.Contains(t, statusRow(m), "↵ close")
	assert.NotContains(t, statusRow(m), "↵ load")

	other := press(t, m, "down")
	assert.Contains(t, strings.Join(boxText(other), "\n"), "Load")
	assert.Contains(t, statusRow(other), "↵ load")
	m = press(t, other, "up") // the list is shared with the copy above

	closed, cmd := send(t, m, key("enter"))
	assert.NotContains(t, plainView(closed), "Switch model")
	for _, msg := range collectMsgs(cmd) {
		_, loaded := msg.(modelLoadedMsg)
		assert.False(t, loaded, "the open version was read again")
	}
	assert.Equal(t, m.modelGen, closed.modelGen)
}

// While another version is on its way, picking the open one is how to stay.
func TestPickerStillLoadsTheOpenVersionWhileAnotherIsOnItsWay(t *testing.T) {
	m := picking(t, 141, 38, "v3", false, nil, threeVersions(t)...)
	m = press(t, m, "down")
	m = press(t, m, "enter")
	m = press(t, m, "m")
	m = feed(t, m, modelsListedMsg{storeID: m.storeID, gen: m.modelsGen, models: threeVersions(t)})
	m = press(t, m, "up")

	assert.Contains(t, strings.Join(boxText(m), "\n"), "Load")
	gen := m.modelGen
	m = press(t, m, "enter")
	assert.Greater(t, m.modelGen, gen)
}
