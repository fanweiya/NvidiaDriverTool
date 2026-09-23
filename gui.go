package main

import (
	"fmt"
	"os"
	"path/filepath"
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
	procGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
	procInitCommonControlsEx = comctl.NewProc("InitCommonControlsEx")
	procCreateFontW          = gdi32.NewProc("CreateFontW")
	procSetTextColor         = gdi32.NewProc("SetTextColor")
	procSetBkMode            = gdi32.NewProc("SetBkMode")
	procGetOpenFileNameW     = comdlg.NewProc("GetOpenFileNameW")
	procShellExecuteW        = shell32.NewProc("ShellExecuteW")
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

	pbmSetRange     = 0x0401
	pbmSetPos       = 0x0402
	emSetSel        = 0x00B1
	emReplaceSel    = 0x00C2
	emSetBkgndColor = 0x0443
	sbBottom        = 7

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

	// Log colors (BGR)
	colInfo  = 0x00333333 // dark charcoal
	colOK    = 0x00007800 // green
	colWarn  = 0x00008BD8 // orange
	colError = 0x000000C8 // red
	colURL   = 0x00B25A00 // blue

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
)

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
	hwndLogEdit        uintptr
	hwndBtnDetect      uintptr
	hwndBtnQuery       uintptr
	hwndBtnDown        uintptr
	hwndBtnInst        uintptr
	hwndBtnStab        uintptr
	hwndBtnAuto        uintptr
	hwndBtnLang        uintptr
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

	mu             sync.Mutex
	busy           atomic.Bool
	detectedGPU    *LocalGPUInfo
	matchedMeta    *ProductMeta
	driverInfo     *DriverInfo
	downloadedFile string
	productsCache  []ProductMeta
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

func (app *GUIApp) appendLog(msg string) {
	fmt.Println(msg)
	if app.hwndLogEdit == 0 {
		return
	}
	app.postTask(func() {
		text := msg + "\r\n"
		// select end and apply color via CHARFORMAT2W
		procSendMessageW.Call(app.hwndLogEdit, emSetSel, ^uintptr(0), ^uintptr(0))
		var cf charFormatW
		cf.CbSize = uint32(unsafe.Sizeof(cf))
		cf.DwMask = cfmColor
		cf.CrTextColor = logColor(msg)
		procSendMessageW.Call(app.hwndLogEdit, emSetCharFormat, scfSelection, uintptr(unsafe.Pointer(&cf)))
		textPtr := toUTF16(text)
		procSendMessageW.Call(app.hwndLogEdit, emReplaceSel, 0, uintptr(unsafe.Pointer(textPtr)))
		procSendMessageW.Call(app.hwndLogEdit, wmVScroll, sbBottom, 0)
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
	})
}

