package cli

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/spf13/cobra"
)

func newSelfCmd(env *Env) *cobra.Command {
	return newGroupCmd("self", "Manage armcade itself", newSelfUninstallCmd(env)) // not logged: it deletes the log
}

type uninstallOutput struct {
	Removed []string `json:"removed"` // armcade's folders that were there
}

func (o uninstallOutput) String() string {
	if len(o.Removed) == 0 {
		return "nothing to remove"
	}
	return "removed " + strings.Join(o.Removed, ", ")
}

func newSelfUninstallCmd(env *Env) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "uninstall --yes",
		Short: "Delete armcade's data: its choices, installed emulators, logs and this binary; emulators' configs, saves and keys stay",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if !yes {
				return errs.UsageOf("self uninstall deletes armcade's data and installed emulators: confirm with --yes")
			}
			out := uninstallOutput{Removed: []string{}}
			for _, dir := range []string{env.Dirs.Config, env.Dirs.Data} {
				if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err := os.RemoveAll(dir); err != nil {
					return err
				}
				out.Removed = append(out.Removed, dir)
			}
			return env.Print(out)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm: there is no undo")
	return cmd
}
