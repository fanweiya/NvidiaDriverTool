package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	comctl   = syscall.NewLazyDLL("comctl32.dll")
	comdlg   = syscall.NewLazyDLL("comdlg32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	msftedit = syscall.NewLazyDLL("msftedit.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	procRegisterClassExW     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW      = user32.NewProc("CreateWindowExW")
	procDefWindowProcW       = user32.NewProc("DefWindowProcW")
	procGetMessageW          = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procPostMessageW         = user32.NewProc("PostMessageW")
	procShowWindow           = user32.NewProc("ShowWindow")
	procUpdateWindow         = user32.NewProc("UpdateWindow")
	procSendMessageW         = user32.NewProc("SendMessageW")
	procSetWindowTextW       = user32.NewProc("SetWindowTextW")
	procEnableWindow         = user32.NewProc("EnableWindow")
	procLoadIconW            = user32.NewProc("LoadIconW")
	procGetSysColorBrush     = user32.NewProc("GetSysColorBrush")
	procInvalidateRect       = user32.NewProc("InvalidateRect")
	procMessageBoxW          = user32.NewProc("MessageBoxW")
	procGetScrollInfo        = user32.NewProc("GetScrollInfo")
	procFlashWindowEx        = user32.NewProc("FlashWindowEx")
	getAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	procSetProcessDpiCtx     = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware   = user32.NewProc("SetProcessDPIAware")
	procGetDpiForWindow      = user32.NewProc("GetDpiForWindow")
	procGetDpiForSystem      = user32.NewProc("GetDpiForSystem")
	procGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
	procExitProcess          = kernel32.NewProc("ExitProcess")
	procInitCommonControlsEx = comctl.NewProc("InitCommonControlsEx")
	procCreateFontW          = gdi32.NewProc("CreateFontW")
	procSetTextColor         = gdi32.NewProc("SetTextColor")
	procSetBkMode            = gdi32.NewProc("SetBkMode")
	procGetOpenFileNameW     = comdlg.NewProc("GetOpenFileNameW")
	procDeleteObject         = gdi32.NewProc("DeleteObject")
	procShellExecuteW        = shell32.NewProc("ShellExecuteW")
	procShellExecuteExW      = shell32.NewProc("ShellExecuteExW")
	procWaitForSingleObject  = kernel32.NewProc("WaitForSingleObject")
	procCloseHandle          = kernel32.NewProc("CloseHandle")
	procGetExitCodeProcess   = kernel32.NewProc("GetExitCodeProcess")
)

const (
	wmCtlColorStatic   = 0x0138
	wmSetIcon          = 0x0080
	iconBig            = 1
	iconSmall          = 0
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsBorder           = 0x00800000
	wsVScroll          = 0x00200000
	wsTabStop          = 0x00010000

	bsGroupBox     = 0x00000007
	bsAutoCheckBox = 0x00000003
	bsPushButton   = 0x00000000

	esMultiline   = 0x0004
	esAutoVScroll = 0x0040
	esReadOnly    = 0x0800

	wmSetFont = 0x0030
	wmSetText = 0x000C
	wmCommand = 0x0111
	wmClose   = 0x0010
	wmDestroy = 0x0002
	wmVScroll = 0x0115

	bmGetCheck = 0x00F0
	bmSetCheck = 0x00F1
	bstChecked = 0x0001

	pbmSetRange   = 0x0401
	pbmSetPos     = 0x0402
	pbmSetRange32 = 0x0406 // 32-bit range: avoids 16-bit packing, 0..100
	pbsSmooth     = 0x01   // PBS_SMOOTH: continuous fill instead of blocks
	// PBM_SETSTATE / PBST_ERROR for progress bar error coloring
	pbmSetState     = 0x0410
	pbstError       = 2
	emSetSel        = 0x00B1
	emReplaceSel    = 0x00C2
	emSetBkgndColor = 0x0443
	sbBottom        = 7

	// Scroll state queries for the log view: GetScrollInfo(SB_VERT) for the
	// at-bottom test, EM_GET/SETSCROLLPOS for pixel positions (RichEdit only).
	sbVert        = 1
	sifRange      = 0x0001
	sifPage       = 0x0002
	sifPos        = 0x0004
	emGetScrollPos = 0x04DD // WM_USER + 221
	emSetScrollPos = 0x04DE // WM_USER + 222

	// RichEdit messages
	emSetCharFormat = 0x0444
	scfSelection    = 0x0001
	cfmColor        = 0x40000000
	emAutoURLDetect = 0x045B
	emSetEventMask  = 0x0431
	enmLink         = 0x00000400
	enLink          = 0x070B
	wmNotify        = 0x004E

	// Custom message to marshal UI work onto the GUI thread
	wmAppRunTask = 0x0400 + 100 // WM_APP + 100

	// Keyboard / notification
	wmKeyDown = 0x0100

	// FlashWindowEx flags
	flashwAll       = 0x03 // FLASHW_CAPTION | FLASHW_TRAY
	flashwTimernoFG = 0x0C // flash until foreground, then stop

	// Control IDs
	idBtnDetect   = 1001
	idBtnQuery    = 1002
	idBtnDownload = 1003
	idBtnInstall  = 1004
	idBtnAuto     = 1005
	idChkClean    = 1006
	idChkTdr      = 1007
	idBtnStab     = 1008
	idBtnLang     = 1009
	idBtnPause    = 1010
	idBtnTdrRestore = 1011
)

// Color tokens (COLORREF 0x00BBGGRR). Every UI color is defined here once, and
// the three former literal sites (log text, pipeline nodes, static labels) all
// reference these names. initTheme chooses the variant set at startup.
var (
	// Log text colors, evaluated against the log background.
	colInfo, colOK, colWarn, colError, colURL uint32
	// Log background color.
	colLogBG uint32
	// Pipeline node colors, evaluated against COLOR_BTNFACE.
	colStepPending, colStepActive, colStepDone uint32
	// Static label colors, evaluated against COLOR_BTNFACE.
	colVerdictOK, colVerdictBad, colPendingGrey uint32
	colAccent, colInk, colModel                 uint32
)

func init() { initTheme() }

// initTheme assigns the color variant set. The log panel owns its own
// background, so it follows the system light/dark setting with a matching text
// set. Labels and nodes sit on COLOR_BTNFACE, which stays light for this
// process regardless of the system theme, so those tokens keep one value set.
func initTheme() {
	if darkAppsTheme() {
		colInfo = 0x00CCCCCC
		colOK = 0x006FBF3F
		colWarn = 0x002F97E0
		colError = 0x006D6DF2
		colURL = 0x00FFA95C
		colLogBG = 0x001E1E1E
	} else {
		colInfo = 0x00333333 // charcoal
		colOK = 0x00007800   // green
		colWarn = 0x0000629A // dark amber #9A6200, about 5:1 on white
		colError = 0x000000C8
		colURL = 0x00B25A00
		colLogBG = 0x00FFFFFF
	}
	colStepPending = 0x00696969  // #696969, >= 4.5:1 on BTNFACE
	colStepActive = 0x001F7A00   // #007A1F, >= 4.5:1 on BTNFACE
	colStepDone = 0x00335C00     // #005C33, separated from active by glyph + luminance
	colVerdictOK = 0x001F7A00    // #007A1F
	colVerdictBad = 0x001010C4   // #C41010, >= 4.5:1 on BTNFACE
	colPendingGrey = 0x00696969  // #696969
	colAccent = 0x00CC6600       // #0066CC
	colInk = 0x002D1E14          // #141E2D
	colModel = 0x005A780A        // #0A785A
}

// darkAppsTheme reports whether Windows apps are set to the dark theme.
func darkAppsTheme() bool {
	const (
		hkeyCurrentUser   = 0x80000001
		appsUseLightTheme = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	)
	subKey, _ := syscall.UTF16PtrFromString(appsUseLightTheme)
	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), 0, keyQueryValue, uintptr(unsafe.Pointer(&hKey)))
	if ret != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)
	nameW, _ := syscall.UTF16PtrFromString("AppsUseLightTheme")
	var valType, valData uint32
	valSize := uint32(4)
	ret, _, _ = procRegQueryValueExW.Call(hKey, uintptr(unsafe.Pointer(nameW)), 0, uintptr(unsafe.Pointer(&valType)), uintptr(unsafe.Pointer(&valData)), uintptr(unsafe.Pointer(&valSize)))
	return ret == 0 && valType == regDword && valData == 0
}

type GUIApp struct {
	hwndMain           uintptr
	hwndGpuName        uintptr
	hwndGpuDriver      uintptr
	hwndGpuStatus      uintptr
	hwndMatchModel     uintptr
	hwndMatchVer       uintptr
	hwndMatchSize      uintptr
	hwndChkClean       uintptr
	hwndChkTdr         uintptr
	hwndProgressBar    uintptr
	hwndStepDetect     uintptr
	hwndStepQuery      uintptr
	hwndStepDownload   uintptr
	hwndStepInstall    uintptr
	hwndLogEdit        uintptr
	hwndBtnDetect      uintptr
	hwndBtnQuery       uintptr
	hwndBtnDown        uintptr
	hwndBtnInst        uintptr
	hwndBtnStab        uintptr
	hwndBtnAuto        uintptr
	hwndBtnLang        uintptr
	hwndBtnPause       uintptr
	hwndBtnTdrRestore  uintptr
	hwndTdrState       uintptr
	hwndGroupLocal     uintptr
	hwndGroupMatch     uintptr
	hwndGroupOpts      uintptr
	hwndLblGpuModel    uintptr
	hwndLblGpuDriver   uintptr
	hwndLblGpuBaseline uintptr
	hwndLblMatchModel  uintptr
	hwndLblMatchVer    uintptr
	hwndLblMatchSize   uintptr
	hFont              uintptr
	hFontBold          uintptr
	dpi                uint32
	// tdrRestoreReady mirrors the last refreshTDRRestoreState result. It is only
	// touched on the GUI thread, so relocalize can re-render the hint text in the
	// new language without re-reading the backup file.
	tdrRestoreReady    bool

	mu             sync.Mutex
	busy           atomic.Bool
	hasError       atomic.Bool
	detectedGPU    *LocalGPUInfo
	matchedMeta    *ProductMeta
	driverInfo     *DriverInfo
	downloadedFile string
	productsCache  []ProductMeta

	downloadControl  atomic.Pointer[DownloadControl]
	downloadPaused   atomic.Bool
	pauseButtonMutex sync.Mutex

	// Which pipeline node is active/finished, read by the color handler.
	// stepBase holds each node's label without its state glyph, so a state
	// change can re-render the glyph without losing detail text.
	stepStateMu sync.Mutex
	stepStatus  [4]int    // 0=pending 1=active 2=done
	stepBase    [4]string

	// suppressProgress keeps background warm-up (the auto-detect run at startup)
	// from driving the progress bar, which would otherwise fill it instantly.
	suppressProgress atomic.Bool
}