func (app *GUIApp) startOperation(operation func()) {
	if !app.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer app.postTask(func() { app.busy.Store(false) })
		operation()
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

	// Refresh placeholder (not-yet-run) status texts so they match the new language.
	// Real detected/queried values are kept as-is since they are language-neutral.
	if app.detectedGPU == nil {
		app.setStatus(app.hwndGpuName, T("st_detecting"))
		app.setStatus(app.hwndGpuDriver, T("st_wait_detect"))
		app.setStatus(app.hwndGpuStatus, T("st_baseline"))
	} else {
		// Re-render the baseline verdict line in the new language
		if app.detectedGPU.NeedsUpgrade {
			app.setStatus(app.hwndGpuStatus, T("st_ver_low"))
		} else {
			app.setStatus(app.hwndGpuStatus, T("st_ver_ok"))
		}
	}
	if app.matchedMeta == nil {
		app.setStatus(app.hwndMatchModel, T("st_wait_query"))
	}
	if app.driverInfo != nil {
		// Re-render driver version tag line in the new language
		proTag := app.driverInfo.Name
		app.setStatus(app.hwndMatchVer, fmt.Sprintf("v%s (%s)", app.driverInfo.Version, proTag))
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
			}
		}
		return 0
	case wmNotify:
		if globalApp != nil {
			if start, end, ok := readLinkNotification(lParam, globalApp.hwndLogEdit); ok {
				url := globalApp.richTextRange(start, end)
				if url != "" {
					openURL(url)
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
						procSetTextColor.Call(hdc, uintptr(0x00289600)) // green
					} else {
						procSetTextColor.Call(hdc, uintptr(0x001414DC)) // red
					}
				} else {
					procSetTextColor.Call(hdc, uintptr(0x00646464))
				}
				return brush
			case globalApp.hwndGpuDriver:
				gpu := globalApp.localGPU()
				if gpu != nil {
					if !gpu.NeedsUpgrade {
						procSetTextColor.Call(hdc, uintptr(0x00289600))
					} else {
						procSetTextColor.Call(hdc, uintptr(0x001414DC))
					}
				}
				return brush
			case globalApp.hwndMatchVer:
				procSetTextColor.Call(hdc, uintptr(0x00CC6600)) // tech blue
				return brush
			case globalApp.hwndGpuName:
				procSetTextColor.Call(hdc, uintptr(0x002D1E14)) // dark charcoal
				return brush
			case globalApp.hwndMatchModel:
				procSetTextColor.Call(hdc, uintptr(0x005A780A)) // emerald cyan
				return brush
			}
		}
		return brush
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (app *GUIApp) createChildControl(class, text string, style uint32, x, y, w, h int, id int) uintptr {
	hInstance, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(toUTF16(class))),
		uintptr(unsafe.Pointer(toUTF16(text))),
		uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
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

	hFont, _, _ := procCreateFontW.Call(
		uintptr(16), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(toUTF16("Microsoft YaHei"))),
	)
	hFontBold, _, _ := procCreateFontW.Call(
		uintptr(16), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(toUTF16("Microsoft YaHei"))),
	)

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(windowTitle)),
		wsOverlappedWindow&^0x00040000&^0x00010000, // no resize/maximize
		100, 100, 800, 680,
		0, 0, hInstance, 0,
	)

	if hIcon != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconBig, hIcon)
		procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, hIcon)
	}

	app := &GUIApp{
		hwndMain:  hwnd,
		hFont:     hFont,
		hFontBold: hFontBold,
	}
	globalApp = app

	// Group 1: Local GPU & Status
	app.hwndGroupLocal = app.createChildControl("BUTTON", T("group_local"), wsVisible|wsChild|bsGroupBox, 15, 10, 750, 110, 0)
	app.hwndLblGpuModel = app.createChildControl("STATIC", T("lbl_gpu_model"), wsVisible|wsChild, 30, 35, 110, 20, 0)
	app.hwndGpuName = app.createChildControl("STATIC", T("st_detecting"), wsVisible|wsChild, 145, 35, 590, 20, 0)
	app.hwndLblGpuDriver = app.createChildControl("STATIC", T("lbl_gpu_driver"), wsVisible|wsChild, 30, 60, 110, 20, 0)
	app.hwndGpuDriver = app.createChildControl("STATIC", T("st_wait_detect"), wsVisible|wsChild, 145, 60, 590, 20, 0)
	app.hwndLblGpuBaseline = app.createChildControl("STATIC", T("lbl_gpu_baseline"), wsVisible|wsChild, 30, 85, 110, 20, 0)
	app.hwndGpuStatus = app.createChildControl("STATIC", T("st_baseline"), wsVisible|wsChild, 145, 85, 590, 20, 0)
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

	// Group 3: Deployment Options
	app.hwndGroupOpts = app.createChildControl("BUTTON", T("group_options"), wsVisible|wsChild|bsGroupBox, 15, 255, 750, 60, 0)
	app.hwndChkClean = app.createChildControl("BUTTON", T("chk_clean"),
		wsVisible|wsChild|wsTabStop|bsAutoCheckBox, 30, 280, 420, 20, idChkClean)
	procSendMessageW.Call(app.hwndChkClean, bmSetCheck, bstChecked, 0)

	app.hwndChkTdr = app.createChildControl("BUTTON", T("chk_tdr"),
		wsVisible|wsChild|wsTabStop|bsAutoCheckBox, 460, 280, 290, 20, idChkTdr)
	procSendMessageW.Call(app.hwndChkTdr, bmSetCheck, bstChecked, 0)

	// Progress Bar
	app.hwndProgressBar = app.createChildControl("msctls_progress32", "", wsVisible|wsChild, 15, 325, 750, 22, 0)
	procSendMessageW.Call(app.hwndProgressBar, pbmSetRange, 0, (100<<16)|0)

	// Log Box (RichEdit 2.0 for colored output, with EDIT fallback)
	app.hwndLogEdit = app.createChildControl("RICHEDIT50W", "",
		wsVisible|wsChild|wsBorder|esMultiline|esAutoVScroll|esReadOnly|wsVScroll,
		15, 355, 750, 190, 0)
	if app.hwndLogEdit == 0 {
		// Fallback to a plain EDIT control if RichEdit is unavailable
		app.hwndLogEdit = app.createChildControl("EDIT", "",
			wsVisible|wsChild|wsBorder|esMultiline|esAutoVScroll|esReadOnly|wsVScroll,
			15, 355, 750, 190, 0)
	} else {
		procSendMessageW.Call(app.hwndLogEdit, emSetBkgndColor, 0, 0x00FFFFFF) // white background
		procSendMessageW.Call(app.hwndLogEdit, emAutoURLDetect, 1, 0)          // enable URL detection
		procSendMessageW.Call(app.hwndLogEdit, emSetEventMask, 0, enmLink)     // request EN_LINK notifications
	}

	// Control Buttons (6 across) + language toggle at top-right
	bw, gap := 118, 6
	y := 560
	app.hwndBtnDetect = app.createChildControl("BUTTON", T("btn_detect"), wsVisible|wsChild|wsTabStop|bsPushButton, 15, y, bw, 42, idBtnDetect)
	app.hwndBtnQuery = app.createChildControl("BUTTON", T("btn_query"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*1, y, bw, 42, idBtnQuery)
	app.hwndBtnDown = app.createChildControl("BUTTON", T("btn_download"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*2, y, bw, 42, idBtnDownload)
	app.hwndBtnInst = app.createChildControl("BUTTON", T("btn_install"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*3, y, bw, 42, idBtnInstall)
	app.hwndBtnStab = app.createChildControl("BUTTON", T("btn_stab"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*4, y, bw, 42, idBtnStab)
	app.hwndBtnAuto = app.createChildControl("BUTTON", T("btn_auto"), wsVisible|wsChild|wsTabStop|bsPushButton, 15+(bw+gap)*5, y, 765-(15+(bw+gap)*5)+15, 42, idBtnAuto)

	app.hwndBtnLang = app.createChildControl("BUTTON", T("btn_lang"), wsVisible|wsChild|wsTabStop|bsPushButton, 690, 8, 75, 18, idBtnLang)

	procShowWindow.Call(hwnd, 5) // SW_SHOW
	procUpdateWindow.Call(hwnd)

	app.appendLog(T("log_banner1"))
	app.appendLog(T("log_title"))
	app.appendLog(T("log_copyright"))
	app.appendLog(T("log_support"))
	app.appendLog(T("log_banner1"))

	app.startOperation(app.handleDetect)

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
}

// toggleLanguage switches between Chinese and English and refreshes UI text
func (app *GUIApp) toggleLanguage() {
	if app.busy.Load() {
		return
	}
	if currentLang == LangZH {
		SetLang(LangEN)
	} else {
		SetLang(LangZH)
	}
	app.relocalize()
	app.clearLog()
	app.appendLog(T("log_banner1"))
	app.appendLog(T("log_title"))
	app.appendLog(T("log_copyright"))
	app.appendLog(T("log_support"))
	app.appendLog(T("log_banner1"))
	// Re-print current GPU status line in the new language if already detected
	if app.detectedGPU != nil {
		verText := app.detectedGPU.DriverVersion
		if verText == "" {
			verText = "N/A"
		}
		if app.detectedGPU.NeedsUpgrade {
			app.appendLog(fmt.Sprintf(T("warn_low_ver"), verText))
		} else {
			app.appendLog(fmt.Sprintf(T("info_ver_ok"), verText))
		}
	}
}

// clearLog empties the log edit control
func (app *GUIApp) clearLog() {
	if app.hwndLogEdit == 0 {
		return
	}
	app.postTask(func() {
		procSetWindowTextW.Call(app.hwndLogEdit, uintptr(unsafe.Pointer(toUTF16(""))))
	})
}

func (app *GUIApp) handleDetect() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.detectInternal()
}

func (app *GUIApp) detectInternal() bool {
	app.mu.Lock()
	app.detectedGPU = nil
	app.mu.Unlock()
	app.clearDriverState()
	app.setStatus(app.hwndGpuDriver, T("st_wait_detect"))
	app.setStatus(app.hwndGpuStatus, T("st_baseline"))
	app.appendLog(T("log_step_detect"))
	info, err := DetectLocalGPU()
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_detect_fail"), err))
		app.setStatus(app.hwndGpuName, T("err_no_gpu"))
		return false
	}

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
		app.setStatus(app.hwndGpuStatus, T("st_ver_low"))
		app.appendLog(fmt.Sprintf(T("warn_low_ver"), verText))
	} else {
		app.setStatus(app.hwndGpuStatus, T("st_ver_ok"))
		app.appendLog(fmt.Sprintf(T("info_ver_ok"), verText))
	}
	return true
}

