// Package errs defines armcade's coded errors: a stable code and parameters the plugin translates, plus an
// English message for logs and terminals. Codes are part of the CLI contract (docs/cli.md#error-codes).
package errs

import "errors"

// Error codes.
const (
	Usage               = "usage"
	Internal            = "internal"
	NotFound            = "not_found"
	GameMissing         = "game_missing"
	GameUnknown         = "game_unknown"
	GameUnidentified    = "game_unidentified"
	NotAGame            = "not_a_game"
	EmulatorUnsupported = "emulator_unsupported"
	VersionInvalid      = "version_invalid"
	StateCorrupt        = "state_corrupt"
	IOFailed            = "io_failed"
	Cancelled           = "cancelled"
	EmulatorMissing     = "emulator_missing"
	SystemFilesMissing  = "system_files_missing"
	SystemFileUnknown   = "system_file_unknown"
	ArchMismatch        = "arch_mismatch"
	InvalidFile         = "invalid_file"
	SettingInvalid      = "setting_invalid"
	SettingScope        = "setting_scope"
	SettingUnsupported  = "setting_unsupported"
	SettingDiffers      = "setting_differs"
	ExecFailed          = "exec_failed"
	DownloadFailed      = "download_failed"
	BuildUnavailable    = "build_unavailable"
	VulkanMissing       = "vulkan_missing"
	DiskLow             = "disk_low"
	AuthFailed          = "auth_failed"
	AlreadyExists       = "already_exists"
	HoldsGames          = "holds_games"
	DiscKeyMissing      = "disc_key_missing"
	GameEncrypted       = "game_encrypted"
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

// NotFoundOf reports that the kind ("emulator", "system", "dir", "file", "run") named id does not exist.
func NotFoundOf(kind, id string) *Error {
	return New(NotFound, Params{"kind": kind, "id": id}, kind+" not found: "+id)
}

// UsageOf reports invalid input from the caller: a command, flag or argument.
func UsageOf(detail string) *Error {
	return New(Usage, Params{"detail": detail}, detail)
}

// CodeOf returns the code of the first coded error in err's chain, or "" when there is none.
func CodeOf(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}
