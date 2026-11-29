package cli

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/armcade-dev/armcade/internal/apply"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/upstream"
	"github.com/spf13/cobra"
)

func newEmulatorsCmd(env *Env) *cobra.Command {
	return newGroupCmd("emulators", "Install and inspect emulators",
		newEmulatorsListCmd(env), newEmulatorsInstallCmd(env), newEmulatorsUseCmd(env), newEmulatorsRemoveCmd(env))
}

type emulatorsListOutput []emulators.Status

func (o emulatorsListOutput) String() string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, e := range o {
		version := "not installed"
		if e.Current != nil {
			version = e.Current.Version
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.ID, version, joinIDs(e.Systems), problemsText(e.Problems))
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
			statuses, err := emulators.NewStore(env.Dirs, env.Arch).Statuses(emulators.All())
			if err != nil {
				return err
			}
			checker := env.checker()
			for i, s := range statuses {
				e, _ := emulators.Find(s.ID)
				if statuses[i].Problems, err = checker.Emulator(e); err != nil {
					return err
				}
			}
			return env.Print(emulatorsListOutput(statuses))
		},
	}
}

type installOutput emulators.Version

func (o installOutput) String() string {
	return fmt.Sprintf("installed %s (%s) from %s", o.Version, o.Arch, o.Source)
}

func newEmulatorsInstallCmd(env *Env) *cobra.Command {
	var from, version string
	cmd := &cobra.Command{
		Use:   "install <name> [--version <v>] [--from <file>]",
		Short: "Install an emulator: its latest stable release, a given version, or a local AppImage",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, ok := emulators.Find(args[0])
			if !ok {
				return errs.NotFoundOf("emulator", args[0])
			}
			var v emulators.Version
			var err error
			if from != "" {
				v, err = emulators.NewStore(env.Dirs, env.Arch).InstallFile(e, from, version)
				if err == nil {
					err = apply.SystemFiles(env.checker(), env.Dirs, e)
				}
			} else {
				v, err = installRelease(cmd.Context(), env, e, version)
			}
			if err != nil {
				return err
			}
			return env.Print(installOutput(v))
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "local AppImage to install instead of downloading one")
	cmd.Flags().StringVar(&version, "version", "",
		"release to download (default: latest stable); with --from, the name to give it (default: local-<sha256>)")
	return cmd
}

// installRelease makes e's build for this device current, downloading it from upstream unless that version is
// still installed, and links its system files.
func installRelease(ctx context.Context, env *Env, e emulators.Emulator, version string) (emulators.Version, error) {
	v, err := downloadRelease(ctx, env, e, version)
	if err != nil {
		return emulators.Version{}, err
	}
	return v, apply.SystemFiles(env.checker(), env.Dirs, e)
}

func downloadRelease(ctx context.Context, env *Env, e emulators.Emulator, version string) (emulators.Version, error) {
	store := emulators.NewStore(env.Dirs, env.Arch)
	cat, err := env.Catalog.Load(ctx)
	if err != nil {
		return emulators.Version{}, err
	}
	entry, ok := cat.Emulators[e.ID()]
	if !ok {
		return emulators.Version{}, errs.New(errs.BuildUnavailable, errs.Params{"emulator": e.ID(), "arch": env.Arch},
			e.Name()+" has no download source")
	}
	build, err := upstream.Resolve(ctx, env.HTTP, e.ID(), entry, env.Arch, version)
	if err != nil {
		return emulators.Version{}, err
	}
	if v, err := store.Use(e, build.Version); errs.CodeOf(err) != errs.NotFound { // installed before: no download
		return v, err
	}
	body, size, err := upstream.Download(ctx, env.HTTP, build.URL)
	if err != nil {
		return emulators.Version{}, err
	}
	defer func() { _ = body.Close() }() // read only
	p := newProgress(env, "download", e.ID(), fmt.Sprintf("downloading %s %s", e.Name(), build.Version), size)
	return store.Install(e, p.reader(body), emulators.Version{Version: build.Version, Source: build.URL})
}

type useOutput emulators.Version

func (o useOutput) String() string { return "using " + o.Version }

func newEmulatorsUseCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "use <name> <version>",
		Short: "Switch an emulator to another installed version",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			e, ok := emulators.Find(args[0])
			if !ok {
				return errs.NotFoundOf("emulator", args[0])
			}
			v, err := emulators.NewStore(env.Dirs, env.Arch).Use(e, args[1])
			if err != nil {
				return err
			}
			return env.Print(useOutput(v))
		},
	}
}

type removeOutput struct {
	Emulator string `json:"emulator"`
	Version  string `json:"version,omitempty"` // empty: every version
}

func (o removeOutput) String() string {
	if o.Version == "" {
		return "removed " + o.Emulator
	}
	return "removed " + o.Emulator + " " + o.Version
}

func newEmulatorsRemoveCmd(env *Env) *cobra.Command {
	var version string
	cmd := &cobra.Command{
		Use:   "remove <name> [--version <v>]",
		Short: "Remove one installed version of an emulator, or all of them; its games' saves and settings stay",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			e, ok := emulators.Find(args[0])
			if !ok {
				return errs.NotFoundOf("emulator", args[0])
			}
			if err := emulators.NewStore(env.Dirs, env.Arch).Remove(e, version); err != nil {
				return err
			}
			return env.Print(removeOutput{e.ID(), version})
		},
	}
	cmd.Flags().StringVar(&version, "version", "", "the version to remove (default: every version)")
	return cmd
}
