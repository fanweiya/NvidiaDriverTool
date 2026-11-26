package main

import (
	_ "embed"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"
)

// 日志语义色 token。logColor 按前缀返回这些值，view 依据当前主题把它们
// 映射为语义色；明暗主题与对比度由 mygo 的主题处理。
const (
	colInfo  uint32 = 0x00333333
	colOK    uint32 = 0x00007800
	colWarn  uint32 = 0x0000629A
	colError uint32 = 0x000000C8
	colURL   uint32 = 0x00B25A00

	colStepPending uint32 = 0x00696969
	colStepActive  uint32 = 0x001F7A00
	colStepDone    uint32 = 0x00335C00
)

// 步骤节点状态。
const (
	stepPending = 0
	stepActive  = 1
	stepDone    = 2
)

// 每个步骤占据进度条的四分之一。
const stepSpanQuarter = 25

//go:embed app_icon_32.png
var appIconPNG []byte

// appVersion 是版本号的单一事实源：窗口标题、CLI 横幅、日志标题、关于框等
// 一切展示用版本字符串都由它拼接，禁止再散落硬编码。发布时须与 mygo.json
// 的 version、version.rc 的 FILEVERSION 同步改动，三者一致性由
// version_consistency_test.go 锁定。
const appVersion = "1.0.3"

// installerLogDir 是 NVIDIA 安装程序写入详细日志的目录。
const installerLogDir = `C:\ProgramData\NVIDIA Corporation\NVIDIA Installer2`

// installOutcome 是安装结果的分类。
type installOutcome int

const (
	installOutcomeFailed   installOutcome = iota // 退出码异常
	installOutcomeVerified                       // 回读版本与安装前不同
	installOutcomeNoChange                       // 回读版本与安装前相同
	installOutcomeReboot                         // 未读到版本且需要重启
	installOutcomeLaunched                       // 未读到版本且无需重启
)

// statusField 标识 setStatus 要更新的状态字段。
type statusField int

const (
	stGpuName statusField = iota
	stGpuDriver
	stGpuStatus
	stMatchModel
	stMatchVer
	stMatchSize
	stTdrState
)

// logLine 是日志区的一行，token 决定它在当前主题下的颜色。
type logLine struct {
	at    time.Time
	text  string
	token uint32
	level int
}

// GUIApp 保存界面状态与业务状态。界面状态只在主线程读写，后台 goroutine
// 通过 postTask 编组；业务状态由互斥锁或原子量保护。
type GUIApp struct {
	win *mygo.Window

	// 界面状态
	gpuName, gpuDriver, gpuStatus   string
	gpuNeedsUpgrade                 bool
	gpuDetected                     bool
	matchModel, matchVer, matchSize string
	cleanInstall                    atomic.Bool
	tdrEnabled                      atomic.Bool
	tdrRestoreReady                 bool
	tdrState                        string
	progressValue                   float64
	progressError                   bool
	controlsEnabled                 bool
	pauseVisible                    bool
	pauseLabel                      string
	titleSuffix                     string
	stepStatus                      [4]int
	stepPct                         [4]int
	stepBase                        [4]string
	logLines                        []logLine
	logList                         ui.ListState
	logSearch                       string
	logLevel                        int
	lastError                       string
	lastOp                          func()
	logFile                         *os.File
	logMu                           sync.Mutex
	downloadDir                     string
	settingsOpen                    bool
	aboutOpen                       bool
	proxyInput                      string
	proxyMode                       string
	speedLimitInput                 string
	focusSearch                     bool
	proxyDirty                      bool
	speedLimitDirty                 bool
	settingsAsk                     bool
	updateChecking                  atomic.Bool
	dlSpeedKB                       atomic.Int64
	dlRemainSec                     atomic.Int64
	tray                            *mygo.Tray
	closeToTray                     bool
	dpi                             uint32
	elevated                        bool

	// 业务状态
	mu               sync.Mutex
	busy             atomic.Bool
	hasError         atomic.Bool
	detectedGPU      *LocalGPUInfo
	matchedMeta      *ProductMeta
	driverInfo       *DriverInfo
	downloadedFile   string
	productsCache    []ProductMeta
	downloadControl  atomic.Pointer[DownloadControl]
	downloadPaused   atomic.Bool
	stepStateMu      sync.Mutex
	suppressProgress atomic.Bool
	installPhase     atomic.Bool
}

var globalApp *GUIApp

// ---------------------------------------------------------------------------
// UI 线程编组
// ---------------------------------------------------------------------------

var (
	taskMu     sync.Mutex
	taskQueue  []func()
	taskPosted atomic.Bool
)

// postTask 把 fn 排入队列，并在窗口存在时通过 Window.Update 让主线程执行
// 队列并请求新帧。窗口尚未创建时（例如单元测试）只入队，由 runQueuedTasks
// 排空。
func (app *GUIApp) postTask(fn func()) {
	taskMu.Lock()
	taskQueue = append(taskQueue, fn)
	taskMu.Unlock()
	if app.win != nil && taskPosted.CompareAndSwap(false, true) {
		app.win.Update(func() {
			taskPosted.Store(false)
			runQueuedTasks()
		})
	}
}

// runQueuedTasks 在主线程执行所有排队的状态更新。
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

// ---------------------------------------------------------------------------
// 纯逻辑函数
// ---------------------------------------------------------------------------

