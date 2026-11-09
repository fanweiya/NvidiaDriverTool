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

// InstallOptions controls how the NVIDIA installer is launched.
type InstallOptions struct {
	CleanInstall bool
	Silent       bool
}

// exitCodeSuccess and exitCodeRebootRequired are the NVIDIA setup.exe silent
// exit codes: 0 = installed, 1 = installed but a reboot is required.
const (
	exitCodeSuccess        = 0
	exitCodeRebootRequired = 1
)

// InstallResult reports the outcome of a completed installer run.
type InstallResult struct {
	ExitCode     int
	RebootNeeded bool
}

// ExecuteDriverInstaller launches the NVIDIA installer and blocks until it has
// actually exited, returning the real exit code instead of only "launched".
// onWait (optional) is invoked about every second so callers can show that the
// silent installer is still running.
func ExecuteDriverInstaller(installerPath string, opts InstallOptions, onWait func(elapsed time.Duration)) (InstallResult, error) {
	if err := VerifyDriverSignature(installerPath); err != nil {
		return InstallResult{}, fmt.Errorf("refusing to execute unverified driver installer: %w", err)
	}
	args := installerArgs(opts)
	code, err := startInstallerWithElevation(
		// setup.exe is a console-subsystem binary, so a silent run must have its
		// console hidden or a black window flashes/stays. Non-silent runs keep
		// the window so NVIDIA's own installer UI is visible.
		func() (int, error) { return runAndWait(exec.Command(installerPath, args...), onWait, opts.Silent) },
		func() (int, error) { return runElevatedAndWait(installerPath, args, onWait) },
	)
	if err != nil {
		return InstallResult{}, err
	}
	return InstallResult{ExitCode: code, RebootNeeded: code == exitCodeRebootRequired}, nil
}

// installerArgs builds the NVIDIA setup.exe command line. -noreboot keeps the
// installer from restarting the machine so the caller stays in control.
func installerArgs(opts InstallOptions) []string {
	var args []string
	if opts.Silent {
		args = append(args, "-s")
	}
	if opts.CleanInstall {
		args = append(args, "-clean")
	}
	return append(args, "-noreboot")
}

// startInstallerWithElevation starts the installer, escalating only when Windows
// demands it (ERROR_ELEVATION_REQUIRED); other launch failures stay visible.
func startInstallerWithElevation(start, elevate func() (int, error)) (int, error) {
	code, err := start()
	if errors.Is(err, syscall.Errno(740)) {
		code, err = elevate()
	}
	if err != nil {
		return code, fmt.Errorf("failed to start installer: %w", err)
	}
	return code, nil
}

// runAndWait starts a non-elevated child and waits for it to exit. When
// hideConsole is set the child's console window is suppressed (used for silent
// installs of console-subsystem installers like NVIDIA setup.exe).
func runAndWait(cmd *exec.Cmd, onWait func(time.Duration), hideConsole bool) (int, error) {
	if hideConsole {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	return waitWithProgress(cmd, onWait)
}

// waitWithProgress blocks until the process exits, ticking onWait every second.
func waitWithProgress(cmd *exec.Cmd, onWait func(time.Duration)) (int, error) {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	start := time.Now()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return processExitCode(err)
		case <-ticker.C:
			if onWait != nil {
				onWait(time.Since(start))
			}
		}
	}
}

// processExitCode turns a Wait error into the process exit code. A non-zero code
// is data (e.g. 1 means "reboot required"), not a launch failure.
func processExitCode(waitErr error) (int, error) {
	if waitErr == nil {
		return exitCodeSuccess, nil
	}
	var exit *exec.ExitError
	if errors.As(waitErr, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode(), nil
	}
	return 0, waitErr
}

// shellExecuteInfoW mirrors the Win32 SHELLEXECUTEINFOW structure.
type shellExecuteInfoW struct {
	CbSize       uint32
	FMask        uint32
	Hwnd         uintptr
	LpVerb       *uint16
	LpFile       *uint16
	LpParameters *uint16
	LpDirectory  *uint16
	NShow        int32
	HInstApp     uintptr
	LpIDList     uintptr
	LpClass      *uint16
	HkeyClass    uintptr
	DwHotKey     uint32
	HIcon        uintptr
	HProcess     uintptr
}

const (
	seeMaskNoCloseProcess     = 0x00000040
	seeMaskNoNewConsole       = 0x00008000
	swShowNormal              = 1
	waitObject0               = 0
	waitTimeout               = 0x102
	waitPollMillis            = 1000
	tokenInformationElevation = 20 // TokenElevation
)

var advapi32Installer = syscall.NewLazyDLL("advapi32.dll")
var procGetTokenInformation = advapi32Installer.NewProc("GetTokenInformation")

