package apperror

import "net/http"

type AppError struct {
	Status  int
	Code    string
	Message string
}

func New(status int, code, msg string) *AppError {
	return &AppError{Status: status, Code: code, Message: msg}
}

func (e *AppError) Error() string {
	return e.Message
}

func BadRequest(msg string) *AppError {
	return New(http.StatusBadRequest, "BAD_REQUEST", msg)
}

func Unauthorized(msg string) *AppError {
	return New(http.StatusUnauthorized, "UNAUTHORIZED", msg)
}

func Forbidden(msg string) *AppError {
	return New(http.StatusForbidden, "FORBIDDEN", msg)
}

func NotFound(msg string) *AppError {
	return New(http.StatusNotFound, "NOT_FOUND", msg)
}

func Conflict(msg string) *AppError {
	return New(http.StatusConflict, "CONFLICT", msg)
}

func Internal(msg string) *AppError {
	return New(http.StatusInternalServerError, "INTERNAL", msg)
}
