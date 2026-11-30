package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/spf13/cobra"
)

// The log is the trace of what armcade changed or ran, read with armcade logs: the only one when the plugin is
// absent. It holds one line when a logged command starts and one when it ends.
const (
	logFile    = "armcade.log"
	logMaxSize = 1 << 20 // past it, the log becomes armcade.log.1 (replacing the previous one) and starts again
	loggedKey  = "log"   // cobra annotation marking a command as logged
)

// logged marks cmd as one the log records: commands that change something or run a game, not the ones that only
// read, which the plugin calls often.
func logged(cmd *cobra.Command) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[loggedKey] = "true"
	return cmd
}

func (e *Env) logPath() string { return filepath.Join(e.Dirs.Logs(), logFile) }

// logLine appends a line to the log. Failing to log never fails a command: the log is only a diagnostic.
func (e *Env) logLine(format string, args ...any) {
	path := e.logPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	if info, err := os.Stat(path); err == nil && info.Size() > logMaxSize {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
	_ = f.Close()
}

// commandLine quotes args as a shell would need them, for the log: paths often hold spaces.
func commandLine(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = a
		if a == "" || strings.ContainsAny(a, " \t\"'\\$") {
			quoted[i] = strconv.Quote(a)
		}
	}
	return strings.Join(quoted, " ")
}

type logsOutput struct {
	Lines []string `json:"lines"`
}

func (o logsOutput) String() string { return strings.Join(o.Lines, "\n") }

func newLogsCmd(env *Env) *cobra.Command {
	var follow bool
	cmd := &cobra.Command{
		Use:   "logs [--follow]",
		Short: "Print what armcade changed or ran: installs, updates, settings, choices, games started and errors",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if follow {
				if env.JSON {
					return errs.UsageOf("logs --follow prints text; without --follow, --json gives the lines")
				}
				ticker := time.NewTicker(time.Second)
				defer ticker.Stop()
				return followLog(cmd.Context(), env.logPath(), env.Stdout, ticker.C)
			}
			data, err := os.ReadFile(env.logPath())
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
			if len(data) == 0 {
				lines = []string{}
			}
			return env.Print(logsOutput{Lines: lines})
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "keep printing new lines as they are written, until stopped")
	return cmd
}

// followLog copies the log to out, then what is appended to it at every tick, until ctx ends. A log rotated or not
// written yet is picked up from its start.
func followLog(ctx context.Context, path string, out io.Writer, tick <-chan time.Time) error {
	var offset int64
	for {
		f, err := os.Open(path)
		if err == nil {
			if info, err := f.Stat(); err == nil && info.Size() < offset {
				offset = 0 // rotated
			}
			if _, err := f.Seek(offset, io.SeekStart); err == nil {
				n, _ := io.Copy(out, bufio.NewReader(f))
				offset += n
			}
			_ = f.Close()
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick:
		}
	}
}
