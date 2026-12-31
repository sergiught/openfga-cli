package apilog

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCurlRunsInAShell sends a captured request again by running the text in a
// real shell, with a body and headers full of what a shell would act on.
func TestCurlRunsInAShell(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	var got *http.Request
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got, body = r.Clone(r.Context()), string(b)
	}))
	defer srv.Close()

	sent := "{\"user\":\"it's $HOME `id` $(id) \\\\ \\\"x\\\"\",\n \"at\":\"@file\"}\n!"
	e := Entry{
		Method: "POST",
		URL:    srv.URL + "/stores/1/check?a=$HOME&b='",
		ReqHeaders: redactHeaders(http.Header{
			"Authorization": {"Bearer very-secret-token"},
			"X-Gate-Secret": {"very-secret-header"},
			"Content-Type":  {"application/json"},
			"X-Note":        {"a 'quoted' `id` $HOME"},
		}, []string{"X-Gate-Secret"}),
		ReqBody: []byte(sent),
	}
	cmd, err := Curl(e)
	require.NoError(t, err)
	assert.NotContains(t, cmd, "very-secret")
	assert.Contains(t, cmd, `-H "Authorization: Bearer $TOKEN"`)
	assert.Contains(t, cmd, `-H "X-Gate-Secret: $HEADER_X_GATE_SECRET"`)

	sh := exec.Command("sh", "-c", cmd)
	sh.Env = append(os.Environ(), "TOKEN=t0ken", "HEADER_X_GATE_SECRET=g4te")
	out, err := sh.CombinedOutput()
	require.NoError(t, err, "%s\n%s", out, cmd)
	require.NotNil(t, got)
	assert.Equal(t, "POST", got.Method)
	assert.Equal(t, sent, body)
	assert.Equal(t, "Bearer t0ken", got.Header.Get("Authorization"))
	assert.Equal(t, "g4te", got.Header.Get("X-Gate-Secret"))
	assert.Equal(t, "a 'quoted' `id` $HOME", got.Header.Get("X-Note"))
	assert.Equal(t, "application/json", got.Header.Get("Content-Type"))
	assert.Equal(t, "$HOME", got.URL.Query().Get("a"))
}

// Go sends the user and password of an address only where no token is set.
func TestCurlSignsInAsTheRequestDid(t *testing.T) {
	for _, tc := range []struct{ name, token, want string }{
		{"by the address", "", `-u "$API_USER:$API_PASSWORD"`},
		{"by a token, whatever the address holds", "t0ken", `-H "Authorization: Bearer $TOKEN"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.NotFoundHandler())
			defer srv.Close()
			rec := NewRecorder(1)
			req, err := http.NewRequest(http.MethodGet, strings.Replace(srv.URL, "//", "//ann:s3cret@", 1)+"/stores", nil)
			require.NoError(t, err)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			client := http.Client{Transport: Transport(http.DefaultTransport, rec, srv.URL, nil)}
			resp, err := client.Do(req)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())

			cmd, err := Curl(rec.All()[0])
			require.NoError(t, err)
			assert.Equal(t, "curl -X GET '"+srv.URL+"/stores' \\\n  "+tc.want, cmd)
		})
	}
}

func TestCurlRefusesAHiddenAddress(t *testing.T) {
	_, err := Curl(Entry{Method: "GET", URL: HiddenURL})
	assert.Error(t, err)
}

func TestMaskedNamesTheAddressAndTheFields(t *testing.T) {
	u, err := url.Parse("http://api.test/stores?page_size=5&key=s3cret")
	require.NoError(t, err)
	assert.Equal(t, []string{"the address", "client_secret"}, Masked(Entry{URL: RedactURL(u), ReqBody: []byte(`{"client_secret":"******"}`)}))
	assert.Empty(t, Masked(Entry{URL: "http://api.test/stores?page_size=5"}))
}

func TestCurlRefusesACutBody(t *testing.T) {
	_, err := Curl(Entry{Method: "POST", URL: "http://api.test/x", ReqCut: true})
	assert.Error(t, err)
}