var globalApp *GUIApp

func toUTF16(s string) *uint16 {
	ptr, _ := syscall.UTF16PtrFromString(s)
	return ptr
}

// --- UI thread marshalling -------------------------------------------------
// Win32 requires all control updates to run on the thread that created the
// window. Worker goroutines never touch controls directly; they enqueue a
// closure here and post WM_APP_RUN_TASK so the message loop runs it.

var (
	taskMu    sync.Mutex
	taskQueue []func()
)

// postTask queues fn to run on the GUI thread and wakes the message loop.
func (app *GUIApp) postTask(fn func()) {
	taskMu.Lock()
	taskQueue = append(taskQueue, fn)
	taskMu.Unlock()
	procPostMessageW.Call(app.hwndMain, wmAppRunTask, 0, 0)
}

// runQueuedTasks executes all pending tasks. Called on the GUI thread.
func runQueuedTasks() {
	for {
		taskMu.Lock()
		if len(taskQueue) == 0 {
			taskMu.Unlock()
			return
		}
		fn := taskQueue[0]
		taskQueue = taskQueue[1:]
		taskMu.Unlock()
		fn()
	}
}

// charFormatW mirrors CHARFORMAT2W (partial, enough to set text color)
type charFormatW struct {
	CbSize          uint32
	DwMask          uint32
	DwEffects       uint32
	YHeight         int32
	YOffset         int32
	CrTextColor     uint32
	BCharSet        byte
	BPitchAndFamily byte
	SzFaceName      [32]uint16
	// padding to full CHARFORMAT2W size (114 bytes + alignment)
	WWeight         uint16
	SSpacing        int16
	LCID            uint32
	DwReserved      uint32
	SStyle          int16
	WKerning        uint16
	BUnderlineType  byte
	BAnimation      byte
	BRevAuthor      byte
	BUnderlineColor byte
}

// logColor picks a color based on the message prefix/tag
func logColor(msg string) uint32 {
	switch {
	case containsAny(msg, "[ERROR]", "失败", "failed", "Failed", "✗", "X "):
		return colError
	case containsAny(msg, "[WARN]", "[HINT]", "[BACKUP]", "[TIP]", "⚠"):
		return colWarn
	case containsAny(msg, "[OK]", "[SUCCESS]", "[MATCH]", "[TDR OPTIMIZED]", "[POWER OPTIMIZED]"):
		return colOK
	case containsAny(msg, "[URL]", "http://", "https://", "下载进度", "Progress"):
		return colURL
	default:
		return colInfo
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if indexOfStr(s, sub) >= 0 {
			return true
		}
	}
	return false
}

func indexOfStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// scrollInfo mirrors Win32 SCROLLINFO (partial: the fields we set).
type scrollInfo struct {
	CbSize    uint32
	FMask     uint32
	NMin      int32
	NMax      int32
	NPage     uint32
	NPos      int32
	NTrackPos int32
}

// scrollPos mirrors Win32 POINT, the payload of EM_GET/SETSCROLLPOS.
type scrollPos struct {
	X int32
	Y int32
}

// logScrollState reports whether the log view is pinned to the bottom and the
// current vertical scroll position. Called on the GUI thread only.
func logScrollState(hwnd uintptr) (atBottom bool, y int32) {
	var si scrollInfo
	si.CbSize = uint32(unsafe.Sizeof(si))
	si.FMask = sifPos | sifRange | sifPage
	if ret, _, _ := procGetScrollInfo.Call(hwnd, sbVert, uintptr(unsafe.Pointer(&si))); ret != 0 {
		maxPos := si.NMax - int32(si.NPage) + 1
		if maxPos < 0 {
			maxPos = 0
		}
		atBottom = si.NPos >= maxPos
	}
	var p scrollPos
	if ret, _, _ := procSendMessageW.Call(hwnd, emGetScrollPos, 0, uintptr(unsafe.Pointer(&p))); ret != 0 {
		y = p.Y
	}
	return atBottom, y
}

func (app *GUIApp) appendLog(msg string) {
	fmt.Println(msg)
	if app.hwndLogEdit == 0 {
		return
	}
	app.postTask(func() {
		// Read the view state before touching the control: moving the caret to
		// the end can scroll the view on its own.
		atBottom, scrollY := logScrollState(app.hwndLogEdit)
		// Errors and warnings always pull the view to the bottom so they are
		// never missed; every other line follows only when the user is already
		// reading the tail, so scrolling up to review stays put.
		forced := containsAny(msg, "[ERROR]", "[WARN]", "[HINT]")
		text := msg + "\r\n"
		// select end and apply color via CHARFORMAT2W
		procSendMessageW.Call(app.hwndLogEdit, emSetSel, ^uintptr(0), ^uintptr(0))
		var cf charFormatW
		// sizeof(CHARFORMAT2W) is 116 in Win32; Go's struct is 120 on 64-bit
		// due to alignment padding. RichEdit validates CbSize strictly, so we
		// must pass the exact Win32 size or EM_SETCHARFORMAT is silently ignored.
		cf.CbSize = 116
		cf.DwMask = cfmColor
		cf.CrTextColor = logColor(msg)
		procSendMessageW.Call(app.hwndLogEdit, emSetCharFormat, scfSelection, uintptr(unsafe.Pointer(&cf)))
		textPtr := toUTF16(text)
		procSendMessageW.Call(app.hwndLogEdit, emReplaceSel, 0, uintptr(unsafe.Pointer(textPtr)))
		if forced || atBottom {
			procSendMessageW.Call(app.hwndLogEdit, wmVScroll, sbBottom, 0) // SB_BOTTOM
		} else {
			// The user scrolled up to review earlier output: put the view back.
			var p scrollPos
			p.Y = scrollY
			procSendMessageW.Call(app.hwndLogEdit, emSetScrollPos, 0, uintptr(unsafe.Pointer(&p)))
		}
	})
}

func (app *GUIApp) setStatus(hwnd uintptr, text string) {
	app.postTask(func() {
		procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(toUTF16(text))))
		procInvalidateRect.Call(hwnd, 0, 1)
	})
}

func (app *GUIApp) setProgress(percent int) {
	app.postTask(func() {
		procSendMessageW.Call(app.hwndProgressBar, pbmSetPos, uintptr(percent), 0)
	})
}

// clearLog empties the log edit control. Called on the GUI thread via postTask.
func (app *GUIApp) clearLog() {
	if app.hwndLogEdit == 0 {
		return
	}
	app.postTask(func() {
		procSetWindowTextW.Call(app.hwndLogEdit, uintptr(unsafe.Pointer(toUTF16(""))))
	})
}

// setTitle updates the window title bar so the user can see status from the taskbar.
func (app *GUIApp) setTitle(suffix string) {
	base := T("win_title")
	if suffix != "" {
		base = suffix + " — " + base
	}
	app.postTask(func() {
		procSetWindowTextW.Call(app.hwndMain, uintptr(unsafe.Pointer(toUTF16(base))))
	})
}

// flashTaskbar flashes the taskbar button until the window regains focus.
func (app *GUIApp) flashTaskbar() {
	app.postTask(func() {
		// FLASHWINFO structure
		var fw struct {
			CbSize    uint32
			Hwnd      uintptr
			DwFlags   uint32
			UCount    uint32
			DwTimeout uint32
		}
		fw.CbSize = uint32(unsafe.Sizeof(fw))
		fw.Hwnd = app.hwndMain
		fw.DwFlags = flashwAll | flashwTimernoFG
		fw.UCount = 5
		procFlashWindowEx.Call(uintptr(unsafe.Pointer(&fw)))
	})
}

// setErrorProgress sets the progress bar to error (red) state.
func (app *GUIApp) setErrorProgress() {
	if app.suppressProgress.Load() {
		return
	}
	app.hasError.Store(true)
	app.postTask(func() {
		procSendMessageW.Call(app.hwndProgressBar, pbmSetState, uintptr(pbstError), 0)
	})
}

// resetProgressState restores the progress bar to normal (green) state.
func (app *GUIApp) resetProgressState() {
	app.hasError.Store(false)
	app.postTask(func() {
		procSendMessageW.Call(app.hwndProgressBar, pbmSetState, 1, 0) // PBST_NORMAL
	})
}

// Step-progress mapping: each pipeline phase owns a fixed slice of the bar so
// users always see which step is running. Download slices share their span
// with the real byte progress (0..100% mapped into 50..85).
// stepSpanQuarter is one of four equal bar slices, so the fill stops exactly at
// the boundary of the node it belongs to (25% per step).
const stepSpanQuarter = 25

// Pipeline node states, used to color the step labels.
const (
	stepPending = 0
	stepActive  = 1
	stepDone    = 2
)

// stepIndex maps a step name to its node index (-1 when not a pipeline step).
func stepIndex(name string) int {
	switch name {
	case "detect":
		return 0
	case "query":
		return 1
	case "download":
		return 2
	case "install":
		return 3
	}
	return -1
}

// setStepState marks a node active/done, advances earlier nodes to done, and
// repaints the labels so the whole row reflects pipeline position.
func (app *GUIApp) setStepState(name string, state int) {
	idx := stepIndex(name)
	if idx < 0 {
		return
	}
	app.stepStateMu.Lock()
	for i := range app.stepStatus {
		switch {
		case i < idx:
			app.stepStatus[i] = stepDone
		case i == idx:
			app.stepStatus[i] = state
		default:
			app.stepStatus[i] = stepPending
		}
	}
	app.stepStateMu.Unlock()
	app.repaintStepLabels()
}

