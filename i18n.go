package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// AppSettings stores user preferences across sessions.
type AppSettings struct {
	Language         string `json:"language,omitempty"`
	DownloadDir      string `json:"download_dir,omitempty"`
	Proxy            string `json:"proxy,omitempty"`
	ProxyMode        string `json:"proxy_mode,omitempty"`
	SpeedLimitKB     int    `json:"speed_limit_kb,omitempty"`
	LastResult       string `json:"last_result,omitempty"`
	LastResultAt     string `json:"last_result_at,omitempty"`
	LastResultDetail string `json:"last_result_detail,omitempty"`
	CloseToTray      bool   `json:"close_to_tray,omitempty"`
}

// loadSettings 读取已保存的应用设置，缺失或损坏时返回零值。
// settingsMu 串行化设置的读改写，避免并发保存互相覆盖。
var settingsMu sync.Mutex

func loadSettings() AppSettings {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	return readSettings()
}

// updateSettings 在锁内完成读取、修改与写回。
func updateSettings(mutate func(*AppSettings)) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	s := readSettings()
	mutate(&s)
	writeSettings(s)
}

func readSettings() AppSettings {
	var s AppSettings
	if data, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

// writeSettings 写回应用设置。
func writeSettings(s AppSettings) {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		log.Printf("保存设置失败: %v", err)
		return
	}
	if err := writeFileAtomic(settingsPath(), data); err != nil {
		log.Printf("保存设置失败: %v", err)
	}
}

