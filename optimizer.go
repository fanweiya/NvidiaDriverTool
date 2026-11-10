package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	advapi32             = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	procRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	procRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	procRegCreateKeyExW  = advapi32.NewProc("RegCreateKeyExW")
	procRegCloseKey      = advapi32.NewProc("RegCloseKey")

	localTDRBackupMu sync.Mutex
	procCreateMutexW = kernel32.NewProc("CreateMutexW")
	procReleaseMutex = kernel32.NewProc("ReleaseMutex")
)

const (
	hkeyLocalMachine = 0x80000002
	keySetValue      = 0x0002
	keyQueryValue    = 0x0001
	regDword         = 4

	// errorCodeFileNotFound means the value is already absent, which is the
	// outcome a delete aims for.
	errorCodeFileNotFound = 2

	waitAbandoned = 0x00000080

	// graphicsDriversKeyPath is the registry key holding TdrDelay/TdrDdiDelay.
	graphicsDriversKeyPath = `SYSTEM\CurrentControlSet\Control\GraphicsDrivers`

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

// tdrMutexTimeoutMs specifies the cross-process mutex acquisition timeout in milliseconds.
// Defaults to 5000ms; can be lowered during unit tests.
var tdrMutexTimeoutMs uint32 = 5000

// acquireCrossProcessTDRLock acquires a Windows named mutex to serialize TDR backup
// operations across multiple instances or elevated child processes.
// Because Win32 mutex ownership is bound to the calling OS thread, runtime.LockOSThread
// pins the goroutine to the current OS thread until the mutex is released.
func acquireCrossProcessTDRLock() (func(), error) {
	runtime.LockOSThread()
	locked := true
	unlockThread := func() {
		if locked {
			locked = false
			runtime.UnlockOSThread()
		}
	}

	mutexName, _ := syscall.UTF16PtrFromString("Local\\NvidiaDriverTool_TDR_Backup_Mutex")
	hMutex, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(mutexName)))
	if hMutex == 0 {
		unlockThread()
		return func() {}, fmt.Errorf("failed to create cross-process mutex: %w", err)
	}

	timeout := tdrMutexTimeoutMs
	if timeout == 0 {
		timeout = 5000
	}
	ret, _, _ := procWaitForSingleObject.Call(hMutex, uintptr(timeout))
	if ret != waitObject0 && ret != waitAbandoned {
		procCloseHandle.Call(hMutex)
		unlockThread()
		return func() {}, fmt.Errorf("timeout waiting for cross-process TDR lock (code 0x%x)", ret)
	}

	unlock := func() {
		defer unlockThread()
		defer procCloseHandle.Call(hMutex)
		if ret, _, err := procReleaseMutex.Call(hMutex); ret == 0 {
			// Mutex was not released successfully (e.g. OS thread mismatch)
			_ = err
		}
	}
	return unlock, nil
}

// writeTDRBackupExclusive creates and writes the TDR backup file using O_EXCL.
// If writing fails, the file handle is explicitly closed BEFORE removal so Windows
// DeleteFile does not fail with ERROR_SHARING_VIOLATION.
func writeTDRBackupExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}

	writeErr := func() error {
		if _, err := f.Write(data); err != nil {
			return err
		}
		return f.Sync()
	}()

	closeErr := f.Close()
	if writeErr != nil {
		_ = os.Remove(path) // Safe to delete now that handle is closed
		return writeErr
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return closeErr
	}
	return nil
}

// loadTDRBackupWithRetry attempts to load the saved TDR backup from disk, retrying
// briefly if another process is actively writing the file (e.g. 0-byte or partial JSON).
func loadTDRBackupWithRetry(attempts int, delay time.Duration) (*TDRBackup, error) {
	path := tdrBackupPath()
	var lastErr error

	for i := 0; i < attempts; i++ {
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, err
			}
			lastErr = err
			time.Sleep(delay)
			continue
		}

		if len(data) == 0 {
			lastErr = fmt.Errorf("backup file is empty")
			time.Sleep(delay)
			continue
		}

		var backup TDRBackup
		if err := json.Unmarshal(data, &backup); err != nil {
			lastErr = fmt.Errorf("invalid backup format: %w", err)
			time.Sleep(delay)
			continue
		}

		return &backup, nil
	}

	return nil, lastErr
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

// withTDRLock holds both the in-process mutex and the cross-process named
// mutex for the whole fn, so a TDR change (backup read/write, registry writes,
// backup deletion) is one atomic transaction across tool instances. Without
// this, a restore running between an instance's backup and its registry writes
// can delete the baseline while the tweaks are still being applied.
func withTDRLock(fn func() error) error {
	localTDRBackupMu.Lock()
	defer localTDRBackupMu.Unlock()
	unlockProc, lockErr := acquireCrossProcessTDRLock()
	if lockErr != nil {
		return fmt.Errorf("failed to acquire cross-process TDR lock: %w", lockErr)
	}
	defer unlockProc()
	return fn()
}

