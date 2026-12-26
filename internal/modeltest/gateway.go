package modeltest

import (
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	httpmiddleware "github.com/openfga/openfga/pkg/middleware/http"
	serverErrors "github.com/openfga/openfga/pkg/server/errors"
	"google.golang.org/grpc/status"
)

// gatewayError answers an error as `openfga run` does, so a caller's mistake
// is a 400 with OpenFGA's code rather than a 500.
func gatewayError(ctx context.Context, _ *runtime.ServeMux, _ runtime.Marshaler, w http.ResponseWriter, r *http.Request, err error) {
	code := serverErrors.ConvertToEncodedErrorCode(status.Convert(err))
	httpmiddleware.CustomHTTPErrorHandler(ctx, w, r, serverErrors.NewEncodedError(code, err.Error()))
}

// serving answers /healthz as `openfga run` does. There is no gRPC health
// service to ask: the server is in this process.
func serving(w http.ResponseWriter, _ *http.Request, _ map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"SERVING"}`))
}

// localOnly refuses what a web page can send to a loopback port: a Host that is
// not this machine's (DNS rebinding) and any Origin, which the CLI never sends.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		} else {
			host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		}
		local := host == "127.0.0.1" || host == "::1" || strings.EqualFold(host, "localhost")
		if _, browser := r.Header["Origin"]; browser || !local {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"forbidden","message":"this server answers only local programs, not web pages"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