func (app *GUIApp) handleQuery() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.queryInternal()
}

func (app *GUIApp) queryInternal() bool {
	app.clearDriverState()
	if app.detectedGPU == nil {
		app.appendLog(T("warn_need_detect"))
		return false
	}

	app.appendLog(T("log_step_query"))
	if len(app.productsCache) == 0 {
		products, err := FetchMetadataWithLog(app.appendLog)
		if err != nil {
			app.appendLog(fmt.Sprintf(T("err_meta_fail"), err))
			return false
		}
		app.productsCache = products
	}
	app.appendLog(fmt.Sprintf(T("info_meta_ok"), len(app.productsCache)))

	matched, err := MatchGPU(app.detectedGPU.Name, app.productsCache)
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_match_fail"), err))
		return false
	}
	app.matchedMeta = matched
	app.setStatus(app.hwndMatchModel, matched.ProductNameMeta)
	app.appendLog(fmt.Sprintf(T("info_match_ok"), matched.ProductNameMeta))

	app.appendLog(T("info_querying"))
	driver, err := QueryDriverWithLog(matched, app.appendLog)
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_query_fail"), err))
		return false
	}
	app.driverInfo = driver

	proTag := driver.Name
	app.setStatus(app.hwndMatchVer, fmt.Sprintf("v%s (%s)", driver.Version, proTag))
	app.setStatus(app.hwndMatchSize, fmt.Sprintf("%s | %s", driver.FileSize, driver.ReleaseDate))

	app.appendLog(fmt.Sprintf(T("info_driver_ok"), driver.Version, proTag))
	app.appendLog(fmt.Sprintf(T("info_url"), driver.DownloadURL))
	return true
}

