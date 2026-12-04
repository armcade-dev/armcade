package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"text/tabwriter"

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

// table lays rows out under an upper-case header, every table the same way: columns two spaces apart, "-" in an
// empty cell.
func table(header []string, rows [][]string) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, row := range append([][]string{header}, rows...) {
		cells := make([]string, len(row))
		for i, c := range row {
			cells[i] = cmp.Or(c, "-")
		}
		_, _ = fmt.Fprintln(w, strings.Join(cells, "\t"))
	}
	_ = w.Flush()
	return strings.TrimSuffix(b.String(), "\n")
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
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok && !usage { // a full disk, a read-only folder…
		return errs.New(errs.CodeIOFailed, errs.Params{"path": pathErr.Path, "op": pathErr.Op}, err.Error())
	}
	if usage {
		return errs.UsageOf(err.Error())
	}
	return errs.New(errs.CodeInternal, nil, err.Error())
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
