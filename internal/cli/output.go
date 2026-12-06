package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/armcade-dev/armcade/internal/errs"
)

// envelope is the JSON shape every command prints last with --json (docs/cli.md#output).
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

// countOutput is the envelope's data after a stream of items: how many there were.
type countOutput struct {
	Count int `json:"count"`
}

func (o countOutput) String() string { return strconv.Itoa(o.Count) }

// rowsPerFlush is how many rows of a streamed table are aligned together: the first ones show at once.
const rowsPerFlush = 50

// stream prints items as they come, each with its row: with --json one JSON line per item and the envelope with
// their count last (docs/cli.md#output); otherwise a table under header, flushed every rowsPerFlush rows so it
// shows as it grows, its columns aligned per block, or empty when there is none. An item that is an error ends the
// stream with it. When ctx is done, items stops being read (the ones printed stay) and the stream ends cancelled.
func (e *Env) stream(ctx context.Context, header []string, items iter.Seq2[any, []string], empty string) error {
	cancelled := errs.New(errs.CodeCancelled, nil, "cancelled")
	n := 0
	w := tabwriter.NewWriter(e.Stdout, 0, 0, 2, ' ', 0)
	for item, row := range items {
		if ctx.Err() != nil {
			_ = w.Flush() // the rows shown stay
			return cancelled
		}
		if err, ok := item.(error); ok {
			return err
		}
		if e.JSON {
			if err := json.NewEncoder(e.Stdout).Encode(item); err != nil {
				return err
			}
			n++
			continue
		}
		if n == 0 {
			writeRow(w, header)
		}
		writeRow(w, row)
		if n++; n%rowsPerFlush == 0 {
			if err := w.Flush(); err != nil {
				return err
			}
		}
	}
	if ctx.Err() != nil { // items may end early when ctx is done
		_ = w.Flush()
		return cancelled
	}
	if e.JSON {
		return e.Print(countOutput{n})
	}
	if n == 0 {
		_, err := fmt.Fprintln(e.Stdout, empty)
		return err
	}
	return w.Flush()
}

// writeRow writes cells as a table's row: "-" in an empty one.
func writeRow(w io.Writer, row []string) {
	cells := make([]string, len(row))
	for i, c := range row {
		cells[i] = cmp.Or(c, "-")
	}
	_, _ = fmt.Fprintln(w, strings.Join(cells, "\t"))
}

// table lays rows out under an upper-case header, every table the same way: columns two spaces apart, "-" in an
// empty cell.
func table(header []string, rows [][]string) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, row := range append([][]string{header}, rows...) {
		writeRow(w, row)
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
