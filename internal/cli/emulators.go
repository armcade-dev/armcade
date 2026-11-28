package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newEmulatorsCmd(env *Env) *cobra.Command {
	return newGroupCmd("emulators", "Install and inspect emulators",
		newEmulatorsListCmd(env), newEmulatorsInstallCmd(env))
}

// EmulatorStatus is one row of `emulators list`.
type EmulatorStatus struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Systems   []systems.ID       `json:"systems"`
	Installed bool               `json:"installed"`
	Current   *emulators.Version `json:"current,omitempty"`
}

type emulatorsListOutput []EmulatorStatus

func (o emulatorsListOutput) String() string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, e := range o {
		version := "not installed"
		if e.Current != nil {
			version = e.Current.Version
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", e.ID, version, joinIDs(e.Systems))
	}
	_ = w.Flush()
	return strings.TrimSuffix(b.String(), "\n")
}

func joinIDs(ids []systems.ID) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = string(id)
	}
	return strings.Join(s, ", ")
}

func newEmulatorsListCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List supported emulators and what is installed",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			store := emulators.NewStore(env.Dirs, env.Arch)
			var out emulatorsListOutput
			for _, e := range emulators.All() {
				status := EmulatorStatus{ID: e.ID(), Name: e.Name(), Systems: e.Systems()}
				inst, ok, err := store.Installed(e.ID())
				if err != nil {
					return err
				}
				if ok {
					status.Installed = true
					status.Current = inst.CurrentVersion()
				}
				out = append(out, status)
			}
			return env.Print(out)
		},
	}
}

type installOutput emulators.Version

func (o installOutput) String() string {
	return fmt.Sprintf("installed %s (%s, unverified)", o.Version, o.Arch)
}

func newEmulatorsInstallCmd(env *Env) *cobra.Command {
	var from, version string
	cmd := &cobra.Command{
		Use:   "install <name> --from <file>",
		Short: "Install an emulator from a local AppImage",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			e, ok := emulators.Find(args[0])
			if !ok {
				return errs.New(errs.NotFound, errs.Params{"kind": "emulator", "id": args[0]}, "unknown emulator: "+args[0])
			}
			v, err := emulators.NewStore(env.Dirs, env.Arch).InstallFile(e, from, version)
			if err != nil {
				return err
			}
			return env.Print(installOutput(v))
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "local AppImage to install (marked unverified)")
	cmd.Flags().StringVar(&version, "version", "", "version name (default: local-<sha256 prefix>)")
	_ = cmd.MarkFlagRequired("from") // until the emulator index exists
	return cmd
}