// runElevatedAndWait elevates via ShellExecuteExW and waits for the child to
// exit, so the caller learns the real exit code rather than just "launched".
func runElevatedAndWait(path string, args []string, onWait func(time.Duration)) (int, error) {
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	parameters, err := syscall.UTF16PtrFromString(strings.Join(args, " "))
	if err != nil {
		return 0, err
	}
	sei := shellExecuteInfoW{
		FMask:        seeMaskNoCloseProcess | seeMaskNoNewConsole,
		LpVerb:       verb,
		LpFile:       file,
		LpParameters: parameters,
		NShow:        swShowNormal,
	}
	sei.CbSize = uint32(unsafe.Sizeof(sei))
	ret, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ret == 0 {
		if errors.Is(callErr, syscall.Errno(1223)) {
			return 0, fmt.Errorf("Windows administrator authorization was cancelled")
		}
		return 0, fmt.Errorf("Windows could not authorize the operation; run the tool as Administrator")
	}
	defer procCloseHandle.Call(sei.HProcess)

	start := time.Now()
	for {
		res, _, _ := procWaitForSingleObject.Call(sei.HProcess, uintptr(waitPollMillis))
		if res == waitObject0 {
			break
		}
		if res == waitTimeout {
			if onWait != nil {
				onWait(time.Since(start))
			}
			continue
		}
		return 0, fmt.Errorf("waiting for the elevated process failed (code %d)", res)
	}
	var code uint32
	ret, _, _ = procGetExitCodeProcess.Call(sei.HProcess, uintptr(unsafe.Pointer(&code)))
	if ret == 0 {
		return 0, fmt.Errorf("failed to retrieve installer exit code")
	}
	return int(code), nil
}

// isElevated reports whether the current process has Administrator rights.
// The elevation check must bypass the LUA group, hence TokenElevation query.
func isElevated() bool {
	var elevation uint32
	var retLen uint32
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer token.Close()
	r, _, _ := procGetTokenInformation.Call(
		uintptr(token), tokenInformationElevation,
		uintptr(unsafe.Pointer(&elevation)), unsafe.Sizeof(elevation),
		uintptr(unsafe.Pointer(&retLen)),
	)
	return r != 0 && elevation != 0
}

// runElevatedSelf relaunches this tool with the given args under UAC and waits
// for it to exit, returning its exit code. Used for one-shot privileged work
// that must not restart the GUI.
func runElevatedSelf(args ...string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	return runElevatedAndWait(exe, args, nil)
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

var (
	wintrustDLL        = syscall.NewLazyDLL("wintrust.dll")
	procWinVerifyTrust = wintrustDLL.NewProc("WinVerifyTrust")
)

var winTrustActionGenericVerifyV2 = syscall.GUID{
	Data1: 0x00AAC56B,
	Data2: 0xCD44,
	Data3: 0x11D0,
	Data4: [8]byte{0x8C, 0xC2, 0x00, 0xC0, 0x4F, 0xC2, 0x95, 0xEE},
}

type winTrustFileInfo struct {
	cbStruct       uint32
	pcwszFilePath  *uint16
	hFile          uintptr
	pgKnownSubject uintptr
}

type winTrustData struct {
	cbStruct            uint32
	pPolicyCallbackData uintptr
	pSIPClientData      uintptr
	dwUIChoice          uint32
	fdwRevocationChecks uint32
	dwUnionChoice       uint32
	pFile               uintptr
	dwStateAction       uint32
	hStateData          uintptr
	pwszURLReference    uintptr
	dwProvFlags         uint32
	dwUIContext         uint32
	pCertServerCheck    uintptr
}

const (
	wtdChoiceFile        = 1
	wtdUINone            = 2
	wtdRevokeNone        = 0
	wtdStateactionIgnore = 0
	wtdSaferFlag         = 0x00000100
)

// VerifyDriverSignature verifies the Authenticode digital signature of an installer
// executable using Windows WinVerifyTrust. Returns nil if the signature is valid.
func VerifyDriverSignature(filePath string) error {
	if _, err := os.Stat(filePath); err != nil {
		return err
	}
	filePathW, err := syscall.UTF16PtrFromString(filePath)
	if err != nil {
		return err
	}

	var fileInfo winTrustFileInfo
	fileInfo.cbStruct = uint32(unsafe.Sizeof(fileInfo))
	fileInfo.pcwszFilePath = filePathW

	var trustData winTrustData
	trustData.cbStruct = uint32(unsafe.Sizeof(trustData))
	trustData.dwUIChoice = wtdUINone
	trustData.fdwRevocationChecks = wtdRevokeNone
	trustData.dwUnionChoice = wtdChoiceFile
	trustData.pFile = uintptr(unsafe.Pointer(&fileInfo))
	trustData.dwStateAction = wtdStateactionIgnore
	trustData.dwProvFlags = wtdSaferFlag

	ret, _, _ := procWinVerifyTrust.Call(
		^uintptr(0), // INVALID_HANDLE_VALUE = (HWND)-1
		uintptr(unsafe.Pointer(&winTrustActionGenericVerifyV2)),
		uintptr(unsafe.Pointer(&trustData)),
	)
	status := int32(ret)
	if status != 0 {
		return fmt.Errorf("digital signature verification failed (code 0x%08X); installer may be corrupted, untrusted, or unsigned", uint32(status))
	}
	return nil
}
