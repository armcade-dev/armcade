// Package errs defines armcade's coded errors: a stable code and parameters the plugin translates, plus an
// English message for logs and terminals. Codes are part of the CLI contract (docs/cli.md#error-codes).
package errs

// Error codes.
const (
	Usage           = "usage"
	Internal        = "internal"
	NotFound        = "not_found"
	GameMissing     = "game_missing"
	GameUnknown     = "game_unknown"
	EmulatorMissing = "emulator_missing"
	ArchMismatch    = "arch_mismatch"
	InvalidFile     = "invalid_file"
	StateNewer      = "state_newer"
	ExecFailed      = "exec_failed"
)

// Params are the values the plugin interpolates into its translated text.
type Params map[string]any

// Error is an error with a stable code.
type Error struct {
	Code    string `json:"code"`
	Params  Params `json:"params,omitempty"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// New returns a coded error.
func New(code string, params Params, message string) *Error {
	return &Error{Code: code, Params: params, Message: message}
}
