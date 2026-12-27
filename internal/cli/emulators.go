package cli

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/armcade-dev/armcade/internal/device"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/settings"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/upstream"
	"github.com/spf13/cobra"
)

func newEmulatorsCmd(env *Env) *cobra.Command {
	return newGroupCmd("emulators", "Install and inspect emulators",
		newEmulatorsListCmd(env), newEmulatorsShowCmd(env), logged(newEmulatorsInstallCmd(env)),
		logged(newEmulatorsUpdateCmd(env)), newEmulatorsFilesCmd(env), logged(newEmulatorsRemoveCmd(env)),
		logged(newEmulatorsOpenCmd(env)))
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
			statuses, err := env.installations().Statuses(available)
			if err != nil {
				return err
			}
			checker := env.checker()
			for i := range statuses {
				if statuses[i].Problems, err = checker.Emulator(available[i]); err != nil {
					return err
				}
				if f, ok := available[i].Emulator.(emulators.Frontend); ok {
					if statuses[i].Cores, err = env.cores(f).Statuses(); err != nil {
						return err
					}
				}
			}
			return env.Print(emulatorsListOutput{statuses})
		},
	}
}

type installOutput struct {
	Emulator string `json:"emulator"`
	emulators.Version
	Cores []emulators.InstalledCore `json:"cores,omitempty"` // those --core asked for
}

func (o installOutput) String() string {
	lines := make([]string, 0, 1+len(o.Cores))
	lines = append(lines, fmt.Sprintf("installed %s %s", o.Emulator, o.Version.Version))
	for _, c := range o.Cores {
		lines = append(lines, fmt.Sprintf("installed core %s %s", c.ID, c.Version))
	}
	return strings.Join(lines, "\n")
}

func newEmulatorsInstallCmd(env *Env) *cobra.Command {
	var (
		from, version string
		cores         []string
	)
	cmd := &cobra.Command{
		Use:   "install <name> [--version <v>] [--from <file>] [--core <c>]…",
		Short: "Install an emulator: the latest release it follows, a given version, or a local AppImage; and cores",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := managedBuild(cmd.Context(), env, args[0])
			if err != nil {
				return err
			}
			var f emulators.Frontend
			if len(cores) > 0 {
				if f, err = frontendOf(b); err != nil {
					return err
				}
			}
			var v emulators.Version
			if from != "" {
				v, err = installFile(cmd.Context(), env, b, from, version)
			} else {
				v, err = installRelease(cmd.Context(), env, b, version)
			}
			if err != nil {
				return err
			}
			installed, err := installCores(cmd.Context(), env, f, cores)
			if err != nil {
				return err
			}
			return env.Print(installOutput{b.ID, v, installed})
		},
	}
	cmd.Flags().StringSliceVar(&cores, "core", nil, "a core of a frontend to install too, at its newest build")
	cmd.Flags().StringVar(&from, "from", "", "local AppImage to install instead of downloading one")
	cmd.Flags().StringVar(&version, "version", "",
		"release to download (default: the latest); with --from, the name to give it (default: local-<sha256>)")
	return cmd
}

// installFile installs a local AppImage of b, as download does a release.
func installFile(ctx context.Context, env *Env, b emulators.Build, from, version string) (emulators.Version, error) {
	store := emulators.NewStore(env.Dirs, env.Arch)
	_, had, err := store.Installed(b)
	if err != nil {
		return emulators.Version{}, err
	}
	v, err := store.InstallFile(b, from, version)
	if err != nil {
		return v, err
	}
	if err := installResources(ctx, env, b); err != nil {
		return v, err
	}
	return v, firstInstalled(env, b, had)
}

// firstInstalled sets, in b's config, what a build's first install brings, when it had no version before: player 1
// on Steam's pad, unless a controller is set already (by another build sharing its config, or the user), then the
// adapter's install defaults that are still unset.
func firstInstalled(env *Env, b emulators.Build, had bool) error {
	if had {
		return nil
	}
	home := env.homeOf(b)
	if err := settings.SetDefaultController(home, b.Emulator.ID()); err != nil {
		return err
	}
	return settings.SetInstallDefaults(home, b.Emulator)
}

// installRelease installs b's release for this device (the latest when version is ""), replacing the installed
// version, unless it is that one already.
func installRelease(ctx context.Context, env *Env, b emulators.Build, version string) (emulators.Version, error) {
	release, err := upstream.Resolve(ctx, env.HTTP, b.ID, b.Entry, env.Arch, version)
	if err != nil {
		return emulators.Version{}, err
	}
	return download(ctx, env, b, release)
}