// logColor 按消息前缀返回语义色 token。
func logColor(msg string) uint32 {
	switch {
	case containsAny(msg, "[ERROR]", "[FATAL]", "失败", "failed", "Failed"):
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

// uiColor 把语义色 token 映射成当前主题下的颜色。
func uiColor(token uint32, t *ui.Theme) ui.Color {
	switch token {
	case colError:
		return t.Danger
	case colWarn:
		return t.Warning
	case colOK, colStepDone:
		return t.Success
	case colURL, colStepActive:
		return t.Accent
	case colStepPending:
		return t.TextMuted
	default:
		return t.Text
	}
}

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

// stepGlyph 给节点加状态字形，让状态不只靠颜色区分。
func stepGlyph(state int) string {
	switch state {
	case stepActive:
		return "▶ "
	case stepDone:
		return "✓ "
	}
	return ""
}

// scale 把 96-DPI 逻辑像素换算成当前显示器 DPI 下的物理像素。mygo 用 DIP
// 布局并自行处理高 DPI，这里供需要物理像素的场合（例如写入窗口状态）使用。
func (app *GUIApp) scale(v int) int {
	dpi := app.dpi
	if dpi == 0 || dpi == 96 {
		return v
	}
	return int(int64(v) * int64(dpi) / 96)
}

type etaTracker struct {
	speedMB float64
	started bool
}

func (e *etaTracker) update(speedMB float64) float64 {
	if speedMB <= 0 {
		return e.speedMB
	}
	if !e.started {
		e.speedMB = speedMB
		e.started = true
		return e.speedMB
	}
	e.speedMB = e.speedMB*0.7 + speedMB*0.3
	return e.speedMB
}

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

func formatElapsed(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

func etaLabel(speedMB, currMB, totMB float64) string {
	remaining := totMB - currMB
	if speedMB <= 0.01 || remaining <= 0 || totMB <= 0 {
		return ""
	}
	return fmt.Sprintf(T("eta_remaining"), formatDuration(time.Duration(remaining/speedMB)*time.Second))
}

// installProgressPercent 是安装阶段进度条的渐近蠕动动画，取值 0..90。
// 安装器没有真实进度，这个值只驱动动画，不作为完成比例显示。
func installProgressPercent(elapsed time.Duration) int {
	const ceiling = 90
	seconds := elapsed.Seconds()
	if seconds <= 0 {
		return 0
	}
	pct := ceiling * (1 - 1/(1+seconds/60))
	return int(pct)
}

// classifyInstallOutcome 依据退出码与安装后回读的版本判定结果，是纯函数。
func classifyInstallOutcome(exitCode int, rebootNeeded bool, beforeVersion, afterVersion string) installOutcome {
	if exitCode != exitCodeSuccess && exitCode != exitCodeRebootRequired {
		return installOutcomeFailed
	}
	if afterVersion != "" {
		if afterVersion != beforeVersion {
			return installOutcomeVerified
		}
		return installOutcomeNoChange
	}
	if rebootNeeded {
		return installOutcomeReboot
	}
	return installOutcomeLaunched
}

// ---------------------------------------------------------------------------
// 状态更新
// ---------------------------------------------------------------------------

func (app *GUIApp) setStatus(field statusField, text string) {
	app.postTask(func() {
		switch field {
		case stGpuName:
			app.gpuName = text
		case stGpuDriver:
			app.gpuDriver = text
		case stGpuStatus:
			app.gpuStatus = text
		case stMatchModel:
			app.matchModel = text
		case stMatchVer:
			app.matchVer = text
		case stMatchSize:
			app.matchSize = text
		case stTdrState:
			app.tdrState = text
		}
	})
}

func (app *GUIApp) setProgress(percent int) {
	app.postTask(func() { app.progressValue = float64(percent) / 100 })
}

// appendLog 追加一行日志：界面带时间戳与级别，同时写入日志文件。
func (app *GUIApp) appendLog(msg string) {
	now := time.Now()
	token := logColor(msg)
	level := 0
	switch token {
	case colError:
		level = 2
	case colWarn:
		level = 1
	}
	fmt.Println(msg)
	app.postTask(func() {
		app.logLines = append(app.logLines, logLine{at: now, text: msg, token: token, level: level})
		if len(app.logLines) > 2000 {
			app.logLines = app.logLines[len(app.logLines)-1000:]
		}
		if level == 2 {
			app.lastError = msg
		}
	})
	app.logMu.Lock()
	if app.logFile != nil {
		_, _ = fmt.Fprintf(app.logFile, "%s %s\n", now.Format("2006-01-02 15:04:05"), msg)
	}
	app.logMu.Unlock()
}

func (app *GUIApp) clearLog() {
	app.postTask(func() { app.logLines = nil })
}

// openLogFile 在本地日志目录创建当天的日志文件，界面日志同时写入文件便于事后排查。
func (app *GUIApp) openLogFile() {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "NvidiaDriverTool", "logs")
	if err := os.MkdirAll(dir, 0755); err != nil {
		app.appendLog(fmt.Sprintf(T("err_log_file"), err))
		return
	}
	entries, _ := os.ReadDir(dir)
	cutoff := time.Now().AddDate(0, 0, -7)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	name := "app-" + time.Now().Format("20060102") + ".log"
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err == nil && st.Size() > 4<<20 {
		_ = os.Remove(path + ".1")
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_log_file"), err))
		return
	}
	app.logMu.Lock()
	app.logFile = f
	app.logMu.Unlock()
}

// handlePanic 记录崩溃堆栈到文件并提示用户。
func (app *GUIApp) handlePanic(r any) {
	stack := string(debug.Stack())
	msg := fmt.Sprintf("%v\n%s", r, stack)
	stamp := time.Now().Format("20060102-150405")
	path := filepath.Join(logDir(), "crash-"+stamp+".log")
	_ = os.WriteFile(path, []byte(msg), 0644)
	app.logMu.Lock()
	if app.logFile != nil {
		_, _ = fmt.Fprintf(app.logFile, "%s [FATAL] %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
	}
	app.logMu.Unlock()
	app.busy.Store(false)
	if app.win != nil {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  app.win,
			Type:    mygo.MessageError,
			Title:   T("crash_title"),
			Message: fmt.Sprintf(T("crash_body"), path),
			Buttons: []string{T("btn_confirm")},
		})
	}
	app.closeLogFile()
	os.Exit(1)
}

// parseFileSize 把 "1.04 GB" 一类的描述换算成字节数。
func parseFileSize(s string) int64 {
	fields := strings.Fields(strings.TrimSpace(s))
	if len(fields) == 0 {
		return 0
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(fields[0], ",", ""), 64)
	if err != nil {
		return 0
	}
	unit := "B"
	if len(fields) > 1 {
		unit = strings.ToUpper(fields[1])
	}
	switch {
	case strings.HasPrefix(unit, "G"):
		value *= 1 << 30
	case strings.HasPrefix(unit, "M"):
		value *= 1 << 20
	case strings.HasPrefix(unit, "K"):
		value *= 1 << 10
	}
	return int64(value)
}

// copyLogLine 复制单条日志到剪贴板。
func (app *GUIApp) copyLogLine(l logLine) {
	mygo.Clipboard.WriteText(l.at.Format("2006-01-02 15:04:05") + " " + l.text)
	app.appendLog(T("info_line_copied"))
}

// buildTrayMenu 构建托盘菜单。
func (app *GUIApp) buildTrayMenu() *mygo.Menu {
	bringToFront := func() {
		app.postTask(func() {
			if app.win != nil {
				app.win.Show()
				app.win.Focus()
			}
		})
	}

	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: T("tray_show"), Click: func(*mygo.MenuItem, *mygo.Window) {
			bringToFront()
		}},
		mygo.Separator(),
		{Label: T("tray_auto"), Click: func(*mygo.MenuItem, *mygo.Window) {
			bringToFront()
			app.startOperation(app.handleAuto)
		}},
		{Label: T("tray_check_driver"), Click: func(*mygo.MenuItem, *mygo.Window) {
			bringToFront()
			app.checkDriverUpdate()
		}},
		{Label: T("tray_open_download"), Click: func(*mygo.MenuItem, *mygo.Window) {
			go app.openDownloadDir()
		}},
		mygo.Separator(),
		{Label: T("tray_settings"), Click: func(*mygo.MenuItem, *mygo.Window) {
			bringToFront()
			app.postTask(func() {
				app.settingsOpen = true
			})
		}},
		{Label: T("tray_open_log"), Click: func(*mygo.MenuItem, *mygo.Window) {
			go func() {
				_ = mygo.Shell.OpenPath(installerLogDir)
			}()
		}},
		{Label: T("tray_check_self_update"), Click: func(*mygo.MenuItem, *mygo.Window) {
			updater.CheckForUpdates()
		}},
		{Label: T("tray_about"), Click: func(*mygo.MenuItem, *mygo.Window) {
			bringToFront()
			go app.showAbout()
		}},
		mygo.Separator(),
		{Label: T("tray_quit"), Click: func(*mygo.MenuItem, *mygo.Window) {
			go app.confirmThenClose()
		}},
	})
}

// setupTray 在通知区域放置托盘图标，便于下载在后台进行时找回窗口。
func (app *GUIApp) setupTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "main", Icon: appIconPNG})
	if err != nil {
		return
	}
	tray.SetToolTip(T("win_title"))
	tray.SetMenu(app.buildTrayMenu())
	tray.OnClick(func() {
		app.postTask(func() {
			if app.win != nil {
				app.win.Show()
				app.win.Focus()
			}
		})
	})
	app.tray = tray
}

// isClosable 判断当前是否允许直接关闭窗口（无进行中的下载或安装，且未开启关闭到托盘）。
func (app *GUIApp) isClosable() bool {
	downloading := app.downloadControl.Load() != nil
	installing := app.stepStateOf(3) == stepActive
	if downloading || installing {
		return false
	}
	if app.closeToTray && app.tray != nil {
		return false
	}
	return true
}

// confirmThenClose 处理关闭请求：空闲时最小化到托盘或直接退出，
// 下载与安装中先确认，确认后销毁窗口。
func (app *GUIApp) confirmThenClose() {
	if app.win != nil {
		app.postTask(func() {
			if app.win != nil && !app.win.IsVisible() {
				app.win.Show()
				app.win.Focus()
			}
		})
		time.Sleep(80 * time.Millisecond)
	}
	downloading := app.downloadControl.Load() != nil
	installing := app.stepStateOf(3) == stepActive
	if !downloading && !installing {
		if app.closeToTray && app.tray != nil {
			app.postTask(func() {
				if app.win != nil {
					app.win.Hide()
				}
			})
			return
		}
		app.postTask(func() {
			if app.win != nil {
				app.win.Destroy()
			}
		})
		return
	}
	if downloading {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:        app.win,
			Type:          mygo.MessageWarning,
			Title:         T("popup_close_title"),
			Message:       T("popup_close_download"),
			Buttons:       []string{T("btn_bg_continue"), T("btn_cancel_quit"), T("btn_back")},
			DefaultButton: 2,
			CancelButton:  2,
		})
		if err != nil {
			return
		}
		switch res.Button {
		case 0:
			app.postTask(func() {
				if app.win == nil {
					return
				}
				if app.tray != nil {
					app.win.Hide()
					return
				}
				app.win.Minimize()
			})
		case 1:
			if ctrl := app.downloadControl.Load(); ctrl != nil {
				ctrl.Abort()
			}
			app.postTask(func() {
				if app.win != nil {
					app.win.Destroy()
				}
			})
		}
		return
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        app.win,
		Type:          mygo.MessageWarning,
		Title:         T("popup_close_title"),
		Message:       T("popup_close_install"),
		Buttons:       []string{T("btn_confirm"), T("btn_cancel")},
		DefaultButton: 1,
		CancelButton:  1,
	})
	if err == nil && res.Button == 0 {
		app.postTask(func() {
			if app.win != nil {
				app.win.Destroy()
			}
		})
	}
}

// closeSettings 关闭设置弹窗；有未保存修改时先确认。
func (app *GUIApp) closeSettings() {
	if !app.proxyDirty && !app.speedLimitDirty {
		app.settingsOpen = false
		return
	}
	if app.settingsAsk {
		return
	}
	app.settingsAsk = true
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:        app.win,
			Type:          mygo.MessageWarning,
			Title:         T("popup_settings_dirty_title"),
			Message:       T("popup_settings_dirty_body"),
			Buttons:       []string{T("btn_discard"), T("btn_back")},
			DefaultButton: 1,
			CancelButton:  1,
		})
		app.postTask(func() {
			app.settingsAsk = false
			if err == nil && res.Button == 0 {
				app.restoreSettingsInputs()
				app.proxyDirty, app.speedLimitDirty = false, false
				app.settingsOpen = false
			}
		})
	}()
}

