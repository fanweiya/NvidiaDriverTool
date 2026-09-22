package main

import (
	"fmt"
	"os/exec"
)

// ExecuteDriverInstaller launches the downloaded NVIDIA installer with clean and silent options
func ExecuteDriverInstaller(installerPath string, cleanInstall bool, silent bool) error {
	var args []string

	if silent {
		args = append(args, "-s")
	}
	if cleanInstall {
		args = append(args, "-clean")
	}
	args = append(args, "-noreboot")

	cmd := exec.Command(installerPath, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start installer: %w", err)
	}

	return nil
}
