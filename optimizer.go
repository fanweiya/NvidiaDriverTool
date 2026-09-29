package main

import (
	"fmt"
	"syscall"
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

	// Read original values before any changes (for rollback reference).
	origDelay, hadDelay := readRegistryDword(graphicsDriversKey, "TdrDelay")
	origDdi, hadDdi := readRegistryDword(graphicsDriversKey, "TdrDdiDelay")
	if hadDelay || hadDdi {
		dStr, ddiStr := "(default 2)", "(default 5)"
		if hadDelay {
			dStr = fmt.Sprintf("%d", origDelay)
		}
		if hadDdi {
			ddiStr = fmt.Sprintf("%d", origDdi)
		}
		logs = append(logs, fmt.Sprintf("[BACKUP] Original TDR values: TdrDelay=%s, TdrDdiDelay=%s (restore in registry to revert)", dStr, ddiStr))
	} else {
		logs = append(logs, "[BACKUP] No existing TDR values found (Windows defaults: TdrDelay=2, TdrDdiDelay=5)")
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
