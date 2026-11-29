package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
)

// envelope is the single JSON shape every command prints with --json (docs/cli.md#output).
type envelope struct {
	OK    bool        `json:"ok"`
	Data  any         `json:"data,omitempty"`
	Error *errs.Error `json:"error,omitempty"`
}

// Print writes a successful result: v as JSON data with --json, its String() form otherwise.
func (e *Env) Print(v fmt.Stringer) error {
	if e.JSON {
		return json.NewEncoder(e.Stdout).Encode(envelope{OK: true, Data: v})
	}
	_, err := fmt.Fprintln(e.Stdout, v.String())
	return err
}

// problemsText summarises problems for a table cell: "ready", or their messages.
func problemsText(problems []*errs.Error) string {
	if len(problems) == 0 {
		return "ready"
	}
	messages := make([]string, len(problems))
	for i, p := range problems {
		messages[i] = p.Message
	}
	return strings.Join(messages, "; ")
}

// report prints the error as a JSON envelope on stdout with --json, or as text on stderr otherwise.
// A failed write here has nowhere left to go.
func report(env *Env, stderr io.Writer, e *errs.Error) {
	if env.JSON {
		_ = json.NewEncoder(env.Stdout).Encode(envelope{OK: false, Error: e})
		return
	}
	_, _ = fmt.Fprintln(stderr, "armcade:", e.Message)
}

// asError maps any error to the contract: coded errors pass through, anything else is a usage error when it
// happened before the command ran, or a bug ("internal").
func asError(err error, usage bool) *errs.Error {
	if coded, ok := errors.AsType[*errs.Error](err); ok {
		return coded
	}
	if usage {
		return errs.UsageOf(err.Error())
	}
	return errs.New(errs.Internal, nil, err.Error())
}

// wantsJSON reports whether --json appears among the flags (before a "--" terminator), for errors raised before
// cobra parsed them.
func wantsJSON(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "--json", "--json=true":
			return true
		}
	}
	return false
}