// restoreSettingsInputs 把代理与限速输入框恢复为已保存的值；放弃修改时调用，
// 与启动时的初始加载保持一致（下载目录是选定即保存，不在此恢复）。
func (app *GUIApp) restoreSettingsInputs() {
	settings := loadSettings()
	app.proxyMode = proxyModeOf(settings)
	app.proxyInput = settings.Proxy
	app.speedLimitInput = ""
	if settings.SpeedLimitKB > 0 {
		app.speedLimitInput = strconv.Itoa(settings.SpeedLimitKB)
	}
}

// resetSettings 恢复下载目录、代理与限速的默认值。
func (app *GUIApp) resetSettings() {
	updateSettings(func(s *AppSettings) {
		s.DownloadDir = ""
		s.Proxy = ""
		s.ProxyMode = "system"
		s.SpeedLimitKB = 0
	})
	downloadSpeedLimitKB.Store(0)
	app.proxyDirty, app.speedLimitDirty = false, false
	app.postTask(func() {
		app.downloadDir = defaultDownloadDir()
		app.proxyMode = "system"
		app.proxyInput = ""
		app.speedLimitInput = ""
	})
	app.appendLog(T("info_settings_reset"))
}

// saveSpeedLimit 保存下载限速设置。
func (app *GUIApp) saveSpeedLimit() {
	kb := 0
	if v := strings.TrimSpace(app.speedLimitInput); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			app.appendLog(fmt.Sprintf(T("err_speed_limit"), v))
			return
		}
		kb = n
	}
	SaveSpeedLimit(kb)
	downloadSpeedLimitKB.Store(int64(kb))
	app.speedLimitDirty = false
	app.appendLog(fmt.Sprintf(T("info_speed_limit"), kb))
}

// testProxy 用当前填写的代理配置访问 NVIDIA 站点，验证连通性。
func (app *GUIApp) testProxy() {
	mode := app.proxyMode
	manual := strings.TrimSpace(app.proxyInput)
	go func() {
		app.appendLog(T("info_proxy_testing"))
		client := newNvidiaClientWithProxy(8*time.Second, mode, manual)
		req, err := http.NewRequest("GET", "https://www.nvidia.cn/", nil)
		if err != nil {
			app.appendLog(fmt.Sprintf(T("err_proxy_test"), err))
			return
		}
		setNvidiaHeaders(req, "text/html,application/xhtml+xml,*/*; q=0.8")
		resp, err := client.Do(req)
		if err != nil {
			app.appendLog(fmt.Sprintf(T("err_proxy_test"), err))
			return
		}
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			app.appendLog(fmt.Sprintf(T("err_proxy_test"), fmt.Sprintf("HTTP %d", resp.StatusCode)))
			return
		}
		app.appendLog(fmt.Sprintf(T("info_proxy_test_ok"), resp.StatusCode))
	}()
}

// lastResultText 返回上次操作结果的描述。
func (app *GUIApp) lastResultText() string {
	s := loadSettings()
	switch s.LastResult {
	case "success":
		return fmt.Sprintf(T("last_success"), s.LastResultAt)
	case "failed":
		if s.LastResultDetail != "" {
			return fmt.Sprintf(T("last_failed_detail"), s.LastResultAt, s.LastResultDetail)
		}
		return fmt.Sprintf(T("last_failed"), s.LastResultAt)
	}
	return T("last_none")
}

// checkDriverUpdate 检索官网最新驱动并与当前版本比较。
func (app *GUIApp) checkDriverUpdate() {
	if !app.updateChecking.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer app.updateChecking.Store(false)
		app.appendLog(T("info_check_update"))
		gpu := app.localGPU()
		if gpu == nil {
			app.appendLog(T("warn_need_detect"))
			return
		}
		products := app.products()
		if len(products) == 0 {
			p, err := FetchMetadataWithLog(app.appendLog)
			if err != nil {
				app.appendLog(fmt.Sprintf(T("err_meta_fail"), err))
				return
			}
			products = p
			app.setProducts(p)
		}
		matched, err := MatchGPU(gpu.Name, products)
		if err != nil {
			app.appendLog(fmt.Sprintf(T("err_match_fail"), err))
			return
		}
		d, err := QueryDriverWithLog(matched, app.appendLog)
		if err != nil {
			app.appendLog(fmt.Sprintf(T("err_query_fail"), err))
			return
		}
		current := gpu.DriverVersion
		if current != "" && current == d.Version {
			app.appendLog(fmt.Sprintf(T("info_latest_driver"), current))
			return
		}
		app.appendLog(fmt.Sprintf(T("info_new_driver"), d.Version, current))
	}()
}

// closeLogFile 关闭日志文件句柄。
func (app *GUIApp) closeLogFile() {
	app.logMu.Lock()
	defer app.logMu.Unlock()
	if app.logFile != nil {
		_ = app.logFile.Close()
		app.logFile = nil
	}
}

// exportLog 把当前日志导出到用户选择的文件。
func (app *GUIApp) exportLog() {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      app.win,
		Title:       T("btn_export_log"),
		DefaultPath: "nvidia-driver-tool.log",
		Filters:     []mygo.FileFilter{{Name: "Log (*.log)", Extensions: []string{"log"}}, {Name: "Text (*.txt)", Extensions: []string{"txt"}}},
	})
	if err != nil || path == "" {
		return
	}
	var b strings.Builder
	for _, l := range app.logLines {
		fmt.Fprintf(&b, "%s %s\r\n", l.at.Format("2006-01-02 15:04:05"), l.text)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0644); err != nil {
		app.appendLog(fmt.Sprintf(T("err_log_export"), err))
		return
	}
	app.appendLog(fmt.Sprintf(T("info_log_exported"), path))
}

// cancelDownload 中止正在进行的下载。
func (app *GUIApp) cancelDownload() {
	ctrl := app.downloadControl.Load()
	if ctrl == nil {
		return
	}
	ctrl.Abort()
	app.appendLog(T("info_download_cancelled"))
}

// retryLast 重新执行上一次操作。
func (app *GUIApp) retryLast() {
	if app.lastOp == nil || app.busy.Load() {
		return
	}
	app.startOperation(app.lastOp)
}

// dismissError 关闭错误提示。
func (app *GUIApp) dismissError() {
	app.postTask(func() {
		app.lastError = ""
		app.progressError = false
	})
	app.hasError.Store(false)
}

// filteredLogs 按搜索词与级别返回要显示的日志行。
func (app *GUIApp) filteredLogs() []logLine {
	query := strings.ToLower(app.logSearch)
	if query == "" && app.logLevel == 0 {
		return app.logLines
	}
	out := make([]logLine, 0, len(app.logLines))
	for _, l := range app.logLines {
		if app.logLevel == 1 && l.level == 0 {
			continue
		}
		if app.logLevel == 2 && l.level < 2 {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(l.text), query) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// confirm 展示是/否确认框，默认按钮为取消。
func (app *GUIApp) confirm(title, message string) bool {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        app.win,
		Type:          mygo.MessageWarning,
		Title:         title,
		Message:       message,
		Buttons:       []string{T("btn_confirm"), T("btn_cancel")},
		DefaultButton: 1,
		CancelButton:  1,
	})
	return err == nil && res.Button == 0
}

// promptRestart 询问是否立即重启使驱动生效。
func (app *GUIApp) promptRestart() {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        app.win,
		Type:          mygo.MessageQuestion,
		Title:         T("popup_restart_title"),
		Message:       T("popup_restart_body"),
		Buttons:       []string{T("btn_restart_now"), T("btn_later")},
		DefaultButton: 1,
		CancelButton:  1,
	})
	if err != nil || res.Button != 0 {
		return
	}
	if err := exec.Command("shutdown", "/r", "/t", "5").Start(); err != nil {
		app.appendLog(fmt.Sprintf(T("err_restart"), err))
		return
	}
	app.appendLog(T("info_restart_pending"))
}

// showAbout 打开关于对话框。
func (app *GUIApp) showAbout() {
	app.postTask(func() { app.aboutOpen = true })
}

// logDir 返回本地日志目录。
func logDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "NvidiaDriverTool", "logs")
}

// browseDownloadDir 选择下载目录并保存。
func (app *GUIApp) browseDownloadDir() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      app.win,
		Title:       T("lbl_download_dir"),
		DefaultPath: defaultDownloadDir(),
		Directory:   true,
	})
	if err != nil || len(paths) == 0 {
		return
	}
	probe := filepath.Join(paths[0], ".nvidiadrivertool-write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0600); err != nil {
		app.appendLog(fmt.Sprintf(T("err_dir_not_writable"), err))
		return
	}
	_ = os.Remove(probe)
	SaveDownloadDir(paths[0])
	app.postTask(func() { app.downloadDir = paths[0] })
	app.appendLog(fmt.Sprintf(T("info_dir_saved"), paths[0]))
}

