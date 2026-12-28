package playground

import (
	"errors"
	"strings"
	"testing"
)

// A copy that fails behind a filter being typed still says what it left behind.
func TestACopyThatFailsBehindAFilterSaysNothingWasCopied(t *testing.T) {
	m := sizedModel(t, 140, 40)
	m.storeID = "store-1"
	tm, _ := m.Update(key("2")) // Stores
	tm, _ = tm.Update(key("/"))
	m = tm.(Model)
	if !m.filterTyping() {
		t.Fatal("no filter is being typed")
	}
	m.assertionsWriting = true
	tm, _ = m.Update(assertionsWrittenMsg{
		origin: m.mutationOrigin("store-1", "model-1", m.assertionWriteGen), modelID: "model-1",
		copying: true, err: errors.New("the disk is full"),
	})
	view := strings.Join(strings.Fields(plainView(tm.(Model))), " ")
	if !strings.Contains(view, "Nothing was copied") {
		t.Errorf("view: %s", view)
	}
}
