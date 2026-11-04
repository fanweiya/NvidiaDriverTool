package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	detectorUser32            = syscall.NewLazyDLL("user32.dll")
	detectorAdvapi32          = syscall.NewLazyDLL("advapi32.dll")
	procEnumDisplayDevicesW   = detectorUser32.NewProc("EnumDisplayDevicesW")
	procDetectorRegOpenKeyExW = detectorAdvapi32.NewProc("RegOpenKeyExW")
	procDetectorRegQueryValW  = detectorAdvapi32.NewProc("RegQueryValueExW")
	procDetectorRegCloseKey   = detectorAdvapi32.NewProc("RegCloseKey")
)

type DISPLAY_DEVICEW struct {
	Cb           uint32
	DeviceName   [32]uint16
	DeviceString [128]uint16
	StateFlags   uint32
	DeviceID     [128]uint16
	DeviceKey    [128]uint16
}

// DetectLocalGPU detects NVIDIA GPU using a 4-tier robust fallback mechanism
func DetectLocalGPU() (*LocalGPUInfo, error) {
	// Tier 1: Multi-path nvidia-smi (checks PATH + standard install paths)
	info, err := queryNvidiaSmiMultiPath()
	if err == nil && info.Name != "" {
		checkCUDA129Compliance(info)
		return info, nil
	}

	// Tier 2: Pure Win32 API (EnumDisplayDevicesW + Video Registry) - 0 subprocesses, <1ms, 100% native
	info, err = queryWin32DisplayDevices()
	if err == nil && info.Name != "" {
		checkCUDA129Compliance(info)
		return info, nil
	}

	// Tier 3: Direct Windows Display Class Registry ({4d36e968-e325-11ce-bfc1-08002be10318})
	info, err = queryDisplayClassRegistry()
	if err == nil && info.Name != "" {
		checkCUDA129Compliance(info)
		return info, nil
	}

	// Tier 4: PowerShell CIM/WMI fallback
	info, err = queryWindowsCIM()
	if err == nil && info.Name != "" {
		checkCUDA129Compliance(info)
		return info, nil
	}

	return nil, fmt.Errorf("no NVIDIA graphics controller detected on this system")
}

// newHiddenCommand creates an exec.Cmd that never shows a console window.
// The tool is built as a GUI app (-H windowsgui); spawning console programs
// (nvidia-smi/tasklist/powershell) without this flag flashes a black window.
func newHiddenCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

const detectorProbeTimeout = 5 * time.Second

func runProbeCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.WaitDelay = 250 * time.Millisecond
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	return out.String(), nil
}

// Tier 1: Queries nvidia-smi checking both system PATH and standard absolute paths
func queryNvidiaSmiMultiPath() (*LocalGPUInfo, error) {
	// 所有候选路径共用这一层的时间预算，超时后继续后面的探测方式。
	ctx, cancel := context.WithTimeout(context.Background(), detectorProbeTimeout)
	defer cancel()
	candidates := []string{
		"nvidia-smi",
		`C:\Windows\System32\nvidia-smi.exe`,
		`C:\Program Files\NVIDIA Corporation\NVSMI\nvidia-smi.exe`,
	}

	for _, exePath := range candidates {
		if exePath != "nvidia-smi" {
			if _, err := os.Stat(exePath); err != nil {
				continue
			}
		}
		out, err := runProbeCommand(ctx, exePath, "--query-gpu=name,driver_version", "--format=csv,noheader")
		if err == nil && strings.TrimSpace(out) != "" {
			return parseNvidiaSmiOutput(out), nil
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("nvidia-smi query timed out: %w", ctx.Err())
		}
	}
	return nil, fmt.Errorf("nvidia-smi not available")
}

func parseNvidiaSmiOutput(output string) *LocalGPUInfo {
	// Keep the first adapter's name and version together on multi-GPU systems.
	line := strings.SplitN(strings.TrimSpace(output), "\n", 2)[0]
	parts := strings.SplitN(line, ",", 2)
	info := &LocalGPUInfo{Name: strings.TrimSpace(parts[0]), Source: "nvidia-smi"}
	if len(parts) == 2 {
		info.DriverVersion = strings.TrimSpace(parts[1])
	}
	return info
}

