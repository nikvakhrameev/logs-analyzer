package llmv2

import "fmt"

// ErrorKind classifies provider errors into stable categories. New providers
// should map their native error types into one of these kinds.
type ErrorKind string

const (
	ErrUnknown        ErrorKind = "unknown"
	ErrAuth           ErrorKind = "auth"       // 401 / invalid API key
	ErrPermission     ErrorKind = "permission" // 403
	ErrNotFound       ErrorKind = "not_found"  // 404 (model, resource)
	ErrInvalidRequest ErrorKind = "invalid_request"
	ErrRateLimit      ErrorKind = "rate_limit"
	ErrOverloaded     ErrorKind = "overloaded"
	ErrTimeout        ErrorKind = "timeout"
	ErrServer         ErrorKind = "server"
	ErrContextLength  ErrorKind = "context_length"
)

// Error is the wire-format-independent error returned by Provider.Send.
// Use errors.As(err, &llmv2.Error{}) to inspect Kind in callers.
type Error struct {
	Kind     ErrorKind
	Provider string // e.g. "anthropic"
	Status   int    // HTTP status, when known
	Message  string
	Cause    error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s [%s]: %s: %v",
			e.Provider, e.Kind, statusOrDash(e.Status), e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s [%s]: %s",
		e.Provider, e.Kind, statusOrDash(e.Status), e.Message)
}

// Unwrap exposes the underlying SDK/HTTP error for errors.Is / errors.As chains.
func (e *Error) Unwrap() error { return e.Cause }

func statusOrDash(s int) string {
	if s == 0 {
		return "-"
	}
	return fmt.Sprintf("%d", s)
}