// saveProxy 校验并保存代理设置；手动模式地址无效时保留设置不变。
// 非手动模式下输入框处于禁用状态，其文本未经校验，只保存模式，
// 已保存的手动地址原样保留，不被输入框里的残留文本覆写。
func (app *GUIApp) saveProxy() {
	manual := strings.TrimSpace(app.proxyInput)
	if app.proxyMode == "manual" {
		if _, err := parseProxyURL(manual); err != nil {
			app.appendLog(fmt.Sprintf(T("err_proxy_invalid"), manual))
			return
		}
	} else {
		manual = loadSettings().Proxy
	}
	SaveProxySettings(app.proxyMode, manual)
	app.proxyDirty = false
	switch app.proxyMode {
	case "manual":
		app.appendLog(fmt.Sprintf(T("info_proxy_saved"), manual))
	case "direct":
		app.appendLog(T("info_proxy_direct"))
	default:
		app.appendLog(T("info_proxy_system"))
	}
}

// copyLog 复制全部日志到剪贴板。
func (app *GUIApp) copyLog() {
	var b strings.Builder
	for _, l := range app.logLines {
		fmt.Fprintf(&b, "%s %s\r\n", l.at.Format("2006-01-02 15:04:05"), l.text)
	}
	mygo.Clipboard.WriteText(b.String())
	app.appendLog(fmt.Sprintf(T("info_log_copied"), len(app.logLines)))
}

// updateTaskbar 同步任务栏进度与状态。
func (app *GUIApp) updateTaskbar() {
	if app.win == nil {
		return
	}
	switch {
	case app.progressError:
		app.win.SetProgressBar(mygo.ProgressBar{State: mygo.ProgressError, Value: 1})
	case !app.busy.Load():
		app.win.SetProgressBar(mygo.ProgressBar{})
	case app.installPhase.Load():
		app.win.SetProgressBar(mygo.ProgressBar{State: mygo.ProgressIndeterminate})
	case app.downloadPaused.Load():
		app.win.SetProgressBar(mygo.ProgressBar{State: mygo.ProgressPaused, Value: app.progressValue})
	default:
		app.win.SetProgressBar(mygo.ProgressBar{Value: app.progressValue})
	}
	app.updateTrayTip()
}

// updateTrayTip 用托盘提示反映当前状态，窗口隐藏后也能看出在做什么。
func (app *GUIApp) updateTrayTip() {
	if app.tray == nil {
		return
	}
	switch {
	case app.progressError:
		app.tray.SetToolTip(T("tray_tip_error"))
	case !app.busy.Load():
		app.tray.SetToolTip(T("win_title"))
	case app.downloadPaused.Load():
		app.tray.SetToolTip(T("tray_tip_paused"))
	default:
		app.tray.SetToolTip(fmt.Sprintf(T("tray_tip_busy"), int(app.progressValue*100)))
	}
}

// openDownloadDir 打开下载目录。
func (app *GUIApp) openDownloadDir() {
	_ = mygo.Shell.OpenPath(defaultDownloadDir())
}
func (app *GUIApp) setTitle(suffix string) {
	app.postTask(func() {
		app.titleSuffix = suffix
		if app.win == nil {
			return
		}
		title := T("win_title")
		if suffix != "" {
			title = suffix + " — " + title
		}
		app.win.SetTitle(title)
	})
}

func (app *GUIApp) flashTaskbar() {
	app.postTask(func() {
		if app.win != nil {
			app.win.FlashFrame(true)
		}
	})
}

func (app *GUIApp) setErrorProgress() {
	if app.suppressProgress.Load() {
		return
	}
	app.hasError.Store(true)
	app.postTask(func() { app.progressError = true; app.updateTaskbar() })
}

func (app *GUIApp) resetProgressState() {
	app.hasError.Store(false)
	app.postTask(func() { app.progressError = false; app.updateTaskbar() })
}

func (app *GUIApp) stepStateOf(idx int) int {
	app.stepStateMu.Lock()
	defer app.stepStateMu.Unlock()
	if idx < 0 || idx >= len(app.stepStatus) {
		return stepPending
	}
	return app.stepStatus[idx]
}

func (app *GUIApp) stepColor(idx int) uint32 {
	switch app.stepStateOf(idx) {
	case stepActive:
		return colStepActive
	case stepDone:
		return colStepDone
	}
	return colStepPending
}

// applyStepState 在主线程内推进节点状态，前面的节点一并标记为完成。
func (app *GUIApp) applyStepState(idx, state int) {
	app.stepStateMu.Lock()
	defer app.stepStateMu.Unlock()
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
}

// applyStepBase 在主线程内写入节点基础文本。
func (app *GUIApp) applyStepBase(idx int, base string) {
	app.stepStateMu.Lock()
	app.stepBase[idx] = base
	app.stepStateMu.Unlock()
}

// stepPctOf 返回某阶段最近的百分比。
func (app *GUIApp) stepPctOf(idx int) int {
	app.stepStateMu.Lock()
	defer app.stepStateMu.Unlock()
	if idx < 0 || idx >= len(app.stepPct) {
		return 0
	}
	return app.stepPct[idx]
}

func (app *GUIApp) stepBaseOf(idx int) string {
	app.stepStateMu.Lock()
	defer app.stepStateMu.Unlock()
	return app.stepBase[idx]
}

