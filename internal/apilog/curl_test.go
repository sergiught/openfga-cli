package apilog

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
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

// The capture does not tell a user with a password from a token alone.
func TestCurlAsksForTheUserAndPasswordOfTheAddress(t *testing.T) {
	for _, address := range []string{"http://ann:s3cret@api.test/stores", "http://t0ken@api.test/stores"} {
		u, err := url.Parse(address)
		require.NoError(t, err)
		cmd, err := Curl(Entry{
			Method:     "GET",
			URL:        RedactURL(u),
			ReqHeaders: http.Header{"Authorization": {"Bearer ***redacted***"}},
		})
		require.NoError(t, err)
		assert.Equal(t, "curl -X GET 'http://api.test/stores' \\\n  -u \"$USERNAME:$PASSWORD\"", cmd)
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