func (app *GUIApp) handleDownload() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.downloadInternal()
}

func (app *GUIApp) downloadInternal() bool {
	app.downloadedFile = ""
	if app.driverInfo == nil {
		app.appendLog(T("warn_need_query"))
		return false
	}

	app.warnBusyProcesses()

	downloadDir := filepath.Join(os.Getenv("USERPROFILE"), "Downloads")
	_ = os.MkdirAll(downloadDir, 0755)

	app.appendLog(fmt.Sprintf(T("log_step_down"), app.driverInfo.FileSize))
	app.appendLog(fmt.Sprintf(T("info_save_dir"), downloadDir))

	lastLoggedProgress := -1
	savedPath, err := DownloadDriverWithLog(app.driverInfo.DownloadURL, downloadDir, func(pct int, speedMB, currMB, totMB float64) {
		app.setProgress(pct)
		if pct/10 != lastLoggedProgress || pct == 100 {
			lastLoggedProgress = pct / 10
			app.appendLog(fmt.Sprintf(T("info_progress"), pct, currMB, totMB, speedMB))
		}
	}, app.appendLog)

	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_down_fail"), err))
		app.appendLog(T("warn_rate_limit"))
		if ShouldSuggestManualPage() {
			app.appendLog(T("warn_manual_page"))
			app.appendLog(fmt.Sprintf(T("warn_manual_tip"), app.matchedModelName(), app.matchedDriverVer()))
			app.promptManualDownload()
		}
		return false
	}

	app.downloadedFile = savedPath
	app.appendLog(fmt.Sprintf(T("info_down_ok"), savedPath))
	return true
}

func (app *GUIApp) handleInstall() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.installInternal(false)
}

// installInternal uses the current download or an explicitly selected installer.
func (app *GUIApp) installInternal(silent bool) bool {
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

	if !app.confirmBusyProcesses() {
		app.appendLog(T("info_install_cancelled"))
		return false
	}

	if isTdr {
		app.applyStability()
	}

	app.appendLog(fmt.Sprintf(T("log_step_inst"), isClean))
	err := ExecuteDriverInstaller(installerPath, isClean, silent)
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_inst_fail"), err))
		return false
	}

	if silent {
		app.appendLog(T("info_inst_silent"))
	} else {
		app.appendLog(T("info_inst_ok"))
	}
	return true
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

	initialDir := toUTF16(filepath.Join(os.Getenv("USERPROFILE"), "Downloads"))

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

func (app *GUIApp) applyStability() {
	app.appendLog(T("info_tdr_apply"))
	logs, err := ApplyStabilityTweaks()
	for _, l := range logs {
		app.appendLog(l)
	}
	if err != nil {
		app.appendLog(fmt.Sprintf(T("warn_tdr"), err))
	} else {
		app.appendLog(T("info_stab_done"))
	}
}

func (app *GUIApp) handleAuto() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)

	app.appendLog(T("info_auto_silent"))
	if !app.detectInternal() {
		return
	}
	if !app.queryInternal() {
		return
	}
	if !app.downloadInternal() {
		return
	}
	// One-click deploy installs silently for a zero-interaction pipeline
	app.installInternal(true)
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
	return <-result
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