// setStepProgress 把步骤名映射到进度条的分段，并更新节点文本与标题栏。
func (app *GUIApp) setStepProgress(step string, percent int, label string) {
	switch step {
	case "done":
		app.postTask(func() { app.applyStepState(3, stepDone) })
	default:
		if idx := stepIndex(step); idx >= 0 {
			state := stepActive
			if percent >= 100 {
				state = stepDone
			}
			app.postTask(func() { app.applyStepState(idx, state) })
		}
	}

	switch step {
	case "detect", "query", "download":
		app.setTitle(fmt.Sprintf("%d%%", percent))
	case "done":
		app.setTitle(T("title_done"))
	}

	app.postTask(func() {
		if idx := stepIndex(step); idx >= 0 {
			app.stepStateMu.Lock()
			app.stepPct[idx] = percent
			app.stepStateMu.Unlock()
			if label != "" {
				app.applyStepBase(idx, label)
			}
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
		app.progressValue = float64(pos) / 100
		app.updateTaskbar()
	})
}

func (app *GUIApp) markAllStepsDone() {
	app.postTask(func() {
		app.stepStateMu.Lock()
		for i := range app.stepStatus {
			app.stepStatus[i] = stepDone
			app.stepPct[i] = 100
		}
		app.stepStateMu.Unlock()
		app.progressValue = 1
	})
}

func (app *GUIApp) resetStepState() {
	app.postTask(func() {
		app.stepStateMu.Lock()
		for i := range app.stepStatus {
			app.stepStatus[i] = stepPending
			app.stepPct[i] = 0
		}
		for i, key := range []string{"node_detect", "node_query", "node_download", "node_install"} {
			app.stepBase[i] = T(key)
		}
		app.stepStateMu.Unlock()
	})
}

func (app *GUIApp) stepProgressFromDownload(pct int, pipeline bool, eta *etaTracker, speedMB, currMB, totMB float64) {
	app.dlSpeedKB.Store(int64(speedMB * 1024))
	if speedMB > 0.01 && totMB > currMB {
		app.dlRemainSec.Store(int64((totMB - currMB) / speedMB))
	}
	label := fmt.Sprintf(T("node_detail"), T("node_download"), pct)
	if note := etaLabel(eta.update(speedMB), currMB, totMB); note != "" {
		label += " · " + note
	}
	app.setStepProgress("download", pct, label)
}

func (app *GUIApp) showPauseButton(show bool, label string) {
	app.postTask(func() {
		app.pauseVisible = show
		app.pauseLabel = label
	})
}

func (app *GUIApp) togglePauseDownload() {
	ctrl := app.downloadControl.Load()
	if ctrl == nil {
		return
	}
	if app.downloadPaused.Load() {
		ctrl.Resume()
		app.downloadPaused.Store(false)
		app.updateTaskbar()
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
	app.postTask(func() { app.controlsEnabled = enabled })
}

func (app *GUIApp) startOperation(operation func()) {
	if !app.busy.CompareAndSwap(false, true) {
		return
	}
	app.lastOp = operation
	app.postTask(func() { app.lastError = "" })
	app.resetProgressState()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				app.handlePanic(r)
			}
		}()
		completed := false
		defer app.postTask(func() {
			app.busy.Store(false)
			app.updateTaskbar()
			app.setTitle("")
			app.flashTaskbar()
			if completed {
				at := time.Now().Format("2006-01-02 15:04")
				if app.hasError.Load() {
					SaveLastResult("failed", at, app.lastError)
				} else {
					SaveLastResult("success", at, "")
					app.resetProgressState()
					app.progressValue = 0
				}
			}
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

// products 返回缓存的官方产品元数据库；工作协程与主线程都会读写，必须加锁。
func (app *GUIApp) products() []ProductMeta {
	app.mu.Lock()
	defer app.mu.Unlock()
	return app.productsCache
}

// setProducts 覆盖产品元数据库缓存。
func (app *GUIApp) setProducts(p []ProductMeta) {
	app.mu.Lock()
	app.productsCache = p
	app.mu.Unlock()
}

// driver 返回当前检索到的驱动信息。
func (app *GUIApp) driver() *DriverInfo {
	app.mu.Lock()
	defer app.mu.Unlock()
	return app.driverInfo
}

// setDriver 覆盖当前驱动信息。
func (app *GUIApp) setDriver(d *DriverInfo) {
	app.mu.Lock()
	app.driverInfo = d
	app.mu.Unlock()
}

// matchedMetaOf 返回匹配到的产品元数据。
func (app *GUIApp) matchedMetaOf() *ProductMeta {
	app.mu.Lock()
	defer app.mu.Unlock()
	return app.matchedMeta
}

// setMatchedMeta 覆盖匹配到的产品元数据。
func (app *GUIApp) setMatchedMeta(m *ProductMeta) {
	app.mu.Lock()
	app.matchedMeta = m
	app.mu.Unlock()
}

func (app *GUIApp) clearDriverState() {
	app.setMatchedMeta(nil)
	app.setDriver(nil)
	app.downloadedFile = ""
	app.setStatus(stMatchModel, T("st_wait_query"))
	app.setStatus(stMatchVer, T("st_wait_query"))
	app.setStatus(stMatchSize, "")
	app.setProgress(0)
}

// ---------------------------------------------------------------------------
// 语言切换
// ---------------------------------------------------------------------------

func (app *GUIApp) printLogBanner() {
	app.appendLog(T("log_banner1"))
	app.appendLog(T("log_title"))
	app.appendLog(T("log_copyright"))
	app.appendLog(T("log_support"))
	app.appendLog(T("log_inst_log"))
	app.appendLog(T("log_banner1"))
}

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
	if m := app.matchedMetaOf(); m != nil {
		app.appendLog(fmt.Sprintf(T("info_match_ok"), m.ProductNameMeta))
	}
	if d := app.driver(); d != nil {
		app.appendLog(fmt.Sprintf(T("info_driver_ok"), d.Version, d.Name))
		app.appendLog(fmt.Sprintf(T("info_url"), d.DownloadURL))
	}
}

// relocalize 刷新状态字段里缓存的文案。view 中的静态标签每帧都调用 T()，
// 语言切换后自动重绘即可，不需要逐个控件设置。
func (app *GUIApp) relocalize() {
	app.postTask(func() {
		if app.win != nil {
			title := T("win_title")
			if app.titleSuffix != "" {
				title = app.titleSuffix + " — " + title
			}
			app.win.SetTitle(title)
		}
		if app.detectedGPU == nil {
			app.gpuName = T("st_detecting")
			app.gpuDriver = T("st_wait_detect")
			app.gpuStatus = fmt.Sprintf(T("st_baseline"), BaselineVersion)
		} else if app.detectedGPU.NeedsUpgrade {
			app.gpuStatus = fmt.Sprintf(T("st_ver_low"), BaselineVersion)
		} else {
			app.gpuStatus = fmt.Sprintf(T("st_ver_ok"), BaselineVersion)
		}
		if app.matchedMetaOf() == nil {
			app.matchModel = T("st_wait_query")
			app.matchVer = T("st_wait_query")
			app.matchSize = ""
		} else if app.driver() == nil {
			app.matchVer = T("st_wait_query")
			app.matchSize = ""
		}
		if app.tdrRestoreReady {
			app.tdrState = T("tdr_restore_ready")
		} else {
			app.tdrState = T("tdr_restore_none")
		}
		if app.downloadPaused.Load() {
			app.pauseLabel = T("btn_resume")
		} else {
			app.pauseLabel = T("btn_pause")
		}
		app.stepStateMu.Lock()
		for i, key := range []string{"node_detect", "node_query", "node_download", "node_install"} {
			app.stepBase[i] = T(key)
		}
		app.stepStateMu.Unlock()
	})
}

// switchLanguage 切换界面语言，刷新界面文案与日志。
func (app *GUIApp) switchLanguage(tag Lang) {
	if app.busy.Load() {
		return
	}
	want := int32(0)
	if tag == LangEN {
		want = 1
	}
	if currentLang.Load() == want {
		return
	}
	SetLang(tag)
	SaveLangPref(tag)
	if tag == LangEN {
		mygo.App.SetLocale("en")
	} else {
		mygo.App.SetLocale("zh-Hans")
	}
	app.lastError = ""
	app.relocalize()
	app.clearLog()
	app.printLogBanner()
	app.printCurrentStatus()
	if app.tray != nil {
		app.tray.SetToolTip(T("win_title"))
		app.tray.SetMenu(app.buildTrayMenu())
	}
}

// ---------------------------------------------------------------------------
// 业务编排
// ---------------------------------------------------------------------------

func (app *GUIApp) handleDetect() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.detectInternal(false)
}

func (app *GUIApp) handleDetectQuiet() {
	app.detectInternal(false)
}

func (app *GUIApp) detectInternal(pipeline bool) bool {
	app.progress("detect", 0, T("node_detect"), pipeline)
	app.progress("detect", 30, T("node_detect"), pipeline)
	app.mu.Lock()
	app.detectedGPU = nil
	app.mu.Unlock()
	app.clearDriverState()
	app.setStatus(stGpuDriver, T("st_wait_detect"))
	app.setStatus(stGpuStatus, fmt.Sprintf(T("st_baseline"), BaselineVersion))
	app.appendLog(T("log_step_detect"))
	info, err := DetectLocalGPU()
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_detect_fail"), err))
		app.setStatus(stGpuName, T("err_no_gpu"))
		app.setErrorProgress()
		return false
	}
	app.progress("detect", 70, T("node_detect"), pipeline)

	app.mu.Lock()
	app.detectedGPU = info
	app.mu.Unlock()
	app.postTask(func() { app.gpuDetected = true; app.gpuNeedsUpgrade = info.NeedsUpgrade })
	app.setStatus(stGpuName, fmt.Sprintf("%s (%s)", info.Name, info.Source))

	verText := info.DriverVersion
	if verText == "" {
		verText = "N/A"
	}
	app.setStatus(stGpuDriver, verText)

	if info.NeedsUpgrade {
		app.setStatus(stGpuStatus, fmt.Sprintf(T("st_ver_low"), BaselineVersion))
		app.appendLog(fmt.Sprintf(T("warn_low_ver"), verText, BaselineVersion))
	} else {
		app.setStatus(stGpuStatus, fmt.Sprintf(T("st_ver_ok"), BaselineVersion))
		app.appendLog(fmt.Sprintf(T("info_ver_ok"), verText))
	}
	app.progress("detect", 100, T("node_detect"), pipeline)
	return true
}

func (app *GUIApp) handleQuery() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.queryInternal(false)
}

func (app *GUIApp) queryInternal(pipeline bool) bool {
	app.clearDriverState()
	if app.detectedGPU == nil {
		app.appendLog(T("warn_need_detect"))
		app.setErrorProgress()
		return false
	}

	app.appendLog(T("log_step_query"))
	app.progress("query", 0, T("node_query"), pipeline)
	app.progress("query", 10, T("node_query"), pipeline)
	products := app.products()
	if len(products) == 0 {
		p, err := FetchMetadataWithLog(app.appendLog)
		if err != nil {
			app.appendLog(fmt.Sprintf(T("err_meta_fail"), err))
			app.setErrorProgress()
			return false
		}
		products = p
		app.setProducts(products)
	}
	app.appendLog(fmt.Sprintf(T("info_meta_ok"), len(products)))
	app.progress("query", 30, T("node_query"), pipeline)

	matched, err := MatchGPU(app.detectedGPU.Name, products)
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_match_fail"), err))
		app.setErrorProgress()
		return false
	}
	app.setMatchedMeta(matched)
	app.setStatus(stMatchModel, matched.ProductNameMeta)
	app.appendLog(fmt.Sprintf(T("info_match_ok"), matched.ProductNameMeta))

	app.appendLog(T("info_querying"))
	app.progress("query", 60, T("node_query"), pipeline)
	driver, err := QueryDriverWithLog(matched, app.appendLog)
	if err != nil {
		app.appendLog(fmt.Sprintf(T("err_query_fail"), err))
		app.setErrorProgress()
		return false
	}
	app.setDriver(driver)

	proTag := driver.Name
	app.setStatus(stMatchVer, fmt.Sprintf("v%s (%s)", driver.Version, proTag))
	app.setStatus(stMatchSize, fmt.Sprintf("%s | %s", driver.FileSize, driver.ReleaseDate))

	app.appendLog(fmt.Sprintf(T("info_driver_ok"), driver.Version, proTag))
	app.appendLog(fmt.Sprintf(T("info_url"), driver.DownloadURL))
	app.progress("query", 100, T("node_query"), pipeline)
	return true
}