// stepColor returns the text color for a pipeline node: pending grey, active
// and done two distinct dark greens. State is also carried by a glyph prefix
// (see stepGlyph), so color never has to be the only cue.
func (app *GUIApp) stepColor(idx int) uint32 {
	switch app.stepStateOf(idx) {
	case stepActive:
		return colStepActive
	case stepDone:
		return colStepDone
	}
	return colStepPending
}

// stepStateOf reports the current state of a node index.
func (app *GUIApp) stepStateOf(idx int) int {
	app.stepStateMu.Lock()
	defer app.stepStateMu.Unlock()
	if idx < 0 || idx >= len(app.stepStatus) {
		return stepPending
	}
	return app.stepStatus[idx]
}

// markAllStepsDone lights every node green and fills the bar to the end.
func (app *GUIApp) markAllStepsDone() {
	app.stepStateMu.Lock()
	for i := range app.stepStatus {
		app.stepStatus[i] = stepDone
	}
	app.stepStateMu.Unlock()
	app.repaintStepLabels()
	app.postTask(func() {
		app.renderStepLabels()
		procSendMessageW.Call(app.hwndProgressBar, pbmSetPos, uintptr(100), 0)
	})
}

// resetStepState clears all nodes back to pending and restores plain labels.
func (app *GUIApp) resetStepState() {
	app.stepStateMu.Lock()
	for i := range app.stepStatus {
		app.stepStatus[i] = stepPending
	}
	app.stepStateMu.Unlock()
	app.repaintStepLabels()
	app.postTask(func() {
		for i, key := range []string{"node_detect", "node_query", "node_download", "node_install"} {
			app.setStepBase(i, T(key))
		}
	})
}

// setNodeText writes detail text onto a node label.
func (app *GUIApp) setNodeText(idx int, text string) {
	if hwnd := app.nodeHwnd(idx); hwnd != 0 {
		procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(toUTF16(text))))
	}
}

// stepGlyph returns the state glyph prefixed to a pipeline node label. State is
// carried by both glyph and color, so it stays readable for color-blind users
// and under high-contrast or monochrome rendering.
func stepGlyph(state int) string {
	switch state {
	case stepActive:
		return "\u25b6 "
	case stepDone:
		return "\u2713 "
	}
	return ""
}

// setStepBase stores a node's base label (without glyph) and renders it with the
// current state glyph. GUI thread only.
func (app *GUIApp) setStepBase(idx int, base string) {
	if idx < 0 || idx >= len(app.stepBase) {
		return
	}
	app.stepStateMu.Lock()
	app.stepBase[idx] = base
	state := app.stepStatus[idx]
	app.stepStateMu.Unlock()
	app.setNodeText(idx, stepGlyph(state)+base)
}

// renderStepLabels rewrites every node label from its stored base plus the
// current state glyph. GUI thread only.
func (app *GUIApp) renderStepLabels() {
	for i := range app.stepBase {
		app.stepStateMu.Lock()
		state := app.stepStatus[i]
		base := app.stepBase[i]
		app.stepStateMu.Unlock()
		if base != "" {
			app.setNodeText(i, stepGlyph(state)+base)
		}
	}
}

// nodeHwnd returns the label handle for a node index.
func (app *GUIApp) nodeHwnd(idx int) uintptr {
	switch idx {
	case 0:
		return app.hwndStepDetect
	case 1:
		return app.hwndStepQuery
	case 2:
		return app.hwndStepDownload
	case 3:
		return app.hwndStepInstall
	}
	return 0
}

// repaintStepLabels re-renders node glyphs and forces a repaint so
// wmCtlColorStatic re-reads node states.
func (app *GUIApp) repaintStepLabels() {
	app.postTask(func() {
		app.renderStepLabels()
		for _, hwnd := range []uintptr{app.hwndStepDetect, app.hwndStepQuery, app.hwndStepDownload, app.hwndStepInstall} {
			if hwnd != 0 {
				procInvalidateRect.Call(hwnd, 0, 1)
			}
		}
	})
}

// setStepProgress maps a step name onto the shared progress bar and updates
// the label text above it, e.g. "Step 3/4: Downloading 47%".
// Both standalone and pipeline modes use the same segment mapping so that
// the bar fills toward the correct node (e.g. query = 25-50%).
func (app *GUIApp) setStepProgress(step string, percent int, label string) {
	// Mirror onto the node row first so it tracks the same step transitions.
	switch step {
	case "detect", "query", "download", "install":
		if percent >= 100 {
			app.setStepState(step, stepDone)
		} else {
			app.setStepState(step, stepActive)
		}
	case "done":
		app.setStepState("install", stepDone)
	}
	// Update window title so the user sees progress from the taskbar.
	switch step {
	case "detect", "query", "download":
		app.setTitle(fmt.Sprintf("%d%%", percent))
	case "install":
		// No real progress exists in this phase; the install heartbeat writes an
		// elapsed-time title instead of showing a synthetic percent.
	case "done":
		app.setTitle(T("title_done"))
	}
	app.postTask(func() {
		// The active node carries the detail text (percent / ETA) so no separate
		// label is needed and the bar can span the full width.
		if idx := stepIndex(step); idx >= 0 && label != "" {
			app.setStepBase(idx, label)
		}
		var pos int
		switch step {
		case "detect":
			pos = percent * stepSpanQuarter / 100
		case "query":
			pos = stepSpanQuarter + percent*stepSpanQuarter/100
		case "download":
			pos = 2*stepSpanQuarter + percent*stepSpanQuarter/100
		case "install":
			pos = 3*stepSpanQuarter + percent*stepSpanQuarter/100
		case "done":
			pos = 100
		default:
			pos = percent
		}
		procSendMessageW.Call(app.hwndProgressBar, pbmSetPos, uintptr(pos), 0)
	})
}

// etaTracker smooths download speed with an EMA so the remaining-time readout
// does not jitter on every network hiccup.
type etaTracker struct {
	speedMB float64
	started bool
}

// update folds a new speed sample in and returns the smoothed speed in MB/s.
func (e *etaTracker) update(speedMB float64) float64 {
	if speedMB <= 0 {
		return e.speedMB
	}
	if !e.started {
		e.speedMB = speedMB
		e.started = true
		return e.speedMB
	}
	// EMA: recent samples weigh 30%.
	e.speedMB = e.speedMB*0.7 + speedMB*0.3
	return e.speedMB
}

// formatDuration renders a duration as "1m05s" / "45s" for ETA display.
func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// etaLabel returns "预计剩余 Xs" for a download, or "" when unknown.
func etaLabel(speedMB, currMB, totMB float64) string {
	remaining := totMB - currMB
	if speedMB <= 0.01 || remaining <= 0 || totMB <= 0 {
		return ""
	}
	return fmt.Sprintf(T("eta_remaining"), formatDuration(time.Duration(remaining/speedMB)*time.Second))
}

// stepProgressFromDownload converts a raw download percentage into both the
// mapped bar value and a display label, appending the ETA when known.
func (app *GUIApp) stepProgressFromDownload(pct int, pipeline bool, eta *etaTracker, speedMB, currMB, totMB float64) {
	label := fmt.Sprintf(T("node_detail"), T("node_download"), pct)
	if note := etaLabel(eta.update(speedMB), currMB, totMB); note != "" {
		label += " · " + note
	}
	app.setStepProgress("download", pct, label)
}

// showPauseButton toggles the pause/resume button visibility and label.
func (app *GUIApp) showPauseButton(show bool, label string) {
	app.pauseButtonMutex.Lock()
	defer app.pauseButtonMutex.Unlock()
	app.postTask(func() {
		if show {
			procSetWindowTextW.Call(app.hwndBtnPause, uintptr(unsafe.Pointer(toUTF16(label))))
			procShowWindow.Call(app.hwndBtnPause, 5) // SW_SHOW
		} else {
			procShowWindow.Call(app.hwndBtnPause, 0) // SW_HIDE
		}
	})
}

// togglePauseDownload flips the current pause state. Runs on the GUI thread.
func (app *GUIApp) togglePauseDownload() {
	ctrl := app.downloadControl.Load()
	if ctrl == nil {
		return
	}
	if app.downloadPaused.Load() {
		ctrl.Resume()
		app.downloadPaused.Store(false)
		app.showPauseButton(true, T("btn_pause"))
		app.appendLog(T("info_resumed"))
	} else {
		if ctrl.Pause() {
			app.downloadPaused.Store(true)
			app.showPauseButton(true, T("btn_resume"))
			app.appendLog(T("info_paused"))
		}
	}
}

func (app *GUIApp) setControlsEnabled(enabled bool) {
	app.postTask(func() {
		flag := uintptr(0)
		if enabled {
			flag = 1
		}
		procEnableWindow.Call(app.hwndBtnDetect, flag)
		procEnableWindow.Call(app.hwndBtnQuery, flag)
		procEnableWindow.Call(app.hwndBtnDown, flag)
		procEnableWindow.Call(app.hwndBtnInst, flag)
		procEnableWindow.Call(app.hwndBtnStab, flag)
		procEnableWindow.Call(app.hwndBtnAuto, flag)
		procEnableWindow.Call(app.hwndBtnLang, flag)
		// The pause button is not part of the operation set: it must stay clickable
		// while a download is running (that is its whole purpose).
	})
}

func (app *GUIApp) startOperation(operation func()) {
	if !app.busy.CompareAndSwap(false, true) {
		return
	}
	app.resetProgressState()
	go func() {
		completed := false
		defer app.postTask(func() {
			app.busy.Store(false)
			// Restore base title and flash taskbar so the user notices completion.
			app.setTitle("")
			app.flashTaskbar()
			if completed && !app.hasError.Load() {
				// Success: reset bar state and position for next operation.
				app.resetProgressState()
				procSendMessageW.Call(app.hwndProgressBar, pbmSetPos, 0, 0)
			}
			// On failure the error state (red bar) is preserved so the user
			// sees it; the next user action will reset it naturally.
		})
		operation()
		completed = true
	}()
}

func (app *GUIApp) localGPU() *LocalGPUInfo {
	app.mu.Lock()
	defer app.mu.Unlock()
	return app.detectedGPU
}

func (app *GUIApp) clearDriverState() {
	app.matchedMeta = nil
	app.driverInfo = nil
	app.downloadedFile = ""
	app.setStatus(app.hwndMatchModel, T("st_wait_query"))
	app.setStatus(app.hwndMatchVer, T("st_wait_query"))
	app.setStatus(app.hwndMatchSize, "")
	app.setProgress(0)
}

