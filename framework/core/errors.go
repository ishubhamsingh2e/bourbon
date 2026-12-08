package core

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
)

// Error represents a structured HTTP error returned from handlers or middlewares.
type Error struct {
	Status  int            `json:"status"`
	Message string         `json:"message"`
	Err     error          `json:"-"`
	Problem *ProblemDetail `json:"-"`
}

// Error implements the standard error interface.
func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s (%d): %v", e.Message, e.Status, e.Err)
	}
	return fmt.Sprintf("%s (%d)", e.Message, e.Status)
}

// Unwrap exposes the wrapped cause for errors.Is and errors.As.
func (e *Error) Unwrap() error {
	return e.Err
}

// NewError constructs an HTTP Error with an optional underlying cause.
func NewError(status int, message string, err ...error) *Error {
	if message == "" {
		message = http.StatusText(status)
	}
	var cause error
	if len(err) > 0 {
		cause = err[0]
	}
	return &Error{
		Status:  status,
		Message: message,
		Err:     cause,
	}
}

// BadRequest creates a 400 Bad Request Error.
func BadRequest(message string, err ...error) *Error {
	return NewError(http.StatusBadRequest, message, err...)
}

// Unauthorized creates a 401 Unauthorized Error.
func Unauthorized(message string, err ...error) *Error {
	return NewError(http.StatusUnauthorized, message, err...)
}

// Forbidden creates a 403 Forbidden Error.
func Forbidden(message string, err ...error) *Error {
	return NewError(http.StatusForbidden, message, err...)
}

// NotFound creates a 404 Not Found Error.
func NotFound(message string, err ...error) *Error {
	return NewError(http.StatusNotFound, message, err...)
}

// Conflict creates a 409 Conflict Error.
func Conflict(message string, err ...error) *Error {
	return NewError(http.StatusConflict, message, err...)
}

// UnprocessableEntity creates a 422 Unprocessable Entity Error.
func UnprocessableEntity(message string, err ...error) *Error {
	return NewError(http.StatusUnprocessableEntity, message, err...)
}

// InternalError creates a 500 Internal Server Error.
func InternalError(message string, err ...error) *Error {
	return NewError(http.StatusInternalServerError, message, err...)
}

// InvalidParam represents a single field-level validation failure in an RFC 7807 payload.
type InvalidParam struct {
	Field   string `json:"field"`
	Tag     string `json:"tag"`
	Message string `json:"message"`
}

// ProblemDetail models an RFC 7807 application/problem+json response payload.
type ProblemDetail struct {
	Type          string         `json:"type"`
	Title         string         `json:"title"`
	Status        int            `json:"status"`
	Detail        string         `json:"detail,omitempty"`
	Instance      string         `json:"instance,omitempty"`
	InvalidParams []InvalidParam `json:"invalid_params,omitempty"`
}

// Error implements the standard error interface for ProblemDetail.
func (p *ProblemDetail) Error() string {
	if p.Detail != "" {
		return fmt.Sprintf("%s (%d): %s", p.Title, p.Status, p.Detail)
	}
	return fmt.Sprintf("%s (%d)", p.Title, p.Status)
}

// NewProblemDetail constructs a standard RFC 7807 ProblemDetail object.
func NewProblemDetail(status int, title, detail string) *ProblemDetail {
	if title == "" {
		title = http.StatusText(status)
	}
	return &ProblemDetail{
		Type:   "about:blank",
		Title:  title,
		Status: status,
		Detail: detail,
	}
}

// NewValidationError constructs an unprocessable entity (422) problem detail with field errors.
func NewValidationError(instance string, params []InvalidParam) *ProblemDetail {
	return &ProblemDetail{
		Type:          "https://bourbon.dev/errors/validation-failed",
		Title:         "Validation Failed",
		Status:        http.StatusUnprocessableEntity,
		Detail:        "One or more request parameters failed validation.",
		Instance:      instance,
		InvalidParams: params,
	}
}

// ErrorHandler handles errors returned from handlers and middlewares.
type ErrorHandler func(c *Context, err error)

// DefaultErrorHandler writes structured JSON or RFC 7807 responses without leaking internal error details.
func DefaultErrorHandler(c *Context, err error) {
	if err == nil || c == nil || c.transport == nil {
		return
	}

	var problem *ProblemDetail
	if errors.As(err, &problem) && problem != nil {
		c.SetHeader("Content-Type", "application/problem+json; charset=utf-8")
		_ = c.JSON(problem.Status, problem)
		return
	}

	var httpErr *Error
	if errors.As(err, &httpErr) && httpErr != nil {
		if httpErr.Problem != nil {
			c.SetHeader("Content-Type", "application/problem+json; charset=utf-8")
			_ = c.JSON(httpErr.Problem.Status, httpErr.Problem)
			return
		}
		_ = c.JSON(httpErr.Status, map[string]string{"error": httpErr.Message})
		return
	}

	var statusErr interface {
		error
		StatusCode() int
	}
	if errors.As(err, &statusErr) && statusErr.StatusCode() > 0 {
		code := statusErr.StatusCode()
		msg := http.StatusText(code)
		if code < http.StatusInternalServerError || code == http.StatusGatewayTimeout {
			msg = statusErr.Error()
		}
		_ = c.JSON(code, map[string]string{"error": msg})
		return
	}

	_ = c.JSON(http.StatusInternalServerError, map[string]string{"error": http.StatusText(http.StatusInternalServerError)})
}

// ErrorMapping maps a domain sentinel error to an HTTP status code and optional message override.
type ErrorMapping struct {
	Target  error
	Status  int
	Message string
}

// NewErrorMapper returns an ErrorHandler checking mappings via errors.Is before delegating to DefaultErrorHandler.
func NewErrorMapper(log *slog.Logger, mappings ...ErrorMapping) ErrorHandler {
	return func(c *Context, err error) {
		if err == nil {
			return
		}
		for _, m := range mappings {
			if m.Target != nil && errors.Is(err, m.Target) {
				msg := m.Message
				if msg == "" && m.Status < http.StatusInternalServerError {
					msg = err.Error()
				}
				DefaultErrorHandler(c, NewError(m.Status, msg, err))
				return
			}
		}

		if log != nil {
			var httpErr *Error
			var problem *ProblemDetail
			if !errors.As(err, &httpErr) && !errors.As(err, &problem) {
				log.Error("unhandled request error", "method", c.Method(), "path", c.Path(), "err", err)
			}
		}
		DefaultErrorHandler(c, err)
	}
}

// WithStandardErrors installs a logger-backed ErrorHandler with optional domain error mappings.
func WithStandardErrors(log *slog.Logger, mappings ...ErrorMapping) Option {
	return WithErrorHandler(NewErrorMapper(log, mappings...))
}
