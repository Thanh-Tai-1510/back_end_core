// Package apperror defines the single error type shared by every layer.
// Its Code values are part of the API contract: clients branch on them, so never rename one.
package apperror

import (
	"fmt"
	"net/http"
)

// Detail points at one invalid input, e.g. {"location": "body.key", "message": "..."}.
type Detail struct {
	Location string `json:"location,omitempty"`
	Message  string `json:"message"`
}

// AppError is the single error type shared by all layers.
// Status is the HTTP status, Code is a stable machine-readable value
// for clients (part of the API contract), Message is human-readable.
// Err is the internal cause: it is logged, never sent to the client.
type AppError struct {
	Status  int
	Code    string
	Message string
	Details []Detail
	Err     error
}

// New creates an AppError with the given HTTP status, code and message.
func New(status int, code, msg string) *AppError {
	return &AppError{Status: status, Code: code, Message: msg}
}

// Error implements the error interface. It includes the cause, so logs show it;
// clients only ever see Message (see httpx).
func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

// Unwrap exposes the cause to errors.Is / errors.As.
func (e *AppError) Unwrap() error { return e.Err }

// GetStatus lets huma write the right HTTP status for this error.
func (e *AppError) GetStatus() int { return e.Status }

// WithCause returns a copy of e that carries err as its internal cause.
// The constructors return fresh values, so this never mutates a shared error.
func (e *AppError) WithCause(err error) *AppError {
	c := *e
	c.Err = err
	return &c
}

// WithDetails returns a copy of e with per-field details attached.
func (e *AppError) WithDetails(d ...Detail) *AppError {
	c := *e
	c.Details = append(append([]Detail(nil), e.Details...), d...)
	return &c
}

// CodeForStatus is the default Code for a status, used when an error has no explicit code
// (e.g. errors produced by the framework itself).
func CodeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "BAD_REQUEST"
	case http.StatusUnauthorized:
		return "UNAUTHORIZED"
	case http.StatusForbidden:
		return "FORBIDDEN"
	case http.StatusNotFound:
		return "NOT_FOUND"
	case http.StatusMethodNotAllowed:
		return "METHOD_NOT_ALLOWED"
	case http.StatusNotAcceptable:
		return "NOT_ACCEPTABLE"
	case http.StatusRequestTimeout:
		return "REQUEST_TIMEOUT"
	case http.StatusConflict:
		return "CONFLICT"
	case http.StatusRequestEntityTooLarge:
		return "PAYLOAD_TOO_LARGE"
	case http.StatusUnsupportedMediaType:
		return "UNSUPPORTED_MEDIA_TYPE"
	case http.StatusUnprocessableEntity:
		return "VALIDATION_FAILED"
	case http.StatusTooManyRequests:
		return "TOO_MANY_REQUESTS"
	case http.StatusServiceUnavailable:
		return "SERVICE_UNAVAILABLE"
	default:
		if status >= http.StatusInternalServerError {
			return "INTERNAL"
		}
		return "ERROR"
	}
}

// BadRequest returns a 400 error for invalid input.
func BadRequest(msg string) *AppError {
	return New(http.StatusBadRequest, "BAD_REQUEST", msg)
}

// Unauthorized returns a 401 error when the caller is not authenticated.
func Unauthorized(msg string) *AppError {
	return New(http.StatusUnauthorized, "UNAUTHORIZED", msg)
}

// Forbidden returns a 403 error when the caller lacks permission.
func Forbidden(msg string) *AppError {
	return New(http.StatusForbidden, "FORBIDDEN", msg)
}

// NotFound returns a 404 error when a resource does not exist.
func NotFound(msg string) *AppError {
	return New(http.StatusNotFound, "NOT_FOUND", msg)
}

// MethodNotAllowed returns a 405 error when the path exists but not for this HTTP method.
func MethodNotAllowed(msg string) *AppError {
	return New(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", msg)
}

// Conflict returns a 409 error, e.g. for duplicates or version clashes.
func Conflict(msg string) *AppError {
	return New(http.StatusConflict, "CONFLICT", msg)
}

// PayloadTooLarge returns a 413 error when the request body exceeds the server limit.
func PayloadTooLarge(msg string) *AppError {
	return New(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", msg)
}

// UnsupportedMediaType returns a 415 error, e.g. for an upload of a forbidden file type.
func UnsupportedMediaType(msg string) *AppError {
	return New(http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", msg)
}

// Validation returns a 422 error listing every invalid field.
func Validation(msg string, details ...Detail) *AppError {
	return New(http.StatusUnprocessableEntity, "VALIDATION_FAILED", msg).WithDetails(details...)
}

// TooManyRequests returns a 429 error when a rate limit is hit.
func TooManyRequests(msg string) *AppError {
	return New(http.StatusTooManyRequests, "TOO_MANY_REQUESTS", msg)
}

// Internal returns a 500 error. Its message never reaches the client (httpx replaces it),
// so it may describe what failed for the logs.
func Internal(msg string) *AppError {
	return New(http.StatusInternalServerError, "INTERNAL", msg)
}

// ServiceUnavailable returns a 503 error when a dependency (e.g. the database) is down.
// Unlike other 5xx errors its message reaches the client, so keep it generic too.
// 503 tells load balancers and orchestrators "retry later / route elsewhere".
func ServiceUnavailable(msg string) *AppError {
	return New(http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", msg)
}