// isChecked reads a checkbox state on the GUI thread (safe from any goroutine).
// Times out (returns false) if the GUI thread is gone, e.g. during app shutdown.
func (app *GUIApp) isChecked(hwnd uintptr) bool {
	result := make(chan bool, 1)
	app.postTask(func() {
		res, _, _ := procSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
		result <- res == bstChecked
	})
	select {
	case v := <-result:
		return v
	case <-time.After(3 * time.Second):
		return false
	}
}

// relocalize refreshes all static UI text after a language switch
func (app *GUIApp) relocalize() {
	procSetWindowTextW.Call(app.hwndMain, uintptr(unsafe.Pointer(toUTF16(T("win_title")))))
	app.setStatus(app.hwndGroupLocal, T("group_local"))
	app.setStatus(app.hwndGroupMatch, T("group_match"))
	app.setStatus(app.hwndGroupOpts, T("group_options"))

	app.setStatus(app.hwndLblGpuModel, T("lbl_gpu_model"))
	app.setStatus(app.hwndLblGpuDriver, T("lbl_gpu_driver"))
	app.setStatus(app.hwndLblGpuBaseline, T("lbl_gpu_baseline"))
	app.setStatus(app.hwndLblMatchModel, T("lbl_match_model"))
	app.setStatus(app.hwndLblMatchVer, T("lbl_match_ver"))
	app.setStatus(app.hwndLblMatchSize, T("lbl_match_size"))

	app.setStatus(app.hwndChkClean, T("chk_clean"))
	app.setStatus(app.hwndChkTdr, T("chk_tdr"))

	app.setStatus(app.hwndBtnDetect, T("btn_detect"))
	app.setStatus(app.hwndBtnQuery, T("btn_query"))
	app.setStatus(app.hwndBtnDown, T("btn_download"))
	app.setStatus(app.hwndBtnInst, T("btn_install"))
	app.setStatus(app.hwndBtnStab, T("btn_stab"))
	app.setStatus(app.hwndBtnAuto, T("btn_auto"))
	app.setStatus(app.hwndBtnLang, T("btn_lang"))
	app.setStatus(app.hwndBtnTdrRestore, T("btn_tdr_restore"))
	if app.tdrRestoreReady {
		app.setStatus(app.hwndTdrState, T("tdr_restore_ready"))
	} else {
		app.setStatus(app.hwndTdrState, T("tdr_restore_none"))
	}
	if app.downloadPaused.Load() {
		app.setStatus(app.hwndBtnPause, T("btn_resume"))
	} else {
		app.setStatus(app.hwndBtnPause, T("btn_pause"))
	}

	// Refresh placeholder (not-yet-run) status texts so they match the new language.
	// Real detected/queried values are kept as-is since they are language-neutral.
	if app.detectedGPU == nil {
		app.setStatus(app.hwndGpuName, T("st_detecting"))
		app.setStatus(app.hwndGpuDriver, T("st_wait_detect"))
		app.setStatus(app.hwndGpuStatus, fmt.Sprintf(T("st_baseline"), BaselineVersion))
	} else {
		// Re-render the baseline verdict line in the new language
		if app.detectedGPU.NeedsUpgrade {
			app.setStatus(app.hwndGpuStatus, fmt.Sprintf(T("st_ver_low"), BaselineVersion))
		} else {
			app.setStatus(app.hwndGpuStatus, fmt.Sprintf(T("st_ver_ok"), BaselineVersion))
		}
	}

	// Step node labels. toggleLanguage only runs when !busy, so no step is
	// actively animating.
	for i, key := range []string{"node_detect", "node_query", "node_download", "node_install"} {
		app.setStepBase(i, T(key))
	}

	if app.matchedMeta == nil {
		app.setStatus(app.hwndMatchModel, T("st_wait_query"))
		app.setStatus(app.hwndMatchVer, T("st_wait_query"))
		app.setStatus(app.hwndMatchSize, "")
	} else if app.driverInfo == nil {
		// Model is already set; version/size still in placeholder state.
		app.setStatus(app.hwndMatchVer, T("st_wait_query"))
		app.setStatus(app.hwndMatchSize, "")
	} else {
		// Re-render driver version tag line in the new language
		proTag := app.driverInfo.Name
		app.setStatus(app.hwndMatchVer, fmt.Sprintf("v%s (%s)", app.driverInfo.Version, proTag))
		app.setStatus(app.hwndMatchSize, fmt.Sprintf("%s | %s", app.driverInfo.FileSize, app.driverInfo.ReleaseDate))
	}
}

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmAppRunTask:
		// Run queued UI tasks on the GUI thread
		runQueuedTasks()
		return 0
	case wmCommand:
		ctrlID := int(wParam & 0xFFFF)
		if globalApp != nil {
			switch ctrlID {
			case idBtnDetect:
				globalApp.startOperation(globalApp.handleDetect)
			case idBtnQuery:
				globalApp.startOperation(globalApp.handleQuery)
			case idBtnDownload:
				globalApp.startOperation(globalApp.handleDownload)
			case idBtnInstall:
				globalApp.startOperation(globalApp.handleInstall)
			case idBtnStab:
				globalApp.startOperation(globalApp.handleStability)
			case idBtnAuto:
				globalApp.startOperation(globalApp.handleAuto)
			case idBtnLang:
				globalApp.toggleLanguage()
			case idBtnPause:
				globalApp.togglePauseDownload()
			case idBtnTdrRestore:
				globalApp.startOperation(globalApp.handleRestoreTDR)
			}
		}
		return 0
	case wmNotify:
		if globalApp != nil {
			// Handle RichEdit link clicks (EN_LINK)
			if start, end, ok := readLinkNotification(lParam, globalApp.hwndLogEdit); ok {
				url := globalApp.richTextRange(start, end)
				if url != "" {
					openURL(url)
				}
			}
			// Handle Ctrl+A (select all) in the log RichEdit via EN_MSGFILTER
			const enMsgFilter = 0x0700 + 1 // WM_USER + 1 = EN_MSGFILTER
			var hdr notificationHeader
			if copyNotification(lParam, unsafe.Pointer(&hdr), unsafe.Sizeof(hdr)) &&
				hdr.Window == globalApp.hwndLogEdit && hdr.Code == enMsgFilter {
				var body [3]uintptr // msg, wParam, lParam
				if copyNotification(lParam+unsafe.Sizeof(hdr), unsafe.Pointer(&body[0]), unsafe.Sizeof(body)) {
					if uint32(body[0]) == wmKeyDown {
						vk := body[1] & 0xFF
						ctrlDown := false
						if getAsyncKeyState != nil {
							ret, _, _ := getAsyncKeyState.Call(0x11) // VK_CONTROL
							ctrlDown = ret&0x8000 != 0
						}
						if ctrlDown && vk == 0x41 { // 'A'
							procSendMessageW.Call(globalApp.hwndLogEdit, emSetSel, 0, ^uintptr(0))
						}
					}
				}
			}
		}
		return 0
	case wmCtlColorStatic:
		hdc := wParam
		ctl := lParam
		brush, _, _ := procGetSysColorBrush.Call(15) // COLOR_BTNFACE
		procSetBkMode.Call(hdc, 1)                   // TRANSPARENT

		if globalApp != nil {
			switch ctl {
			case globalApp.hwndGpuStatus:
				gpu := globalApp.localGPU()
				if gpu != nil {
					if !gpu.NeedsUpgrade {
						procSetTextColor.Call(hdc, uintptr(colVerdictOK))
					} else {
						procSetTextColor.Call(hdc, uintptr(colVerdictBad))
					}
				} else {
					procSetTextColor.Call(hdc, uintptr(colPendingGrey))
				}
				return brush
			case globalApp.hwndGpuDriver:
				gpu := globalApp.localGPU()
				if gpu != nil {
					if !gpu.NeedsUpgrade {
						procSetTextColor.Call(hdc, uintptr(colVerdictOK))
					} else {
						procSetTextColor.Call(hdc, uintptr(colVerdictBad))
					}
				}
				return brush
			case globalApp.hwndMatchVer:
				procSetTextColor.Call(hdc, uintptr(colAccent))
				return brush
			case globalApp.hwndStepDetect:
				procSetTextColor.Call(hdc, uintptr(globalApp.stepColor(0)))
				return brush
			case globalApp.hwndStepQuery:
				procSetTextColor.Call(hdc, uintptr(globalApp.stepColor(1)))
				return brush
			case globalApp.hwndStepDownload:
				procSetTextColor.Call(hdc, uintptr(globalApp.stepColor(2)))
				return brush
			case globalApp.hwndStepInstall:
				procSetTextColor.Call(hdc, uintptr(globalApp.stepColor(3)))
				return brush
			case globalApp.hwndGpuName:
				procSetTextColor.Call(hdc, uintptr(colInk))
				return brush
			case globalApp.hwndMatchModel:
				procSetTextColor.Call(hdc, uintptr(colModel))
				return brush
			}
		}
		return brush
	case wmClose:
		if globalApp != nil && globalApp.busy.Load() {
			// Confirm only when closing would actually cost something: an
			// in-flight download (partial data is kept and resumable, so a mild
			// heads-up) or an install (interrupting it can leave the driver
			// half-installed). Detect and query lose nothing, so the window
			// closes right away instead of nagging.
			if key := globalApp.closeConfirmKey(); key != "" {
				const mbYesNo = 0x04
				const mbIconWarning = 0x30
				const idYes = 6
				ret, _, _ := procMessageBoxW.Call(hwnd,
					uintptr(unsafe.Pointer(toUTF16(T(key)))),
					uintptr(unsafe.Pointer(toUTF16(T("popup_close_title")))),
					uintptr(mbYesNo|mbIconWarning),
				)
				if ret != idYes {
					return 0 // cancel close
				}
			}
			// User confirmed close: abort any in-flight download so the HTTP
			// goroutine stops promptly and partial files remain resumable.
			if ctrl := globalApp.downloadControl.Load(); ctrl != nil {
				ctrl.Abort()
			}
		}
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		// ExitProcess is the most reliable way to ensure the process disappears
		// from Task Manager. os.Exit skips defers and may leave Go runtime
		// cleanup unfinished; ExitProcess terminates at the OS level immediately.
		procExitProcess.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}


