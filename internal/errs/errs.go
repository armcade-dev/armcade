// Package errs defines armcade's coded errors: a stable code and parameters the plugin translates, plus an
// English message for logs and terminals. Codes are part of the CLI contract (docs/cli.md#error-codes).
package errs

import "errors"

// Code is an error's stable code.
type Code string

// Error codes.
const (
	CodeUsage                  Code = "usage"
	CodeInternal               Code = "internal"
	CodeNotFound               Code = "not_found"
	CodeGameMissing            Code = "game_missing"
	CodeGameUnknown            Code = "game_unknown"
	CodeGameUnidentified       Code = "game_unidentified"
	CodeNotAGame               Code = "not_a_game"
	CodeEmulatorUnsupported    Code = "emulator_unsupported"
	CodeFormatUnsupported      Code = "format_unsupported"
	CodeVersionInvalid         Code = "version_invalid"
	CodeStateCorrupt           Code = "state_corrupt"
	CodeIOFailed               Code = "io_failed"
	CodeCancelled              Code = "cancelled"
	CodeEmulatorMissing        Code = "emulator_missing"
	CodeCoreMissing            Code = "core_missing"
	CodeEmulatorUnmanaged      Code = "emulator_unmanaged"
	CodeSystemFilesMissing     Code = "system_files_missing"
	CodeSystemFileUnknown      Code = "system_file_unknown"
	CodeArchMismatch           Code = "arch_mismatch"
	CodeInvalidFile            Code = "invalid_file"
	CodeSettingInvalid         Code = "setting_invalid"
	CodeSettingScope           Code = "setting_scope"
	CodeSettingUnsupported     Code = "setting_unsupported"
	CodeExecFailed             Code = "exec_failed"
	CodeDownloadFailed         Code = "download_failed"
	CodeBuildUnavailable       Code = "build_unavailable"
	CodeVulkanMissing          Code = "vulkan_missing"
	CodeDiskLow                Code = "disk_low"
	CodeAuthFailed             Code = "auth_failed"
	CodeAlreadyExists          Code = "already_exists"
	CodeHoldsGames             Code = "holds_games"
	CodeDiscKeyMissing         Code = "disc_key_missing"
	CodeGameEncrypted          Code = "game_encrypted"
	CodeGameNotPrepared        Code = "game_not_prepared"
	CodeGameUnsupported        Code = "game_unsupported"
	CodeGameVersionUnsupported Code = "game_version_unsupported"
	CodeGameNameInvalid        Code = "game_name_invalid"
	CodeGameRunning            Code = "game_running"
	CodePrepareUnsupported     Code = "prepare_unsupported"
	CodePrepareBusy            Code = "prepare_busy"
	CodePrepareFailed          Code = "prepare_failed"
	CodeOpenUnsupported        Code = "open_unsupported"
	CodeRAUnsupported          Code = "ra_unsupported"
	CodeRAUnhashable           Code = "ra_unhashable"
	CodeRADumpUnknown          Code = "ra_dump_unknown"
)

// Params are the values the plugin interpolates into its translated text.
type Params map[string]any

// Error is an error with a stable code.
type Error struct {
	Code    Code   `json:"code"`
	Params  Params `json:"params,omitempty"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// New returns a coded error.
func New(code Code, params Params, message string) *Error {
	return &Error{Code: code, Params: params, Message: message}
}

// NotFoundOf reports that the kind ("emulator", "system", "dir", "file", "run") named id does not exist.
func NotFoundOf(kind, id string) *Error {
	return New(CodeNotFound, Params{"kind": kind, "id": id}, kind+" not found: "+id)
}

// UsageOf reports invalid input from the caller: a command, flag or argument.
func UsageOf(detail string) *Error {
	return New(CodeUsage, Params{"detail": detail}, detail)
}

// CodeOf returns the code of the first coded error in err's chain, or "" when there is none.
func CodeOf(err error) Code {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}
