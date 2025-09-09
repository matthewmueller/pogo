package main

import (
	"os"

	"github.com/matthewmueller/pogo/internal/cli"
)

func main() {
	os.Exit(cli.Run())
}
