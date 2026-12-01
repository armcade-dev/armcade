package cli

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/settings"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/upstream"
	"github.com/spf13/cobra"
)

func newEmulatorsCmd(env *Env) *cobra.Command {
	return newGroupCmd("emulators", "Install and inspect emulators",
		newEmulatorsListCmd(env), newEmulatorsShowCmd(env), logged(newEmulatorsInstallCmd(env)),
		logged(newEmulatorsUpdateCmd(env)),
		logged(newEmulatorsUseCmd(env)), newEmulatorsFilesCmd(env), logged(newEmulatorsRemoveCmd(env)))
}

type emulatorsListOutput struct {
	Emulators []emulators.Status `json:"emulators"`
}

func (o emulatorsListOutput) String() string {
	rows := make([][]string, len(o.Emulators))
	for i, e := range o.Emulators {
		current := ""
		if e.Current != nil {
			current = e.Current.Version
		}
		rows[i] = []string{e.ID, e.Adapter, current, joinIDs(e.Systems), problemsText(e.Problems)}
	}
	return table([]string{"EMULATOR", "ADAPTER", "CURRENT", "SYSTEMS", "STATUS"}, rows)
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
		Short: "List the emulators built for the device and what is installed of each",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			builds, err := env.builds(cmd.Context())
			if err != nil {
				return err
			}
			available := builds.Available(env.Arch)
			statuses, err := emulators.NewStore(env.Dirs, env.Arch).Statuses(available)
			if err != nil {
				return err
			}
			checker := env.checker()
			for i := range statuses {
				if statuses[i].Problems, err = checker.Emulator(available[i]); err != nil {
					return err
				}
			}
			return env.Print(emulatorsListOutput{statuses})
		},
	}
}

type installOutput struct {
	Emulator string `json:"emulator"`
	emulators.Version
}

func (o installOutput) String() string {
	return fmt.Sprintf("installed %s %s", o.Emulator, o.Version.Version)
}

func newEmulatorsInstallCmd(env *Env) *cobra.Command {
	var from, version string
	cmd := &cobra.Command{
		Use:   "install <name> [--version <v>] [--from <file>]",
		Short: "Install an emulator: the latest release it follows, a given version, or a local AppImage",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := availableBuild(cmd.Context(), env, args[0])
			if err != nil {
				return err
			}
			var v emulators.Version
			if from != "" {
				v, err = installFile(env, b, from, version)
			} else {
				v, err = installRelease(cmd.Context(), env, b, version)
			}
			if err != nil {
				return err
			}
			return env.Print(installOutput{b.ID, v})
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "local AppImage to install instead of downloading one")
	cmd.Flags().StringVar(&version, "version", "",
		"release to download (default: the latest); with --from, the name to give it (default: local-<sha256>)")
	return cmd
}

// installFile installs a local AppImage of b, as download does a release.
func installFile(env *Env, b emulators.Build, from, version string) (emulators.Version, error) {
	store := emulators.NewStore(env.Dirs, env.Arch)
	inst, _, err := store.Installed(b.ID)
	if err != nil {
		return emulators.Version{}, err
	}
	v, err := store.InstallFile(b, from, version)
	if err != nil {
		return v, err
	}
	return v, firstInstalled(env, b, inst)
}

// firstInstalled sets what a build's first install brings, when inst (before it) held no version: player 1 on
// Steam's pad, unless a controller is set already (by another build of the same program, or the user).
func firstInstalled(env *Env, b emulators.Build, inst emulators.Installed) error {
	if len(inst.Versions) > 0 {
		return nil
	}
	return settings.SetDefaultController(env.home(), b.Emulator.ID())
}

// installRelease makes b's release for this device current, downloading it from upstream unless that version is
// still installed.
func installRelease(ctx context.Context, env *Env, b emulators.Build, version string) (emulators.Version, error) {
	release, err := upstream.Resolve(ctx, env.HTTP, b.ID, b.Source, env.Arch, version)
	if err != nil {
		return emulators.Version{}, err
	}
	return download(ctx, env, b, release, true)
}

