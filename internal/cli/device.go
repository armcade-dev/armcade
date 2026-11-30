package cli

import (
	"fmt"
	"strings"

	"github.com/armcade-dev/armcade/internal/device"
	"github.com/spf13/cobra"
)

func newDeviceCmd(env *Env) *cobra.Command {
	return newGroupCmd("device", "See what armcade detects of this device", newDeviceShowCmd(env))
}

type deviceOutput device.Info

func (o deviceOutput) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "arch:      %s\npage size: %d\nlanguage:  %s\nvulkan:    %s\n", o.Arch, o.PageSize,
		orDash(o.Language), orDash(strings.Join(o.Vulkan, ", ")))
	if len(o.Controllers) > 0 {
		rows := make([][]string, len(o.Controllers))
		for i, c := range o.Controllers {
			rows[i] = []string{c.Name, c.Vendor + ":" + c.Product}
		}
		b.WriteString("\n" + table([]string{"CONTROLLER", "ID"}, rows) + "\n")
	}
	if len(o.Screens) > 0 {
		rows := make([][]string, len(o.Screens))
		for i, s := range o.Screens {
			rows[i] = []string{s.Name, s.Mode}
		}
		b.WriteString("\n" + table([]string{"SCREEN", "MODE"}, rows) + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func newDeviceShowCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show the detected architecture, memory page size, language, controllers and screens",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return env.Print(deviceOutput(device.Detect(env.Device)))
		},
	}
}
