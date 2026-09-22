package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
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
