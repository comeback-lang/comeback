// Command cb is the tool for the comeback language.
package main

import (
	"github.com/comeback-lang/comeback/internal/cli"
	"github.com/comeback-lang/comeback/internal/host"
)

func main() {
	res := cli.Run(host.Args())
	host.Stdout(res.Stdout)
	host.Stderr(res.Stderr)
	host.Exit(res.Code)
}
