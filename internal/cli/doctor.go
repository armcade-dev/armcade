package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/device"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

// minFree is the free space below which doctor warns: an emulator is ~70 MB, a Switch firmware ~350 MB.
const minFree = 1 << 30

// systemCheck is a system, the emulator its games run with, and what stops it.
type systemCheck struct {
	System   systems.ID     `json:"system"`
	Emulator string         `json:"emulator,omitempty"` // "" when none is built for the device
	Choice   choices.Source `json:"choice,omitempty"`   // system or default
	Core     string         `json:"core,omitempty"`     // the core a frontend loads
	// CoreChoice is why: system or default.
	CoreChoice choices.Source `json:"core_choice,omitempty"`
	Problems   []*errs.Error  `json:"problems"`
}

type doctorOutput struct {
	OK      bool          `json:"ok"` // nothing found
	Systems []systemCheck `json:"systems"`
	Device  []*errs.Error `json:"device"` // the device's own problems: no Vulkan driver, little free space
}

func (o doctorOutput) String() string {
	rows := make([][]string, len(o.Systems))
	for i, s := range o.Systems {
		rows[i] = []string{string(s.System), s.Emulator, problemsText(s.Problems)}
	}
	var b strings.Builder
	b.WriteString(table([]string{"SYSTEM", "EMULATOR", "STATUS"}, rows) + "\n\ndevice: " + problemsText(o.Device))
	if o.OK {
		b.WriteString("\n\nall good")
	}
	return b.String()
}

func newDoctorCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check everything games need: each system's emulator and system files, a Vulkan driver, free space",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			builds, err := env.builds(cmd.Context())
			if err != nil {
				return err
			}
			chosen, checker := env.choices(builds), env.checker()
			out := doctorOutput{OK: true, Systems: []systemCheck{}, Device: deviceProblems(env)}
			for _, s := range systems.All() {
				c := systemCheck{System: s.ID(), Problems: []*errs.Error{}}
				pick, ok, err := chosen.SystemPick(s.ID())
				switch {
				case err != nil:
					return err
				case !ok:
					c.Problems = append(c.Problems, errs.New(errs.CodeEmulatorUnsupported,
						errs.Params{"system": s.ID(), "arch": env.Arch},
						fmt.Sprintf("no emulator runs %s games on %s", s.ID(), env.Arch)))
				default:
					c.Emulator, c.Choice, c.Core, c.CoreChoice = pick.Build.ID, pick.Source, pick.Core, pick.CoreSource
					emulator, err := checker.Emulator(pick.Build)
					if err != nil {
						return err
					}
					core, err := checker.Core(pick.Build, pick.Core)
					if err != nil {
						return err
					}
					c.Problems = append(append(c.Problems, emulator...), core...)
				}
				out.OK = out.OK && len(c.Problems) == 0
				out.Systems = append(out.Systems, c)
			}
			out.OK = out.OK && len(out.Device) == 0
			return env.Print(out)
		},
	}
}

// deviceProblems checks what every emulator needs from the device.
func deviceProblems(env *Env) []*errs.Error {
	problems := []*errs.Error{}
	if len(device.Detect(env.Device).Vulkan) == 0 {
		problems = append(problems, errs.New(errs.CodeVulkanMissing, nil, "no Vulkan driver installed: emulators need one"))
	}
	if free, err := env.FreeSpace(existing(env.Dirs.Data)); err == nil && free < minFree {
		problems = append(problems, errs.New(errs.CodeDiskLow,
			errs.Params{"path": env.Dirs.Data, "free": free, "needed": minFree},
			fmt.Sprintf("%d MB free for armcade's data, below %d MB", free>>20, minFree>>20)))
	}
	return problems
}

// existing returns path, or its closest parent that exists: armcade's folder may not have been created yet.
func existing(path string) string {
	for {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) || filepath.Dir(path) == path {
			return path
		}
		path = filepath.Dir(path)
	}
}

func freeSpace(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}
