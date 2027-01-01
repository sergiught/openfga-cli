package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
)

// modelState is the model the mapping is checked against, and the store fetch
// that may be producing the next one.
type modelState struct {
	label  string // "model ./model.fga (12 types)", "store model 01ARZ… (3 types)", "no model"
	path   string // the file in use, "" otherwise
	gen    int    // numbers the choices, so a late fetch is told from the current one
	cancel context.CancelFunc
	// fromStore is set on a model read from the store. follows is set when the
	// store's model is wanted but not there: it is read again from another store,
	// chosen in Apply, or could not be read.
	fromStore, follows bool
}

// name is the model as the top bar has it: a file by its own name, and neither
// with the count of its types.
func (m modelState) name() string {
	if m.path != "" {
		return filepath.Base(m.path)
	}
	name, _, _ := strings.Cut(m.label, " (")
	return name
}

// storeModelMsg is a store fetch finishing.
type storeModelMsg struct {
	gen   int
	model *openfga.AuthorizationModel
	err   error
}

// chooseModel settles the model to check against when nothing is chosen yet.
// A model named by flag goes first, then a model.fga beside the mapping, and
// with neither the dialog asks.
func (w *workspace) chooseModel() tea.Cmd {
	if w.opts.ModelByFlag && w.opts.LoadStoreModel != nil {
		w.modelDue = false
		return w.useModel(modelChoice{kind: modelStore})
	}
	beside := filepath.Join(filepath.Dir(w.path), "model.fga")
	if _, err := os.Stat(beside); err != nil || isModulePart(beside) {
		return w.openModelDialog()
	}
	used := w.useModel(modelChoice{kind: modelFile, path: beside})
	// What is wrong with the file has been said; the question still stands.
	if w.model.path != beside {
		return tea.Batch(used, w.openModelDialog())
	}
	w.modelDue = false
	return tea.Batch(used, w.toast("Using "+w.besideName(beside)+", found beside the file. m changes it.", false))
}

// isModulePart is whether the file at path is one module of a modular model,
// which is not to be taken for the whole.
func isModulePart(path string) bool {
	// A pipe would block the read; useModel says what is wrong with it.
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return strings.HasPrefix(line, "module ")
		}
	}
	return false
}

// besideName is the model found beside the mapping as the toast names it: the
// path it was read from, shortened as the top bar's is.
func (w *workspace) besideName(path string) string {
	if filepath.Dir(path) == "." {
		return "./" + filepath.Base(path)
	}
	return shortPath(style.SanitizeTerminal(path), w.wd, w.home, 40)
}

// openModelDialog asks which model to check against. Esc keeps the one in use.
func (w *workspace) openModelDialog() tea.Cmd {
	// While the file is broken the dialog is still owed: backing out of one
	// the user asked for with m is no answer to the one postponed at open.
	if w.loadErr == nil {
		w.modelDue = false
	}
	st := newStack(w.sess, newModelDialog(w.sess, filepath.Dir(w.path), w.opts.Store))
	return w.openOverlay(st, func(result any) tea.Cmd {
		if c, ok := result.(modelChoice); ok {
			// A choice is the answer, even over a broken file.
			w.modelDue = false
			return w.useModel(c)
		}
		return nil
	})
}

// useModel switches to the chosen model. A store model arrives later, as a
// storeModelMsg; a choice made meanwhile cancels the fetch.
func (w *workspace) useModel(c modelChoice) tea.Cmd {
	w.cancelModelFetch()
	w.model.gen++
	w.model.follows = false
	switch c.kind {
	case modelFile:
		// A pipe would block the read; a folder is no model.
		if info, err := os.Stat(c.path); err == nil && !info.Mode().IsRegular() {
			return w.modelFailed("could not read the model: " + c.path + " is not a regular file")
		}
		raw, err := os.ReadFile(c.path)
		if err != nil {
			return w.modelFailed("could not read the model: " + err.Error())
		}
		lm, err := modeltest.LoadModelBytes(raw)
		if err != nil {
			return w.modelFailed("could not read the model: " + err.Error())
		}
		ix := mapping.IndexModel(lm.SDK)
		if ix.Empty() {
			// Checking against no types would pass every mapping; the CLI refuses it too.
			return w.modelFailed("could not read the model: " + c.path + " defines no types")
		}
		return w.modelChanged(ix, w.fileLabel(c.path, ix), c.path)
	case modelStore:
		if w.opts.LoadStoreModel == nil {
			return w.modelFailed("could not read the store model: no store is configured")
		}
		ctx, cancel := context.WithCancel(w.ctx)
		w.model.cancel = cancel
		w.busy++
		gen, load := w.model.gen, w.opts.LoadStoreModel
		fetch := func() tea.Msg {
			m, err := load(ctx)
			return storeModelMsg{gen: gen, model: m, err: err}
		}
		return tea.Batch(w.spin.Tick, fetch)
	}
	return w.modelChanged(nil, noModel, "")
}

