package cli

import "errors"

// Error codes are part of the CLI contract (docs/cli.md#error-codes); the plugin translates them.
const (
	CodeUsage    = "usage"
	CodeInternal = "internal"
)

// Error is an error with a stable code and parameters for the plugin, plus an English message for humans.
type Error struct {
	Code    string         `json:"code"`
	Params  map[string]any `json:"params,omitempty"`
	Message string         `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// asError maps any error to the contract: coded errors pass through, anything else is a bug ("internal").
func asError(err error, usage bool) *Error {
	var coded *Error
	if errors.As(err, &coded) {
		return coded
	}
	if usage {
		return &Error{Code: CodeUsage, Params: map[string]any{"detail": err.Error()}, Message: err.Error()}
	}
	return &Error{Code: CodeInternal, Message: err.Error()}
}