func (app *GUIApp) handleDownload() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.downloadInternal(false)
}

func (app *GUIApp) downloadInternal(pipeline bool) bool {
	app.downloadedFile = ""
	driver := app.driver()
	if driver == nil {
		app.appendLog(T("warn_need_query"))
		return false
	}

	app.warnBusyProcesses()

	downloadDir := defaultDownloadDir()
	_ = os.MkdirAll(downloadDir, 0755)
	if free, err := freeSpaceBytes(downloadDir); err == nil {
		needed := parseFileSize(driver.FileSize)
		if needed > 0 && free < uint64(needed)+(256<<20) {
			app.appendLog(fmt.Sprintf(T("err_disk_space"), free>>20, needed>>20))
			app.setErrorProgress()
			return false
		}
	}

	app.appendLog(fmt.Sprintf(T("log_step_down"), driver.FileSize))
	app.appendLog(fmt.Sprintf(T("info_save_dir"), downloadDir))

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
	savedPath, err := DownloadDriverWithControl(driver.DownloadURL, downloadDir, func(pct int, speedMB, currMB, totMB float64) {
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
	app.appendLog(fmt.Sprintf(T("info_open_folder"), downloadDir))
	return true
}

func (app *GUIApp) handleInstall() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	app.installInternal(false, false)
}

func (app *GUIApp) installInternal(silent, pipeline bool) bool {
	installerPath := app.downloadedFile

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

	isClean := app.cleanInstall.Load()
	isTdr := app.tdrEnabled.Load()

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

	if err := VerifyDriverSignature(installerPath); err != nil {
		app.appendLog(fmt.Sprintf(T("err_inst_fail"), err))
		app.setErrorProgress()
		return false
	}

	beforeVersion := app.currentDriverVersion()

	if isTdr {
		app.applyStability()
	}

	if !isElevated() {
		app.appendLog(T("info_uac_needed"))
	}

	app.appendLog(fmt.Sprintf(T("log_step_inst"), isClean))
	app.installPhase.Store(true)
	defer app.installPhase.Store(false)
	app.progress("install", 0, T("node_install"), pipeline)
	onWait := func(elapsed time.Duration) {
		if silent {
			app.appendLog(fmt.Sprintf(T("info_inst_waiting"), formatElapsed(elapsed)))
		}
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

func (app *GUIApp) progress(step string, percent int, label string, pipeline bool) {
	if app.suppressProgress.Load() {
		return
	}
	app.setStepProgress(step, percent, label)
}

func (app *GUIApp) reportInstallResult(result InstallResult, beforeVersion string, pipeline bool) bool {
	after, _ := DetectLocalGPU()
	afterVersion := ""
	if after != nil {
		afterVersion = after.DriverVersion
	}

	switch classifyInstallOutcome(result.ExitCode, result.RebootNeeded, beforeVersion, afterVersion) {
	case installOutcomeFailed:
		app.appendLog(fmt.Sprintf(T("err_inst_exit"), result.ExitCode))
		app.progress("install", 0, T("node_install"), pipeline)
		app.setErrorProgress()
		return false
	case installOutcomeVerified:
		app.appendLog(fmt.Sprintf(T("info_inst_verified"), afterVersion))
		app.mu.Lock()
		app.detectedGPU = after
		app.mu.Unlock()
		app.setStatus(stGpuDriver, afterVersion)
		app.markAllStepsDone()
		app.promptRestart()
		return true
	case installOutcomeNoChange:
		app.appendLog(fmt.Sprintf(T("info_inst_nochange"), afterVersion))
		app.setStatus(stGpuDriver, afterVersion)
		app.markAllStepsDone()
		return true
	case installOutcomeReboot:
		app.appendLog(T("info_inst_reboot"))
		app.markAllStepsDone()
		app.promptRestart()
		return true
	default:
		app.appendLog(T("info_inst_ok"))
		app.markAllStepsDone()
		return true
	}
}

func (app *GUIApp) currentDriverVersion() string {
	if g := app.localGPU(); g != nil {
		return g.DriverVersion
	}
	return ""
}

func (app *GUIApp) pickDriverFile() string {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      app.win,
		Title:       T("dlg_pick_driver"),
		DefaultPath: defaultDownloadDir(),
		Filters: []mygo.FileFilter{
			{Name: "NVIDIA Driver (*.exe)", Extensions: []string{"exe"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func (app *GUIApp) handleStability() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	if !app.confirm(T("popup_tdr_apply_title"), T("popup_tdr_apply_body")) {
		app.appendLog(T("info_stability_cancelled"))
		return
	}
	app.applyStability()
}

func (app *GUIApp) handleRestoreTDR() {
	app.setControlsEnabled(false)
	defer app.setControlsEnabled(true)
	if !app.confirm(T("popup_tdr_restore_title"), T("popup_tdr_restore_body")) {
		return
	}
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

func (app *GUIApp) refreshTDRRestoreState() {
	ready := false
	if _, err := LoadTDRBackup(); err == nil {
		ready = true
	}
	app.postTask(func() {
		app.tdrRestoreReady = ready
		if ready {
			app.tdrState = T("tdr_restore_ready")
		} else {
			app.tdrState = T("tdr_restore_none")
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

func applyStabilityWithElevation() ([]string, error) {
	if isElevated() {
		return ApplyStabilityTweaks()
	}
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
	if !app.confirmAutoDeploy() {
		app.appendLog(T("info_auto_cancelled"))
		app.resetStepState()
		return
	}
	if !app.downloadInternal(true) {
		app.resetStepState()
		return
	}
	if !app.installInternal(true, true) {
		app.resetStepState()
	}
}

// confirmAutoDeploy 用系统对话框展示 preflight 摘要，默认按钮是取消。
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
	if app.cleanInstall.Load() {
		cleanState = T("txt_yes")
	}
	message := fmt.Sprintf(T("popup_preflight_body"), current, target, cleanState)
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        app.win,
		Type:          mygo.MessageWarning,
		Title:         T("popup_preflight_title"),
		Message:       message,
		Buttons:       []string{T("btn_confirm"), T("btn_cancel")},
		DefaultButton: 1,
		CancelButton:  1,
	})
	return err == nil && res.Button == 0
}

func (app *GUIApp) confirmBusyProcesses() bool {
	procs := DetectGPUBusyProcesses()
	if len(procs) == 0 {
		return true
	}
	app.appendLog(fmt.Sprintf(T("warn_busy_procs"), strings.Join(procs, ", ")))
	message := fmt.Sprintf(T("popup_busy_body"), strings.Join(procs, "\r\n"))
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        app.win,
		Type:          mygo.MessageWarning,
		Title:         T("popup_busy_title"),
		Message:       message,
		Buttons:       []string{T("btn_confirm"), T("btn_cancel")},
		DefaultButton: 1,
		CancelButton:  1,
	})
	return err == nil && res.Button == 0
}

func (app *GUIApp) warnBusyProcesses() {
	procs := DetectGPUBusyProcesses()
	if len(procs) == 0 {
		return
	}
	app.appendLog(fmt.Sprintf(T("warn_busy_procs"), strings.Join(procs, ", ")))
	app.appendLog(T("warn_busy_tip"))
}

func (app *GUIApp) matchedModelName() string {
	if m := app.matchedMetaOf(); m != nil {
		return m.ProductNameMeta
	}
	return ""
}

func (app *GUIApp) matchedDriverVer() string {
	if d := app.driver(); d != nil {
		return d.Version
	}
	return ""
}

func (app *GUIApp) promptManualDownload() {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        app.win,
		Type:          mygo.MessageQuestion,
		Title:         T("popup_manual_title"),
		Message:       T("popup_manual_body"),
		Buttons:       []string{T("btn_confirm"), T("btn_cancel")},
		DefaultButton: 1,
		CancelButton:  1,
	})
	if err == nil && res.Button == 0 {
		_ = mygo.Shell.OpenExternal(nvidiaManualPage)
	}
}

// ---------------------------------------------------------------------------
// 界面
// ---------------------------------------------------------------------------

// infoRow 画一行「标签: 值」，值可选中复制。
// infoField 渲染一行「标签 + 值」，用 Field 建立标签与控制的可访问关联。
func (app *GUIApp) infoField(c *ui.Context, label, value string, color ui.Color) {
	ui.Field(c, label, func() {
		ui.Text(c, value).TextColor(color).FontSize(13).SingleLine().Tooltip(value).Selectable()
	})
}

// stepSegmentProgress 计算每个 25% 阶段相对填充比例（0.0 到 1.0）。
func stepSegmentProgress(overall float64, stepIdx int) float64 {
	stepStart := float64(stepIdx) * 0.25
	if overall <= stepStart {
		return 0
	}
	if overall >= stepStart+0.25 {
		return 1
	}
	return (overall - stepStart) / 0.25
}

// segmentFill 返回某一段的填充比例：已完成阶段为满，未开始阶段为空，进行中阶段按整体进度换算。
// 安装阶段没有真实进度，返回负值让进度条显示不定长动画。
func (app *GUIApp) segmentFill(idx int) float64 {
	switch app.stepStateOf(idx) {
	case stepDone:
		return 1
	case stepActive:
		if idx == 3 && app.installPhase.Load() {
			return -1
		}
		return stepSegmentProgress(app.progressValue, idx)
	}
	return 0
}

// view 是 mygo 的声明式界面：每帧从状态构建控件，静态标签每次都调用 T()，
// 所以语言切换后无需逐个控件刷新。
func (app *GUIApp) view(c *ui.Context) {
	t := c.Theme()
	c.OnShortcut(ui.Cmd, ui.KeyL, func() { app.clearLog() })
	c.OnShortcut(ui.Cmd, ui.KeyF, func() {
		app.postTask(func() { app.focusSearch = true })
	})
	c.OnShortcut(ui.Cmd, ui.KeyEnter, func() {
		if !app.busy.Load() {
			app.startOperation(app.handleAuto)
		}
	})
	if !app.settingsOpen && (app.proxyDirty || app.speedLimitDirty) && !app.settingsAsk {
		app.settingsAsk = true
		go func() {
			res, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:        app.win,
				Type:          mygo.MessageWarning,
				Title:         T("popup_settings_dirty_title"),
				Message:       T("popup_settings_dirty_body"),
				Buttons:       []string{T("btn_discard"), T("btn_back")},
				DefaultButton: 1,
				CancelButton:  1,
			})
			app.postTask(func() {
				app.settingsAsk = false
				if err == nil && res.Button == 0 {
					app.restoreSettingsInputs()
					app.proxyDirty, app.speedLimitDirty = false, false
					return
				}
				app.settingsOpen = true
			})
		}()
	}
	ui.Column(c).Fill().Padding(16).Gap(10).Children(func() {
		verdict := t.TextMuted
		if app.gpuDetected {
			if app.gpuNeedsUpgrade {
				verdict = t.Danger
			} else {
				verdict = t.Success
			}
		}
		ui.Fieldset(c, T("group_local"), func() {
			ui.Form(c, func() {
				app.infoField(c, T("lbl_gpu_model"), app.gpuName, t.Text)
				app.infoField(c, T("lbl_gpu_driver"), app.gpuDriver, t.Text)
				app.infoField(c, T("lbl_gpu_baseline"), app.gpuStatus, verdict)
			})
		}).Shrink(0).Background(t.Surface).Border(1, t.Border).Radius(8).Padding(10)

		ui.Fieldset(c, T("group_match"), func() {
			ui.Form(c, func() {
				app.infoField(c, T("lbl_match_model"), app.matchModel, t.Text)
				app.infoField(c, T("lbl_match_ver"), app.matchVer, t.Accent)
				app.infoField(c, T("lbl_match_size"), app.matchSize, t.Text)
			})
		}).Shrink(0).Background(t.Surface).Border(1, t.Border).Radius(8).Padding(10)

		ui.Fieldset(c, T("group_options"), func() {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				clean := app.cleanInstall.Load()
				ui.Checkbox(c, &clean, T("chk_clean")).OnChange(func() { app.cleanInstall.Store(clean) })
				tdr := app.tdrEnabled.Load()
				ui.Checkbox(c, &tdr, T("chk_tdr")).OnChange(func() { app.tdrEnabled.Store(tdr) })
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, T("btn_stab")).Disabled(!app.controlsEnabled || app.busy.Load()).Clicked() {
					app.startOperation(app.handleStability)
				}
				if ui.Button(c, T("btn_tdr_restore")).
					Disabled(!app.tdrRestoreReady || app.busy.Load()).Clicked() {
					app.startOperation(app.handleRestoreTDR)
				}
				ui.Text(c, app.tdrState).Grow(1).TextColor(t.TextMuted).FontSize(12).SingleLine()
			})
		}).Shrink(0).Background(t.Surface).Border(1, t.Border).Radius(8).Padding(10).Gap(6)

		if app.lastError != "" {
			ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, app.lastError).Grow(1).FontSize(12).TextColor(t.Danger).
					SingleLine().Tooltip(app.lastError)
				if ui.Button(c, T("btn_retry")).Clicked() {
					app.retryLast()
				}
				if ui.Button(c, T("btn_dismiss")).Clicked() {
					app.dismissError()
				}
			})
		}

		app.mu.Lock()
		hasGPU := app.detectedGPU != nil
		hasDriver := app.driverInfo != nil
		app.mu.Unlock()
		ui.Row(c).Shrink(0).Gap(8).Children(func() {
			ops := []func(){app.handleDetect, app.handleQuery, app.handleDownload, app.handleInstall}
			blockedBy := []bool{false, !hasGPU, !hasDriver, false}
			tips := []string{"", T("prereq_need_detect"), T("prereq_need_query"), ""}
			keys := []string{"btn_step_detect", "btn_step_query", "btn_step_download", "btn_step_install"}
			for i := 0; i < 4; i++ {
				idx := i
				state := app.stepStateOf(idx)
				label := stepGlyph(state) + T(keys[idx])
				if state == stepActive {
					if pct := app.stepPctOf(idx); pct > 0 {
						label += fmt.Sprintf(" %d%%", pct)
					}
				}
				col := uiColor(app.stepColor(idx), t)
				blocked := blockedBy[idx]
				tip := tips[idx]
				if tip == "" {
					tip = app.stepBaseOf(idx)
				}
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					if ui.Button(c, label).Grow(1).Shrink(0).TextColor(col).
						Tooltip(tip).
						Disabled(!app.controlsEnabled || app.busy.Load() || blocked).Clicked() {
						app.startOperation(ops[idx])
					}
					ui.Progress(c, app.segmentFill(idx)).Height(8).Shrink(0).Label(T(keys[idx]))
				})
			}
		})

		ui.Row(c).Shrink(0).Gap(8).Children(func() {
			if ui.PrimaryButton(c, T("btn_auto")).Grow(1).Shrink(0).
				Disabled(!app.controlsEnabled || app.busy.Load()).Clicked() {
				app.startOperation(app.handleAuto)
			}
			if app.downloadControl.Load() != nil {
				if ui.Button(c, T("btn_cancel_op")).Clicked() {
					app.cancelDownload()
				}
			} else if app.installPhase.Load() {
				ui.Button(c, T("btn_cancel_op")).Disabled(true).Tooltip(T("cancel_install_hint"))
			}
			if app.pauseVisible {
				if ui.Button(c, app.pauseLabel).Clicked() {
					app.togglePauseDownload()
				}
			}
		})

		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			sf := ui.SearchField(c, &app.logSearch).Grow(1).Placeholder(T("log_search_placeholder"))
			if app.focusSearch {
				sf.Focus()
				app.focusSearch = false
			}
			lvlOptions := []string{T("log_level_all"), T("log_level_warn"), T("log_level_error")}
			lvl := lvlOptions[app.logLevel]
			ui.Select(c, &lvl, lvlOptions).Width(140).Label(T("log_level_label")).OnChange(func() {
				for i, opt := range lvlOptions {
					if opt == lvl {
						app.logLevel = i
						break
					}
				}
			})
			if ui.Button(c, T("btn_open_dir")).Clicked() {
				app.openDownloadDir()
			}
			if ui.Button(c, T("btn_copy_log")).Clicked() {
				app.copyLog()
			}
			if ui.Button(c, T("btn_clear_log")).Clicked() {
				app.clearLog()
			}
			if ui.Button(c, T("btn_export_log")).Clicked() {
				go app.exportLog()
			}
		})

		visible := app.filteredLogs()
		ui.List(c, &app.logList, len(visible), func(i int) {
			line := visible[i]
			row := ui.Text(c, line.at.Format("15:04:05")+"  "+line.text).
				TextColor(uiColor(line.token, t)).FontSize(12).Font("monospace").Selectable()
			row.ContextMenu(func(m *ui.Menu) {
				if m.Item(T("menu_copy_line")).Chosen() {
					app.copyLogLine(line)
				}
				if m.Item(T("menu_copy_all")).Chosen() {
					app.copyLog()
				}
			})
		}).Grow(1).Shrink(0).MinHeight(150).Background(t.Background).
			Border(1, t.Border).Radius(6).Padding(8).KeepScrollbars(true)

		ui.Modal(c, &app.settingsOpen, func() {
			ui.Column(c).Width(560).Gap(10).Padding(16).Children(func() {
				ui.Text(c, T("settings_title")).FontSize(15).Bold()
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, T("lbl_download_dir")).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, app.downloadDir).Grow(1).FontSize(12).SingleLine().Tooltip(app.downloadDir)
					if ui.Button(c, T("btn_browse")).Clicked() {
						go app.browseDownloadDir()
					}
					if ui.Button(c, T("btn_open_dir")).Clicked() {
						app.openDownloadDir()
					}
				})
				proxyModes := []string{"system", "direct", "manual"}
				modeOptions := []string{T("proxy_system"), T("proxy_direct"), T("proxy_manual")}
				modeIdx := 0
				for i, m := range proxyModes {
					if m == app.proxyMode {
						modeIdx = i
					}
				}
				modeLabel := modeOptions[modeIdx]
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, T("proxy_mode_label")).FontSize(12).TextColor(t.TextMuted)
					ui.Select(c, &modeLabel, modeOptions).Width(180).Label(T("proxy_mode_label")).OnChange(func() {
						for i, opt := range modeOptions {
							if opt == modeLabel {
								app.proxyMode = proxyModes[i]
								app.proxyDirty = true
							}
						}
					})
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, T("lbl_proxy")).FontSize(12).TextColor(t.TextMuted)
					input := ui.TextInput(c, &app.proxyInput).Grow(1).Placeholder(T("proxy_placeholder")).OnChange(func() { app.proxyDirty = true })
					if app.proxyMode != "manual" {
						input.Disabled(true)
					}
					if ui.Button(c, T("btn_save")).Clicked() {
						app.saveProxy()
					}
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					closeToTray := app.closeToTray
					ui.Checkbox(c, &closeToTray, T("chk_close_to_tray")).OnChange(func() {
						app.closeToTray = closeToTray
						SaveCloseToTray(closeToTray)
					})
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, T("lbl_speed_limit")).FontSize(12).TextColor(t.TextMuted)
					ui.TextInput(c, &app.speedLimitInput).Width(140).Placeholder(T("speed_limit_placeholder")).OnChange(func() { app.speedLimitDirty = true })
					if ui.Button(c, T("btn_save")).Clicked() {
						app.saveSpeedLimit()
					}
				})
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, T("btn_test_proxy")).Clicked() {
						app.testProxy()
					}
					if ui.Button(c, T("btn_reset_settings")).Clicked() {
						app.resetSettings()
					}
					ui.Spacer(c)
					if ui.Button(c, T("btn_close")).Clicked() {
						app.closeSettings()
					}
				})
			})
		})
		ui.Modal(c, &app.aboutOpen, func() {
			ui.Column(c).Width(620).Gap(10).Padding(18).Children(func() {
				ui.Text(c, T("win_title")).FontSize(17).Bold()
				ui.Text(c, fmt.Sprintf(T("about_version"), appVersion, BaselineVersion)).
					FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, T("about_copyright")).FontSize(12).TextColor(t.TextMuted)
				ui.Divider(c)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, T("lbl_download_dir")).Width(120).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, app.downloadDir).Grow(1).FontSize(12).SingleLine().Tooltip(app.downloadDir).Selectable()
					if ui.Button(c, T("btn_open_dir")).Clicked() {
						app.openDownloadDir()
					}
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, T("lbl_log_dir")).Width(120).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, logDir()).Grow(1).FontSize(12).SingleLine().Tooltip(logDir()).Selectable()
					if ui.Button(c, T("btn_open_log_dir")).Clicked() {
						_ = mygo.Shell.OpenPath(logDir())
					}
				})
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, T("about_components_label")).Width(120).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, T("about_components")).Grow(1).FontSize(12)
				})
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, T("about_shortcuts_label")).Width(120).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, T("about_shortcuts")).Grow(1).FontSize(12)
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, T("about_driver_page_label")).Width(120).FontSize(12).TextColor(t.TextMuted)
					ui.Link(c, "nvidia.cn/Download/index.aspx", "https://www.nvidia.cn/Download/index.aspx")
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, T("lbl_installer_log")).Width(120).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, installerLogDir).Grow(1).FontSize(12).SingleLine().Tooltip(installerLogDir).Selectable()
					if ui.Button(c, T("btn_open_installer_log")).Clicked() {
						_ = mygo.Shell.OpenPath(installerLogDir)
					}
				})
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, T("lbl_last_result")).Width(120).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, app.lastResultText()).Grow(1).FontSize(12)
				})
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, T("btn_check_update")).Disabled(app.updateChecking.Load()).Clicked() {
						app.checkDriverUpdate()
					}
					if ui.Button(c, T("btn_check_app_update")).Clicked() {
						updater.CheckForUpdates()
					}
					ui.Spacer(c)
					if ui.Button(c, T("btn_close")).Clicked() {
						app.aboutOpen = false
					}
				})
			})
		})
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Children(func() {
			privilege := T("privilege_user")
			if app.elevated {
				privilege = T("privilege_admin")
			}
			state := T("state_ready")
			if app.hasError.Load() {
				state = T("state_error")
			} else if app.busy.Load() {
				state = T("state_running")
			}
			ui.Text(c, fmt.Sprintf(T("footer_status"), appVersion, privilege, state)).FontSize(12).TextColor(t.TextMuted)
			if app.downloadControl.Load() != nil {
				if app.downloadPaused.Load() {
					ui.Text(c, T("state_paused")).FontSize(12).TextColor(t.Warning)
				} else {
					speed := float64(app.dlSpeedKB.Load()) / 1024
					remain := time.Duration(app.dlRemainSec.Load()) * time.Second
					ui.Text(c, fmt.Sprintf(T("footer_download"), fmt.Sprintf("%.1f MB/s", speed), formatDuration(remain))).
						FontSize(12).TextColor(t.TextMuted)
				}
			}
			ui.Spacer(c)
			if ui.Button(c, T("btn_settings")).Clicked() {
				app.settingsOpen = true
			}
			if ui.Button(c, T("btn_about")).Clicked() {
				go app.showAbout()
			}
			ui.Text(c, T("lbl_lang")).FontSize(12).TextColor(t.TextMuted)
			lang := "中文"
			if currentLang.Load() == 1 {
				lang = "English"
			}
			ui.Select(c, &lang, []string{"中文", "English"}).Width(160).Label(T("lbl_lang")).OnChange(func() {
				if lang == "中文" {
					app.switchLanguage(LangZH)
					return
				}
				app.switchLanguage(LangEN)
			})
		})
	})
}