// initDPIAwareness opts into PerMonitorV2 DPI awareness so high-DPI displays
// render crisp native controls instead of bitmap scaling.
func initDPIAwareness() uint32 {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4
	const dpiAwarenessPerMonitorV2 = ^uintptr(3) // -4
	if procSetProcessDpiCtx != nil && procSetProcessDpiCtx.Find() == nil {
		procSetProcessDpiCtx.Call(dpiAwarenessPerMonitorV2)
	} else if procSetProcessDPIAware != nil && procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}
	if procGetDpiForSystem != nil && procGetDpiForSystem.Find() == nil {
		dpi, _, _ := procGetDpiForSystem.Call()
		if dpi != 0 {
			return uint32(dpi)
		}
	}
	return 96
}
// scale converts a logical 96-DPI pixel measurement to physical pixels for
// the current monitor DPI.
func (app *GUIApp) scale(v int) int {
	if app.dpi == 0 || app.dpi == 96 {
		return v
	}
	return int(int64(v) * int64(app.dpi) / 96)
}

func (app *GUIApp) createChildControl(class, text string, style uint32, x, y, w, h int, id int) uintptr {
	hInstance, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(toUTF16(class))),
		uintptr(unsafe.Pointer(toUTF16(text))),
		uintptr(style),
		uintptr(app.scale(x)), uintptr(app.scale(y)), uintptr(app.scale(w)), uintptr(app.scale(h)),
		app.hwndMain,
		uintptr(id),
		hInstance,
		0,
	)
	if app.hFont != 0 {
		procSendMessageW.Call(hwnd, wmSetFont, app.hFont, 1)
	}
	return hwnd
}

