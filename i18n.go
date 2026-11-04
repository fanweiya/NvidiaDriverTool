package main
import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
)

// AppSettings stores user preferences across sessions.
type AppSettings struct {
	Language string `json:"language,omitempty"`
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
	path := settingsPath()
	var s AppSettings
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	s.Language = string(l)
	if data, err := json.MarshalIndent(s, "", "  "); err == nil {
		_ = os.WriteFile(path, data, 0644)
	}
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
	"win_title":        "NVIDIA 官方驱动下载与部署工具 v1.0",
	"group_local":      "【本机硬件与驱动状态】",
	"group_match":      "【NVIDIA 官网驱动实时匹配结果】",
	"group_options":    "【部署与稳态选项】",
	"lbl_gpu_model":    "检测显卡型号:",
	"lbl_gpu_driver":   "当前驱动版本:",
	"lbl_gpu_baseline": "推荐基线版本:",
	"lbl_match_model":  "官网匹配型号:",
	"lbl_match_ver":    "最新驱动版本:",
	"lbl_match_size":   "文件大小 / 发布:",

	// Buttons & checkboxes
	"btn_detect":   "① 重新检测显卡",
	"btn_query":    "② 检索官方驱动",
	"btn_download": "③ 开始拉取驱动",
	"btn_pause":    "⏸ 暂停下载",
	"btn_resume":   "▶ 继续下载",
	"btn_install":  "④ 执行驱动安装",
	"btn_stab":     "⑤ 应用稳态配置",
	"btn_auto":     "⚡ 一键全自动部署",
	"btn_lang":     "English",
	"chk_clean":    "全新清洁安装 (-clean 清除老驱动残留)",
	"chk_tdr":      "应用 TDR 超时保护 (TdrDelay=15s)",

	// Status placeholders
	"st_detecting":   "正在探测硬件...",
	"st_wait_detect": "等待检测...",
	"st_baseline":    "基线标准 >= %s",
	"st_wait_query":  "等待检索官网...",

	// Log / runtime
	"log_banner1":   "=========================================================================",
	"log_title":     "  NVIDIA 官方驱动极速拉取与部署工具 v1.0",
	"log_copyright": "  版权所有: 上海睿钰生物科技有限公司",
	"log_support":   "  支持: NVIDIA GeForce / RTX / Quadro 全系列显卡与计算卡",
	"log_inst_log":   "  安装日志位置: C:\\ProgramData\\NVIDIA Corporation\\NVIDIA Installer2 (安装异常时查看)",

	"log_step_detect": "[1/4] 正在检测本机显卡硬件与驱动环境...",
	"log_step_query":  "[2/4] 正在连接 NVIDIA 官方驱动元数据库...",
	"log_step_down":   "[3/4] 开始从 NVIDIA 官方 CDN 高速拉取驱动包 (%s)...",
	"log_step_inst":   "[4/4] 正在启动 NVIDIA 驱动安装程序 (清洁安装: %v)...",

	// Step progress bar labels
	"node_detect":       "① 检测硬件",
	"node_query":        "② 查询驱动",
	"node_download":     "③ 下载驱动",
	"node_install":      "④ 安装驱动",
	"node_detail":       "%s %d%%",
	"node_install_elapsed": "④ 安装驱动 · 已用 %s · 通常需 2-5 分钟",
	"eta_remaining":     "剩 %s",
	"eta_installing":    "已用 %s · 通常需 2-5 分钟",
	"info_paused":       "[PAUSE] 下载已暂停,点击【继续下载】恢复 (已下载部分已保留,可断点续传)。",
	"info_resumed":      "[RESUME] 下载已恢复。",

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

	"info_save_dir":      "[SAVE] 存储目录: %s",
	"info_progress":      "  -> 下载进度: %d%% (%.2f MB / %.2f MB) | 实时速度: %.2f MB/s",
	"err_down_fail":      "[ERROR] 下载驱动包失败: %v",
	"info_down_ok":       "[SUCCESS] 驱动下载完成！文件路径: %s",

	"info_tdr_apply":        "[OPTIMIZE] 正在注入系统稳定性配置...",
	"warn_tdr":              "[WARN] 稳态注入警告: %v",
	"err_inst_fail":         "[ERROR] 启动安装程序失败: %v",
	"err_inst_exit":         "[ERROR] 安装程序异常退出 (退出码 %d)。请查看 NVIDIA 安装日志: C:\\ProgramData\\NVIDIA Corporation\\NVIDIA Installer2",
	"info_inst_ok":          "[SUCCESS] NVIDIA 安装向导已成功拉起，请在弹出的界面中完成安装！安装完毕后重启电脑生效。",
	"info_inst_waiting":     "[WAIT] 静默安装进行中,已等待 %s,请勿关机或重启...",
	"info_inst_verified":    "[SUCCESS] 驱动安装完成并已验证,当前驱动版本: %s。建议重启电脑生效。",
	"info_inst_reboot":      "[SUCCESS] 静默安装完成 (退出码 1),需要重启电脑后新驱动才生效。",
	"info_tdr_elevated":     "[TDR OPTIMIZED] 已通过管理员权限完成 TdrDelay/TdrDdiDelay = 15 秒配置。",
	"info_tdr_skipped_auto": "[HINT] 一键部署为保持全程零交互,已跳过 TDR 稳态配置 (需要 UAC 提权)。如需应用,请单独点击⑤ 应用稳态配置。",
	"info_uac_needed":       "[UAC] 安装驱动需要管理员权限,接下来会弹出 Windows 授权窗口,请点击【是】继续...",
	"info_auto_silent":      "[AUTO] 一键全自动部署: 将先检索并确认目标版本,确认后自动下载并静默安装,全程无需人工干预...",
	"info_auto_cancelled": "[INFO] 已取消一键全自动部署，尚未下载或安装。",

	// Download fallback / rate-limit hints
	"warn_rate_limit":  "[HINT] 请查看上方具体错误。断点文件会保留，重试时可续传；检查网络、代理及磁盘空间。若返回 429，请等待后再试。",
	"warn_manual_page": "[BACKUP] 备用渠道: 请前往 NVIDIA 官方驱动检索页手动下载:\r\n         https://www.nvidia.com/en-us/drivers/",
	"warn_manual_tip":  "[TIP] 在官网手动检索并下载与上方【官网匹配型号】一致的驱动 (%s, 版本 v%s)，\r\n         下载到系统【下载】目录后，直接点击④ 执行驱动安装即可自动识别安装。",

	"info_stab_done": "[SUCCESS] 稳态配置已写入注册表。请重启电脑使 TDR 设置生效。",

	"dlg_pick_driver": "选择 NVIDIA 驱动安装包",
	"info_picked":     "[INFO] 已选择本地驱动包: %s",
	"info_ask_pick":   "[INFO] 未在【下载】目录找到驱动包,请手动选择安装文件...",
	"err_no_pkg":      "[WARN] 未找到可用的驱动安装包。请先执行③ 开始拉取驱动或手动下载。",

	// Running-process warning before download/install
	"warn_busy_procs":        "[WARN] 检测到以下程序可能正在占用显卡,建议先关闭再继续: %s",
	"popup_busy_title":       "安装前请检查显卡占用程序",
	"popup_busy_body":        "检测到以下可能使用显卡的程序：\r\n\r\n%s\r\n\r\n此列表按进程名称筛选，不代表已确认 GPU 占用。\r\n请先保存工作并正常退出算法、成像软件或浏览器。不要随意强制结束 NVIDIA 或系统服务。\r\n\r\n点击“取消”停止本次安装，关闭程序后重新点击安装。\r\n点击“确定”继续安装；可能需要重启。工具不会自动关闭这些程序。",
	"info_install_cancelled": "[INFO] 已取消本次安装，尚未执行本次 TDR 配置或启动安装器。请保存工作并关闭相关程序后重试。",
	"warn_busy_tip":          "[HINT] 成像软件 / 推理服务 / 浏览器(硬件加速) / 视频会议等会占用显卡,可能导致驱动安装失败或需重启。",

	// Manual-download popup
	"popup_manual_title": "下载多次失败",
	"popup_manual_body":  "已连续多次下载失败,可能触发了 NVIDIA 官方风控。\r\n\r\n是否打开 NVIDIA 官方驱动检索页,手动下载驱动?\r\nhttps://www.nvidia.com/en-us/drivers/\r\n\r\n下载到“下载”目录后,回到本工具点击【④ 执行驱动安装】即可自动识别安装。",

	// Close confirmation dialog
	"popup_close_title": "确认关闭",
	"popup_close_download": "当前正在下载驱动安装包。\r\n\r\n已下载的部分会保留在磁盘上，下次启动本工具可断点续传，不会真正丢失。\r\n\r\n确定要关闭吗？",
	"popup_close_install":  "当前正在静默安装驱动。\r\n\r\n强制关闭可能使驱动安装中断，导致安装不完整、显示异常甚至系统无法正常启动。\r\n\r\n除非工具已失去响应，建议等待安装完成（通常需 2-5 分钟）。\r\n\r\n确定要强制关闭吗？",

	// Window title states
	"popup_preflight_title": "确认一键全自动部署",
	"popup_preflight_body":  "即将执行一键全自动部署（自动下载并静默安装）：\r\n\r\n  当前驱动: v%s\r\n  目标驱动: v%s\r\n  清洁安装: %s\r\n  TDR 稳态配置: 跳过（无人值守模式不弹 UAC）\r\n\r\n安装过程中屏幕可能闪烁，完成后可能需要重启电脑。\r\n\r\n点击「取消」返回；点击「确定」开始部署。",
	"txt_yes":                "是",
	"txt_no":                 "否",
	"btn_tdr_restore":        "恢复 TDR 原始设置",
	"tdr_restore_none":       "未检测到 TDR 备份（从未修改过 TDR 设置）",
	"tdr_restore_ready":      "检测到 TDR 备份，可恢复原始注册表值",
	"info_tdr_restore_start": "[INFO] 正在恢复 TDR 原始注册表值...",
	"info_tdr_restore_ok":    "[SUCCESS] TDR 原始设置已恢复。若此前应用过 TDR 修改，恢复后建议重启电脑使原值生效。",
	"err_restore_fail":       "[ERROR] TDR 恢复失败: %v",
	"info_lang_switched":     "[INFO] 已切换到中文，上方历史日志保留原文。",
	"title_done": "完成 \u2713",

	// Open folder hint after download
	"info_open_folder": "[SAVE] 驱动存储目录: %s （已下载文件在此目录中）",

	// CLI
	"cli_no_auto_hint": "\n提示: 添加 --auto 参数可自动下载并安装此驱动。",
}

