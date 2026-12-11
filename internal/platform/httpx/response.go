// Package httpx holds the HTTP conventions every handler follows: one success shape
// ({"data": ...}), one error shape ({"error": {"code", "message", "details"}}) and
// pagination. Request binding and validation are done by huma from struct tags.
package httpx

import (
	"errors"
	"net/http"
	"sync"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/gin-gonic/gin"
)

// Data is the body of every successful JSON response.
type Data[T any] struct {
	Data T `json:"data"`
}

// Response is the output type of every JSON operation: huma writes Body as the response body.
type Response[T any] struct {
	Body Data[T]
}

// OK wraps v as {"data": v}. The status comes from the operation (DefaultStatus),
// so the same helper serves 200 and 201.
func OK[T any](v T) *Response[T] {
	return &Response[T]{Body: Data[T]{Data: v}}
}

// ErrorBody is what a client sees inside {"error": ...}.
type ErrorBody struct {
	Code    string            `json:"code" doc:"Stable machine-readable error code" example:"NOT_FOUND"`
	Message string            `json:"message" doc:"Human-readable message" example:"setting not found"`
	Details []apperror.Detail `json:"details,omitempty" doc:"One entry per invalid input"`
}

// ErrorResponse is the body of every error response. It is also the error model huma
// documents in the OpenAPI spec, so the docs show exactly what clients receive.
type ErrorResponse struct {
	Body ErrorBody `json:"error"`

	status int
	cause  error // logged, never serialized
}

// GetStatus implements huma.StatusError.
func (e *ErrorResponse) GetStatus() int { return e.status }

// Unwrap exposes the internal cause to errors.Is / errors.As.
func (e *ErrorResponse) Unwrap() error { return e.cause }

// Error implements error; it includes the cause, so it is meant for logs only.
func (e *ErrorResponse) Error() string {
	if e.cause != nil {
		return e.Body.Message + ": " + e.cause.Error()
	}
	return e.Body.Message
}

var setupOnce sync.Once

// Setup installs the error conventions into huma for the whole process. Call it before
// the first operation is registered (server.New does). Safe to call more than once.
func Setup() {
	setupOnce.Do(func() {
		huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
			return fromFramework(status, msg, errs)
		}
		huma.NewErrorWithContext = func(_ huma.Context, status int, msg string, errs ...error) huma.StatusError {
			return huma.NewError(status, msg, errs...)
		}
	})
}

// fromFramework turns an error built by huma (validation, unknown handler error,
// body too large...) into an ErrorResponse.
func fromFramework(status int, msg string, errs []error) *ErrorResponse {
	appErr := apperror.New(status, apperror.CodeForStatus(status), msg)
	var causes []error
	for _, err := range errs {
		if err == nil {
			continue
		}
		var d huma.ErrorDetailer
		if errors.As(err, &d) {
			ed := d.ErrorDetail()
			appErr.Details = append(appErr.Details, apperror.Detail{Location: ed.Location, Message: ed.Message})
			continue
		}
		// An AppError returned from a resolver keeps its own code and message.
		var ae *apperror.AppError
		if errors.As(err, &ae) && len(errs) == 1 {
			return toPublic(ae)
		}
		causes = append(causes, err)
	}
	appErr.Err = errors.Join(causes...)
	return toPublic(appErr)
}

// toPublic decides what the client may see. 4xx errors and 503 pass through: their
// messages are written for clients. Every other 5xx becomes a generic message.
func toPublic(e *apperror.AppError) *ErrorResponse {
	out := &ErrorResponse{status: e.Status, cause: e}
	if e.Err == nil && e.Status < http.StatusInternalServerError {
		// A plain 4xx has nothing worth logging beyond the status the access log already has.
		out.cause = nil
	}
	if e.Status >= http.StatusInternalServerError && e.Status != http.StatusServiceUnavailable {
		out.Body = ErrorBody{Code: "INTERNAL", Message: "internal server error, please try again later"}
		return out
	}
	code := e.Code
	if code == "" {
		code = apperror.CodeForStatus(e.Status)
	}
	out.Body = ErrorBody{Code: code, Message: e.Message, Details: e.Details}
	return out
}

// ErrorTransformer is installed on the huma API by server.New. It runs on every
// response body: errors returned by handlers are turned into ErrorResponse, and their
// cause is recorded on the Gin context so the Logger middleware logs it.
func ErrorTransformer(ctx huma.Context, _ string, v any) (any, error) {
	var out *ErrorResponse
	switch e := v.(type) {
	case *apperror.AppError:
		out = toPublic(e)
	case *ErrorResponse:
		out = e
	default:
		return v, nil
	}
	if out.cause != nil {
		recordError(ctx, out.cause)
	}
	return out, nil
}

// recordError hands err to the Logger middleware through the Gin context.
func recordError(ctx huma.Context, err error) {
	defer func() { _ = recover() }() // not a Gin context (e.g. in unit tests): nothing to record on
	_ = humagin.Unwrap(ctx).Error(err)
}

// AbortGin writes err in the standard error shape from plain Gin middleware
// (no-route, panics, CORS...). Handlers never call it: they return errors to huma.
func AbortGin(c *gin.Context, err error) {
	if err == nil {
		err = errors.New("httpx.AbortGin called with nil error")
	}
	var ae *apperror.AppError
	if !errors.As(err, &ae) {
		ae = apperror.Internal("unexpected error")
	}
	_ = c.Error(err)
	out := toPublic(ae)
	c.AbortWithStatusJSON(out.status, out)
}
