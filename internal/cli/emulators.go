package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/armcade-dev/armcade/internal/apply"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/upstream"
	"github.com/spf13/cobra"
)

func newEmulatorsCmd(env *Env) *cobra.Command {
	return newGroupCmd("emulators", "Install and inspect emulators",
		newEmulatorsListCmd(env), newEmulatorsInstallCmd(env), newEmulatorsUpdateCmd(env),
		newEmulatorsUseCmd(env), newEmulatorsRemoveCmd(env))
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
			statuses, err := emulators.NewStore(env.Dirs, env.Arch).Statuses(emulators.Available(env.Arch))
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
					err = applyEmulator(env, e)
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
// still installed, and applies its system files and settings.
func installRelease(ctx context.Context, env *Env, e emulators.Emulator, version string) (emulators.Version, error) {
	build, err := resolveBuild(ctx, env, e, version)
	if err != nil {
		return emulators.Version{}, err
	}
	return installBuild(ctx, env, e, build)
}

// applyEmulator writes everything armcade manages into a freshly installed emulator: a new version may have
// reset or migrated its config.
func applyEmulator(env *Env, e emulators.Emulator) error {
	if err := apply.SystemFiles(env.checker(), env.Dirs, e); err != nil {
		return err
	}
	return apply.Settings(config.Store{Dirs: env.Dirs}, env.Dirs, nil, e)
}

// installAside installs version of e for the games chosen to run it, keeping its current version current.
func installAside(ctx context.Context, env *Env, e emulators.Emulator, version string) error {
	store := emulators.NewStore(env.Dirs, env.Arch)
	before, _, err := store.Installed(e.ID())
	if err != nil {
		return err
	}
	if _, err := installRelease(ctx, env, e, version); err != nil {
		return err
	}
	if before.Current == "" || before.Current == version {
		return nil
	}
	_, err = store.Use(e, before.Current)
	return err
}

// resolveBuild finds e's build for this device in its upstream releases: version's, or the latest stable one's.
func resolveBuild(ctx context.Context, env *Env, e emulators.Emulator, version string) (upstream.Build, error) {
	cat, err := env.Catalog.Load(ctx)
	if err != nil {
		return upstream.Build{}, err
	}
	entry, ok := cat.Emulators[e.ID()]
	if !ok {
		return upstream.Build{}, errs.New(errs.BuildUnavailable, errs.Params{"emulator": e.ID(), "arch": env.Arch},
			e.Name()+" has no download source")
	}
	return upstream.Resolve(ctx, env.HTTP, e.ID(), entry, env.Arch, version)
}

func installBuild(ctx context.Context, env *Env, e emulators.Emulator, build upstream.Build) (emulators.Version, error) {
	v, err := downloadBuild(ctx, env, e, build)
	if err != nil {
		return emulators.Version{}, err
	}
	return v, applyEmulator(env, e)
}

func downloadBuild(ctx context.Context, env *Env, e emulators.Emulator, build upstream.Build) (emulators.Version, error) {
	store := emulators.NewStore(env.Dirs, env.Arch)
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

type useOutput struct {
	Emulator string       `json:"emulator"`
	Systems  []systems.ID `json:"systems"`           // it runs their games unless a game chose another
	Current  string       `json:"current,omitempty"` // the version just made current
}

func (o useOutput) String() string {
	s := fmt.Sprintf("%s runs %s games", o.Emulator, joinIDs(o.Systems))
	if o.Current != "" {
		s += ", " + o.Current + " current"
	}
	return s
}

func newEmulatorsUseCmd(env *Env) *cobra.Command {
	var system string
	cmd := &cobra.Command{
		Use:   "use <name> [<version>] [--system <s>]",
		Short: "Run its systems' games with an emulator (one of them with --system), and switch it to an installed version",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			e, err := availableEmulator(env, args[0])
			if err != nil {
				return err
			}
			out := useOutput{Emulator: e.ID(), Systems: e.Systems()}
			if system != "" {
				if !slices.Contains(e.Systems(), systems.ID(system)) {
					return errs.UsageOf(fmt.Sprintf("%s does not run %s games", e.Name(), system))
				}
				out.Systems = []systems.ID{systems.ID(system)}
			}
			if len(args) == 2 {
				v, err := emulators.NewStore(env.Dirs, env.Arch).Use(e, args[1])
				if err != nil {
					return err
				}
				out.Current = v.Version
			}
			chosen := choices.Store{Dirs: env.Dirs}
			for _, s := range out.Systems {
				if err := chosen.UseForSystem(s, e); err != nil {
					return err
				}
			}
			return env.Print(out)
		},
	}
	cmd.Flags().StringVar(&system, "system", "", "only for this system's games (default: all it runs)")
	return cmd
}

// availableEmulator returns the emulator named id when it runs on the device.
func availableEmulator(env *Env, id string) (emulators.Emulator, error) {
	e, ok := emulators.Find(id)
	if !ok {
		return nil, errs.NotFoundOf("emulator", id)
	}
	if !slices.Contains(emulators.Available(env.Arch), e) {
		return nil, errs.UsageOf(fmt.Sprintf("%s does not run on %s", e.Name(), env.Arch))
	}
	return e, nil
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

// updateResult is what update did, or with --check would do, to one installed emulator.
type updateResult struct {
	Emulator string `json:"emulator"`
	Current  string `json:"current"` // before updating
	Latest   string `json:"latest"`  // latest stable release upstream
	Updated  bool   `json:"updated"`
}

type updateOutput []updateResult

func (o updateOutput) String() string {
	if len(o) == 0 {
		return "no emulator installed"
	}
	lines := make([]string, len(o))
	for i, r := range o {
		switch {
		case r.Updated:
			lines[i] = fmt.Sprintf("%s: %s → %s", r.Emulator, r.Current, r.Latest)
		case r.Current == r.Latest:
			lines[i] = fmt.Sprintf("%s: %s is the latest", r.Emulator, r.Current)
		default:
			lines[i] = fmt.Sprintf("%s: %s, %s available", r.Emulator, r.Current, r.Latest)
		}
	}
	return strings.Join(lines, "\n")
}

func newEmulatorsUpdateCmd(env *Env) *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:   "update [<name>] [--check]",
		Short: "Update installed emulators, or one, to their latest stable release",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			targets, err := updateTargets(env, args)
			if err != nil {
				return err
			}
			out := updateOutput{}
			for _, t := range targets {
				r, err := update(cmd.Context(), env, t, check)
				if err != nil {
					return err
				}
				out = append(out, r)
			}
			return env.Print(out)
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only report whether a newer release exists")
	return cmd
}

// updateTarget is an installed emulator and its current version.
type updateTarget struct {
	emulator emulators.Emulator
	current  string
}

// updateTargets returns the emulator named in args, which must be installed, or every installed one.
func updateTargets(env *Env, args []string) ([]updateTarget, error) {
	among := emulators.Available(env.Arch)
	if len(args) == 1 {
		e, ok := emulators.Find(args[0])
		if !ok {
			return nil, errs.NotFoundOf("emulator", args[0])
		}
		among = []emulators.Emulator{e}
	}
	statuses, err := emulators.NewStore(env.Dirs, env.Arch).Statuses(among)
	if err != nil {
		return nil, err
	}
	var targets []updateTarget
	for i, s := range statuses {
		switch {
		case s.Current != nil:
			targets = append(targets, updateTarget{among[i], s.Current.Version})
		case len(args) == 1:
			return nil, errs.New(errs.EmulatorMissing, errs.Params{"emulator": s.ID}, s.Name+" is not installed")
		}
	}
	return targets, nil
}

func update(ctx context.Context, env *Env, t updateTarget, check bool) (updateResult, error) {
	build, err := resolveBuild(ctx, env, t.emulator, "")
	if err != nil {
		return updateResult{}, err
	}
	r := updateResult{Emulator: t.emulator.ID(), Current: t.current, Latest: build.Version}
	if check || build.Version == t.current {
		return r, nil
	}
	if _, err := installBuild(ctx, env, t.emulator, build); err != nil {
		return updateResult{}, err
	}
	r.Updated = true
	return r, nil
}
