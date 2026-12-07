// Command loadout links shared instructions and portable Agent Skills into
// supported AI coding harnesses.
package main

import (
	"os"

	"github.com/johnnymayodev/loadout/loadout/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
