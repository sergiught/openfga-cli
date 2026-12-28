package playground

import (
	"errors"
	"io"
	"net"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
)

// A delete that fails once the connection is known to be lost is still said:
// the header says only that the connection is lost.
func TestAFailedWriteWhileTheConnectionIsLostIsSaid(t *testing.T) {
	dial := &net.OpError{Op: "dial", Err: errors.New("refused")}
	cut := io.ErrUnexpectedEOF
	for name, tc := range map[string]struct {
		msg  func(Model) tea.Msg
		want []string
	}{
		"delete a tuple, never sent": {func(m Model) tea.Msg {
			return tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), deleted: true, err: dial}
		}, []string{"Could not delete the tuple: Can't reach"}},
		"delete a tuple, maybe sent": {func(m Model) tea.Msg {
			return tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), deleted: true, err: cut}
		}, []string{"Could not delete the tuple:", "may or may not have arrived"}},
		"delete a store": {func(m Model) tea.Msg {
			return storeDeletedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.storeDeleteGen), id: m.storeID, err: dial}
		}, []string{"Could not delete the store: Can't reach"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := openStore(t, secTuples)
			m.connLost, m.tupleMutating, m.storeDeleting = true, true, true
			tm, _ := m.Update(tc.msg(m))
			for _, want := range tc.want {
				assert.Contains(t, toastWords(tm.(Model)), want)
			}
		})
	}
}