// SaveTDRBackup reads the current TDR settings from registry, persists them to
// disk if no prior backup exists, and returns the baseline backup and log string.
// It runs the whole operation under withTDRLock.
func SaveTDRBackup() (*TDRBackup, string, error) {
	var result *TDRBackup
	var logMsg string
	err := withTDRLock(func() error {
		var e error
		result, logMsg, e = saveTDRBackupLocked()
		return e
	})
	if err != nil {
		return nil, "", err
	}
	return result, logMsg, nil
}

// saveTDRBackupLocked is the body of SaveTDRBackup without locking. The caller
// must hold withTDRLock so this shares one transaction with registry writes.
// It uses exclusive non-overwriting file creation to guarantee atomicity even
// if two tool instances are launched concurrently for the first time.
func saveTDRBackupLocked() (*TDRBackup, string, error) {
	// Double-checked locking: check if another process finished writing the baseline.
	if existing, err := loadTDRBackupWithRetry(5, 20*time.Millisecond); err == nil && existing != nil {
		return existing, formatBackupLog(existing, true), nil
	} else if !os.IsNotExist(err) {
		// Only remove corrupted residual files, not directories.
		if fi, statErr := os.Lstat(tdrBackupPath()); statErr == nil && !fi.IsDir() {
			_ = os.Remove(tdrBackupPath())
		}
	}

	graphicsDriversKey := graphicsDriversKeyPath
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

	// Atomic, non-overwriting creation: O_EXCL prevents overriding an existing backup.
	if err := writeTDRBackupExclusive(tdrBackupPath(), data); err != nil {
		if os.IsExist(err) {
			// Another concurrent instance completed file creation first; load its baseline.
			if existing, loadErr := loadTDRBackupWithRetry(10, 20*time.Millisecond); loadErr == nil && existing != nil {
				return existing, formatBackupLog(existing, true), nil
			}
			// If loading still failed and it's a regular file, remove it to allow healing on next run.
			if fi, statErr := os.Lstat(tdrBackupPath()); statErr == nil && !fi.IsDir() {
				_ = os.Remove(tdrBackupPath())
			}
		}
		return nil, "", fmt.Errorf("failed to write TDR backup file: %w", err)
	}

	return backup, formatBackupLog(backup, false), nil
}

// LoadTDRBackup loads the saved TDR backup from disk with retry protection.
func LoadTDRBackup() (*TDRBackup, error) {
	return loadTDRBackupWithRetry(5, 20*time.Millisecond)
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
// enables NVIDIA Persistence Mode. The backup read and the registry writes run
// under one withTDRLock transaction, so a concurrent restore cannot delete the
// rollback baseline in the middle of the modification.
func ApplyStabilityTweaks() ([]string, error) {
	var logs []string
	err := withTDRLock(func() error {
		graphicsDriversKey := graphicsDriversKeyPath

		// Read and persist original values before any changes (for rollback reference).
		// saveTDRBackupLocked is used because the transaction lock is already held.
		backup, backupLog, err := saveTDRBackupLocked()
		if err != nil {
			return fmt.Errorf("failed to save TDR backup (registry modification aborted): %w", err)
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
			return fmt.Errorf("failed to open registry key (code %d, please run as Administrator)", ret)
		}
		defer procRegCloseKey.Call(hKey)

		delayVal := uint32(tdrDelaySec)

		if err := writeRegistryDword(hKey, "TdrDelay", delayVal); err != nil {
			return err
		}
		if err := writeRegistryDword(hKey, "TdrDdiDelay", delayVal); err != nil {
			// 第二个值写失败时回滚已写入的值，避免只应用一半
			rollbackRegistryValue(hKey, backup, "TdrDelay")
			logs = append(logs, "[TDR ROLLBACK] TdrDelay reverted because TdrDdiDelay could not be written")
			return err
		}
		logs = append(logs, fmt.Sprintf("[TDR OPTIMIZED] Successfully set TdrDelay = %d seconds (prevents AI/rendering false-positive timeout)", tdrDelaySec))
		logs = append(logs, fmt.Sprintf("[TDR OPTIMIZED] Successfully set TdrDdiDelay = %d seconds", tdrDelaySec))
		return nil
	})
	if err != nil {
		return logs, err
	}

	// Persistence mode is unrelated to the backup and the TDR registry values;
	// run it outside the transaction lock so a slow nvidia-smi never holds it.
	cmd := newHiddenCommand("nvidia-smi", "-pm", "1")
	if err := cmd.Run(); err == nil {
		logs = append(logs, "[POWER OPTIMIZED] Persistence Mode enabled via nvidia-smi")
	}

	return logs, nil
}

// openGraphicsDriversKey opens HKLM\SYSTEM\...\GraphicsDrivers for read+write.
// The caller must close the returned handle with RegCloseKey.
func openGraphicsDriversKey() (uintptr, error) {
	subKey, _ := syscall.UTF16PtrFromString(graphicsDriversKeyPath)
	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(
		hkeyLocalMachine,
		uintptr(unsafe.Pointer(subKey)),
		0,
		keySetValue|keyQueryValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != 0 {
		return 0, fmt.Errorf("failed to open registry key (code %d, please run as Administrator)", ret)
	}
	return hKey, nil
}

// writeRegistryDword writes a DWORD value into an already-open key.
// rollbackRegistryValue 把单个 TDR 值还原为备份记录的原始状态；原本不存在的值会被删除。
func rollbackRegistryValue(hKey uintptr, backup *TDRBackup, valueName string) {
	if backup == nil {
		return
	}
	had, original := false, uint32(0)
	switch valueName {
	case "TdrDelay":
		had, original = backup.HadDelay, backup.OrigDelay
	case "TdrDdiDelay":
		had, original = backup.HadDdi, backup.OrigDdi
	default:
		return
	}
	if !had {
		_ = deleteRegistryValue(hKey, valueName)
		return
	}
	_ = writeRegistryDword(hKey, valueName, original)
}

func writeRegistryDword(hKey uintptr, valueName string, value uint32) error {
	nameW, _ := syscall.UTF16PtrFromString(valueName)
	ret, _, _ := procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(nameW)),
		0,
		regDword,
		uintptr(unsafe.Pointer(&value)),
		4,
	)
	if ret != 0 {
		return fmt.Errorf("failed to set %s (code %d)", valueName, ret)
	}
	return nil
}