// download installs release of b, replacing the installed version, unless it is that one already, and what its
// frontend lacks from the buildbot.
func download(ctx context.Context, env *Env, b emulators.Build, release upstream.Build) (emulators.Version, error) {
	store := emulators.NewStore(env.Dirs, env.Arch)
	installed, had, err := store.Installed(b)
	if err != nil {
		return emulators.Version{}, err
	}
	if had && installed.Version == release.Version {
		return installed, installResources(ctx, env, b)
	}
	body, size, err := upstream.Download(ctx, env.HTTP, release.URL)
	if err != nil {
		return emulators.Version{}, err
	}
	defer func() { _ = body.Close() }() // read only
	p := newProgress(env, "download", b.ID, fmt.Sprintf("downloading %s %s", b.Name, release.Version), size)
	v, err := store.Install(b, p.reader(body), release.Version)
	if err != nil {
		return v, err
	}
	if err := installResources(ctx, env, b); err != nil {
		return v, err
	}
	return v, firstInstalled(env, b, had)
}

// managedBuild returns the emulator named id when it is built for the device and armcade's to install.
func managedBuild(ctx context.Context, env *Env, id string) (emulators.Build, error) {
	b, err := availableBuild(ctx, env, id)
	if err == nil && !b.Managed() {
		return emulators.Build{}, emulators.Unmanaged(b)
	}
	return b, err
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
		return emulators.Build{}, errs.New(errs.CodeEmulatorUnsupported, errs.Params{"emulator": b.ID, "arch": env.Arch},
			fmt.Sprintf("%s is not built for %s", b.Name, env.Arch))
	}
	return b, nil
}

// newEmulatorsOpenCmd starts an emulator as `run` starts a game: installed when missing, prepared, recorded as the
// last run, then exec'ed; with --games-dir, its game list shows those folders' games.
func newEmulatorsOpenCmd(env *Env) *cobra.Command {
	var gameDirs []string
	cmd := &cobra.Command{
		Use:   "open <name>",
		Short: "Open an emulator with no game: its own interface, where what armcade offers no setting for is set",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := availableBuild(cmd.Context(), env, args[0])
			if err != nil {
				return err
			}
			runner, err := newRunner(cmd, env)
			if err != nil {
				return err
			}
			runner.UIScale = device.Detect(env.Device).UIScale()
			if runner.GameDirs, err = resolveGameDirs(gameDirs); err != nil {
				return err
			}
			return runner.RunEmulator(b)
		},
	}
	cmd.Flags().StringArrayVar(&gameDirs, "games-dir", nil,
		"a folder of games for the emulator's game list, added after the user's (repeatable; missing ones skipped)")
	return cmd
}

// resolveGameDirs returns the --games-dir values as real paths, as emulators compare the folders in their lists. An
// empty one (it would be the working directory) or one holding a line break (it would write lines into the
// emulator's config) is refused.
func resolveGameDirs(values []string) ([]string, error) {
	dirs := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" || strings.ContainsAny(v, "\r\n") {
			return nil, errs.UsageOf(fmt.Sprintf("--games-dir %q is not a folder's path", v))
		}
		dir, err := paths.Resolve(v)
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, dir)
	}
	return dirs, nil
}

type removeOutput struct {
	Emulator string `json:"emulator"`
}

func (o removeOutput) String() string { return "removed " + o.Emulator }

func newEmulatorsRemoveCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove an emulator; its games' saves and settings stay",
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
			if !b.Managed() {
				return emulators.Unmanaged(b)
			}
			if err := emulators.NewStore(env.Dirs, env.Arch).Remove(b); err != nil {
				return err
			}
			return env.Print(removeOutput{b.ID})
		},
	}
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
	// Frontends are the cores of each frontend that has some installed (with a name, the named build's), once
	// per program: whichever of its builds loads them.
	Frontends []coresUpdate `json:"frontends"`
}

