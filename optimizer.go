package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	advapi32           = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW   = advapi32.NewProc("RegOpenKeyExW")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
	procRegCloseKey     = advapi32.NewProc("RegCloseKey")
)

const (
	hkeyLocalMachine = 0x80000002
	keySetValue      = 0x0002
	regDword         = 4
)

// ApplyStabilityTweaks applies TdrDelay=60s and high-performance power configurations
func ApplyStabilityTweaks() ([]string, error) {
	var logs []string

	// 1. Inject TdrDelay and TdrDdiDelay to 60s
	subKey, _ := syscall.UTF16PtrFromString(`SYSTEM\CurrentControlSet\Control\GraphicsDrivers`)
	var hKey uintptr

	ret, _, _ := procRegOpenKeyExW.Call(
		hkeyLocalMachine,
		uintptr(unsafe.Pointer(subKey)),
		0,
		keySetValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != 0 {
		return logs, fmt.Errorf("failed to open registry key (code %d, please run as Administrator)", ret)
	}
	defer procRegCloseKey.Call(hKey)

	delayVal := uint32(60)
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
		logs = append(logs, "[TDR OPTIMIZED] Successfully set TdrDelay = 60 seconds (prevents AI inference timeout)")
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
		logs = append(logs, "[TDR OPTIMIZED] Successfully set TdrDdiDelay = 60 seconds")
	} else {
		return logs, fmt.Errorf("failed to set TdrDdiDelay (code %d)", ret)
	}

	// 2. Set NVIDIA driver power management mode to persistence if nvidia-smi is available
	cmd := newHiddenCommand("nvidia-smi", "-pm", "1")
	if err := cmd.Run(); err == nil {
		logs = append(logs, "[POWER OPTIMIZED] Persistence Mode enabled via nvidia-smi")
	}

	return logs, nil
}