// storeModelArrived applies a finished fetch unless a later choice replaced it.
func (w *workspace) storeModelArrived(msg storeModelMsg) tea.Cmd {
	w.busy--
	if msg.gen != w.model.gen {
		return nil
	}
	w.model.cancel = nil
	if msg.err != nil || msg.model == nil {
		err := msg.err
		if err == nil {
			err = fmt.Errorf("the store has no model")
		}
		if w.model.follows {
			return w.modelFailed(fmt.Sprintf("could not read the model of store %s: %s. Checking without a model",
				w.storeLabel(), err))
		}
		// With no other model in use, the next store chosen may have one.
		w.model.follows = w.sess.Index == nil
		return w.modelFailed("could not read the store model: " + err.Error())
	}
	ix := mapping.IndexModel(msg.model)
	label := "store model"
	if msg.model.ID != "" {
		label += " " + msg.model.ID
	}
	changed := w.modelChanged(ix, fmt.Sprintf("%s (%s)", label, mapping.Plural(len(ix.Types), "type")), "")
	w.model.fromStore = true
	if w.model.follows {
		return tea.Batch(changed, w.done("Checking against the model of store "+w.storeLabel()))
	}
	return changed
}

// storeChanged makes the store model the one of a, the store now chosen: the
// dialog's row names it and reads from it, and a model of the store before,
// loaded or on its way, is read again. A model from a file stays.
func (w *workspace) storeChanged(a *ApplyTarget) tea.Cmd {
	w.opts.LoadStoreModel = a.LoadModel
	// --model-id named a model of the configured store.
	w.opts.ModelByFlag = false
	w.opts.Store = ""
	if a.LoadModel != nil {
		w.opts.Store = fmt.Sprintf("profile %s, store %s", a.Profile, w.storeLabel())
	}
	var dropped tea.Cmd
	switch {
	case w.model.fromStore:
		dropped = w.modelChanged(nil, noModel, "")
	case w.model.cancel == nil && !w.model.follows:
		return nil
	}
	read := w.useModel(modelChoice{kind: modelStore})
	w.model.follows = true
	return tea.Batch(dropped, read)
}

// modelFailed says why the choice cannot be used. The model in use stays.
func (w *workspace) modelFailed(text string) tea.Cmd {
	if w.sess.Index != nil {
		return w.toast(text+"; still checking against "+w.model.label, true)
	}
	return tea.Batch(w.toast(text, true), w.modelChanged(nil, noModel, ""))
}

// fileLabel names a model file the way the mapping sits beside it.
func (w *workspace) fileLabel(path string, ix *mapping.ModelIndex) string {
	name := path
	if filepath.Dir(path) == filepath.Dir(w.path) {
		name = "./" + filepath.Base(path)
	}
	return fmt.Sprintf("model %s (%s)", name, mapping.Plural(len(ix.Types), "type"))
}

// modelChanged makes ix the model in use. The shown pane re-reads it now and
// the others when switchTo shows them: each resume can run samples, up to a
// second apiece, on the goroutine that draws the screen. Check runs at once:
// the answer is what the user asked for, not an edit to settle. While an
// overlay's answer is handled, the pane is resumed once it is on screen again.
func (w *workspace) modelChanged(ix *mapping.ModelIndex, label, path string) tea.Cmd {
	w.sess.Index = ix
	w.model.fromStore = false
	w.model.label, w.model.path = label, path
	var cmd tea.Cmd
	if !w.closing {
		cmd = w.switchTo(w.active)
	}
	w.runCheck()
	return cmd
}

// cancelModelFetch stops a store fetch in flight.
func (w *workspace) cancelModelFetch() {
	if w.model.cancel != nil {
		w.model.cancel()
		w.model.cancel = nil
	}
}

// modelName is the model as Check words it, "" when there is none.
func (w *workspace) modelName() string {
	if w.sess.Index == nil {
		return ""
	}
	return style.SanitizeTerminal(w.model.label)
}
