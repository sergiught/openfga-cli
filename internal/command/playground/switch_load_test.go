package playground

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreSwitchFromThePaletteLoadsOnce(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	require.NoError(t, err)

	requests := func(sec section) int {
		m := newTestModel().(Model)
		m.client, m.section = cl, sec
		m = openPaletteOn(t, m)
		mu.Lock()
		paths = nil
		mu.Unlock()
		_, cmd := pickPalette(t, m, "Store: other")
		collectMsgs(cmd)
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, p := range paths {
			if strings.HasSuffix(p, "/stores/store-2/authorization-models") {
				n++
			}
		}
		return n
	}
	want := requests(secStores)
	require.Positive(t, want)
	for _, sec := range []section{secProfiles, secModel, secTuples, secChanges, secQuery, secAssertions, secTestResults, secAPILogs} {
		assert.Equal(t, want, requests(sec), sectionNames[sec])
	}
}