// ---------------------------------------------------------------------------
// 启动
// ---------------------------------------------------------------------------

// StartGUI 创建 mygo 窗口并运行原生事件循环。
func StartGUI() {
	runtime.LockOSThread()
	if !ensureSingleInstance() {
		return
	}

	mygo.App.SetLanguages("zh-Hans", "en")
	if currentLang.Load() == 1 {
		mygo.App.SetLocale("en")
	} else {
		mygo.App.SetLocale("zh-Hans")
	}
	app := &GUIApp{
		controlsEnabled: true,
		cleanInstall:    atomic.Bool{},
		tdrEnabled:      atomic.Bool{},
		dpi:             96,
	}
	app.logList.FollowEnd = true
	app.elevated = isElevated()
	app.downloadDir = defaultDownloadDir()
	settings := loadSettings()
	app.proxyMode = proxyModeOf(settings)
	app.proxyInput = settings.Proxy
	if settings.SpeedLimitKB > 0 {
		app.speedLimitInput = strconv.Itoa(settings.SpeedLimitKB)
	}
	downloadSpeedLimitKB.Store(int64(settings.SpeedLimitKB))
	app.closeToTray = settings.CloseToTray
	app.gpuName = T("st_detecting")
	app.gpuDriver = T("st_wait_detect")
	app.gpuStatus = fmt.Sprintf(T("st_baseline"), BaselineVersion)
	app.matchModel = T("st_wait_query")
	app.matchVer = T("st_wait_query")
	app.tdrState = T("tdr_restore_none")
	app.pauseLabel = T("btn_pause")
	app.stepStateMu.Lock()
	for i, key := range []string{"node_detect", "node_query", "node_download", "node_install"} {
		app.stepBase[i] = T(key)
	}
	app.stepStateMu.Unlock()
	globalApp = app

	app.openLogFile()
	app.printLogBanner()

	mygo.Use(native.Plugin)
	mygo.App.SetName("NVIDIA Driver Tool")
	mygo.App.WhenReady(func() {
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     T("win_title"),
			Width:     980,
			Height:    880,
			MinWidth:  780,
			MinHeight: 780,
			StateKey:  "main",
			Content:   ui.View(app.view),
		})

		app.setupTray()

		app.win.OnClose(func(e *mygo.CloseEvent) {
			// isClosable() 为 true 表示无需确认、也不需要托盘，直接交给 mygo 关闭；
			// 其余情况（下载/安装中、开启关闭到托盘）必须先阻止默认关闭。
			if app.isClosable() {
				return
			}
			e.PreventDefault()
			go app.confirmThenClose()
		})
		app.startOperation(func() {
			app.suppressProgress.Store(true)
			defer app.suppressProgress.Store(false)
			app.handleDetectQuiet()
			app.refreshTDRRestoreState()
		})
	})

	defer func() {
		if r := recover(); r != nil {
			app.handlePanic(r)
		}
	}()
	err := mygo.App.Run()
	if app.tray != nil {
		app.tray.Destroy()
	}
	app.closeLogFile()
	if err != nil {
		fmt.Println("GUI stopped:", err)
		os.Exit(1)
	}
}
