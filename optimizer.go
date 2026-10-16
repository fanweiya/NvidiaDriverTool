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

// tdrBackupDir allows overriding the backup folder during tests to avoid
// touching the user's real %LOCALAPPDATA%\NvidiaDriverTool\tdr_backup.json.
var tdrBackupDir string

func tdrBackupPath() string {
	if tdrBackupDir != "" {
		_ = os.MkdirAll(tdrBackupDir, 0755)
		return filepath.Join(tdrBackupDir, "tdr_backup.json")
	}
	if appData := os.Getenv("LOCALAPPDATA"); appData != "" {
		dir := filepath.Join(appData, "NvidiaDriverTool")
		_ = os.MkdirAll(dir, 0755)
		return filepath.Join(dir, "tdr_backup.json")
	}
	return filepath.Join(os.TempDir(), "nvidia_tdr_backup.json")
}

// formatBackupLog formats a human-readable log message describing the backed up TDR values.
func formatBackupLog(b *TDRBackup, preserved bool) string {
	prefix := "[BACKUP] Original TDR values"
	if preserved {
		prefix = "[BACKUP] Preserved initial TDR baseline"
	}
	if b.HadDelay || b.HadDdi {
		dStr, ddiStr := "(default 2)", "(default 5)"
		if b.HadDelay {
			dStr = fmt.Sprintf("%d", b.OrigDelay)
		}
		if b.HadDdi {
			ddiStr = fmt.Sprintf("%d", b.OrigDdi)
		}
		return fmt.Sprintf("%s: TdrDelay=%s (exists=%v), TdrDdiDelay=%s (exists=%v)", prefix, dStr, b.HadDelay, ddiStr, b.HadDdi)
	}
	if preserved {
		return "[BACKUP] Preserved initial TDR baseline: Windows defaults (TdrDelay=2, TdrDdiDelay=5, neither existed in registry)"
	}
	return "[BACKUP] No existing TDR values found (Windows defaults: TdrDelay=2, TdrDdiDelay=5, neither existed in registry)"
}

// SaveTDRBackup reads the current TDR settings from registry, persists them to
// disk if no prior backup exists, and returns the baseline backup and log string.
// If an initial backup is already present on disk, it is preserved without modification
// so subsequent optimization runs do not overwrite the initial configuration.
func SaveTDRBackup() (*TDRBackup, string, error) {
	if existing, err := LoadTDRBackup(); err == nil && existing != nil {
		return existing, formatBackupLog(existing, true), nil
	}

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

	data, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return nil, "", fmt.Errorf("failed to encode TDR backup: %w", err)
	}

	if err := os.WriteFile(tdrBackupPath(), data, 0644); err != nil {
		return nil, "", fmt.Errorf("failed to write TDR backup file: %w", err)
	}

	return backup, formatBackupLog(backup, false), nil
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
	// If saving the backup fails, abort modification immediately for safety.
	_, backupLog, err := SaveTDRBackup()
	if err != nil {
		return nil, fmt.Errorf("failed to save TDR backup (registry modification aborted): %w", err)
	}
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
