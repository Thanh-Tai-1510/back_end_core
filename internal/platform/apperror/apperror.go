// Package apperror defines the single error type shared by every layer.
// Its Code values are part of the API contract: clients branch on them, so never rename one.
package apperror

import "net/http"

// AppError is the single error type shared by all layers.
// Status is the HTTP status, Code is a stable machine-readable value
// for clients (part of the API contract), Message is human-readable.
type AppError struct {
	Status  int
	Code    string
	Message string
}

// New creates an AppError with the given HTTP status, code and message.
func New(status int, code, msg string) *AppError {
	return &AppError{Status: status, Code: code, Message: msg}
}

// Error implements the error interface.
func (e *AppError) Error() string {
	return e.Message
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

// Internal returns a 500 error. Keep msg generic; never leak internal details.
func Internal(msg string) *AppError {
	return New(http.StatusInternalServerError, "INTERNAL", msg)
}

// ServiceUnavailable returns a 503 error when a dependency (e.g. the database) is down.
// Unlike other 5xx errors its message reaches the client, so keep it generic too.
// 503 tells load balancers and orchestrators "retry later / route elsewhere".
func ServiceUnavailable(msg string) *AppError {
	return New(http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", msg)
}
