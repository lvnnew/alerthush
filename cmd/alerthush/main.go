package main

import (
	"github.com/lvnnew/alerthush/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		cli.ExitWithError(err)
	}
}
