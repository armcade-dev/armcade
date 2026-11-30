package cli

import (
	"fmt"
	"time"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/run"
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
			install := func(b emulators.Build, version string) error { // on first use
				if version == "" {
					_, err := installRelease(cmd.Context(), env, b, "")
					return err
				}
				return installAside(cmd.Context(), env, b, version)
			}
			builds, err := env.builds(cmd.Context())
			if err != nil {
				return err
			}
			runner := run.New(env.systems(), emulators.NewStore(env.Dirs, env.Arch), env.choices(builds),
				env.checker().Emulator, install, env.home(), env.Dirs.Logs())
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

type lastRunOutput run.Result

func (o lastRunOutput) String() string {
	when := o.At.Local().Format(time.DateTime)
	if o.Status == run.Started {
		return fmt.Sprintf("%s  started %s with %s", when, o.Path, o.Emulator)
	}
	reason := "unknown error"
	if o.Error != nil {
		reason = o.Error.Message
	}
	return fmt.Sprintf("%s  failed %s: %s", when, o.Path, reason)
}
