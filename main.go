package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
)

var (
	kernel32Main      = syscall.NewLazyDLL("kernel32.dll")
	procAttachConsole = kernel32Main.NewProc("AttachConsole")
	procGetStdHandle  = kernel32Main.NewProc("GetStdHandle")
)

const (
	attachParentProcess = ^uintptr(0)
	stdOutputHandle     = ^uintptr(11) + 1 // (DWORD)-11
	stdErrorHandle      = ^uintptr(12) + 1 // (DWORD)-12
)

func isValidHandle(h uintptr) bool {
	return h != 0 && h != ^uintptr(0)
}

// isCLIMode determines if the process was launched with command-line arguments.
func isCLIMode() bool {
	for _, arg := range os.Args[1:] {
		lower := strings.ToLower(arg)
		if strings.Contains(lower, "cli") ||
			strings.Contains(lower, "auto") ||
			strings.Contains(lower, "download-only") ||
			strings.Contains(lower, "tdr") ||
			strings.Contains(lower, "gpu") ||
			strings.Contains(lower, "selftest") ||
			strings.Contains(lower, "help") ||
			lower == "-h" || lower == "/h" || lower == "/?" {
			return true
		}
	}
	return false
}

// attachConsoleIfNeeded attaches to the parent console only when running in CLI
// mode and standard output/error are not already redirected to a file or pipe.
func attachConsoleIfNeeded() {
	if !isCLIMode() {
		return // GUI launch: avoid console attachment to prevent flashing
	}

	hOut, _, _ := procGetStdHandle.Call(stdOutputHandle)
	hErr, _, _ := procGetStdHandle.Call(stdErrorHandle)
	outRedirected := isValidHandle(hOut)
	errRedirected := isValidHandle(hErr)

	ret, _, _ := procAttachConsole.Call(attachParentProcess)
	if ret == 0 {
		return // Failed to attach to parent console
	}

	// Reopen standard handles to CONOUT$ if not already redirected
	if !outRedirected {
		if conout, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			os.Stdout = conout
		}
	}
	if !errRedirected {
		if conout, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			os.Stderr = conout
		}
	}
}