// StartGUI initializes and runs the native Windows GUI event loop
func StartGUI() {
	runtime.LockOSThread()

	initialDPI := initDPIAwareness()

	// Load RichEdit library so the RICHEDIT50W class is registered
	if err := msftedit.Load(); err != nil {
		fmt.Println("Warning: failed to load msftedit.dll:", err)
	}

	var icex struct {
		DwSize uint32
		DwICC  uint32
	}
	icex.DwSize = uint32(unsafe.Sizeof(icex))
	icex.DwICC = 0x00000020 // ICC_PROGRESS_CLASS
	procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icex)))

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	className := toUTF16("NvidiaDriverToolMainWin")
	windowTitle := toUTF16(T("win_title"))

	var wc struct {
		CbSize        uint32
		Style         uint32
		LpfnWndProc   uintptr
		CbClsExtra    int32
		CbWndExtra    int32
		HInstance     uintptr
		HIcon         uintptr
		HCursor       uintptr
		HbrBackground uintptr
		LpszMenuName  *uint16
		LpszClassName *uint16
		HIconSm       uintptr
	}
	hIcon, _, _ := procLoadIconW.Call(hInstance, uintptr(1))

	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = syscall.NewCallback(wndProc)
	wc.HInstance = hInstance
	wc.LpszClassName = className
	wc.HbrBackground = 16 // COLOR_BTNFACE + 1
	wc.HIcon = hIcon
	wc.HIconSm = hIcon

	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	fontH := int(int64(16) * int64(initialDPI) / 96)
	hFont, _, _ := procCreateFontW.Call(
		uintptr(fontH), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(toUTF16("Microsoft YaHei"))),
	)
	hFontBold, _, _ := procCreateFontW.Call(
		uintptr(fontH), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(toUTF16("Microsoft YaHei"))),
	)

	winW := int(int64(800) * int64(initialDPI) / 96)
	winH := int(int64(700) * int64(initialDPI) / 96)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(windowTitle)),
		wsOverlappedWindow&^0x00040000&^0x00010000, // no resize/maximize
		100, 100, uintptr(winW), uintptr(winH),
		0, 0, hInstance, 0,
	)

	realDPI := initialDPI
	if procGetDpiForWindow != nil && procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(hwnd); d != 0 {
			realDPI = uint32(d)
		}
	}

	if hIcon != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconBig, hIcon)
		procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, hIcon)
	}

	app := &GUIApp{
		hwndMain:  hwnd,
		hFont:     hFont,
		hFontBold: hFontBold,
		dpi:       realDPI,
	}
	globalApp = app

	// Group 1: Local GPU & Status
	app.hwndGroupLocal = app.createChildControl("BUTTON", T("group_local"), wsVisible|wsChild|bsGroupBox, 15, 10, 750, 110, 0)
	app.hwndLblGpuModel = app.createChildControl("STATIC", T("lbl_gpu_model"), wsVisible|wsChild, 30, 35, 110, 20, 0)
	app.hwndGpuName = app.createChildControl("STATIC", T("st_detecting"), wsVisible|wsChild, 145, 35, 590, 20, 0)
	app.hwndLblGpuDriver = app.createChildControl("STATIC", T("lbl_gpu_driver"), wsVisible|wsChild, 30, 60, 110, 20, 0)
	app.hwndGpuDriver = app.createChildControl("STATIC", T("st_wait_detect"), wsVisible|wsChild, 145, 60, 590, 20, 0)
	app.hwndLblGpuBaseline = app.createChildControl("STATIC", T("lbl_gpu_baseline"), wsVisible|wsChild, 30, 85, 110, 20, 0)
	app.hwndGpuStatus = app.createChildControl("STATIC", fmt.Sprintf(T("st_baseline"), BaselineVersion), wsVisible|wsChild, 145, 85, 590, 20, 0)
	procSendMessageW.Call(app.hwndGpuStatus, wmSetFont, app.hFontBold, 1)

	// Group 2: NVIDIA Official Match
	app.hwndGroupMatch = app.createChildControl("BUTTON", T("group_match"), wsVisible|wsChild|bsGroupBox, 15, 130, 750, 115, 0)
	app.hwndLblMatchModel = app.createChildControl("STATIC", T("lbl_match_model"), wsVisible|wsChild, 30, 155, 110, 20, 0)
	app.hwndMatchModel = app.createChildControl("STATIC", T("st_wait_query"), wsVisible|wsChild, 145, 155, 590, 20, 0)
	app.hwndLblMatchVer = app.createChildControl("STATIC", T("lbl_match_ver"), wsVisible|wsChild, 30, 180, 110, 20, 0)
	app.hwndMatchVer = app.createChildControl("STATIC", "---", wsVisible|wsChild, 145, 180, 590, 20, 0)
	procSendMessageW.Call(app.hwndMatchVer, wmSetFont, app.hFontBold, 1)
	app.hwndLblMatchSize = app.createChildControl("STATIC", T("lbl_match_size"), wsVisible|wsChild, 30, 205, 110, 20, 0)
	app.hwndMatchSize = app.createChildControl("STATIC", "---", wsVisible|wsChild, 145, 205, 590, 20, 0)

	// Group 3: Deployment Options. Two checkboxes side by side on one row.
	app.hwndGroupOpts = app.createChildControl("BUTTON", T("group_options"), wsVisible|wsChild|bsGroupBox, 15, 255, 750, 80, 0)
	app.hwndChkClean = app.createChildControl("BUTTON", T("chk_clean"),
		wsVisible|wsChild|wsTabStop|bsAutoCheckBox, 30, 295, 365, 20, idChkClean)
	// Clean install defaults to unchecked: it removes old driver settings, so it
	// must be a deliberate choice, and one-click deploy restates it in the
	// preflight dialog before a silent install runs.
	app.hwndChkTdr = app.createChildControl("BUTTON", T("chk_tdr"),
		wsVisible|wsChild|wsTabStop|bsAutoCheckBox, 400, 295, 365, 20, idChkTdr)
	// TDR checkbox defaults to unchecked: only enable for targeted TDR troubleshooting.

	// Step node row: four equal labels across the top of the progress area. The
	// bar below spans the same width, so a node lights up exactly when the fill
	// reaches it. nodeW*4 matches the bar so node boundaries line up.
	const nodeW = 187
	app.hwndStepDetect = app.createChildControl("STATIC", T("node_detect"), wsVisible|wsChild, 15, 348, nodeW, 18, 0)
	app.hwndStepQuery = app.createChildControl("STATIC", T("node_query"), wsVisible|wsChild, 15+nodeW, 348, nodeW, 18, 0)
	app.hwndStepDownload = app.createChildControl("STATIC", T("node_download"), wsVisible|wsChild, 15+nodeW*2, 348, nodeW, 18, 0)
	app.hwndStepInstall = app.createChildControl("STATIC", T("node_install"), wsVisible|wsChild, 15+nodeW*3, 348, 750-nodeW*3, 18, 0)
	for i, key := range []string{"node_detect", "node_query", "node_download", "node_install"} {
		app.setStepBase(i, T(key))
	}

	// Progress Bar spans the full width, aligned with the nodes above.
	// PBS_SMOOTH + an explicit 32-bit range and zero position: without the
	// explicit reset the control can paint as full under visual themes.
	app.hwndProgressBar = app.createChildControl("msctls_progress32", "", wsVisible|wsChild|pbsSmooth, 15, 370, 750, 22, 0)
	procSendMessageW.Call(app.hwndProgressBar, pbmSetRange32, 0, 100)
	procSendMessageW.Call(app.hwndProgressBar, pbmSetPos, 0, 0)
	app.hwndBtnPause = app.createChildControl("BUTTON", T("btn_pause"), wsChild|wsTabStop|bsPushButton, 631, 368, 134, 26, idBtnPause)
	app.showPauseButton(false, T("btn_pause")) // hidden until a download is in flight

	// Log Box (RichEdit 2.0 for colored output, with EDIT fallback)
	app.hwndLogEdit = app.createChildControl("RICHEDIT50W", "",
		wsVisible|wsChild|wsBorder|esMultiline|esAutoVScroll|esReadOnly|wsVScroll,
		15, 400, 750, 155, 0)
	if app.hwndLogEdit == 0 {
		// Fallback to a plain EDIT control if RichEdit is unavailable
		app.hwndLogEdit = app.createChildControl("EDIT", "",
			wsVisible|wsChild|wsBorder|esMultiline|esAutoVScroll|esReadOnly|wsVScroll,
			15, 400, 750, 155, 0)
	} else {
		procSendMessageW.Call(app.hwndLogEdit, emSetBkgndColor, 0, uintptr(colLogBG))
		procSendMessageW.Call(app.hwndLogEdit, emAutoURLDetect, 1, 0)          // enable URL detection
		// ENM_LINK for URL clicks + ENM_KEYEVENTS so the parent gets WM_KEYDOWN via WM_NOTIFY
		const enmKeyEvents = 0x00010000
		procSendMessageW.Call(app.hwndLogEdit, emSetEventMask, 0, enmLink|enmKeyEvents)
	}

	// Control Buttons (6 across)
	bw, gap := 118, 6
	y := 568
	app.hwndBtnDetect = app.createChildControl("BUTTON", T("btn_detect"), wsVisible|wsChild|wsTabStop|bsPushButton, 15, y, bw, 42, idBtnDetect)
	app.hwndBtnQuery = app.createChildControl("BUTTON", T("btn_query"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*1, y, bw, 42, idBtnQuery)
	app.hwndBtnDown = app.createChildControl("BUTTON", T("btn_download"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*2, y, bw, 42, idBtnDownload)
	app.hwndBtnInst = app.createChildControl("BUTTON", T("btn_install"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*3, y, bw, 42, idBtnInstall)
	app.hwndBtnStab = app.createChildControl("BUTTON", T("btn_stab"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*4, y, bw, 42, idBtnStab)
	app.hwndBtnAuto = app.createChildControl("BUTTON", T("btn_auto"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*5, y, 765-(15+(bw+gap)*5)+15, 42, idBtnAuto)

	// Utility row: TDR restore + language toggle, kept together below the main
	// actions. The restore control is a recovery path, not a deployment option,
	// so it reads as a secondary action and never clutters the options group.
	const uy = 620
	app.hwndBtnTdrRestore = app.createChildControl("BUTTON", T("btn_tdr_restore"),
		wsVisible|wsChild|wsTabStop|bsPushButton, 15, uy, 190, 30, idBtnTdrRestore)
	procEnableWindow.Call(app.hwndBtnTdrRestore, 0) // enabled only when a backup exists
	app.hwndTdrState = app.createChildControl("STATIC", T("tdr_restore_none"), wsVisible|wsChild, 215, uy+6, 455, 20, 0)
	app.hwndBtnLang = app.createChildControl("BUTTON", T("btn_lang"),
		wsVisible|wsChild|wsTabStop|bsPushButton, 690, uy, 75, 30, idBtnLang)

	procShowWindow.Call(hwnd, 5) // SW_SHOW
	procUpdateWindow.Call(hwnd)

	app.printLogBanner()

	// Warm-up: detect silently so the UI shows hardware state immediately. The
	// bar stays untouched - this is not a user-started pipeline step.
	app.startOperation(func() {
		app.suppressProgress.Store(true)
		defer app.suppressProgress.Store(false)
		app.handleDetectQuiet()
		app.refreshTDRRestoreState()
	})


	// Message Loop
	var msg struct {
		Hwnd    uintptr
		Message uint32
		WParam  uintptr
		LParam  uintptr
		Time    uint32
		Pt      struct{ X, Y int32 }
	}

	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if ret == 0 || int32(ret) == -1 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	// Release GDI font objects created at startup.
	if app.hFont != 0 {
		procDeleteObject.Call(app.hFont)
	}
	if app.hFontBold != 0 {
		procDeleteObject.Call(app.hFontBold)
	}
}

// printLogBanner writes the tool header block in the current language.
func (app *GUIApp) printLogBanner() {
	app.appendLog(T("log_banner1"))
	app.appendLog(T("log_title"))
	app.appendLog(T("log_copyright"))
	app.appendLog(T("log_support"))
	app.appendLog(T("log_inst_log"))
	app.appendLog(T("log_banner1"))
}

// printCurrentStatus re-renders the meaningful run state in the current
// language, so a language switch does not leave the user with a log they cannot
// read. Historical per-run diagnostics are not translatable and are dropped.
func (app *GUIApp) printCurrentStatus() {
	if gpu := app.detectedGPU; gpu != nil {
		verText := gpu.DriverVersion
		if verText == "" {
			verText = "N/A"
		}
		if gpu.NeedsUpgrade {
			app.appendLog(fmt.Sprintf(T("warn_low_ver"), verText, BaselineVersion))
		} else {
			app.appendLog(fmt.Sprintf(T("info_ver_ok"), verText))
		}
	}
	if app.matchedMeta != nil {
		app.appendLog(fmt.Sprintf(T("info_match_ok"), app.matchedMeta.ProductNameMeta))
	}
	if d := app.driverInfo; d != nil {
		app.appendLog(fmt.Sprintf(T("info_driver_ok"), d.Version, d.Name))
		app.appendLog(fmt.Sprintf(T("info_url"), d.DownloadURL))
	}
}

// toggleLanguage switches between Chinese and English, persists the choice,
// refreshes UI text, and re-renders the log in the new language so the whole
// tool reads consistently. Run-history diagnostics cannot be re-translated, so
// they are replaced by the current state summary.
func (app *GUIApp) toggleLanguage() {
	if app.busy.Load() {
		return
	}
	if currentLang.Load() == 0 { // 0 = LangZH
		SetLang(LangEN)
		SaveLangPref(LangEN)
	} else {
		SetLang(LangZH)
		SaveLangPref(LangZH)
	}
	app.relocalize()
	app.clearLog()
	app.printLogBanner()
	app.printCurrentStatus()
}
func (app *GUIApp) handleDetect() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.detectInternal(false) // standalone: the bar represents just this step
}

// handleDetectQuiet runs detection for the startup warm-up: it fills the
// hardware panel but never disables controls or drives the progress bar.
func (app *GUIApp) handleDetectQuiet() {
	app.detectInternal(false)
}

// detectInternal detects the local GPU. pipeline=true accumulates this step's
// segment toward the overall bar; standalone fills the whole bar on its own.
func (app *GUIApp) detectInternal(pipeline bool) bool {
	app.progress("detect", 0, T("node_detect"), pipeline)
	// Intermediate checkpoint: detection started.
	app.progress("detect", 30, T("node_detect"), pipeline)
	app.mu.Lock()
	app.detectedGPU = nil
	app.mu.Unlock()
	app.clearDriverState()
	app.setStatus(app.hwndGpuDriver, T("st_wait_detect"))
	app.setStatus(app.hwndGpuStatus, fmt.Sprintf(T("st_baseline"), BaselineVersion))
	app.appendLog(T("log_step_detect"))
	info, err := DetectLocalGPU()
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_detect_fail"), err))
		app.setStatus(app.hwndGpuName, T("err_no_gpu"))
		app.setErrorProgress()
		return false
	}
	// Intermediate checkpoint: GPU found, processing results.
	app.progress("detect", 70, T("node_detect"), pipeline)

	app.mu.Lock()
	app.detectedGPU = info
	app.mu.Unlock()
	app.setStatus(app.hwndGpuName, fmt.Sprintf("%s (%s)", info.Name, info.Source))

	verText := info.DriverVersion
	if verText == "" {
		verText = "N/A"
	}
	app.setStatus(app.hwndGpuDriver, verText)

	if info.NeedsUpgrade {
		app.setStatus(app.hwndGpuStatus, fmt.Sprintf(T("st_ver_low"), BaselineVersion))
		app.appendLog(fmt.Sprintf(T("warn_low_ver"), verText, BaselineVersion))
	} else {
		app.setStatus(app.hwndGpuStatus, fmt.Sprintf(T("st_ver_ok"), BaselineVersion))
		app.appendLog(fmt.Sprintf(T("info_ver_ok"), verText))
	}
	app.progress("detect", 100, T("node_detect"), pipeline)
	return true
}

func (app *GUIApp) handleQuery() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.queryInternal(false) // standalone: the bar represents just this step
}

// queryInternal queries the official driver. pipeline=true accumulates this
// step's segment toward the overall bar; standalone fills the whole bar.
func (app *GUIApp) queryInternal(pipeline bool) bool {
	app.clearDriverState()
	if app.detectedGPU == nil {
		app.appendLog(T("warn_need_detect"))
		app.setErrorProgress()
		return false
	}

	app.appendLog(T("log_step_query"))
	app.progress("query", 0, T("node_query"), pipeline)
	// Intermediate checkpoint: query just started.
	app.progress("query", 10, T("node_query"), pipeline)
	if len(app.productsCache) == 0 {
		products, err := FetchMetadataWithLog(app.appendLog)
		if err != nil {
			app.appendLog(fmt.Sprintf(T("err_meta_fail"), err))
			app.setErrorProgress()
			return false
		}
		app.productsCache = products
	}
	app.appendLog(fmt.Sprintf(T("info_meta_ok"), len(app.productsCache)))
	// Intermediate checkpoint: metadata loaded, about to match GPU model.
	app.progress("query", 30, T("node_query"), pipeline)

	matched, err := MatchGPU(app.detectedGPU.Name, app.productsCache)
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_match_fail"), err))
		app.setErrorProgress()
		return false
	}
	app.matchedMeta = matched
	app.setStatus(app.hwndMatchModel, matched.ProductNameMeta)
	app.appendLog(fmt.Sprintf(T("info_match_ok"), matched.ProductNameMeta))

	app.appendLog(T("info_querying"))
	// Intermediate checkpoint: model matched, now querying driver details.
	app.progress("query", 60, T("node_query"), pipeline)
	driver, err := QueryDriverWithLog(matched, app.appendLog)
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_query_fail"), err))
		app.setErrorProgress()
		return false
	}
	app.driverInfo = driver

	proTag := driver.Name
	app.setStatus(app.hwndMatchVer, fmt.Sprintf("v%s (%s)", driver.Version, proTag))
	app.setStatus(app.hwndMatchSize, fmt.Sprintf("%s | %s", driver.FileSize, driver.ReleaseDate))

	app.appendLog(fmt.Sprintf(T("info_driver_ok"), driver.Version, proTag))
	app.appendLog(fmt.Sprintf(T("info_url"), driver.DownloadURL))
	app.progress("query", 100, T("node_query"), pipeline)
	return true
}

func (app *GUIApp) handleDownload() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.downloadInternal(false) // standalone: the bar represents just this step
}

