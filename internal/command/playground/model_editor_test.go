package playground

import (
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	transformer "github.com/openfga/language/pkg/go/transformer"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestDSLTransformsToWriteRequest(t *testing.T) {
	dsl := "model\n  schema 1.1\ntype user\ntype document\n  relations\n    define viewer: [user]"
	js, err := transformer.TransformDSLToJSON(dsl)
	if err != nil {
		t.Fatal(err)
	}
	var req openfga.WriteAuthorizationModelRequest
	if err := json.Unmarshal([]byte(js), &req); err != nil {
		t.Fatal(err)
	}
	if req.SchemaVersion != "1.1" {
		t.Errorf("schema = %q, want \"1.1\"", req.SchemaVersion)
	}
	if len(req.TypeDefinitions) != 2 {
		t.Errorf("types = %d, want 2", len(req.TypeDefinitions))
	}
}

func TestModelEditorOpensAndCloses(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("3"))     // Model section
	m, _ = m.Update(key("enter")) // descend into the panel
	m, _ = m.Update(key("e"))     // open editor
	if !m.(Model).editorOpen {
		t.Fatal("e should open the editor")
	}
	if strings.TrimSpace(m.(Model).viewString()) == "" {
		t.Fatal("editor view empty")
	}
	m, _ = m.Update(key("esc")) // insert → normal mode
	if !m.(Model).editorOpen {
		t.Fatal("esc in insert mode should only leave insert mode")
	}
	m, _ = m.Update(key("esc"))
	if m.(Model).editorOpen {
		t.Error("esc in normal mode should close the unchanged editor")
	}
}

func TestModelEditorPreFillsWithModelDSL(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("3"))     // Model section
	m, _ = m.Update(key("enter")) // descend into the panel
	// Pre-load a DSL string into modelDSL
	mod := m.(Model)
	mod.modelDSL = "model\n  schema 1.1\ntype user\n"
	m = mod
	m, _ = m.Update(key("e")) // open editor
	mm := m.(Model)
	val := mm.editor.Value()
	if !strings.Contains(val, "schema 1.1") {
		t.Errorf("editor should be pre-filled with model DSL, got: %q", val)
	}
}

func TestModelEditorFallsBackToTemplate(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("3"))     // Model section
	m, _ = m.Update(key("enter")) // descend into the panel
	// Ensure no DSL pre-fill
	mod := m.(Model)
	mod.modelDSL = ""
	m = mod
	m, _ = m.Update(key("e")) // open editor
	mm := m.(Model)
	val := mm.editor.Value()
	if !strings.Contains(val, "schema 1.1") {
		t.Errorf("editor template should contain schema 1.1, got: %q", val)
	}
	if !strings.Contains(val, "document") {
		t.Errorf("editor template should contain document type, got: %q", val)
	}
}

func TestModelEditorApplyErrorKeepsEditorOpen(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("3"))
	m, _ = m.Update(key("enter")) // descend into the panel
	m, _ = m.Update(key("e"))
	if !m.(Model).editorOpen {
		t.Fatal("editor should be open")
	}
	// Simulate a DSL error response
	m, _ = m.Update(modelAppliedMsg{err: fmt.Errorf("syntax error at line 1"), modelID: ""})
	if !m.(Model).editorOpen {
		t.Error("editor should stay open on error")
	}
	if m.(Model).editorErr == "" {
		t.Error("editorErr should be set on error")
	}
}

// A press on a section with the DSL editor open goes there, unless the editor
// holds edits: then it asks first, and keeps the editor until answered.
func TestNavClickWithModelEditorOpen(t *testing.T) {
	configtest.Isolate(t)
	for _, edited := range []bool{false, true} {
		tm := newTestModel()
		tm, _ = tm.Update(key("3"))     // Model section
		tm, _ = tm.Update(key("enter")) // descend into the panel
		tm, _ = tm.Update(key("e"))     // open the editor
		m := sized(t, tm.(Model), 140, 32)
		require.True(t, m.editorOpen)
		if edited {
			for _, k := range []string{"i", "x", "esc"} {
				m = press(t, m, k)
			}
		}

		m = clickID(t, m, nav(secProfiles))
		if !edited {
			assert.Equal(t, secProfiles, m.section)
			assert.False(t, m.editorOpen)
			continue
		}
		assert.Equal(t, secModel, m.section, "unsaved edits keep the section")
		assert.True(t, m.editorOpen, "a nav click is not a discard")
		assert.Contains(t, seen(m), "Discard the edits?")
		assert.Contains(t, seen(m), "The changes to the model are not applied yet.")
	}
}

func TestModelEditorApplySuccessClosesEditor(t *testing.T) {
	// No assertions to leave behind, so that applying asks nothing.
	tm, _ := newTestModel().Update(assertionsLoadedMsg{modelID: "model-1"})
	m := tm
	m, _ = m.Update(key("3"))
	m, _ = m.Update(key("enter")) // descend into the panel
	m, _ = m.Update(key("e"))
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	mod := m.(Model)
	m, _ = m.Update(modelAppliedMsg{origin: mod.mutationOrigin(mod.storeID, mod.modelID, mod.modelApplyGen), modelID: "new-model-id"})
	if m.(Model).editorOpen {
		t.Error("editor should close on success")
	}
}
