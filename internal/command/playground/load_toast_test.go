package playground

import (
	"io"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
)

func TestTheToastOfAFailedLoadNamesIt(t *testing.T) {
	m := openStore(t, secTuples)
	m = sized(t, m, 150, 42)
	for what, msg := range map[string]func(Model) tea.Msg{
		"stores": func(m Model) tea.Msg { return storesLoadedMsg{gen: m.storesGen, err: io.ErrUnexpectedEOF} },
		"model": func(m Model) tea.Msg {
			return modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, err: io.ErrUnexpectedEOF}
		},
		"models": func(m Model) tea.Msg {
			return modelsListedMsg{storeID: m.storeID, gen: m.modelsGen, err: io.ErrUnexpectedEOF}
		},
		"tuples": func(m Model) tea.Msg {
			return tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, err: io.ErrUnexpectedEOF}
		},
		"changes": func(m Model) tea.Msg {
			return changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, err: io.ErrUnexpectedEOF}
		},
		"assertions": func(m Model) tea.Msg {
			return assertionsLoadedMsg{storeID: m.storeID, modelID: m.modelID, gen: m.assertLoadGen, err: io.ErrUnexpectedEOF}
		},
	} {
		got := feed(t, m, msg(m))
		assert.Contains(t, toastWords(got), "Could not load the "+what+": ", what)
		got.toasts.Drop(loadToast)
	}
}
