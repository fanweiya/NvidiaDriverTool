package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

var (
	advapi32              = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW      = advapi32.NewProc("RegOpenKeyExW")
	procRegSetValueExW     = advapi32.NewProc("RegSetValueExW")
	procRegQueryValueExW   = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey        = advapi32.NewProc("RegCloseKey")
)

const (
	hkeyLocalMachine = 0x80000002
	keySetValue      = 0x0002
	keyQueryValue    = 0x0001
	regDword         = 4

	// tdrDelaySec is the recommended TDR timeout. 15 seconds is enough to
	// prevent most AI-inference / rendering false-positive timeouts while
	// still detecting genuine GPU hangs quickly (default Windows value is 2s).
	tdrDelaySec = 15
)

// TDRBackup records the pre-optimization state of registry TDR values.
type TDRBackup struct {
	HadDelay   bool      `json:"had_delay"`
	OrigDelay  uint32    `json:"orig_delay"`
	HadDdi     bool      `json:"had_ddi"`
	OrigDdi    uint32    `json:"orig_ddi"`
	BackupTime time.Time `json:"backup_time"`
}

func tdrBackupPath() string {
	if appData := os.Getenv("LOCALAPPDATA"); appData != "" {
		dir := filepath.Join(appData, "NvidiaDriverTool")
		_ = os.MkdirAll(dir, 0755)
		return filepath.Join(dir, "tdr_backup.json")
	}
	return filepath.Join(os.TempDir(), "nvidia_tdr_backup.json")
}

// SaveTDRBackup reads the current TDR settings from registry, persists them to
// disk, and returns the backup object and a formatted log string.
func SaveTDRBackup() (*TDRBackup, string, error) {
	const graphicsDriversKey = `SYSTEM\CurrentControlSet\Control\GraphicsDrivers`
	origDelay, hadDelay := readRegistryDword(graphicsDriversKey, "TdrDelay")
	origDdi, hadDdi := readRegistryDword(graphicsDriversKey, "TdrDdiDelay")

	backup := &TDRBackup{
		HadDelay:   hadDelay,
		OrigDelay:  origDelay,
		HadDdi:     hadDdi,
		OrigDdi:    origDdi,
		BackupTime: time.Now(),
	}

	var saveErr error
	data, err := json.MarshalIndent(backup, "", "  ")
	if err == nil {
		saveErr = os.WriteFile(tdrBackupPath(), data, 0644)
	} else {
		saveErr = err
	}

	var logMsg string
	if hadDelay || hadDdi {
		dStr, ddiStr := "(default 2)", "(default 5)"
		if hadDelay {
			dStr = fmt.Sprintf("%d", origDelay)
		}
		if hadDdi {
			ddiStr = fmt.Sprintf("%d", origDdi)
		}
		logMsg = fmt.Sprintf("[BACKUP] Original TDR values: TdrDelay=%s (exists=%v), TdrDdiDelay=%s (exists=%v)", dStr, hadDelay, ddiStr, hadDdi)
	} else {
		logMsg = "[BACKUP] No existing TDR values found (Windows defaults: TdrDelay=2, TdrDdiDelay=5, neither existed in registry)"
	}

	return backup, logMsg, saveErr
}

// LoadTDRBackup loads the saved TDR backup from disk.
func LoadTDRBackup() (*TDRBackup, error) {
	data, err := os.ReadFile(tdrBackupPath())
	if err != nil {
		return nil, err
	}
	var backup TDRBackup
	if err := json.Unmarshal(data, &backup); err != nil {
		return nil, err
	}
	return &backup, nil
}

// readRegistryDword reads a DWORD value from HKLM. Returns (value, true) on
// success and (0, false) when the value does not exist or has a different type.
func readRegistryDword(subKey, valueName string) (uint32, bool) {
	subKeyW, _ := syscall.UTF16PtrFromString(subKey)
	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(
		hkeyLocalMachine,
		uintptr(unsafe.Pointer(subKeyW)),
		0,
		keyQueryValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != 0 {
		return 0, false
	}
	defer procRegCloseKey.Call(hKey)

	valNameW, _ := syscall.UTF16PtrFromString(valueName)
	var valType, valData uint32
	valSize := uint32(4)
	ret, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valNameW)),
		0,
		uintptr(unsafe.Pointer(&valType)),
		uintptr(unsafe.Pointer(&valData)),
		uintptr(unsafe.Pointer(&valSize)),
	)
	if ret == 0 && valType == regDword {
		return valData, true
	}
	return 0, false
}

// ApplyStabilityTweaks sets TdrDelay and TdrDdiDelay to a safe value and
// enables NVIDIA Persistence Mode. It logs original values so the user can
// revert if needed.
func ApplyStabilityTweaks() ([]string, error) {
	var logs []string
	const graphicsDriversKey = `SYSTEM\CurrentControlSet\Control\GraphicsDrivers`

	// Read and persist original values before any changes (for rollback reference).
	_, backupLog, _ := SaveTDRBackup()
	if backupLog != "" {
		logs = append(logs, backupLog)
	}

	// Open key with read + write access so we can verify our writes.
	subKey, _ := syscall.UTF16PtrFromString(graphicsDriversKey)
	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(
		hkeyLocalMachine,
		uintptr(unsafe.Pointer(subKey)),
		0,
		keySetValue|keyQueryValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != 0 {
		return logs, fmt.Errorf("failed to open registry key (code %d, please run as Administrator)", ret)
	}
	defer procRegCloseKey.Call(hKey)

	delayVal := uint32(tdrDelaySec)

	tdrName, _ := syscall.UTF16PtrFromString("TdrDelay")
	ret, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(tdrName)),
		0,
		regDword,
		uintptr(unsafe.Pointer(&delayVal)),
		4,
	)
	if ret == 0 {
		logs = append(logs, fmt.Sprintf("[TDR OPTIMIZED] Successfully set TdrDelay = %d seconds (prevents AI/rendering false-positive timeout)", tdrDelaySec))
	} else {
		return logs, fmt.Errorf("failed to set TdrDelay (code %d)", ret)
	}

	tdrDdiName, _ := syscall.UTF16PtrFromString("TdrDdiDelay")
	ret, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(tdrDdiName)),
		0,
		regDword,
		uintptr(unsafe.Pointer(&delayVal)),
		4,
	)
	if ret == 0 {
		logs = append(logs, fmt.Sprintf("[TDR OPTIMIZED] Successfully set TdrDdiDelay = %d seconds", tdrDelaySec))
	} else {
		return logs, fmt.Errorf("failed to set TdrDdiDelay (code %d)", ret)
	}

	// Enable NVIDIA driver persistence mode if nvidia-smi is available.
	cmd := newHiddenCommand("nvidia-smi", "-pm", "1")
	if err := cmd.Run(); err == nil {
		logs = append(logs, "[POWER OPTIMIZED] Persistence Mode enabled via nvidia-smi")
	}

	return logs, nil
}