// installAside installs version of b for the games chosen to run it, keeping its current version current.
func installAside(ctx context.Context, env *Env, b emulators.Build, version string) error {
	release, err := upstream.Resolve(ctx, env.HTTP, b.ID, b.Source, env.Arch, version)
	if err != nil {
		return err
	}
	_, err = download(ctx, env, b, release, false)
	return err
}

// download installs release of b, making it current when current is set, unless that version is installed already.
func download(ctx context.Context, env *Env, b emulators.Build, release upstream.Build,
	current bool) (emulators.Version, error) {
	store := emulators.NewStore(env.Dirs, env.Arch)
	inst, _, err := store.Installed(b.ID)
	if err != nil {
		return emulators.Version{}, err
	}
	if i := slices.IndexFunc(inst.Versions, func(v emulators.Version) bool { return v.Version == release.Version }); i >= 0 {
		if !current {
			return inst.Versions[i], nil
		}
		return store.Use(b, release.Version)
	}
	body, size, err := upstream.Download(ctx, env.HTTP, release.URL)
	if err != nil {
		return emulators.Version{}, err
	}
	defer func() { _ = body.Close() }() // read only
	p := newProgress(env, "download", b.ID, fmt.Sprintf("downloading %s %s", b.Name, release.Version), size)
	v, err := store.Install(b, p.reader(body), release.Version, current)
	if err != nil {
		return v, err
	}
	return v, firstInstalled(env, b, inst)
}

type useOutput struct {
	Emulator string `json:"emulator"`
	Current  string `json:"current"` // the version just made current
}

func (o useOutput) String() string { return o.Emulator + " " + o.Current + " is current" }

func newEmulatorsUseCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "use <name> <version>",
		Short: "Switch an emulator to another installed version (rollback); games chosen to run a version keep it",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := availableBuild(cmd.Context(), env, args[0])
			if err != nil {
				return err
			}
			v, err := emulators.NewStore(env.Dirs, env.Arch).Use(b, args[1])
			if err != nil {
				return err
			}
			return env.Print(useOutput{Emulator: b.ID, Current: v.Version})
		},
	}
}

// availableBuild returns the emulator named id when it is built for the device.
func availableBuild(ctx context.Context, env *Env, id string) (emulators.Build, error) {
	builds, err := env.builds(ctx)
	if err != nil {
		return emulators.Build{}, err
	}
	b, ok := builds.Find(id)
	if !ok {
		return emulators.Build{}, errs.NotFoundOf("emulator", id)
	}
	if !b.RunsOn(env.Arch) {
		return emulators.Build{}, errs.New(errs.EmulatorUnsupported, errs.Params{"emulator": b.ID, "arch": env.Arch},
			fmt.Sprintf("%s is not built for %s", b.Name, env.Arch))
	}
	return b, nil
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
		RunE: func(cmd *cobra.Command, args []string) error {
			builds, err := env.builds(cmd.Context())
			if err != nil {
				return err
			}
			b, ok := builds.Find(args[0])
			if !ok {
				return errs.NotFoundOf("emulator", args[0])
			}
			if err := emulators.NewStore(env.Dirs, env.Arch).Remove(b, version); err != nil {
				return err
			}
			return env.Print(removeOutput{b.ID, version})
		},
	}
	cmd.Flags().StringVar(&version, "version", "", "the version to remove (default: every version)")
	return cmd
}

// updateResult is what update did, or with --check would do, to one installed emulator.
type updateResult struct {
	Emulator string      `json:"emulator"`
	Current  string      `json:"current"`          // before updating
	Latest   string      `json:"latest,omitempty"` // latest release of its upstream
	Updated  bool        `json:"updated"`
	Error    *errs.Error `json:"error,omitempty"` // why this one could not be checked or updated
}

