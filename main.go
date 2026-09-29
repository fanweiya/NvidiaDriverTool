package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

var (
	kernel32Main      = syscall.NewLazyDLL("kernel32.dll")
	procAttachConsole = kernel32Main.NewProc("AttachConsole")
	procGetStdHandle  = kernel32Main.NewProc("GetStdHandle")
)

const attachParentProcess = ^uintptr(0)
const stdOutputHandle = ^uintptr(11) + 1 // (DWORD)-11

// attachConsoleIfNeeded attaches to the parent console only when the process was
// launched from a terminal. When started by double-click (GUI subsystem, no
// inherited stdout handle) it does nothing, so no console window ever flashes.
func attachConsoleIfNeeded() {
	// If we already inherit a valid stdout handle, a parent console exists.
	h, _, _ := procGetStdHandle.Call(stdOutputHandle)
	if h == 0 || h == ^uintptr(0) {
		return // GUI launch: no console, skip attach to avoid a flashing console window
	}
	procAttachConsole.Call(attachParentProcess)
}

func main() {
	// Attach to parent console if run from terminal
	attachConsoleIfNeeded()

	cliMode := flag.Bool("cli", false, "Run in headless CLI mode")
	tdrOnly := flag.Bool("tdr-only", false, "Apply TDR 60s registry tweaks and exit")
	autoMode := flag.Bool("auto", false, "Fully automated detect, query, download, and install")
	silentInstall := flag.Bool("silent", false, "Execute driver installer silently")
	customGPU := flag.String("gpu", "", "Manually specify target GPU model (e.g. 'RTX 4000 Ada')")
	lang := flag.String("lang", "", "UI language: zh (default) or en")
	selfTest := flag.Bool("selftest", false, "Check GUI/rich-edit availability and exit")
	flag.Parse()

	if *lang == "en" {
		SetLang(LangEN)
	}

	if *selfTest {
		runSelfTest()
		return
	}

	if *tdrOnly {
		fmt.Println("Applying TDR 60s registry tweaks...")
		logs, err := ApplyStabilityTweaks()
		for _, l := range logs {
			fmt.Println(l)
		}
		if err != nil {
			fmt.Printf("Error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Done.")
		os.Exit(0) // ensure elevated child process terminates immediately
	}

	if *cliMode || *autoMode || *customGPU != "" {
		runCLI(*autoMode, *silentInstall, *customGPU)
		return
	}

	// Default to native Windows GUI
	StartGUI()
	// Force process termination: DestroyWindow has already been called and
	// the message loop exited, but background goroutines (warm-up detection,
	// network requests, etc.) may still be running. os.Exit ensures the
	// process disappears from Task Manager immediately rather than lingering
	// until every goroutine unwinds.
	os.Exit(0)
}

// runSelfTest reports whether the RichEdit library loads and key features are wired.
func runSelfTest() {
	if err := msftedit.Load(); err != nil {
		fmt.Printf("[SELFTEST] RichEdit (msftedit.dll): UNAVAILABLE - %v\n", err)
		fmt.Println("[SELFTEST] Log box will fall back to plain EDIT (no colors).")
	} else {
		fmt.Println("[SELFTEST] RichEdit (msftedit.dll): OK (colored log enabled)")
	}
	procs := DetectGPUBusyProcesses()
	fmt.Printf("[SELFTEST] GPU-busy process detection: %d running (%v)\n", len(procs), procs)
	fmt.Printf("[SELFTEST] i18n keys: zh=%d en=%d\n", len(zhStrings), len(enStrings))
}

func runCLI(auto bool, silent bool, manualGPU string) {
	fmt.Println("=========================================================")
	fmt.Println("  NVIDIA Official Driver Downloader & Deployer v1.0")
	fmt.Println(T("log_copyright"))
	fmt.Println("=========================================================")

	// 1. Detect
	var gpu *LocalGPUInfo
	var err error
	if manualGPU != "" {
		fmt.Printf("[1/4] Using manually specified GPU: %s\n", manualGPU)
		gpu = &LocalGPUInfo{
			Name:          manualGPU,
			DriverVersion: "Manual Query",
			Source:        "CLI Flag (--gpu)",
			NeedsUpgrade:  true,
		}
	} else {
		fmt.Println("[1/4] Detecting local GPU hardware...")
		gpu, err = DetectLocalGPU()
		if err != nil {
			fmt.Printf("Error: %v\n", err)
			return
		}
		fmt.Printf("Detected GPU:    %s\n", gpu.Name)
		fmt.Printf("Current Driver:  %s\n", gpu.DriverVersion)
		fmt.Printf("Baseline Check: Needs upgrade = %v (Baseline >= 572.60)\n", gpu.NeedsUpgrade)
	}

	// 2. Query
	fmt.Println("\n[2/4] Querying NVIDIA official product database...")
	logNetwork := func(message string) { fmt.Println(message) }
	products, err := FetchMetadataWithLog(logNetwork)
	if err != nil {
		fmt.Printf("Error fetching metadata: %v\n", err)
		return
	}

	matched, err := MatchGPU(gpu.Name, products)
	if err != nil {
		fmt.Printf("Error matching model: %v\n", err)
		return
	}
	fmt.Printf("Matched Model:   %s\n", matched.ProductNameMeta)

	driver, err := QueryDriverWithLog(matched, logNetwork)
	if err != nil {
		fmt.Printf("Error querying driver: %v\n", err)
		return
	}
	proLabel := driver.Name
	fmt.Printf("Latest Driver:   v%s [%s]\n", driver.Version, proLabel)
	fmt.Printf("Package Size:    %s\n", driver.FileSize)
	fmt.Printf("Release Date:    %s\n", driver.ReleaseDate)
	fmt.Printf("Official URL:    %s\n", driver.DownloadURL)

	if !auto {
		fmt.Println(T("cli_no_auto_hint"))
		return
	}

	// 3. Download
	destDir := filepath.Join(os.Getenv("USERPROFILE"), "Downloads")
	fmt.Printf("\n[3/4] Downloading driver to %s...\n", destDir)
	savedFile, err := DownloadDriverWithLog(driver.DownloadURL, destDir, func(pct int, speedMB, currMB, totMB float64) {
		fmt.Printf("\rProgress: %3d%% (%.1f MB / %.1f MB) | Speed: %.2f MB/s", pct, currMB, totMB, speedMB)
	}, func(message string) { fmt.Println("\n" + message) })
	fmt.Println()
	if err != nil {
		fmt.Printf("Download error: %v\n", err)
		fmt.Println(T("warn_rate_limit"))
		if ShouldSuggestManualPage() {
			fmt.Println(T("warn_manual_page"))
			fmt.Printf(T("warn_manual_tip")+"\n", matched.ProductNameMeta, driver.Version)
		}
		return
	}
	fmt.Printf("Downloaded file: %s\n", savedFile)

	// 4. Apply TDR
	fmt.Println("\n[Applying Stability Tweaks]...")
	logs, err := ApplyStabilityTweaks()
	for _, l := range logs {
		fmt.Println(l)
	}
	if err != nil {
		fmt.Printf("Warning: %v\n", err)
	}

	// 5. Install
	fmt.Printf("\n[4/4] Executing NVIDIA installer (clean install = true, silent = %v)...\n", silent)
	onWait := func(elapsed time.Duration) {
		if silent {
			fmt.Printf("\rInstaller running... %s   ", elapsed.Round(time.Second))
		}
	}
	result, err := ExecuteDriverInstaller(savedFile, InstallOptions{CleanInstall: true, Silent: silent}, onWait)
	if err != nil {
		fmt.Printf("\nInstall error: %v\n", err)
		return
	}
	fmt.Println()
	if result.ExitCode != exitCodeSuccess && result.ExitCode != exitCodeRebootRequired {
		fmt.Printf("Installer exited with code %d (may indicate a failed install).\n", result.ExitCode)
		return
	}
	if result.RebootNeeded {
		fmt.Println("Installer finished (exit code 1): reboot required to complete the installation.")
		return
	}
	fmt.Println("Installer finished successfully.")
}
