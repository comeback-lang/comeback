// The host package alone may import os, os/exec and runtime.
package fixture

import (
	"os"
	"os/exec"
	"runtime"
)

func goos() string { return runtime.GOOS }

func lookup(name string) (string, bool) { return os.LookupEnv(name) }

func find(name string) (string, error) { return exec.LookPath(name) }
