//go:build !unix

package runner

import "os/exec"

func setupProcess(*exec.Cmd) {}
