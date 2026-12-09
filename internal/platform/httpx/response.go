// Package httpx holds the HTTP helpers every handler uses: one response shape
// ({"data": ...} or {"error": {...}}), request binding with readable validation
// messages, and pagination.
package httpx

import (
	"errors"
	"net/http"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/gin-gonic/gin"
)

type dataBody struct {
	Data any `json:"data"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

// OK writes 200 with {"data": data}.
func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, dataBody{Data: data})
}

// Created writes 201 with {"data": data}.
func Created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, dataBody{Data: data})
}

// Error records err on the context (the Logger middleware logs it) and writes
// {"error": {"code", "message"}}. Internal errors are replaced by a generic message,
// so SQL errors, file paths or panic values never reach the client.
func Error(c *gin.Context, err error) {
	if err == nil {
		err = errors.New("httpx.Error called with nil error")
	}

	_ = c.Error(err)

	appErr := toPublicError(err)
	c.AbortWithStatusJSON(appErr.Status, errorBody{Error: errorDetail{Code: appErr.Code, Message: appErr.Message}})
}

// toPublicError decides what the client may see.
// 4xx AppErrors are written for clients and pass through unchanged.
// 503 also passes through: its message is generic by design and its status tells
// load balancers to retry. Every other error becomes a generic 500.
func toPublicError(err error) *apperror.AppError {
	var appErr *apperror.AppError

	if errors.As(err, &appErr) &&
		(appErr.Status < http.StatusInternalServerError || appErr.Status == http.StatusServiceUnavailable) {
		return appErr
	}

	return apperror.Internal("internal server error, please try again later")
}