// deleteRegistryValue removes a value from an already-open key. A value that is
// already absent is treated as success, because the restore goal is "absent".
func deleteRegistryValue(hKey uintptr, valueName string) error {
	nameW, _ := syscall.UTF16PtrFromString(valueName)
	ret, _, _ := procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(nameW)))
	if ret != 0 && ret != errorCodeFileNotFound {
		return fmt.Errorf("failed to delete %s (code %d)", valueName, ret)
	}
	return nil
}

// tdrDelayRestoreLog describes restoring TdrDelay from the backup.
func tdrDelayRestoreLog(b *TDRBackup) string {
	if b.HadDelay {
		return fmt.Sprintf("[TDR RESTORE] TdrDelay = %d seconds (original value)", b.OrigDelay)
	}
	return "[TDR RESTORE] TdrDelay deleted (did not exist before the tweak)"
}

// tdrDdiRestoreLog describes restoring TdrDdiDelay from the backup.
func tdrDdiRestoreLog(b *TDRBackup) string {
	if b.HadDdi {
		return fmt.Sprintf("[TDR RESTORE] TdrDdiDelay = %d seconds (original value)", b.OrigDdi)
	}
	return "[TDR RESTORE] TdrDdiDelay deleted (did not exist before the tweak)"
}

// tdrRestoreLogs describes which TDR values a completed restore wrote back.
// Only use it once the restore has actually succeeded (the elevated-helper
// path in gui.go); RestoreTDRBackup appends the per-value lines as each
// write lands, so a failed write never produces a success line.
func tdrRestoreLogs(b *TDRBackup) []string {
	return []string{tdrDelayRestoreLog(b), tdrDdiRestoreLog(b)}
}

func RestoreTDRBackup() ([]string, error) {
	var logs []string
	err := withTDRLock(func() error {
		// Re-read under the transaction lock: another instance may have restored
		// or re-saved since this call started, so the baseline must be current.
		b, err := loadTDRBackupWithRetry(5, 20*time.Millisecond)
		if err != nil {
			return fmt.Errorf("no TDR backup available (%w)", err)
		}

		hKey, err := openGraphicsDriversKey()
		if err != nil {
			return err
		}
		defer procRegCloseKey.Call(hKey)

		// Append each value's log line only after its write/delete succeeds
		// (same pattern as ApplyStabilityTweaks): a failed write must not
		// leave a success line behind for an operation that never happened.
		if b.HadDelay {
			if err := writeRegistryDword(hKey, "TdrDelay", b.OrigDelay); err != nil {
				return err
			}
		} else if err := deleteRegistryValue(hKey, "TdrDelay"); err != nil {
			return err
		}
		logs = append(logs, tdrDelayRestoreLog(b))
		if b.HadDdi {
			if err := writeRegistryDword(hKey, "TdrDdiDelay", b.OrigDdi); err != nil {
				return err
			}
		} else if err := deleteRegistryValue(hKey, "TdrDdiDelay"); err != nil {
			return err
		}
		logs = append(logs, tdrDdiRestoreLog(b))

		if err := os.Remove(tdrBackupPath()); err == nil {
			logs = append(logs, "[TDR RESTORE] Backup file removed; registry values are back to their original state.")
		}
		return nil
	})
	if err != nil {
		return logs, err
	}
	return logs, nil
}