func main() {
	configureUpdates()
	startUpdateCleanup()

	// Attach to parent console if run from terminal
	attachConsoleIfNeeded()

	cliMode := flag.Bool("cli", false, "Run in headless CLI mode")
	tdrOnly := flag.Bool("tdr-only", false, "Apply TDR 15s registry tweaks and exit")
	tdrRestore := flag.Bool("tdr-restore", false, "Restore original TDR registry values from backup and exit")
	autoMode := flag.Bool("auto", false, "Fully automated detect, query, download, and install")
	downloadOnly := flag.Bool("download-only", false, "Download the official driver without installing it")
	silentInstall := flag.Bool("silent", false, "Execute driver installer silently")
	customGPU := flag.String("gpu", "", "Manually specify target GPU model (e.g. 'RTX 4000 Ada')")
	lang := flag.String("lang", "", "UI language: zh or en (defaults to the Windows display language)")
	selfTest := flag.Bool("selftest", false, "Check the mygo UI backend and i18n tables, then exit")
	flag.Parse()

	// 语言优先级：命令行指定 > 用户已保存的选择 > 系统界面语言。
	chosen := resolveLang(*lang, LoadLangPref(), systemUILang())
	SetLang(chosen)
	if *downloadOnly && (*autoMode || *tdrOnly || *tdrRestore || *silentInstall || *selfTest) {
		fmt.Fprintln(os.Stderr, T("cli_download_only_conflict"))
		os.Exit(2)
	}
	if *lang == "en" || *lang == "zh" {
		SaveLangPref(chosen)
	}

	if *selfTest {
		runSelfTest()
		return
	}

	if *tdrOnly {
		fmt.Println("Applying TDR 15s registry tweaks...")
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

	if *tdrRestore {
		fmt.Println("Restoring original TDR registry values...")
		logs, err := RestoreTDRBackup()
		for _, l := range logs {
			fmt.Println(l)
		}
		if err != nil {
			fmt.Printf("Error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Done.")
		os.Exit(0)
	}

	if *cliMode || *autoMode || *downloadOnly || *customGPU != "" {
		if err := runCLI(*autoMode, *silentInstall, *customGPU, *downloadOnly); err != nil {
			os.Exit(1)
		}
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

// runSelfTest reports the UI backend and key wired features.
func runSelfTest() {
	fmt.Println("[SELFTEST] UI: mygo native (GPU-drawn, no webview, no cgo)")
	procs := DetectGPUBusyProcesses()
	fmt.Printf("[SELFTEST] GPU-busy process detection: %d running (%v)\n", len(procs), procs)
	fmt.Printf("[SELFTEST] i18n keys: zh=%d en=%d\n", len(zhStrings), len(enStrings))
}

func runCLI(auto bool, silent bool, manualGPU string, downloadOnly bool) error {
	fmt.Println("=========================================================")
	fmt.Println("  " + T("cli_banner_title"))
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
			return err
		}
		fmt.Printf("Detected GPU:    %s\n", gpu.Name)
		fmt.Printf("Current Driver:  %s\n", gpu.DriverVersion)
		fmt.Printf("Baseline Check: Needs upgrade = %v (Baseline >= %s)\n", gpu.NeedsUpgrade, BaselineVersion)
	}

	// 2. Query
	fmt.Println("\n[2/4] Querying NVIDIA official product database...")
	logNetwork := func(message string) { fmt.Println(message) }
	products, err := FetchMetadataWithLog(logNetwork)
	if err != nil {
		fmt.Printf("Error fetching metadata: %v\n", err)
		return err
	}

	matched, err := MatchGPU(gpu.Name, products)
	if err != nil {
		fmt.Printf("Error matching model: %v\n", err)
		return err
	}
	fmt.Printf("Matched Model:   %s\n", matched.ProductNameMeta)

	driver, err := QueryDriverWithLog(matched, logNetwork)
	if err != nil {
		fmt.Printf("Error querying driver: %v\n", err)
		return err
	}
	proLabel := driver.Name
	fmt.Printf("Latest Driver:   v%s [%s]\n", driver.Version, proLabel)
	fmt.Printf("Package Size:    %s\n", driver.FileSize)
	fmt.Printf("Release Date:    %s\n", driver.ReleaseDate)
	fmt.Printf("Official URL:    %s\n", driver.DownloadURL)

	if !auto && !downloadOnly {
		fmt.Println(T("cli_no_auto_hint"))
		return nil
	}

	// 3. Download
	destDir := defaultDownloadDir()
	fmt.Printf("\n[3/4] Downloading driver to %s...\n", destDir)
	savedFile, err := DownloadDriverWithControl(driver.DownloadURL, destDir, func(pct int, speedMB, currMB, totMB float64) {
		fmt.Printf("\rProgress: %3d%% (%.1f MB / %.1f MB) | Speed: %.2f MB/s", pct, currMB, totMB, speedMB)
	}, func(message string) { fmt.Println("\n" + message) }, NewDownloadControl())
	fmt.Println()
	if err != nil {
		fmt.Printf("Download error: %v\n", err)
		fmt.Println(T("warn_rate_limit"))
		if ShouldSuggestManualPage() {
			fmt.Println(T("warn_manual_page"))
			fmt.Printf(T("warn_manual_tip")+"\n", matched.ProductNameMeta, driver.Version)
		}
		return err
	}
	fmt.Printf("Downloaded file: %s\n", savedFile)
	if hash, err := computeFileSHA256(savedFile); err == nil {
		fmt.Printf("SHA-256:         %s\n", hash)
	}
	if !auto {
		return nil
	}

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
		return err
	}
	fmt.Println()
	if result.ExitCode != exitCodeSuccess && result.ExitCode != exitCodeRebootRequired {
		fmt.Printf("Installer exited with code %d (may indicate a failed install).\n", result.ExitCode)
		return fmt.Errorf("installer exited with code %d", result.ExitCode)
	}
	if result.RebootNeeded {
		fmt.Println("Installer finished (exit code 1): reboot required to complete the installation.")
		return nil
	}
	fmt.Println("Installer finished successfully.")
	return nil
}
