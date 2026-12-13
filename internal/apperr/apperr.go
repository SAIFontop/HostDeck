// Package apperr carries API error codes through the backend packages.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// Error codes from docs/API.md (plus rate_limited).
const (
	CodeUnauthorized  = "unauthorized"
	CodeForbidden     = "forbidden"
	CodeNotFound      = "not_found"
	CodeValidation    = "validation"
	CodeConflict      = "conflict"
	CodeSetupRequired = "setup_required"
	CodeTOTPRequired  = "totp_required"
	CodeInternal      = "internal"
	CodeRateLimited   = "rate_limited"
)

// Error is an error with an API code and HTTP status.
type Error struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string // optional per-field messages (validation)
}

func (e *Error) Error() string { return e.Message }

func New(status int, code, format string, a ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, a...)}
}

func Validation(format string, a ...any) *Error {
	return New(http.StatusUnprocessableEntity, CodeValidation, format, a...)
}
func NotFound(format string, a ...any) *Error {
	return New(http.StatusNotFound, CodeNotFound, format, a...)
}
func Conflict(format string, a ...any) *Error {
	return New(http.StatusConflict, CodeConflict, format, a...)
}
func Forbidden(format string, a ...any) *Error {
	return New(http.StatusForbidden, CodeForbidden, format, a...)
}
func Unauthorized(format string, a ...any) *Error {
	return New(http.StatusUnauthorized, CodeUnauthorized, format, a...)
}

// As extracts an *Error from err.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}