func (app *GUIApp) downloadInternal(pipeline bool) bool {
	app.downloadedFile = ""
	if app.driverInfo == nil {
		app.appendLog(T("warn_need_query"))
		return false
	}

	app.warnBusyProcesses()

	downloadDir := defaultDownloadDir()
	_ = os.MkdirAll(downloadDir, 0755)

	app.appendLog(fmt.Sprintf(T("log_step_down"), app.driverInfo.FileSize))
	app.appendLog(fmt.Sprintf(T("info_save_dir"), downloadDir))

	// Enable pause/resume for this download only.
	ctrl := NewDownloadControl()
	app.downloadControl.Store(ctrl)
	app.downloadPaused.Store(false)
	app.showPauseButton(true, T("btn_pause"))
	app.progress("download", 0, T("node_download"), pipeline)
	defer func() {
		app.showPauseButton(false, T("btn_pause"))
		app.downloadControl.Store(nil)
		app.downloadPaused.Store(false)
	}()

	lastLoggedProgress := -1
	eta := &etaTracker{}
	savedPath, err := DownloadDriverWithControl(app.driverInfo.DownloadURL, downloadDir, func(pct int, speedMB, currMB, totMB float64) {
		app.stepProgressFromDownload(pct, pipeline, eta, speedMB, currMB, totMB)
		if pct/10 != lastLoggedProgress || pct == 100 {
			lastLoggedProgress = pct / 10
			app.appendLog(fmt.Sprintf(T("info_progress"), pct, currMB, totMB, speedMB))
		}
	}, app.appendLog, ctrl)

	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_down_fail"), err))
		app.setErrorProgress()
		app.appendLog(T("warn_rate_limit"))
		if ShouldSuggestManualPage() {
			app.appendLog(T("warn_manual_page"))
			app.appendLog(fmt.Sprintf(T("warn_manual_tip"), app.matchedModelName(), app.matchedDriverVer()))
			app.promptManualDownload()
		}
		return false
	}

	app.downloadedFile = savedPath
	if hash, err := computeFileSHA256(savedPath); err == nil {
		app.appendLog(fmt.Sprintf("[SHA-256] %s", hash))
	}
	app.appendLog(fmt.Sprintf(T("info_down_ok"), savedPath))
	// Show a clickable folder link so the user can quickly locate the file.
	app.appendLog(fmt.Sprintf(T("info_open_folder"), downloadDir))
	return true
}

func (app *GUIApp) handleInstall() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.installInternal(false, false) // standalone: the bar represents just this step
}

// installInternal uses the current download or an explicitly selected installer.
// pipeline=true means it runs as part of one-click deploy, so the progress bar
// accumulates the install phase toward 100%; standalone steps fill their own 0..100.
func (app *GUIApp) installInternal(silent, pipeline bool) bool {
	installerPath := app.downloadedFile

	// Unattended installation must never guess or prompt for a different package.
	if installerPath == "" && !silent {
		app.appendLog(T("info_ask_pick"))
		installerPath = app.pickDriverFile()
		if installerPath != "" {
			app.appendLog(fmt.Sprintf(T("info_picked"), installerPath))
		}
	}

	if installerPath == "" {
		app.appendLog(T("err_no_pkg"))
		return false
	}

	isClean := app.isChecked(app.hwndChkClean)
	isTdr := app.isChecked(app.hwndChkTdr)

	// Zero-interaction runs never block on dialogs: the busy-process warning was
	// already logged during download, and TDR registry writes would prompt UAC.
	if silent {
		if procs := DetectGPUBusyProcesses(); len(procs) > 0 {
			app.appendLog(fmt.Sprintf(T("warn_busy_procs"), strings.Join(procs, ", ")))
			app.appendLog(T("warn_busy_tip"))
		}
		wasTdr := isTdr
		isTdr = false
		if wasTdr {
			app.appendLog(T("info_tdr_skipped_auto"))
		}
	} else if !app.confirmBusyProcesses() {
		app.appendLog(T("info_install_cancelled"))
		return false
	}

	// Verify digital signature before proceeding to elevation
	if err := VerifyDriverSignature(installerPath); err != nil {
		app.appendLog(fmt.Sprintf(T("err_inst_fail"), err))
		app.setErrorProgress()
		return false
	}

	beforeVersion := app.currentDriverVersion()

	if isTdr {
		app.applyStability()
	}

	// Installing a driver always needs elevation. Tell the user up front so the
	// upcoming UAC prompt reads as an expected step, not as a hang.
	if !isElevated() {
		app.appendLog(T("info_uac_needed"))
	}

	app.appendLog(fmt.Sprintf(T("log_step_inst"), isClean))
	app.progress("install", 0, T("node_install"), pipeline)
	// Silent installs show no window, so tick a heartbeat while we genuinely wait
	// and creep the bar so it never looks frozen mid-install.
	onWait := func(elapsed time.Duration) {
		if silent {
			app.appendLog(fmt.Sprintf(T("info_inst_waiting"), formatElapsed(elapsed)))
		}
		// The installer exposes no real progress. Report only the elapsed time and
		// the typical duration; never a number that reads as a percentage of the
		// work done. The bar keeps creeping as a liveness animation, and no
		// synthetic percent is shown as text anywhere.
		app.progress("install", installProgressPercent(elapsed),
			fmt.Sprintf(T("node_install_elapsed"), formatDuration(elapsed)), pipeline)
		app.setTitle(fmt.Sprintf("%s · %s", T("node_install"), formatDuration(elapsed)))
	}
	result, err := ExecuteDriverInstaller(installerPath, InstallOptions{CleanInstall: isClean, Silent: silent}, onWait)
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_inst_fail"), err))
		app.progress("install", 0, T("node_install"), pipeline)
		app.setErrorProgress()
		return false
	}

	return app.reportInstallResult(result, beforeVersion, pipeline)
}

// progress routes progress updates to the shared bar and node row.
// Both standalone and pipeline modes use the same step segment mapping so
// that clicking "② Query Driver" fills the bar toward the query node (25-50%).
func (app *GUIApp) progress(step string, percent int, label string, pipeline bool) {
	if app.suppressProgress.Load() {
		return
	}
	app.setStepProgress(step, percent, label)
}

// reportInstallResult turns the installer exit code into a verified user-facing
// result: it re-reads the installed driver version rather than trusting the
// mere launch, so "install finished" is based on evidence.
func (app *GUIApp) reportInstallResult(result InstallResult, beforeVersion string, pipeline bool) bool {
	if result.ExitCode != exitCodeSuccess && result.ExitCode != exitCodeRebootRequired {
		app.appendLog(fmt.Sprintf(T("err_inst_exit"), result.ExitCode))
		app.progress("install", 0, T("node_install"), pipeline)
		app.setErrorProgress()
		return false
	}

	after, _ := DetectLocalGPU()
	if after != nil && after.DriverVersion != "" && after.DriverVersion != beforeVersion {
		app.appendLog(fmt.Sprintf(T("info_inst_verified"), after.DriverVersion))
		app.mu.Lock()
		app.detectedGPU = after
		app.mu.Unlock()
		app.setStatus(app.hwndGpuDriver, after.DriverVersion)
		app.markAllStepsDone()
		return true
	}
	if result.RebootNeeded {
		app.appendLog(T("info_inst_reboot"))
		app.markAllStepsDone()
		return true
	}
	app.appendLog(T("info_inst_ok"))
	app.markAllStepsDone()
	return true
}

// installProgressPercent yields an asymptotic 0..90 creep that drives the
// progress bar during the install phase. It is a liveness animation only: the
// installer reports no byte progress, so this value is never displayed as a
// percentage of the work. Text surfaces show elapsed time instead.
func installProgressPercent(elapsed time.Duration) int {
	const ceiling = 90
	seconds := elapsed.Seconds()
	if seconds <= 0 {
		return 0
	}
	// Approaches `ceiling` slowly: ~50% at 1 minute, ~75% at 3 minutes.
	pct := ceiling * (1 - 1/(1+seconds/60))
	return int(pct)
}

// currentDriverVersion returns the last detected driver version, if any.
func (app *GUIApp) currentDriverVersion() string {
	if g := app.localGPU(); g != nil {
		return g.DriverVersion
	}
	return ""
}

// formatElapsed renders a duration like "1m23s" for the wait heartbeat.
func formatElapsed(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// pickDriverFile opens a Win32 open-file dialog for choosing an .exe installer.
// Returns "" if the user cancels. The modal dialog runs on the GUI thread; this
// method blocks the calling worker until a result is available.
func (app *GUIApp) pickDriverFile() string {
	result := make(chan string, 1)
	app.postTask(func() {
		result <- app.showOpenFileDialog()
	})
	select {
	case v := <-result:
		return v
	case <-time.After(120 * time.Second):
		return "" // GUI thread likely gone (window closed while dialog pending)
	}
}

// showOpenFileDialog must be called on the GUI thread.
func (app *GUIApp) showOpenFileDialog() string {
	const ofnExplorer = 0x00080000
	const ofnFileMustExist = 0x00001000
	const ofnHideReadOnly = 0x00000004

	// Filter string: pairs of "label\x00pattern\x00...\x00\x00"
	filter := utf16.Encode([]rune("NVIDIA Driver (*.exe)\x00*.exe\x00All Files (*.*)\x00*.*\x00\x00"))
	title := toUTF16(T("dlg_pick_driver"))

	fileBuf := make([]uint16, 1024)
	fileBuf[0] = 0

	type openFileName struct {
		LStructSize       uint32
		HwndOwner         uintptr
		HInstance         uintptr
		LpstrFilter       *uint16
		LpstrCustomFilter *uint16
		NMaxCustFilter    uint32
		NFilterIndex      uint32
		LpstrFile         *uint16
		NMaxFile          uint32
		LpstrFileTitle    *uint16
		NMaxFileTitle     uint32
		LpstrInitialDir   *uint16
		LpstrTitle        *uint16
		Flags             uint32
		NFileOffset       uint16
		NFileExtension    uint16
		LpstrDefExt       *uint16
		LCustData         uintptr
		LpfnHook          uintptr
		LpTemplateName    *uint16
		PvReserved        uintptr
		DwReserved        uint32
		FlagsEx           uint32
	}

	initialDir := toUTF16(defaultDownloadDir())

	var ofn openFileName
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.HwndOwner = app.hwndMain
	ofn.LpstrFilter = &filter[0]
	ofn.NFilterIndex = 1
	ofn.LpstrFile = &fileBuf[0]
	ofn.NMaxFile = uint32(len(fileBuf))
	ofn.LpstrInitialDir = initialDir
	ofn.LpstrTitle = title
	ofn.Flags = ofnExplorer | ofnFileMustExist | ofnHideReadOnly

	ret, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return ""
	}
	return syscall.UTF16ToString(fileBuf)
}