// writeFileAtomic 同目录写唯一临时件、同步后改名替换，截断或中断不损坏正式件。
func writeFileAtomic(path string, data []byte) error {
	if !json.Valid(data) {
		return fmt.Errorf("拒绝写入无效 JSON: %s", path)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// SaveDownloadDir 保存用户选择的下载目录。
func SaveDownloadDir(dir string) {
	updateSettings(func(s *AppSettings) { s.DownloadDir = dir })
}

// SaveProxySettings 保存代理模式与手动地址。
func SaveProxySettings(mode, manual string) {
	updateSettings(func(s *AppSettings) { s.ProxyMode = mode; s.Proxy = manual })
}

// SaveCloseToTray 保存「关闭时最小化到托盘」的选择。
func SaveCloseToTray(v bool) {
	updateSettings(func(s *AppSettings) { s.CloseToTray = v })
}

// SaveSpeedLimit 保存下载限速（KB/s，0 表示不限速）。
func SaveSpeedLimit(kb int) {
	updateSettings(func(s *AppSettings) { s.SpeedLimitKB = kb })
}

// SaveLastResult 记录上一次操作的结果与时间。
func SaveLastResult(result, at, detail string) {
	updateSettings(func(s *AppSettings) { s.LastResult = result; s.LastResultAt = at; s.LastResultDetail = detail })
}

// proxyModeOf 返回代理模式，缺省时按是否填过地址推断。
func proxyModeOf(s AppSettings) string {
	switch s.ProxyMode {
	case "system", "direct", "manual":
		return s.ProxyMode
	}
	if s.Proxy != "" {
		return "manual"
	}
	return "system"
}

func settingsPath() string {
	if appData := os.Getenv("LOCALAPPDATA"); appData != "" {
		dir := filepath.Join(appData, "NvidiaDriverTool")
		_ = os.MkdirAll(dir, 0755)
		return filepath.Join(dir, "settings.json")
	}
	return filepath.Join(os.TempDir(), "nvidia_driver_tool_settings.json")
}

// SaveLangPref persists the chosen language to %LOCALAPPDATA%\NvidiaDriverTool\settings.json.
func SaveLangPref(l Lang) {
	updateSettings(func(s *AppSettings) { s.Language = string(l) })
}

// LoadLangPref loads the persisted language choice, returning "" if absent.
func LoadLangPref() Lang {
	path := settingsPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var s AppSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return ""
	}
	if s.Language == string(LangEN) {
		return LangEN
	}
	if s.Language == string(LangZH) {
		return LangZH
	}
	return ""
}

// Lang represents supported UI languages
type Lang string

const (
	LangZH Lang = "zh"
	LangEN Lang = "en"
)

// currentLang is the active UI language (default: Chinese).
// Atomic to avoid data races between the GUI thread (SetLang) and worker
// goroutines that call T() via download/network callbacks.
var currentLang atomic.Int32 // 0 = zh, 1 = en

// SetLang switches the active language
func SetLang(l Lang) {
	if l == LangEN {
		currentLang.Store(1)
	} else {
		currentLang.Store(0)
	}
}

// resolveLang 按优先级决定启动语言：命令行指定 > 用户已保存的选择 > 系统界面语言。
func resolveLang(flagLang string, saved, system Lang) Lang {
	switch flagLang {
	case "en":
		return LangEN
	case "zh":
		return LangZH
	}
	if saved != "" {
		return saved
	}
	return system
}

// T returns the localized string for the given key
func T(key string) string {
	if currentLang.Load() == 1 {
		if s, ok := enStrings[key]; ok {
			return s
		}
	}
	if s, ok := zhStrings[key]; ok {
		return s
	}
	return key
}

var zhStrings = map[string]string{
	"network_query":   "[NETWORK] 正在请求 NVIDIA 查询服务 (%d/%d)...",
	"network_attempt": "[NETWORK] 下载节点: %s (%d/%d)",
	"network_retry":   "[NETWORK] 等待 %s 后重试...",
	"network_resume":  "[NETWORK] 从 %.2f MB 继续下载。",
	// Window & groups
	"win_title":                  "NVIDIA 官方驱动下载与部署工具 v" + appVersion,
	"app_subtitle":               "检测、下载、安装与还原 NVIDIA 官方驱动",
	"tab_deploy":                 "驱动部署",
	"tab_logs":                   "运行日志",
	"main_navigation":            "主功能导航",
	"group_local":                "【本机硬件与驱动状态】",
	"group_match":                "【NVIDIA 官网驱动实时匹配结果】",
	"group_options":              "【部署与稳态选项】",
	"lbl_gpu_model":              "检测显卡型号:",
	"lbl_lang":                   "界面语言:",
	"btn_step_detect":            "检测显卡",
	"btn_step_query":             "检索驱动",
	"btn_step_download":          "下载驱动",
	"btn_step_install":           "安装驱动",
	"btn_cancel_op":              "取消",
	"btn_retry":                  "重试",
	"btn_dismiss":                "忽略",
	"btn_clear_log":              "清空",
	"btn_export_log":             "导出",
	"btn_about":                  "关于",
	"popup_settings_dirty_title": "有未保存的设置",
	"popup_settings_dirty_body":  "代理或限速的修改尚未保存。\r\n\r\n放弃修改并关闭，还是返回继续编辑？",
	"btn_discard":                "放弃修改",
	"last_failed_detail":         "失败 · %s — %s",
	"btn_bg_continue":            "后台继续下载",
	"btn_cancel_quit":            "取消并退出",
	"btn_back":                   "返回",
	"crash_title":                "程序遇到错误",
	"crash_body":                 "程序发生异常，已把详细信息写入：\n%s\n\n请把该文件提供给维护人员。",
	"err_disk_space":             "[ERROR] 磁盘空间不足：剩余 %d MB，需要约 %d MB。",
	"info_line_copied":           "[OK] 已复制该行日志。",
	"menu_copy_line":             "复制本行",
	"menu_copy_all":              "复制全部",
	"info_settings_reset":        "[OK] 设置已恢复默认。",
	"err_speed_limit":            "[ERROR] 限速值无效: %s",
	"info_speed_limit":           "[OK] 下载限速已设为 %d KB/s（0 表示不限速）。",
	"info_proxy_testing":         "[INFO] 正在测试代理连通性...",
	"err_proxy_test":             "[ERROR] 代理连接失败: %v",
	"info_proxy_test_ok":         "[OK] 代理连接正常，HTTP %d。",
	"btn_reset_settings":         "重置默认",
	"btn_test_proxy":             "测试代理",
	"lbl_speed_limit":            "下载限速:",
	"speed_limit_placeholder":    "KB/s，0 为不限",
	"lbl_installer_log":          "安装日志目录:",
	"btn_open_installer_log":     "打开安装日志",
	"lbl_last_result":            "上次操作:",
	"last_success":               "成功 · %s",
	"last_failed":                "失败 · %s",
	"last_none":                  "暂无记录",
	"btn_check_update":           "检查驱动更新",
	"btn_check_app_update":       "检查软件更新…",
	"info_check_update":          "[INFO] 正在检查官网最新驱动...",
	"info_latest_driver":         "[OK] 当前驱动 %s 已是最新版本。",
	"info_new_driver":            "[OK] 官网最新驱动为 v%s，当前为 v%s，可执行「检索驱动」获取。",
	"about_version":              "版本 v%s · 驱动基线 %s",
	"lbl_log_dir":                "日志目录:",
	"btn_open_log_dir":           "打开日志",
	"about_components_label":     "组件:",
	"about_components":           "Go、mygo、nuxt-ui-go（MIT 许可）",
	"about_shortcuts_label":      "快捷键:",
	"about_shortcuts":            "Ctrl+L 清空日志 · Ctrl+Enter 一键全自动部署",
	"about_driver_page_label":    "官方驱动页面:",
	"btn_settings":               "设置",
	"settings_title":             "设置",
	"settings_description":       "下载目录、网络代理、限速与托盘行为",
	"btn_close":                  "关闭",
	"btn_browse":                 "浏览...",
	"btn_open_dir":               "打开目录",
	"btn_save":                   "保存",
	"lbl_download_dir":           "下载目录:",
	"proxy_mode_label":           "代理模式:",
	"proxy_system":               "跟随系统",
	"proxy_direct":               "直连",
	"proxy_manual":               "手动",
	"err_proxy_invalid":          "[ERROR] 代理地址无效: %s",
	"info_proxy_direct":          "[OK] 已切换为直连，不使用代理。",
	"info_proxy_system":          "[OK] 已切换为跟随系统代理。",
	"err_dir_not_writable":       "[ERROR] 下载目录不可写: %v",
	"btn_copy_log":               "复制",
	"info_log_copied":            "[OK] 已复制 %d 行日志到剪贴板。",
	"cancel_install_hint":        "安装由 NVIDIA 安装程序接管，无法中断",
	"tip_apply_stability":        "备份原始注册表值后应用 TDR 稳态配置",
	"tip_install_driver":         "安装已下载的驱动，或选择本地 NVIDIA 安装包",
	"tip_cancel_download":        "取消当前下载，已下载部分保留用于断点续传",
	"tip_pause_download":         "暂停或继续当前驱动下载",
	"tip_search_logs":            "按关键字筛选运行日志",
	"tip_copy_log":               "复制全部运行日志",
	"tip_clear_log":              "清空当前界面日志",
	"tip_export_log":             "把当前日志导出为文件",
	"prereq_need_detect":         "请先执行「检测显卡」",
	"prereq_need_query":          "请先执行「检索驱动」",
	"lbl_proxy":                  "代理:",
	"proxy_placeholder":          "例如 http://127.0.0.1:7890",
	"log_search_placeholder":     "搜索日志",
	"log_level_label":            "日志级别",
	"log_level_all":              "全部",
	"log_level_warn":             "警告及以上",
	"log_level_error":            "仅错误",
	"popup_tdr_apply_title":      "修改 TDR 设置",
	"popup_tdr_apply_body":       "将写入 TdrDelay 与 TdrDdiDelay = 15 秒并备份原始值，是否继续？",
	"popup_tdr_restore_title":    "还原 TDR 设置",
	"popup_tdr_restore_body":     "将把 TdrDelay 与 TdrDdiDelay 还原为备份中的原始值，是否继续？",
	"popup_restart_title":        "需要重启",
	"popup_restart_body":         "新驱动需要重启电脑后才能生效，是否立即重启？",
	"btn_restart_now":            "立即重启",
	"btn_later":                  "稍后",
	"err_log_file":               "[WARN] 日志文件不可写: %v",
	"err_log_export":             "[ERROR] 日志导出失败: %v",
	"info_log_exported":          "[OK] 日志已导出: %s",
	"info_download_cancelled":    "[INFO] 已请求取消下载。",
	"info_stability_cancelled":   "[INFO] 已取消修改 TDR 设置。",
	"err_restart":                "[ERROR] 无法发起重启: %v",
	"err_open_url":               "[ERROR] 无法打开链接: %v",
	"err_open_path":              "[ERROR] 无法打开路径 %s: %v",
	"info_restart_pending":       "[INFO] 系统将在 5 秒后重启，请保存其它工作。",
	"info_dir_saved":             "[OK] 下载目录已改为: %s",
	"info_proxy_saved":           "[OK] 代理已保存: %s",
	"footer_status":              "v%s · 运行权限：%s · 状态：%s",
	"privilege_admin":            "管理员",
	"privilege_user":             "普通用户",
	"state_ready":                "就绪",
	"state_running":              "运行中",
	"state_error":                "上次操作失败",
	"lbl_gpu_driver":             "当前驱动版本:",
	"lbl_gpu_baseline":           "推荐基线版本:",
	"lbl_match_model":            "官网匹配型号:",
	"lbl_match_ver":              "最新驱动版本:",
	"lbl_match_size":             "文件大小 / 发布:",

	// Buttons & checkboxes
	"btn_download": "开始拉取驱动",
	"btn_pause":    "⏸ 暂停下载",
	"btn_resume":   "▶ 继续下载",
	"btn_stab":     "应用稳态配置",
	"btn_auto":     "⚡ 一键全自动部署",
	"btn_confirm":  "确定",
	"btn_cancel":   "取消",
	"lbl_progress": "部署进度",
	"chk_clean":    "全新清洁安装 (-clean 清除老驱动残留)",
	"chk_tdr":      "应用 TDR 超时保护 (TdrDelay=15s)",

	// Status placeholders
	"st_detecting":   "正在探测硬件...",
	"st_wait_detect": "等待检测...",
	"st_baseline":    "基线标准 >= %s",
	"st_wait_query":  "等待检索官网...",

	// Log / runtime
	"log_banner1":     "=========================================================================",
	"log_title":       "  NVIDIA 官方驱动极速拉取与部署工具 v" + appVersion,
	"log_copyright":   "  版权所有: 上海睿钰生物科技有限公司",
	"about_copyright": "版权所有: 上海睿钰生物科技有限公司",
	"log_support":     "  支持: NVIDIA GeForce / RTX / Quadro 全系列显卡与计算卡",
	"log_inst_log":    "  安装日志位置: C:\\ProgramData\\NVIDIA Corporation\\NVIDIA Installer2 (安装异常时查看)",

	"log_step_detect": "[1/4] 正在检测本机显卡硬件与驱动环境...",
	"log_step_query":  "[2/4] 正在连接 NVIDIA 官方驱动元数据库...",
	"log_step_down":   "[3/4] 开始从 NVIDIA 官方 CDN 高速拉取驱动包 (%s)...",
	"log_step_inst":   "[4/4] 正在启动 NVIDIA 驱动安装程序 (清洁安装: %v)...",

	// Step progress bar labels
	"node_detect":          "检测硬件",
	"node_query":           "查询驱动",
	"node_download":        "下载驱动",
	"node_install":         "安装驱动",
	"node_detail":          "%s %d%%",
	"node_install_elapsed": "安装驱动 · 已用 %s · 通常需 2-5 分钟",
	"eta_remaining":        "剩 %s",
	"eta_installing":       "已用 %s · 通常需 2-5 分钟",
	"info_paused":          "[PAUSE] 下载已暂停,点击【继续下载】恢复 (已下载部分已保留,可断点续传)。",
	"info_resumed":         "[RESUME] 下载已恢复。",

	"err_detect_fail":  "[ERROR] 显卡检测失败: %v",
	"err_no_gpu":       "未检测到 NVIDIA 显卡",
	"warn_need_detect": "[WARN] 请先检测显卡！",
	"warn_need_query":  "[WARN] 请先执行第二步检索官方驱动！",
	"warn_low_ver":     "[WARN] 当前驱动版本 %s 低于推荐基线 (%s)，部分 AI 算法可能无法运行！",
	"info_ver_ok":      "[INFO] 当前显卡驱动 %s 符合基线要求。",

	"st_ver_low": "✗ 当前版本过低，低于基线标准 (>= %s)，急需升级！",
	"st_ver_ok":  "✓ 当前版本符合基线标准 (>= %s)",

	"info_meta_ok":   "[INFO] 官方产品数据库就绪 (收录 %d 个硬件型号)",
	"err_meta_fail":  "[ERROR] 获取官方元数据失败: %v",
	"info_match_ok":  "[MATCH] 成功匹配官方型号: %s",
	"err_match_fail": "[ERROR] 匹配型号失败: %v",
	"info_querying":  "[INFO] 正在拉取官方直链与驱动发布信息...",
	"err_query_fail": "[ERROR] 检索官方驱动失败: %v",
	"info_driver_ok": "[OK] 最新官方驱动: v%s [%s]",
	"info_url":       "[URL] 官方直链 CDN: %s",

	"info_save_dir": "[SAVE] 存储目录: %s",
	"info_progress": "  -> 下载进度: %d%% (%.2f MB / %.2f MB) | 实时速度: %.2f MB/s",
	"err_down_fail": "[ERROR] 下载驱动包失败: %v",
	"info_down_ok":  "[SUCCESS] 驱动下载完成！文件路径: %s",

	"info_tdr_apply":        "[OPTIMIZE] 正在注入系统稳定性配置...",
	"warn_tdr":              "[WARN] 稳态注入警告: %v",
	"err_inst_fail":         "[ERROR] 启动安装程序失败: %v",
	"err_inst_exit":         "[ERROR] 安装程序异常退出 (退出码 %d)。请查看 NVIDIA 安装日志: C:\\ProgramData\\NVIDIA Corporation\\NVIDIA Installer2",
	"info_inst_ok":          "[SUCCESS] NVIDIA 安装向导已成功拉起，请在弹出的界面中完成安装！安装完毕后重启电脑生效。",
	"info_inst_waiting":     "[WAIT] 静默安装进行中,已等待 %s,请勿关机或重启...",
	"info_inst_verified":    "[SUCCESS] 驱动安装完成并已验证,当前驱动版本: %s。建议重启电脑生效。",
	"info_inst_reboot":      "[SUCCESS] 静默安装完成 (退出码 1),需要重启电脑后新驱动才生效。",
	"info_inst_nochange":    "[INFO] 安装程序已退出,但驱动版本未变化 (当前 v%s)。当前驱动已是该安装包对应的版本,无需额外操作。",
	"info_tdr_elevated":     "[TDR OPTIMIZED] 已通过管理员权限完成 TdrDelay/TdrDdiDelay = 15 秒配置。",
	"info_tdr_skipped_auto": "[HINT] 一键部署为保持全程零交互,已跳过 TDR 稳态配置 (需要 UAC 提权)。如需应用,请单独点击「应用稳态配置」。",
	"info_uac_needed":       "[UAC] 安装驱动需要管理员权限,接下来会弹出 Windows 授权窗口,请点击【是】继续...",
	"info_auto_silent":      "[AUTO] 一键全自动部署: 将先检索并确认目标版本,确认后自动下载并静默安装,全程无需人工干预...",
	"info_auto_cancelled":   "[INFO] 已取消一键全自动部署，尚未下载或安装。",

	// Download fallback / rate-limit hints
	"warn_rate_limit":  "[HINT] 请查看上方具体错误。断点文件会保留，重试时可续传；检查网络、代理及磁盘空间。若返回 429，请等待后再试。",
	"warn_manual_page": "[BACKUP] 备用渠道: 请前往 NVIDIA 官方驱动检索页手动下载:\r\n         https://www.nvidia.com/en-us/drivers/",
	"warn_manual_tip":  "[TIP] 在官网手动检索并下载与上方【官网匹配型号】一致的驱动 (%s, 版本 v%s)，\r\n         下载到系统【下载】目录后，直接点击「安装驱动」即可自动识别安装。",

	"info_stab_done": "[SUCCESS] 稳态配置已写入注册表。请重启电脑使 TDR 设置生效。",

	"dlg_pick_driver": "选择 NVIDIA 驱动安装包",
	"info_picked":     "[INFO] 已选择本地驱动包: %s",
	"info_ask_pick":   "[INFO] 未在【下载】目录找到驱动包,请手动选择安装文件...",
	"err_no_pkg":      "[WARN] 未找到可用的驱动安装包。请先执行「下载驱动」或手动下载。",

	// Running-process warning before download/install
	"warn_busy_procs":        "[WARN] 检测到以下程序可能正在占用显卡,建议先关闭再继续: %s",
	"popup_busy_title":       "安装前请检查显卡占用程序",
	"popup_busy_body":        "检测到以下可能使用显卡的程序：\r\n\r\n%s\r\n\r\n此列表按进程名称筛选，不代表已确认 GPU 占用。\r\n请先保存工作并正常退出算法、成像软件或浏览器。不要随意强制结束 NVIDIA 或系统服务。\r\n\r\n点击“取消”停止本次安装，关闭程序后重新点击安装。\r\n点击“确定”继续安装；可能需要重启。工具不会自动关闭这些程序。",
	"info_install_cancelled": "[INFO] 已取消本次安装，尚未执行本次 TDR 配置或启动安装器。请保存工作并关闭相关程序后重试。",
	"warn_busy_tip":          "[HINT] 成像软件 / 推理服务 / 浏览器(硬件加速) / 视频会议等会占用显卡,可能导致驱动安装失败或需重启。",

	// Manual-download popup
	"popup_manual_title": "下载多次失败",
	"popup_manual_body":  "已连续多次下载失败,可能触发了 NVIDIA 官方风控。\r\n\r\n是否打开 NVIDIA 官方驱动检索页,手动下载驱动?\r\nhttps://www.nvidia.com/en-us/drivers/\r\n\r\n下载到“下载”目录后,回到本工具点击【安装驱动】即可自动识别安装。",

	// Close confirmation dialog
	"popup_close_title":    "确认关闭",
	"popup_close_download": "当前正在下载驱动安装包。\r\n\r\n已下载的部分会保留在磁盘上，下次启动本工具可断点续传，不会真正丢失。\r\n\r\n确定要关闭吗？",
	"popup_close_install":  "当前正在静默安装驱动。\r\n\r\n强制关闭可能使驱动安装中断，导致安装不完整、显示异常甚至系统无法正常启动。\r\n\r\n除非工具已失去响应，建议等待安装完成（通常需 2-5 分钟）。\r\n\r\n确定要强制关闭吗？",

	// Window title states
	"popup_preflight_title":  "确认一键全自动部署",
	"popup_preflight_body":   "即将执行一键全自动部署（自动下载并静默安装）：\r\n\r\n  当前驱动: v%s\r\n  目标驱动: v%s\r\n  清洁安装: %s\r\n  TDR 稳态配置: 跳过（无人值守模式不弹 UAC）\r\n\r\n安装过程中屏幕可能闪烁，完成后可能需要重启电脑。\r\n\r\n点击「取消」返回；点击「确定」开始部署。",
	"txt_yes":                "是",
	"txt_no":                 "否",
	"btn_tdr_restore":        "恢复 TDR 原始设置",
	"tdr_restore_none":       "未检测到 TDR 备份（从未修改过 TDR 设置）",
	"tdr_restore_ready":      "检测到 TDR 备份，可恢复原始注册表值",
	"info_tdr_restore_start": "[INFO] 正在恢复 TDR 原始注册表值...",
	"info_tdr_restore_ok":    "[SUCCESS] TDR 原始设置已恢复。若此前应用过 TDR 修改，恢复后建议重启电脑使原值生效。",
	"err_restore_fail":       "[ERROR] TDR 恢复失败: %v",
	"info_lang_switched":     "[INFO] 已切换到中文，上方历史日志保留原文。",
	"title_done":             "完成 \u2713",

	// Open folder hint after download
	"info_open_folder": "[SAVE] 驱动存储目录: %s （已下载文件在此目录中）",

	// CLI
	"cli_banner_title":           "NVIDIA 官方驱动下载与部署工具 v" + appVersion,
	"cli_no_auto_hint":           "\n添加 --download-only 下载驱动，或添加 --auto 下载并安装。",
	"cli_download_only_conflict": "--download-only 不可与 --auto、--tdr-only、--tdr-restore、--silent 或 --selftest 同时使用。",

	"single_instance_title":  "程序已在运行",
	"single_instance_body":   "NVIDIA 驱动工具已经打开，请切换到已运行的窗口。",
	"footer_download":        "下载中 · %s · 剩余 %s",
	"state_paused":           "已暂停",
	"chk_close_to_tray":      "关闭窗口时最小化到托盘（下载在后台继续）",
	"tray_show":              "显示主窗口",
	"tray_auto":              "⚡ 一键全自动部署",
	"tray_check_driver":      "检查驱动更新",
	"tray_open_download":     "打开下载目录",
	"tray_settings":          "设置…",
	"tray_open_log":          "打开安装日志",
	"tray_check_self_update": "检查软件更新…",
	"tray_about":             "关于…",
	"tray_quit":              "退出",
	"tray_tip_busy":          "%d%% · 正在处理",
	"tray_tip_paused":        "已暂停下载",
	"tray_tip_error":         "上次操作失败",
}

var enStrings = map[string]string{
	"network_query":              "[NETWORK] Requesting NVIDIA query service (%d/%d)...",
	"network_attempt":            "[NETWORK] Download source: %s (%d/%d)",
	"network_retry":              "[NETWORK] Retrying in %s...",
	"network_resume":             "[NETWORK] Resuming from %.2f MB.",
	"win_title":                  "NVIDIA Official Driver Downloader & Deployer v" + appVersion,
	"app_subtitle":               "Detect, download, install, and restore official NVIDIA drivers",
	"tab_deploy":                 "Driver deployment",
	"tab_logs":                   "Runtime log",
	"main_navigation":            "Main navigation",
	"group_local":                "[ Local GPU & Driver Status ]",
	"group_match":                "[ NVIDIA Official Driver Match ]",
	"group_options":              "[ Deployment & Stability Options ]",
	"lbl_gpu_model":              "GPU Model:",
	"lbl_lang":                   "Language:",
	"btn_step_detect":            "Detect GPU",
	"btn_step_query":             "Query Driver",
	"btn_step_download":          "Download",
	"btn_step_install":           "Install",
	"btn_cancel_op":              "Cancel",
	"btn_retry":                  "Retry",
	"btn_dismiss":                "Dismiss",
	"btn_clear_log":              "Clear",
	"btn_export_log":             "Export",
	"btn_about":                  "About",
	"popup_settings_dirty_title": "Unsaved settings",
	"popup_settings_dirty_body":  "Proxy or speed-limit changes have not been saved.\r\n\r\nDiscard them and close, or go back?",
	"btn_discard":                "Discard",
	"last_failed_detail":         "Failed · %s — %s",
	"btn_bg_continue":            "Keep downloading in background",
	"btn_cancel_quit":            "Cancel and quit",
	"btn_back":                   "Back",
	"crash_title":                "The program hit an error",
	"crash_body":                 "An unexpected error occurred. Details were written to:\n%s\n\nPlease send that file to the maintainer.",
	"err_disk_space":             "[ERROR] Not enough disk space: %d MB free, about %d MB needed.",
	"info_line_copied":           "[OK] Log line copied.",
	"menu_copy_line":             "Copy this line",
	"menu_copy_all":              "Copy all",
	"info_settings_reset":        "[OK] Settings restored to defaults.",
	"err_speed_limit":            "[ERROR] Invalid speed limit: %s",
	"info_speed_limit":           "[OK] Download limit set to %d KB/s (0 means unlimited).",
	"info_proxy_testing":         "[INFO] Testing proxy connectivity...",
	"err_proxy_test":             "[ERROR] Proxy connection failed: %v",
	"info_proxy_test_ok":         "[OK] Proxy connection works, HTTP %d.",
	"btn_reset_settings":         "Reset defaults",
	"btn_test_proxy":             "Test proxy",
	"lbl_speed_limit":            "Download limit:",
	"speed_limit_placeholder":    "KB/s, 0 = unlimited",
	"lbl_installer_log":          "Installer log:",
	"btn_open_installer_log":     "Open installer log",
	"lbl_last_result":            "Last run:",
	"last_success":               "Succeeded · %s",
	"last_failed":                "Failed · %s",
	"last_none":                  "No record yet",
	"btn_check_update":           "Check driver update",
	"btn_check_app_update":       "Check for tool updates…",
	"info_check_update":          "[INFO] Checking the latest driver on the official site...",
	"info_latest_driver":         "[OK] Current driver %s is the latest.",
	"info_new_driver":            "[OK] The latest official driver is v%s; the current one is v%s. Use \"Query Driver\" to fetch it.",
	"about_version":              "Version v%s · Driver baseline %s",
	"lbl_log_dir":                "Log folder:",
	"btn_open_log_dir":           "Open log",
	"about_components_label":     "Components:",
	"about_components":           "Go, mygo, nuxt-ui-go (MIT license)",
	"about_shortcuts_label":      "Shortcuts:",
	"about_shortcuts":            "Ctrl+L clears the log · Ctrl+Enter runs auto deploy",
	"about_driver_page_label":    "Driver downloads:",
	"btn_settings":               "Settings",
	"settings_title":             "Settings",
	"settings_description":       "Download folder, proxy, speed limit, and tray behavior",
	"btn_close":                  "Close",
	"btn_browse":                 "Browse...",
	"btn_open_dir":               "Open folder",
	"btn_save":                   "Save",
	"lbl_download_dir":           "Download folder:",
	"proxy_mode_label":           "Proxy mode:",
	"proxy_system":               "Use system proxy",
	"proxy_direct":               "Direct connection",
	"proxy_manual":               "Manual",
	"err_proxy_invalid":          "[ERROR] Invalid proxy address: %s",
	"info_proxy_direct":          "[OK] Switched to a direct connection.",
	"info_proxy_system":          "[OK] Now following the system proxy.",
	"err_dir_not_writable":       "[ERROR] Download folder is not writable: %v",
	"btn_copy_log":               "Copy",
	"info_log_copied":            "[OK] Copied %d log lines to the clipboard.",
	"cancel_install_hint":        "The NVIDIA installer is in control; it cannot be interrupted",
	"tip_apply_stability":        "Back up the original registry values, then apply the TDR stability settings",
	"tip_install_driver":         "Install the downloaded driver or choose a local NVIDIA installer",
	"tip_cancel_download":        "Cancel this download and keep the partial file for resuming",
	"tip_pause_download":         "Pause or resume the current driver download",
	"tip_search_logs":            "Filter runtime logs by keyword",
	"tip_copy_log":               "Copy all runtime logs",
	"tip_clear_log":              "Clear the log shown in this window",
	"tip_export_log":             "Export the current log to a file",
	"prereq_need_detect":         "Run \"Detect GPU\" first",
	"prereq_need_query":          "Run \"Query Driver\" first",
	"lbl_proxy":                  "Proxy:",
	"proxy_placeholder":          "e.g. http://127.0.0.1:7890",
	"log_search_placeholder":     "Search log",
	"log_level_label":            "Log level",
	"log_level_all":              "All",
	"log_level_warn":             "Warnings + errors",
	"log_level_error":            "Errors only",
	"popup_tdr_apply_title":      "Change TDR settings",
	"popup_tdr_apply_body":       "This writes TdrDelay and TdrDdiDelay = 15 s and backs up the current values. Continue?",
	"popup_tdr_restore_title":    "Restore TDR settings",
	"popup_tdr_restore_body":     "This restores TdrDelay and TdrDdiDelay from the backup. Continue?",
	"popup_restart_title":        "Restart required",
	"popup_restart_body":         "The new driver takes effect after a restart. Restart now?",
	"btn_restart_now":            "Restart now",
	"btn_later":                  "Later",
	"err_log_file":               "[WARN] Log file is not writable: %v",
	"err_log_export":             "[ERROR] Failed to export the log: %v",
	"info_log_exported":          "[OK] Log exported to %s",
	"info_download_cancelled":    "[INFO] Download cancellation requested.",
	"info_stability_cancelled":   "[INFO] TDR change cancelled.",
	"err_restart":                "[ERROR] Could not start the restart: %v",
	"err_open_url":               "[ERROR] Could not open the link: %v",
	"err_open_path":              "[ERROR] Could not open path %s: %v",
	"info_restart_pending":       "[INFO] The system restarts in 5 seconds; save your work.",
	"info_dir_saved":             "[OK] Download folder set to %s",
	"info_proxy_saved":           "[OK] Proxy saved: %s",
	"footer_status":              "v%s · Privileges: %s · Status: %s",
	"privilege_admin":            "Administrator",
	"privilege_user":             "Standard user",
	"state_ready":                "Ready",
	"state_running":              "Running",
	"state_error":                "Last run failed",
	"lbl_gpu_driver":             "Current Driver:",
	"lbl_gpu_baseline":           "Baseline:",
	"lbl_match_model":            "Matched Model:",
	"lbl_match_ver":              "Latest Driver:",
	"lbl_match_size":             "Size / Released:",

	"btn_download": "Download",
	"btn_pause":    "⏸ Pause Download",
	"btn_resume":   "▶ Resume Download",
	"btn_stab":     "Apply Stability",
	"btn_auto":     "⚡ Auto Deploy All",
	"btn_confirm":  "OK",
	"btn_cancel":   "Cancel",
	"lbl_progress": "Deployment progress",
	"chk_clean":    "Clean install (-clean removes old driver leftovers)",
	"chk_tdr":      "TDR timeout guard (TdrDelay=15s)",

	"st_detecting":   "Detecting hardware...",
	"st_wait_detect": "Waiting for detection...",
	"st_baseline":    "Baseline >= %s",
	"st_wait_query":  "Waiting for query...",

	"log_banner1":     "=========================================================================",
	"log_title":       "  NVIDIA Official Driver Downloader & Deployer v" + appVersion,
	"log_copyright":   "  Copyright: Shanghai Ruiyu Biotech Co., Ltd.",
	"about_copyright": "Copyright: Shanghai Ruiyu Biotech Co., Ltd.",
	"log_support":     "  Supports: NVIDIA GeForce / RTX / Quadro full series",
	"log_inst_log":    "  Install log location: C:\\ProgramData\\NVIDIA Corporation\\NVIDIA Installer2 (check here on failure)",

	"log_step_detect":      "[1/4] Detecting local GPU and driver environment...",
	"log_step_query":       "[2/4] Connecting to NVIDIA official metadata database...",
	"log_step_down":        "[3/4] Downloading driver package from NVIDIA CDN (%s)...",
	"node_detect":          "Detect",
	"node_query":           "Query",
	"node_download":        "Download",
	"node_install":         "Install",
	"node_detail":          "%s %d%%",
	"node_install_elapsed": "Install Driver · %s elapsed · usually 2-5 min",
	"eta_remaining":        "%s left",
	"eta_installing":       "%s elapsed · usually 2-5 min",
	"log_step_inst":        "[4/4] Launching NVIDIA driver installer (clean: %v)...",

	// Step progress bar labels
	"info_paused":  "[PAUSE] Download paused. Click [Resume Download] to continue (partial data kept for resuming).",
	"info_resumed": "[RESUME] Download resumed.",

	"err_detect_fail":  "[ERROR] GPU detection failed: %v",
	"err_no_gpu":       "No NVIDIA GPU detected",
	"warn_need_detect": "[WARN] Please click \"Detect GPU\" first!",
	"warn_need_query":  "[WARN] Please click \"Query Driver\" first!",
	"warn_low_ver":     "[WARN] Current driver %s is below baseline (%s); some AI features may fail!",
	"info_ver_ok":      "[INFO] Current driver %s meets the baseline.",

	"st_ver_low": "✗ Driver too old, below baseline (>= %s). Upgrade required!",
	"st_ver_ok":  "✓ Driver meets baseline (>= %s)",

	"info_meta_ok":   "[INFO] Official product DB ready (%d models)",
	"err_meta_fail":  "[ERROR] Failed to fetch metadata: %v",
	"info_match_ok":  "[MATCH] Matched official model: %s",
	"err_match_fail": "[ERROR] Model match failed: %v",
	"info_querying":  "[INFO] Fetching official download link & release info...",
	"err_query_fail": "[ERROR] Driver query failed: %v",
	"info_driver_ok": "[OK] Latest official driver: v%s [%s]",
	"info_url":       "[URL] Official CDN link: %s",

	"info_save_dir": "[SAVE] Destination: %s",
	"info_progress": "  -> Progress: %d%% (%.2f / %.2f MB) | Speed: %.2f MB/s",
	"err_down_fail": "[ERROR] Driver download failed: %v",
	"info_down_ok":  "[SUCCESS] Download complete: %s",

	"info_tdr_apply":        "[OPTIMIZE] Applying system stability tweaks...",
	"warn_tdr":              "[WARN] Stability tweak warning: %v",
	"err_inst_fail":         "[ERROR] Failed to launch installer: %v",
	"err_inst_exit":         "[ERROR] Installer exited abnormally (code %d). Check the NVIDIA install log: C:\\ProgramData\\NVIDIA Corporation\\NVIDIA Installer2",
	"info_inst_ok":          "[SUCCESS] NVIDIA installer launched. Finish it in the popup, then reboot.",
	"info_inst_waiting":     "[WAIT] Silent install running, %s elapsed. Do not power off or reboot...",
	"info_inst_verified":    "[SUCCESS] Install verified; current driver version: %s. Reboot to finalize.",
	"info_inst_reboot":      "[SUCCESS] Silent install finished (exit code 1); reboot to activate the new driver.",
	"info_inst_nochange":    "[INFO] Installer exited, but the driver version is unchanged (current v%s). The current driver already matches this package; no further action is needed.",
	"info_tdr_elevated":     "[TDR OPTIMIZED] TdrDelay/TdrDdiDelay = 15s applied with administrator rights.",
	"info_tdr_skipped_auto": "[HINT] One-click deploy stays fully unattended, so the TDR tweak (needs UAC) was skipped. Click \"Apply Stability\" separately to apply it.",
	"info_uac_needed":       "[UAC] Installing a driver needs administrator rights. A Windows authorization prompt follows - click [Yes] to continue...",
	"info_auto_silent":      "[AUTO] One-click deploy: checks and confirms the target version first, then downloads and installs silently with zero interaction...",
	"info_auto_cancelled":   "[INFO] Auto deploy cancelled before downloading or installing.",

	"warn_rate_limit":  "[HINT] Check the error above, network/proxy settings and disk space. Partial downloads are retained for resuming. Wait before retrying HTTP 429 responses.",
	"warn_manual_page": "[BACKUP] Fallback: download manually from NVIDIA's official driver page:\r\n         https://www.nvidia.com/en-us/drivers/",
	"warn_manual_tip":  "[TIP] On that page, search for the model shown above and download the matching driver (%s, v%s)\r\n         into your Downloads folder, then click \"Install\" - it will be detected automatically.",

	"info_stab_done":  "[SUCCESS] Stability tweaks written to registry. Please reboot for TDR settings to take effect.",
	"dlg_pick_driver": "Select NVIDIA Driver Installer",
	"info_picked":     "[INFO] Local driver package selected: %s",
	"info_ask_pick":   "[INFO] No driver package found in Downloads. Please pick the installer file...",
	"err_no_pkg":      "[WARN] No usable driver package found. Run \"Download\" first or download manually.",

	"warn_busy_procs":        "[WARN] These programs may be using the GPU; close them before continuing: %s",
	"popup_busy_title":       "Check GPU applications before installation",
	"popup_busy_body":        "These programs may be using the GPU:\r\n\r\n%s\r\n\r\nThis list is based on process names, not verified GPU activity.\r\nSave your work and exit algorithm, imaging or browser applications normally. Do not force-stop NVIDIA or system services indiscriminately.\r\n\r\nCancel stops this installation; close the applications, then click Install again.\r\nOK continues installation; a reboot may be needed. This tool will not close these programs automatically.",
	"info_install_cancelled": "[INFO] Installation cancelled before this operation applied TDR settings or launched the installer. Save your work, close relevant applications, then retry.",
	"warn_busy_tip":          "[HINT] Imaging software / inference services / browsers (hardware acceleration) / video-conferencing may hold the GPU and break installation or force a reboot.",

	"popup_manual_title": "Repeated Download Failures",
	"popup_manual_body":  "The download has failed several times in a row - NVIDIA's CDN may be rate-limiting.\r\n\r\nOpen NVIDIA's official driver page to download manually?\r\nhttps://www.nvidia.com/en-us/drivers/\r\n\r\nSave it to your Downloads folder, then click \"Install\" here - it will be detected automatically.",

	// Close confirmation dialog
	"popup_close_title":    "Confirm Close",
	"popup_close_download": "Driver download is currently in progress.\r\n\r\nDownloaded parts are kept on disk and can be resumed next time without actual data loss.\r\n\r\nAre you sure you want to close?",
	"popup_close_install":  "Silent driver installation is currently running.\r\n\r\nForce closing may interrupt driver setup, leaving it broken, causing display issues, or preventing normal startup.\r\n\r\nUnless the tool has completely hung, please wait for installation to finish (usually 2-5 minutes).\r\n\r\nAre you sure you want to force close?",

	// Window title states
	"popup_preflight_title":  "Confirm Auto Deploy",
	"popup_preflight_body":   "Ready to run one-click automated deploy (download and silent install):\r\n\r\n  Current Driver: v%s\r\n  Target Driver:  v%s\r\n  Clean Install:  %s\r\n  TDR Tweaks:     Skipped (no UAC in unattended mode)\r\n\r\nThe screen may flicker during installation, and a reboot may be needed afterwards.\r\n\r\nClick Cancel to go back; click OK to start deployment.",
	"txt_yes":                "Yes",
	"txt_no":                 "No",
	"btn_tdr_restore":        "Restore Original TDR",
	"tdr_restore_none":       "No TDR backup found (TDR settings have not been modified)",
	"tdr_restore_ready":      "TDR backup found; can restore original registry values",
	"info_tdr_restore_start": "[INFO] Restoring original TDR registry values...",
	"info_tdr_restore_ok":    "[SUCCESS] Original TDR settings restored. If TDR was previously applied, rebooting is recommended.",
	"err_restore_fail":       "[ERROR] TDR restore failed: %v",
	"info_lang_switched":     "[INFO] Language switched to English. Previous log entries are kept in original language.",
	"title_done":             "Done \u2713",

	// Open folder hint after download
	"info_open_folder": "[SAVE] Saved to folder: %s (downloaded file is in this directory)",

	"cli_banner_title":           "NVIDIA Official Driver Downloader & Deployer v" + appVersion,
	"cli_no_auto_hint":           "\nUse --download-only to download the driver, or --auto to download and install it.",
	"cli_download_only_conflict": "--download-only cannot be combined with --auto, --tdr-only, --tdr-restore, --silent, or --selftest.",

	"single_instance_title":  "Already running",
	"single_instance_body":   "NVIDIA Driver Tool is already open. Switch to its window.",
	"footer_download":        "Downloading · %s · %s left",
	"state_paused":           "Paused",
	"chk_close_to_tray":      "Minimize to the tray on close (downloads keep running)",
	"tray_show":              "Show window",
	"tray_auto":              "⚡ Auto Deploy All",
	"tray_check_driver":      "Check driver update",
	"tray_open_download":     "Open download folder",
	"tray_settings":          "Settings…",
	"tray_open_log":          "Open installer log",
	"tray_check_self_update": "Check for software updates…",
	"tray_about":             "About…",
	"tray_quit":              "Quit",
	"tray_tip_busy":          "%d%% · working",
	"tray_tip_paused":        "Download paused",
	"tray_tip_error":         "Last operation failed",
}
