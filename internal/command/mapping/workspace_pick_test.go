package mapping

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"charm.land/log/v2"
	"github.com/openfga/mapper/language"
	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// A model belongs to its store: the one configured, by profile, flag or
// environment, goes with no request to another store, nor on the command that
// resumes there.
func TestAnotherStoreGetsNoModelOfTheConfiguredOne(t *testing.T) {
	const (
		storeB = "01BX5ZZKBKACTAV9WEVGEMMVRZ"
		modelA = "01CX5ZZKBKACTAV9WEVGEMMVRZ"
		modelB = "01DX5ZZKBKACTAV9WEVGEMMVRZ"
	)
	for name, set := range map[string]func(*testing.T, *cli.CLI, *config.Profile, *cobra.Command){
		"profile": func(_ *testing.T, _ *cli.CLI, p *config.Profile, _ *cobra.Command) { p.ModelID = modelA },
		"environment": func(t *testing.T, _ *cli.CLI, _ *config.Profile, _ *cobra.Command) {
			t.Setenv("OPENFGA_MODEL_ID", modelA)
		},
		"flag": func(_ *testing.T, c *cli.CLI, _ *config.Profile, cmd *cobra.Command) {
			c.Overrides.ModelID = modelA
			cmd.Flags().String("model-id", "", "")
			_ = cmd.Flags().Set("model-id", modelA)
		},
	} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			var mu sync.Mutex
			var wrote []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(r.URL.Path, "/write"):
					body, _ := io.ReadAll(r.Body)
					mu.Lock()
					wrote = append(wrote, string(body))
					mu.Unlock()
					_, _ = w.Write([]byte(`{}`))
				case strings.HasSuffix(r.URL.Path, "/authorization-models"):
					_, _ = w.Write([]byte(`{"authorization_models":[{"id":"` + modelB + `","schema_version":"1.1"}]}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			c := cli.New(log.New(io.Discard), config.New(), "test")
			cmd := &cobra.Command{}
			p := config.Profile{APIURL: srv.URL, StoreID: applyStoreID}
			set(t, c, &p, cmd)
			c.Config.Set("default", p)
			opts := New(c).workspaceOptions(cmd, nil)
			tuples := []language.Tuple{{User: "user:a", Relation: "member", Object: "team:x"}}
			write := func(id string) (body, resume string) {
				t.Helper()
				target, why := opts.UseStore(id)
				if target == nil {
					t.Fatal(why)
				}
				if err := target.Writer.Write(t.Context(), tuples, nil); err != nil {
					t.Fatal(err)
				}
				mu.Lock()
				defer mu.Unlock()
				return wrote[len(wrote)-1], target.Resume("m.yaml", "", 2)
			}

			// Stopped before any write, the model was never read.
			if target, _ := opts.UseStore(storeB); !strings.HasSuffix(target.Resume("m.yaml", "", 2), " --model-id MODEL_ID") {
				t.Errorf("resume before a write = %q", target.Resume("m.yaml", "", 2))
			}
			if target, _ := opts.UseStore(storeB); target.ListModels != "ofga model list --store-id "+storeB {
				t.Errorf("lists the models with %q", target.ListModels)
			}
			body, resume := write(storeB)
			if strings.Contains(body, "authorization_model_id") {
				t.Errorf("the write to the other store names a model: %s", body)
			}
			if strings.Contains(resume, modelA) || !strings.HasSuffix(resume, "--store-id "+storeB+" --model-id "+modelB) {
				t.Errorf("resume = %q, want the other store and its latest model", resume)
			}
			other, _ := opts.UseStore(storeB)
			if m, err := other.LoadModel(t.Context()); err != nil || m.ID != modelB {
				t.Errorf("the other store's model = %v, %v", m, err)
			}
			body, resume = write(applyStoreID)
			if !strings.Contains(body, modelA) {
				t.Errorf("the configured store lost its model: %s", body)
			}
			if strings.Contains(resume, "--store-id") {
				t.Errorf("resume = %q for the configured store", resume)
			}
		})
	}
}