// Tier 2: Pure Win32 EnumDisplayDevicesW enumeration (Zero external processes, instant response)
func queryWin32DisplayDevices() (*LocalGPUInfo, error) {
	var dd DISPLAY_DEVICEW
	dd.Cb = uint32(unsafe.Sizeof(dd))

	for i := uint32(0); ; i++ {
		ret, _, _ := procEnumDisplayDevicesW.Call(0, uintptr(i), uintptr(unsafe.Pointer(&dd)), 0)
		if ret == 0 {
			break
		}
		devString := syscall.UTF16ToString(dd.DeviceString[:])
		devID := syscall.UTF16ToString(dd.DeviceID[:])
		devKey := syscall.UTF16ToString(dd.DeviceKey[:])

		// Check for NVIDIA Vendor ID (VEN_10DE) or NVIDIA in device string
		if strings.Contains(strings.ToUpper(devID), "VEN_10DE") || strings.Contains(strings.ToUpper(devString), "NVIDIA") {
			ver := readRegistryValue(devKey, "DriverVersion")
			return &LocalGPUInfo{
				Name:          devString,
				DriverVersion: parseWindowsDriverVersion(ver),
				Source:        "Win32 API (EnumDisplayDevices)",
			}, nil
		}
	}
	return nil, fmt.Errorf("no NVIDIA display device found via Win32 API")
}