type updateOutput struct {
	Emulators []updateResult `json:"emulators"`
}

func (o updateOutput) String() string {
	if len(o.Emulators) == 0 {
		return "no emulator installed"
	}
	lines := make([]string, len(o.Emulators))
	for i, r := range o.Emulators {
		switch {
		case r.Error != nil:
			lines[i] = fmt.Sprintf("%s: %s", r.Emulator, r.Error.Message)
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
		Short: "Update installed emulators, or one, to the latest release each follows",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			targets, err := updateTargets(cmd.Context(), env, args)
			if err != nil {
				return err
			}
			out := updateOutput{Emulators: []updateResult{}}
			for _, t := range targets {
				r, err := update(cmd.Context(), env, t, check)
				if err != nil && len(args) == 1 {
					return err
				}
				if err != nil { // one failing must not hide what happened to the others
					r = updateResult{Emulator: t.build.ID, Current: t.current, Error: asError(err, false)}
				}
				out.Emulators = append(out.Emulators, r)
			}
			return env.Print(out)
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only report whether a newer release exists")
	return cmd
}

// updateTarget is an installed emulator and its current version.
type updateTarget struct {
	build   emulators.Build
	current string
}

// updateTargets returns the emulator named in args, which must be installed, or every installed one.
func updateTargets(ctx context.Context, env *Env, args []string) ([]updateTarget, error) {
	builds, err := env.builds(ctx)
	if err != nil {
		return nil, err
	}
	among := builds.Available(env.Arch)
	if len(args) == 1 {
		b, err := availableBuild(ctx, env, args[0])
		if err != nil {
			return nil, err
		}
		among = []emulators.Build{b}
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
	release, err := upstream.Resolve(ctx, env.HTTP, t.build.ID, t.build.Source, env.Arch, "")
	if err != nil {
		return updateResult{}, err
	}
	r := updateResult{Emulator: t.build.ID, Current: t.current, Latest: release.Version}
	if check || release.Version == t.current {
		return r, nil
	}
	if _, err := download(ctx, env, t.build, release, true); err != nil {
		return updateResult{}, err
	}
	r.Updated = true
	return r, nil
}

// emulatorShowOutput is one emulator: what emulators list says of it, and the system files it reads.
type emulatorShowOutput struct {
	emulators.Status
	Files []systemFile `json:"files"`
}

func (o emulatorShowOutput) String() string {
	current := "not installed"
	if o.Current != nil {
		current = o.Current.Version
	}
	versions := make([]string, len(o.Versions))
	for i, v := range o.Versions {
		versions[i] = v.Version
	}
	var b strings.Builder
	for _, f := range [][2]string{
		{"emulator", fmt.Sprintf("%s (%s)", o.ID, o.Name)}, {"adapter", o.Adapter}, {"systems", joinIDs(o.Systems)},
		{"current", current}, {"versions", strings.Join(versions, ", ")}, {"status", problemsText(o.Problems)},
	} {
		fmt.Fprintf(&b, "%-9s %s\n", f[0]+":", cmp.Or(f[1], "-"))
	}
	if len(o.Files) > 0 {
		b.WriteString("\n" + filesOutput{Files: o.Files}.String())
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func newEmulatorsShowCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "Show an emulator: its installed versions, what stops it from running and the system files it reads",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := availableBuild(cmd.Context(), env, args[0])
			if err != nil {
				return err
			}
			statuses, err := emulators.NewStore(env.Dirs, env.Arch).Statuses([]emulators.Build{b})
			if err != nil {
				return err
			}
			out := emulatorShowOutput{Status: statuses[0]}
			if out.Problems, err = env.checker().Emulator(b); err != nil {
				return err
			}
			f, err := files(env, b.Emulator)
			if err != nil {
				return err
			}
			out.Files = f.Files
			return env.Print(out)
		},
	}
}
