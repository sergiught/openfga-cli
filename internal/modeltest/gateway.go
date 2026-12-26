package modeltest

import (
	"context"
	"net/http"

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