// Tier 3: Query Windows Display Adapter Class Registry
func queryDisplayClassRegistry() (*LocalGPUInfo, error) {
	baseClass := `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	for i := 0; i < 16; i++ {
		subKey := fmt.Sprintf(`%s\%04d`, baseClass, i)
		provider := readRegistryPathValue(subKey, "ProviderName")
		desc := readRegistryPathValue(subKey, "DriverDesc")
		matchID := readRegistryPathValue(subKey, "MatchingDeviceId")

		if strings.Contains(strings.ToUpper(provider), "NVIDIA") ||
			strings.Contains(strings.ToUpper(desc), "NVIDIA") ||
			strings.Contains(strings.ToUpper(matchID), "VEN_10DE") {
			ver := readRegistryPathValue(subKey, "DriverVersion")
			name := desc
			if name == "" {
				name = readRegistryPathValue(subKey, "Device Description")
			}
			if name != "" {
				return &LocalGPUInfo{
					Name:          name,
					DriverVersion: parseWindowsDriverVersion(ver),
					Source:        "Windows Hardware Registry",
				}, nil
			}
		}
	}
	return nil, fmt.Errorf("no NVIDIA device found in Display Class registry")
}

// Tier 4: Query Win32_VideoController via PowerShell CIM
func queryWindowsCIM() (*LocalGPUInfo, error) {
	psScript := `Get-CimInstance Win32_VideoController | Where-Object { $_.Name -like '*NVIDIA*' -or $_.PNPDeviceID -like '*VEN_10DE*' } | Select-Object -Property Name, DriverVersion | ForEach-Object { "$($_.Name)|$($_.DriverVersion)" }`
	ctx, cancel := context.WithTimeout(context.Background(), detectorProbeTimeout)
	defer cancel()
	out, err := runProbeCommand(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", psScript)
	if err != nil {
		return nil, fmt.Errorf("WMI query failed: %w", err)
	}
	if strings.TrimSpace(out) == "" {
		return nil, fmt.Errorf("WMI query returned no NVIDIA controller")
	}

	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) == 0 {
		return nil, fmt.Errorf("no NVIDIA device found in WMI")
	}

	parts := strings.Split(strings.TrimSpace(lines[0]), "|")
	name := strings.TrimSpace(parts[0])
	if name == "" {
		return nil, fmt.Errorf("empty device name from WMI")
	}

	info := &LocalGPUInfo{
		Name:   name,
		Source: "Win32_VideoController (WMI)",
	}

	if len(parts) > 1 {
		info.DriverVersion = parseWindowsDriverVersion(parts[1])
	}
	return info, nil
}

// Helper: reads string value from registry using direct Win32 API
func readRegistryValue(deviceKey, valueName string) string {
	prefix := `\Registry\Machine\`
	if !strings.HasPrefix(strings.ToLower(deviceKey), strings.ToLower(prefix)) {
		return ""
	}
	subPath := deviceKey[len(prefix):]
	return readRegistryPathValue(subPath, valueName)
}

func readRegistryPathValue(subPath, valueName string) string {
	subPathW, _ := syscall.UTF16PtrFromString(subPath)
	var hKey uintptr
	ret, _, _ := procDetectorRegOpenKeyExW.Call(
		0x80000002, // HKEY_LOCAL_MACHINE
		uintptr(unsafe.Pointer(subPathW)),
		0,
		0x20019, // KEY_READ
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != 0 {
		return ""
	}
	defer procDetectorRegCloseKey.Call(hKey)

	valNameW, _ := syscall.UTF16PtrFromString(valueName)
	var valType uint32
	var valBuf [256]uint16
	valSize := uint32(len(valBuf) * 2)

	ret, _, _ = procDetectorRegQueryValW.Call(
		hKey,
		uintptr(unsafe.Pointer(valNameW)),
		0,
		uintptr(unsafe.Pointer(&valType)),
		uintptr(unsafe.Pointer(&valBuf[0])),
		uintptr(unsafe.Pointer(&valSize)),
	)
	// REG_SZ = 1; reject other types (REG_DWORD, REG_BINARY, etc.) to avoid
	// misinterpreting binary data as UTF-16 and silently returning garbled strings.
	if ret == 0 && valType == 1 {
		return syscall.UTF16ToString(valBuf[:])
	}
	return ""
}

// Converts Windows internal version format (e.g. 32.0.16.1692 -> 616.92)
func parseWindowsDriverVersion(rawVer string) string {
	rawVer = strings.TrimSpace(rawVer)
	subParts := strings.Split(rawVer, ".")
	if len(subParts) == 4 {
		lastCombined := subParts[2] + subParts[3]
		if len(lastCombined) >= 5 {
			majorStr := lastCombined[len(lastCombined)-5 : len(lastCombined)-2]
			minorStr := lastCombined[len(lastCombined)-2:]
			return fmt.Sprintf("%s.%s", majorStr, minorStr)
		}
	}
	return rawVer
}

// BaselineVersion is the minimum recommended driver version. It is defined
// once here; every UI string and the compliance check inject it, so a version
// bump touches a single line instead of eleven scattered literals.
const BaselineVersion = "572.60"

// checkCUDA129Compliance verifies if the driver meets the BaselineVersion requirement.
func checkCUDA129Compliance(info *LocalGPUInfo) {
	info.BaselineCUDA = ">= " + BaselineVersion + " (基线标准)"
	if info.DriverVersion == "" {
		info.NeedsUpgrade = true
		return
	}
	var baseMajor, baseMinor int
	fmt.Sscanf(BaselineVersion, "%d.%d", &baseMajor, &baseMinor)
	var major, minor int
	if _, err := fmt.Sscanf(info.DriverVersion, "%d.%d", &major, &minor); err != nil {
		info.NeedsUpgrade = true // unparseable version; conservatively recommend upgrade
		return
	}
	if major < baseMajor || (major == baseMajor && minor < baseMinor) {
		info.NeedsUpgrade = true
	} else {
		info.NeedsUpgrade = false
	}
}

// gpuBusyProcesses lists process names that commonly hold the GPU or its driver
// and may interfere with driver installation.
var gpuBusyProcesses = []string{
	"python.exe", "pythonw.exe", "conda.exe", // AI inference / training
	"nvcontainer.exe", "cuda.exe",
	"obs64.exe", "obs32.exe", // screen capture
	"msedge.exe", "chrome.exe", "firefox.exe", // browsers w/ hardware accel
	"zoom.exe", "teams.exe", "wechat.exe", // video conferencing
	"nvidia share.exe", "nvidia web helper.exe",
	"mvmf.exe", "imaging.exe", "microscope.exe",
}

// DetectGPUBusyProcesses returns a list of running process names that are likely
// using the GPU (best-effort, via tasklist). Used to warn the user before install.
func DetectGPUBusyProcesses() []string {
	cmd := newHiddenCommand("tasklist", "/FO", "CSV", "/NH")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil
	}
	running := map[string]bool{}
	for _, line := range strings.Split(out.String(), "\n") {
		line = strings.TrimSpace(line)
		if len(line) < 2 {
			continue
		}
		// CSV: "name.exe","pid",...
		name := strings.ToLower(strings.Trim(strings.SplitN(line, ",", 2)[0], `"`))
		running[name] = true
	}
	self := strings.ToLower(filepath.Base(os.Args[0]))
	var found []string
	seen := map[string]bool{}
	for _, p := range gpuBusyProcesses {
		if running[p] && p != self && !seen[p] {
			seen[p] = true
			found = append(found, p)
		}
	}
	return found
}