// handleStability applies only the stability tweaks (button 5)
func (app *GUIApp) handleStability() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.applyStability()
}

// handleRestoreTDR restores the original TDR registry values from the backup
// the tool wrote when TDR was changed, then refreshes the restore button state.
func (app *GUIApp) handleRestoreTDR() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.appendLog(T("info_tdr_restore_start"))
	logs, err := restoreTDRWithElevation()
	for _, l := range logs {
		app.appendLog(l)
	}
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_restore_fail"), err))
		app.setErrorProgress()
		return
	}
	app.appendLog(T("info_tdr_restore_ok"))
	app.refreshTDRRestoreState()
}

// restoreTDRWithElevation restores the original TDR values, requesting UAC
// consent through a one-shot elevated re-launch when not already admin, which
// keeps the GUI alive the same way applyStabilityWithElevation does.
func restoreTDRWithElevation() ([]string, error) {
	if isElevated() {
		return RestoreTDRBackup()
	}
	b, err := LoadTDRBackup()
	if err != nil {
		return nil, fmt.Errorf("no TDR backup available (%w)", err)
	}
	code, err := runElevatedSelf("--tdr-restore")
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("elevated restore helper exited with code %d (administrator consent declined?)", code)
	}
	return tdrRestoreLogs(b), nil
}

// refreshTDRRestoreState enables the TDR restore button only when a backup file
// exists and updates the hint text. Safe to call from any goroutine.
func (app *GUIApp) refreshTDRRestoreState() {
	ready := false
	if _, err := LoadTDRBackup(); err == nil {
		ready = true
	}
	app.postTask(func() {
		app.tdrRestoreReady = ready
		var flag uintptr
		if ready {
			flag = 1
		}
		procEnableWindow.Call(app.hwndBtnTdrRestore, flag)
		if ready {
			app.setStatus(app.hwndTdrState, T("tdr_restore_ready"))
		} else {
			app.setStatus(app.hwndTdrState, T("tdr_restore_none"))
		}
	})
}

func (app *GUIApp) applyStability() {
	app.appendLog(T("info_tdr_apply"))
	logs, err := applyStabilityWithElevation()
	for _, l := range logs {
		app.appendLog(l)
	}
	if err != nil {
		app.appendLog(fmt.Sprintf(T("warn_tdr"), err))
		app.setErrorProgress()
	} else {
		app.appendLog(T("info_stab_done"))
	}
	app.refreshTDRRestoreState()
}

// applyStabilityWithElevation applies the registry tweaks, requesting UAC
// consent through a one-shot elevated re-launch when we are not already admin.
// This keeps the current GUI alive instead of restarting the whole tool.
func applyStabilityWithElevation() ([]string, error) {
	if isElevated() {
		return ApplyStabilityTweaks()
	}

	// Save original TDR values from parent process before elevating child,
	// ensuring existing custom values are reliably preserved and recorded.
	// If saving the backup fails, abort before triggering UAC.
	_, backupLog, err := SaveTDRBackup()
	if err != nil {
		return nil, fmt.Errorf("failed to save TDR backup (registry modification aborted): %w", err)
	}

	code, err := runElevatedSelf("--tdr-only")
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("elevated stability helper exited with code %d (administrator consent declined?)", code)
	}
	var logs []string
	if backupLog != "" {
		logs = append(logs, backupLog)
	}
	logs = append(logs, T("info_tdr_elevated"))
	return logs, nil
}

func (app *GUIApp) handleAuto() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)

	app.appendLog(T("info_auto_silent"))
	app.progress("detect", 0, T("node_detect"), true)
	if !app.detectInternal(true) {
		app.resetStepState()
		return
	}
	if !app.queryInternal(true) {
		app.resetStepState()
		return
	}
	// One-click deploy reaches a silent install with no further interaction, so
	// confirm the target version and the clean-install choice before any bytes
	// move. Cancel is the default button.
	if !app.confirmAutoDeploy() {
		app.appendLog(T("info_auto_cancelled"))
		app.resetStepState()
		return
	}
	if !app.downloadInternal(true) {
		app.resetStepState()
		return
	}
	// One-click deploy installs silently for a zero-interaction pipeline
	if !app.installInternal(true, true) {
		app.resetStepState()
	}
}

// confirmAutoDeploy shows the preflight summary for one-click deploy: the target
// version, whether the run is a clean install, and the side effects the user
// cannot see coming (TDR skipped in unattended mode, screen flicker, possible
// reboot). It mirrors confirmBusyProcesses: OK/Cancel with Cancel as the default
// button, so an accidental Enter never launches a silent install.
func (app *GUIApp) confirmAutoDeploy() bool {
	current := app.currentDriverVersion()
	if current == "" {
		current = "N/A"
	}
	target := app.matchedDriverVer()
	if target == "" {
		target = "?"
	}
	cleanState := T("txt_no")
	if app.isChecked(app.hwndChkClean) {
		cleanState = T("txt_yes")
	}
	message := fmt.Sprintf(T("popup_preflight_body"), current, target, cleanState)
	result := make(chan bool, 1)
	app.postTask(func() {
		// MB_OKCANCEL | MB_ICONWARNING | MB_DEFBUTTON2: default to cancelling.
		choice, _, _ := procMessageBoxW.Call(app.hwndMain,
			uintptr(unsafe.Pointer(toUTF16(message))),
			uintptr(unsafe.Pointer(toUTF16(T("popup_preflight_title")))), 0x131)
		result <- choice == 1 // IDOK
	})
	select {
	case v := <-result:
		return v
	case <-time.After(5 * time.Minute):
		return false // GUI thread likely gone; never deploy unattended
	}
}

// closeConfirmKey returns the close-confirmation message key that matches the
// operation in flight: the download copy while bytes are moving, the install
// copy while the installer is running. It returns "" when closing costs nothing,
// such as during detection or metadata queries.
func (app *GUIApp) closeConfirmKey() string {
	if ctrl := app.downloadControl.Load(); ctrl != nil {
		return "popup_close_download"
	}
	if app.stepStateOf(3) == stepActive {
		return "popup_close_install"
	}
	return ""
}

// confirmBusyProcesses asks before any installation-side changes, including TDR.
func (app *GUIApp) confirmBusyProcesses() bool {
	procs := DetectGPUBusyProcesses()
	if len(procs) == 0 {
		return true
	}
	app.appendLog(fmt.Sprintf(T("warn_busy_procs"), strings.Join(procs, ", ")))
	message := fmt.Sprintf(T("popup_busy_body"), strings.Join(procs, "\r\n"))
	result := make(chan bool, 1)
	app.postTask(func() {
		// MB_OKCANCEL | MB_ICONWARNING | MB_DEFBUTTON2: default to cancelling.
		choice, _, _ := procMessageBoxW.Call(app.hwndMain,
			uintptr(unsafe.Pointer(toUTF16(message))),
			uintptr(unsafe.Pointer(toUTF16(T("popup_busy_title")))), 0x131)
		result <- choice == 1
	})
	select {
	case v := <-result:
		return v
	case <-time.After(5 * time.Minute):
		return false // GUI thread likely gone; cancel installation
	}
}

// warnBusyProcesses logs a warning listing programs that may be holding the GPU
func (app *GUIApp) warnBusyProcesses() {
	procs := DetectGPUBusyProcesses()
	if len(procs) == 0 {
		return
	}
	joined := procs[0]
	for _, p := range procs[1:] {
		joined += ", " + p
	}
	app.appendLog(fmt.Sprintf(T("warn_busy_procs"), joined))
	app.appendLog(T("warn_busy_tip"))
}

// matchedModelName returns the matched product name for user-facing hints
func (app *GUIApp) matchedModelName() string {
	if app.matchedMeta != nil {
		return app.matchedMeta.ProductNameMeta
	}
	return ""
}

// matchedDriverVer returns the queried driver version for user-facing hints
func (app *GUIApp) matchedDriverVer() string {
	if app.driverInfo != nil {
		return app.driverInfo.Version
	}
	return ""
}

// promptManualDownload shows a Yes/No dialog offering to open NVIDIA's driver page
func (app *GUIApp) promptManualDownload() {
	const mbYesNo = 0x00000004
	const mbIconWarning = 0x00000030
	const idYes = 6
	app.postTask(func() {
		ret, _, _ := procMessageBoxW.Call(
			app.hwndMain,
			uintptr(unsafe.Pointer(toUTF16(T("popup_manual_body")))),
			uintptr(unsafe.Pointer(toUTF16(T("popup_manual_title")))),
			uintptr(mbYesNo|mbIconWarning),
		)
		if ret == idYes {
			openURL("https://www.nvidia.com/en-us/drivers/")
		}
	})
}

// openURL opens a URL in the default browser via ShellExecute
func openURL(u string) {
	procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(toUTF16("open"))),
		uintptr(unsafe.Pointer(toUTF16(u))),
		0, 0, 1, // SW_SHOWNORMAL
	)
}

// richTextRange returns the text in the log box between character positions cpMin..cpMax.
// Used to read the clicked hyperlink text.
func (app *GUIApp) richTextRange(cpMin, cpMax int32) string {
	const emGetTextRange = 0x044B
	if cpMin < 0 || cpMax <= cpMin || int64(cpMax)-int64(cpMin) > 2048 {
		return ""
	}
	type textRangeW struct {
		ChRange   struct{ CpMin, CpMax int32 }
		LpstrText *uint16
	}
	var tr textRangeW
	tr.ChRange.CpMin = cpMin
	tr.ChRange.CpMax = cpMax
	buf := make([]uint16, cpMax-cpMin+2)
	tr.LpstrText = &buf[0]
	procSendMessageW.Call(app.hwndLogEdit, emGetTextRange, 0, uintptr(unsafe.Pointer(&tr)))
	return syscall.UTF16ToString(buf)
}