func (o updateOutput) String() string {
	if len(o.Emulators) == 0 && len(o.Frontends) == 0 {
		return "no emulator installed"
	}
	lines := make([]string, 0, len(o.Emulators))
	line := func(name string, e *errs.Error, updated bool, current, latest string) {
		switch {
		case e != nil:
			lines = append(lines, fmt.Sprintf("%s: %s", name, e.Message))
		case updated:
			lines = append(lines, fmt.Sprintf("%s: %s → %s", name, current, latest))
		case latest == "":
			lines = append(lines, fmt.Sprintf("%s: %s, no longer published", name, current))
		case current == latest:
			lines = append(lines, fmt.Sprintf("%s: %s is the latest", name, current))
		default:
			lines = append(lines, fmt.Sprintf("%s: %s, %s available", name, current, latest))
		}
	}
	for _, r := range o.Emulators {
		line(r.Emulator, r.Error, r.Updated, r.Current, r.Latest)
	}
	for _, f := range o.Frontends {
		if f.Error != nil {
			line(f.Emulator+"'s cores", f.Error, false, "", "")
		}
		for _, c := range f.Cores {
			line(f.Emulator+"/"+c.Core, c.Error, c.Updated, c.Current, c.Latest)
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
			out := updateOutput{Emulators: make([]updateResult, len(targets))}
			failed := make([]error, len(targets))
			if check { // only reads: every upstream at once, each given updateCheckTimeout
				var wg sync.WaitGroup
				for i, t := range targets {
					wg.Go(func() {
						ctx, cancel := context.WithTimeout(cmd.Context(), updateCheckTimeout)
						defer cancel()
						out.Emulators[i], failed[i] = update(ctx, env, t, true)
					})
				}
				wg.Wait()
			} else {
				for i, t := range targets {
					out.Emulators[i], failed[i] = update(cmd.Context(), env, t, false)
				}
			}
			for i, err := range failed {
				if err != nil && len(args) == 1 {
					return err
				}
				if err != nil { // one failing must not hide what happened to the others
					t := targets[i]
					out.Emulators[i] = updateResult{Emulator: t.build.ID, Current: t.current, Error: asError(err, false)}
				}
			}
			if out.Frontends, err = updateFrontends(cmd.Context(), env, args, check); err != nil {
				return err
			}
			return env.Print(out)
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only report whether a newer release exists")
	return cmd
}

// updateFrontends updates the cores of every frontend that has some installed, or with a name in args, of that
// build's frontend; check only reports. Without a name, one failing is its entry's error.
func updateFrontends(ctx context.Context, env *Env, args []string, check bool) ([]coresUpdate, error) {
	frontends := []emulators.Frontend{}
	if len(args) == 1 {
		b, err := availableBuild(ctx, env, args[0])
		if err != nil {
			return nil, err
		}
		if f, ok := b.Emulator.(emulators.Frontend); ok {
			frontends = append(frontends, f)
		}
	} else {
		for _, e := range emulators.All() {
			if f, ok := e.(emulators.Frontend); ok {
				frontends = append(frontends, f)
			}
		}
	}
	out := []coresUpdate{}
	for _, f := range frontends {
		fctx, cancel := ctx, context.CancelFunc(func() {})
		if check {
			fctx, cancel = context.WithTimeout(ctx, updateCheckTimeout)
		}
		u, err := updateCores(fctx, env, f, check)
		cancel()
		switch {
		case err != nil && len(args) == 1:
			return nil, err
		case err != nil:
			u.Error = asError(err, false)
		case len(u.Cores) == 0:
			continue
		}
		out = append(out, u)
	}
	return out, nil
}

// updateCheckTimeout bounds each upstream's answer to update --check, which the plugin runs on its pages: a forge
// that does not answer from the device (git.eden-emu.dev from the Odin) must not hold them for minutes.
var updateCheckTimeout = 5 * time.Second

// updateTarget is an installed emulator and its current version.
type updateTarget struct {
	build   emulators.Build
	current string
}

// updateTargets returns the emulator named in args, which must be installed, or every installed one armcade
// installed: any other build is updated where it was installed.
func updateTargets(ctx context.Context, env *Env, args []string) ([]updateTarget, error) {
	builds, err := env.builds(ctx)
	if err != nil {
		return nil, err
	}
	among := slices.DeleteFunc(builds.Available(env.Arch), func(b emulators.Build) bool { return !b.Managed() })
	if len(args) == 1 {
		b, err := managedBuild(ctx, env, args[0])
		if err != nil {
			return nil, err
		}
		among = []emulators.Build{b}
	}
	statuses, err := env.installations().Statuses(among)
	if err != nil {
		return nil, err
	}
	var targets []updateTarget
	for i, s := range statuses {
		switch {
		case s.Current != nil:
			targets = append(targets, updateTarget{among[i], s.Current.Version})
		case len(args) == 1:
			return nil, errs.New(errs.CodeEmulatorMissing, errs.Params{"emulator": s.ID}, s.Name+" is not installed")
		}
	}
	return targets, nil
}

func update(ctx context.Context, env *Env, t updateTarget, check bool) (updateResult, error) {
	release, err := upstream.Resolve(ctx, env.HTTP, t.build.ID, t.build.Entry, env.Arch, "")
	if err != nil {
		return updateResult{}, err
	}
	r := updateResult{Emulator: t.build.ID, Current: t.current, Latest: release.Version}
	if check || release.Version == t.current {
		return r, nil
	}
	if _, err := download(ctx, env, t.build, release); err != nil {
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
	var b strings.Builder
	for _, f := range [][2]string{
		{"emulator", fmt.Sprintf("%s (%s)", o.ID, o.Name)}, {"adapter", o.Adapter}, {"systems", joinIDs(o.Systems)},
		{"version", current}, {"status", problemsText(o.Problems)},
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
		Short: "Show an emulator: its installed version, what stops it from running and the system files it reads",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := availableBuild(cmd.Context(), env, args[0])
			if err != nil {
				return err
			}
			statuses, err := env.installations().Statuses([]emulators.Build{b})
			if err != nil {
				return err
			}
			out := emulatorShowOutput{Status: statuses[0]}
			if out.Problems, err = env.checker().Emulator(b); err != nil {
				return err
			}
			f, err := files(env, b, "")
			if err != nil {
				return err
			}
			out.Files = f.Files
			return env.Print(out)
		},
	}
}