var enStrings = map[string]string{
	"network_query":    "[NETWORK] Requesting NVIDIA query service (%d/%d)...",
	"network_attempt":  "[NETWORK] Download source: %s (%d/%d)",
	"network_retry":    "[NETWORK] Retrying in %s...",
	"network_resume":   "[NETWORK] Resuming from %.2f MB.",
	"win_title":        "NVIDIA Official Driver Downloader & Deployer v1.0",
	"group_local":      "[ Local GPU & Driver Status ]",
	"group_match":      "[ NVIDIA Official Driver Match ]",
	"group_options":    "[ Deployment & Stability Options ]",
	"lbl_gpu_model":    "GPU Model:",
	"lbl_gpu_driver":   "Current Driver:",
	"lbl_gpu_baseline": "Baseline:",
	"lbl_match_model":  "Matched Model:",
	"lbl_match_ver":    "Latest Driver:",
	"lbl_match_size":   "Size / Released:",

	"btn_detect":   "① Detect GPU",
	"btn_query":    "② Query Driver",
	"btn_download": "③ Download",
	"btn_pause":    "⏸ Pause Download",
	"btn_resume":   "▶ Resume Download",
	"btn_install":  "④ Install Driver",
	"btn_stab":     "⑤ Apply Stability",
	"btn_auto":     "⚡ Auto Deploy All",
	"btn_lang":     "中文",
	"chk_clean":    "Clean install (-clean removes old driver leftovers)",
	"chk_tdr":      "TDR timeout guard (TdrDelay=15s)",

	"st_detecting":   "Detecting hardware...",
	"st_wait_detect": "Waiting for detection...",
	"st_baseline":    "Baseline >= %s",
	"st_wait_query":  "Waiting for query...",

	"log_banner1":   "=========================================================================",
	"log_title":     "  NVIDIA Official Driver Downloader & Deployer v1.0",
	"log_copyright": "  Copyright: Shanghai Ruiyu Biotech Co., Ltd.",
	"log_support":   "  Supports: NVIDIA GeForce / RTX / Quadro full series",
	"log_inst_log":   "  Install log location: C:\\ProgramData\\NVIDIA Corporation\\NVIDIA Installer2 (check here on failure)",

	"log_step_detect": "[1/4] Detecting local GPU and driver environment...",
	"log_step_query":  "[2/4] Connecting to NVIDIA official metadata database...",
	"log_step_down":   "[3/4] Downloading driver package from NVIDIA CDN (%s)...",
	"node_detect":     "① Detect",
	"node_query":      "② Query",
	"node_download":   "③ Download",
	"node_install":    "④ Install",
	"node_detail":     "%s %d%%",
	"node_install_elapsed": "④ Install Driver · %s elapsed · usually 2-5 min",
	"eta_remaining":   "%s left",
	"eta_installing":  "%s elapsed · usually 2-5 min",
	"log_step_inst":   "[4/4] Launching NVIDIA driver installer (clean: %v)...",

	// Step progress bar labels
	"info_paused":       "[PAUSE] Download paused. Click [Resume Download] to continue (partial data kept for resuming).",
	"info_resumed":      "[RESUME] Download resumed.",

	"err_detect_fail":  "[ERROR] GPU detection failed: %v",
	"err_no_gpu":       "No NVIDIA GPU detected",
	"warn_need_detect": "[WARN] Please run ① Detect GPU first!",
	"warn_need_query":  "[WARN] Please run ② Query Driver first!",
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

	"info_save_dir":      "[SAVE] Destination: %s",
	"info_progress":      "  -> Progress: %d%% (%.2f / %.2f MB) | Speed: %.2f MB/s",
	"err_down_fail":      "[ERROR] Driver download failed: %v",
	"info_down_ok":       "[SUCCESS] Download complete: %s",

	"info_tdr_apply":        "[OPTIMIZE] Applying system stability tweaks...",
	"warn_tdr":              "[WARN] Stability tweak warning: %v",
	"err_inst_fail":         "[ERROR] Failed to launch installer: %v",
	"err_inst_exit":         "[ERROR] Installer exited abnormally (code %d). Check the NVIDIA install log: C:\\ProgramData\\NVIDIA Corporation\\NVIDIA Installer2",
	"info_inst_ok":          "[SUCCESS] NVIDIA installer launched. Finish it in the popup, then reboot.",
	"info_inst_waiting":     "[WAIT] Silent install running, %s elapsed. Do not power off or reboot...",
	"info_inst_verified":    "[SUCCESS] Install verified; current driver version: %s. Reboot to finalize.",
	"info_inst_reboot":      "[SUCCESS] Silent install finished (exit code 1); reboot to activate the new driver.",
	"info_tdr_elevated":     "[TDR OPTIMIZED] TdrDelay/TdrDdiDelay = 15s applied with administrator rights.",
	"info_tdr_skipped_auto": "[HINT] One-click deploy stays fully unattended, so the TDR tweak (needs UAC) was skipped. Click ⑤ Apply Stability separately to apply it.",
	"info_uac_needed":       "[UAC] Installing a driver needs administrator rights. A Windows authorization prompt follows - click [Yes] to continue...",
	"info_auto_silent":      "[AUTO] One-click deploy: checks and confirms the target version first, then downloads and installs silently with zero interaction...",
	"info_auto_cancelled": "[INFO] Auto deploy cancelled before downloading or installing.",

	"warn_rate_limit":  "[HINT] Check the error above, network/proxy settings and disk space. Partial downloads are retained for resuming. Wait before retrying HTTP 429 responses.",
	"warn_manual_page": "[BACKUP] Fallback: download manually from NVIDIA's official driver page:\r\n         https://www.nvidia.com/en-us/drivers/",
	"warn_manual_tip":  "[TIP] On that page, search for the model shown above and download the matching driver (%s, v%s)\r\n         into your Downloads folder, then click ④ Install Driver - it will be detected automatically.",


	"info_stab_done": "[SUCCESS] Stability tweaks written to registry. Please reboot for TDR settings to take effect.",
	"dlg_pick_driver": "Select NVIDIA Driver Installer",
	"info_picked":     "[INFO] Local driver package selected: %s",
	"info_ask_pick":   "[INFO] No driver package found in Downloads. Please pick the installer file...",
	"err_no_pkg":      "[WARN] No usable driver package found. Run ③ Download first or download manually.",

	"warn_busy_procs":        "[WARN] These programs may be using the GPU; close them before continuing: %s",
	"popup_busy_title":       "Check GPU applications before installation",
	"popup_busy_body":        "These programs may be using the GPU:\r\n\r\n%s\r\n\r\nThis list is based on process names, not verified GPU activity.\r\nSave your work and exit algorithm, imaging or browser applications normally. Do not force-stop NVIDIA or system services indiscriminately.\r\n\r\nCancel stops this installation; close the applications, then click Install again.\r\nOK continues installation; a reboot may be needed. This tool will not close these programs automatically.",
	"info_install_cancelled": "[INFO] Installation cancelled before this operation applied TDR settings or launched the installer. Save your work, close relevant applications, then retry.",
	"warn_busy_tip":          "[HINT] Imaging software / inference services / browsers (hardware acceleration) / video-conferencing may hold the GPU and break installation or force a reboot.",

	"popup_manual_title": "Repeated Download Failures",
	"popup_manual_body":  "The download has failed several times in a row - NVIDIA's CDN may be rate-limiting.\r\n\r\nOpen NVIDIA's official driver page to download manually?\r\nhttps://www.nvidia.com/en-us/drivers/\r\n\r\nSave it to your Downloads folder, then click ④ Install Driver here - it will be detected automatically.",

	// Close confirmation dialog
	"popup_close_title": "Confirm Close",
	"popup_close_download": "Driver download is currently in progress.\r\n\r\nDownloaded parts are kept on disk and can be resumed next time without actual data loss.\r\n\r\nAre you sure you want to close?",
	"popup_close_install":  "Silent driver installation is currently running.\r\n\r\nForce closing may interrupt driver setup, leaving it broken, causing display issues, or preventing normal startup.\r\n\r\nUnless the tool has completely hung, please wait for installation to finish (usually 2-5 minutes).\r\n\r\nAre you sure you want to force close?",

	// Window title states
	"popup_preflight_title": "Confirm Auto Deploy",
	"popup_preflight_body":  "Ready to run one-click automated deploy (download and silent install):\r\n\r\n  Current Driver: v%s\r\n  Target Driver:  v%s\r\n  Clean Install:  %s\r\n  TDR Tweaks:     Skipped (no UAC in unattended mode)\r\n\r\nThe screen may flicker during installation, and a reboot may be needed afterwards.\r\n\r\nClick Cancel to go back; click OK to start deployment.",
	"txt_yes":                "Yes",
	"txt_no":                 "No",
	"btn_tdr_restore":        "Restore Original TDR",
	"tdr_restore_none":       "No TDR backup found (TDR settings have not been modified)",
	"tdr_restore_ready":      "TDR backup found; can restore original registry values",
	"info_tdr_restore_start": "[INFO] Restoring original TDR registry values...",
	"info_tdr_restore_ok":    "[SUCCESS] Original TDR settings restored. If TDR was previously applied, rebooting is recommended.",
	"err_restore_fail":       "[ERROR] TDR restore failed: %v",
	"info_lang_switched":     "[INFO] Language switched to English. Previous log entries are kept in original language.",
	"title_done": "Done \u2713",

	// Open folder hint after download
	"info_open_folder": "[SAVE] Saved to folder: %s (downloaded file is in this directory)",

	"cli_no_auto_hint": "\nRun with '--auto' to download and install this driver automatically.",
}
