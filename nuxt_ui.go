package main

import (
	"sync"

	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	confirmCancel = iota
	confirmPrimary
	confirmSecondary
)

type confirmationRequest struct {
	title          string
	message        string
	primaryLabel   string
	cancelLabel    string
	secondaryLabel string
	danger         bool
	response       chan int
}

type nuxtUIState struct {
	config          nui.AppConfig
	mainTab         string
	logLevelValue   string
	languageValue   string
	cleanInstall    bool
	tdrEnabled      bool
	logLevelSelect  nui.SelectState[string]
	proxyModeSelect nui.SelectState[string]
	languageSelect  nui.SelectState[string]
	settingsTrigger ui.Handle
	aboutTrigger    ui.Handle
	confirmOpen     bool
	confirm         *confirmationRequest
	confirmMu       sync.Mutex
}

func newNuxtUIConfig() nui.AppConfig {
	palettes := nui.DefaultPalettes()
	primary, ok := nui.PaletteByName("blue")
	if !ok {
		panic("nui: 缺少 blue 配色")
	}
	neutral, ok := nui.PaletteByName("slate")
	if !ok {
		panic("nui: 缺少 slate 配色")
	}
	palettes.Primary = primary
	palettes.Neutral = neutral
	config := nui.AppConfig{
		Mode:  nui.SystemMode,
		Light: nui.NewTheme(false, palettes),
		Dark:  nui.NewTheme(true, palettes),
	}
	config.Light.Radius, config.Dark.Radius = 8, 8
	config.Light.Density, config.Dark.Density = 0.92, 0.92
	return config
}

func nuiSupportedLocales() []string {
	return nui.SupportedLocales()
}

func (app *GUIApp) initNuxtUI() {
	app.nui.config = newNuxtUIConfig()
	app.nui.cleanInstall = app.cleanInstall.Load()
	app.nui.tdrEnabled = app.tdrEnabled.Load()
	app.nui.mainTab = "deploy"
	app.nui.logLevelValue = "all"
	app.nui.languageValue = string(LangZH)
	if currentLang.Load() == 1 {
		app.nui.languageValue = string(LangEN)
	}
	app.refreshNuxtOptions()
}

func (app *GUIApp) refreshNuxtOptions() {
	app.nui.logLevelSelect.SetOptions([]nui.Option[string]{
		{Value: "all", Label: T("log_level_all")},
		{Value: "warn", Label: T("log_level_warn")},
		{Value: "error", Label: T("log_level_error")},
	})
	app.nui.proxyModeSelect.SetOptions([]nui.Option[string]{
		{Value: "system", Label: T("proxy_system")},
		{Value: "direct", Label: T("proxy_direct")},
		{Value: "manual", Label: T("proxy_manual")},
	})
	app.nui.languageSelect.SetOptions([]nui.Option[string]{
		{Value: string(LangZH), Label: "中文"},
		{Value: string(LangEN), Label: "English"},
	})
	if currentLang.Load() == 1 {
		app.nui.languageValue = string(LangEN)
	} else {
		app.nui.languageValue = string(LangZH)
	}
}

func (app *GUIApp) requestConfirmation(request confirmationRequest) int {
	app.nui.confirmMu.Lock()
	defer app.nui.confirmMu.Unlock()
	request.response = make(chan int, 1)
	app.postTask(func() {
		app.nui.confirm = &request
		app.nui.confirmOpen = true
	})
	return <-request.response
}

func (app *GUIApp) resolveConfirmation(result int) {
	request := app.nui.confirm
	if request == nil {
		// 幂等：无待处理请求时直接返回。同帧内 OnClose 与按钮 OnClick
		// 可能先后各触发一次 resolve，第二次必须无副作用而非 panic
		// （handlePanic 会 os.Exit(1)，panic 即整个应用退出）。
		return
	}
	app.nui.confirmOpen = false
	app.nui.confirm = nil
	request.response <- result
}
