package cli

import (
	"fmt"
	"time"

	"github.com/armcade-dev/armcade/internal/device"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/run"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newRunCmd(env *Env) *cobra.Command {
	var (
		last bool
		bios string
	)
	cmd := &cobra.Command{
		Use:   "run <path> | run --bios <system> | run --last",
		Short: "Start a game with its emulator, boot a system's BIOS, or show the result of the last run",
		Args: func(cmd *cobra.Command, args []string) error {
			if last && bios != "" {
				return errs.UsageOf("--last and --bios cannot go together")
			}
			if last || bios != "" {
				return cobra.NoArgs(cmd, args)
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			runner, err := newRunner(cmd, env)
			if err != nil {
				return err
			}
			if bios != "" {
				system, err := findSystem(bios)
				if err != nil {
					return err
				}
				return runner.RunBIOS(system.ID())
			}
			if !last {
				return runner.Run(args[0])
			}
			res, found, err := runner.Last()
			if err != nil {
				return err
			}
			if !found {
				return errs.NotFoundOf("run", "last")
			}
			return env.Print(lastRunOutput(res))
		},
	}
	cmd.Flags().BoolVar(&last, "last", false, "show the result of the last run")
	cmd.Flags().StringVar(&bios, "bios", "", "boot the BIOS of a system (ps2), with the emulator its games run with: "+
		"the console's menu, where its language is set")
	return cmd
}

// newRunner returns the runner of cmd: it installs a missing emulator or core on first use and prepares the
// emulator's config before it starts.
func newRunner(cmd *cobra.Command, env *Env) (run.Runner, error) {
	install := func(b emulators.Build) error { // on first use
		_, err := installRelease(cmd.Context(), env, b, "")
		return err
	}
	installCore := func(b emulators.Build, core string) error {
		return fetchCore(cmd.Context(), env, b, core)
	}
	prepare := func(b emulators.Build) error {
		if err := adopt(env, b); err != nil {
			return err
		}
		return env.prepare(b)
	}
	builds, err := env.builds(cmd.Context())
	if err != nil {
		return run.Runner{}, err
	}
	chosen, err := env.choices(builds)
	if err != nil {
		return run.Runner{}, err
	}
	// A checker per question: it caches what it reads, and a run asks again once it installed a build.
	check := func(b emulators.Build, core string, system systems.ID) ([]*errs.Error, error) {
		return env.checker().Pick(b, core, system)
	}
	checkGame := func(b emulators.Build, core string, game systems.File) ([]*errs.Error, error) {
		if _, ok := b.Emulator.(emulators.GamePreparer); ok {
			busy, err := env.preparing(b)
			if err != nil {
				return nil, err
			}
			if busy { // a game being prepared for it: both would not fit in memory
				return []*errs.Error{errs.New(errs.CodePrepareBusy, errs.Params{"emulator": b.ID},
					"a game is being prepared for "+b.Name+": it runs no game meanwhile")}, nil
			}
		}
		return env.checker().Game(cmd.Context(), b, core, game)
	}
	runner := run.New(env.systems(), emulators.NewStore(env.Dirs, env.Arch), env.homeOf, chosen, check, checkGame,
		install, installCore, prepare, env.Dirs.Logs())
	runner.Adreno = device.Adreno(env.Device.Root)
	return runner, nil
}

type lastRunOutput run.Result

func (o lastRunOutput) String() string {
	when := o.At.Local().Format(time.DateTime)
	if o.Status == run.StatusStarted {
		return fmt.Sprintf("%s  started %s with %s", when, o.Path, o.Emulator)
	}
	reason := "unknown error"
	if o.Error != nil {
		reason = o.Error.Message
	}
	return fmt.Sprintf("%s  failed %s: %s", when, o.Path, reason)
}

// adopt sets, before the first run of a build installed outside armcade, what armcade sets on a first install
// (firstInstalled), in the build's config: it never installs one. Once per build: a marker records it (a Flatpak's in
// its own config), so what the user changes afterwards stays.
func adopt(env *Env, b emulators.Build) error {
	installed, home := env.installations(), env.homeOf(b)
	if b.Managed() || installed.Adopted(b, home) {
		return nil
	}
	if err := firstInstalled(env, b, false); err != nil {
		return err
	}
	return installed.Adopt(b, home)
}
