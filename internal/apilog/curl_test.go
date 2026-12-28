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

func TestCurlKeepsAPasswordOut(t *testing.T) {
	cmd, err := Curl(Entry{
		Method:     "GET",
		URL:        "http://me:%2A%2A%2A%2A%2A%2A@api.test/stores",
		ReqHeaders: http.Header{"Authorization": {"Bearer ***redacted***"}},
	})
	require.NoError(t, err)
	assert.Equal(t, "curl -X GET 'http://api.test/stores' \\\n  -u 'me':\"$PASSWORD\"", cmd)
}

func TestCurlRefusesACutBody(t *testing.T) {
	_, err := Curl(Entry{Method: "POST", URL: "http://api.test/x", ReqCut: true})
	assert.Error(t, err)
}

// A token given as the user of a URL is a secret like a password.
func TestAUserWithoutAPasswordIsASecret(t *testing.T) {
	u, err := url.Parse("http://tok3n@localhost:8080/stores")
	require.NoError(t, err)
	masked := RedactURL(u)
	assert.NotContains(t, masked, "tok3n")
	cmd, err := Curl(Entry{Method: "GET", URL: masked, ReqHeaders: http.Header{"Authorization": {"Bearer ***redacted***"}}})
	require.NoError(t, err)
	assert.Contains(t, cmd, `-u "$USERNAME:"`)
	assert.NotContains(t, cmd, "******")
	assert.NotContains(t, cmd, "Bearer")
}
