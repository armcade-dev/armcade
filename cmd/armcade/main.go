// Command armcade manages emulated games on SteamOS-like ARM handhelds.
package main

import (
	"os"

	"github.com/armcade-dev/armcade/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
