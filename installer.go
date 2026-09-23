package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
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
	return startInstallerWithElevation(func() error {
		if err := cmd.Start(); err != nil {
			return err
		}
		return cmd.Process.Release()
	}, func() error { return runInstallerElevated(installerPath, args) })
}

// Retry only ERROR_ELEVATION_REQUIRED; other launch failures must remain visible.
func startInstallerWithElevation(start, elevate func() error) error {
	err := start()
	if errors.Is(err, syscall.Errno(740)) {
		err = elevate()
	}
	if err != nil {
		return fmt.Errorf("failed to start installer: %w", err)
	}
	return nil
}

// Ask Windows for consent without relaunching the tool or repeating TDR changes.
func runInstallerElevated(path string, args []string) error {
	file, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	parameters, err := syscall.UTF16PtrFromString(strings.Join(args, " "))
	if err != nil {
		return err
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	result, _, callErr := procShellExecuteW.Call(0,
		uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(parameters)), 0, 1)
	if result <= 32 {
		if errors.Is(callErr, syscall.Errno(1223)) {
			return fmt.Errorf("Windows administrator authorization was cancelled: %w", callErr)
		}
		return fmt.Errorf("Windows could not authorize the installer (ShellExecute code %d); run the tool as Administrator", result)
	}
	return nil
}

// FindLatestDriverInDownloads scans the given directory for the most recent
// NVIDIA driver installer executable. It prefers files whose names look like
// NVIDIA driver packages and returns "" if none is found.
func FindLatestDriverInDownloads(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	var bestPath string
	var bestTime time.Time
	var bestScore int

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".exe") {
			continue
		}

		score := scoreDriverName(lower)
		if score == 0 {
			continue
		}

		info, err := e.Info()
		if err != nil {
			continue
		}
		mt := info.ModTime()

		// Higher score wins; on tie, newer file wins
		if score > bestScore || (score == bestScore && mt.After(bestTime)) {
			bestScore = score
			bestTime = mt
			bestPath = filepath.Join(dir, name)
		}
	}
	return bestPath
}

// scoreDriverName rates how likely a file name is an NVIDIA driver installer.
// 0 = not a candidate; higher = more confident.
func scoreDriverName(lower string) int {
	// Avoid picking our own tool or unrelated NVIDIA utilities first
	if strings.Contains(lower, "nvidiadrivertool") || strings.Contains(lower, "inspector") {
		return 0
	}

	hasNvidiaKeyword := strings.Contains(lower, "nvidia") ||
		strings.Contains(lower, "geforce") ||
		strings.Contains(lower, "quadro") ||
		strings.Contains(lower, "rtx") ||
		strings.Contains(lower, "gtx")

	// Typical official package names: "<ver>-desktop-win10-win11-64bit-...-dch-whql"
	hasVersion := containsVersionLike(lower)
	hasDriverToken := strings.Contains(lower, "driver") || strings.Contains(lower, "display") ||
		strings.Contains(lower, "desktop") || strings.Contains(lower, "notebook") ||
		strings.Contains(lower, "dch") || strings.Contains(lower, "whql") ||
		strings.Contains(lower, "win10") || strings.Contains(lower, "win11") ||
		strings.Contains(lower, "win-")

	if !hasNvidiaKeyword && !(hasVersion && hasDriverToken) {
		return 0
	}

	score := 1
	if hasNvidiaKeyword {
		score++
	}
	if hasDriverToken {
		score++
	}
	if hasVersion {
		score++
	}
	return score
}

// containsVersionLike reports whether s contains a pattern like "123.45"
func containsVersionLike(s string) bool {
	for i := 0; i+4 < len(s); i++ {
		if isDigit(s[i]) && isDigit(s[i+1]) && isDigit(s[i+2]) && s[i+3] == '.' && isDigit(s[i+4]) {
			return true
		}
	}
	return false
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
