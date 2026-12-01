package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func nuiLogColor(token uint32, t nui.Theme) ui.Color {
	switch token {
	case colError:
		return t.Error
	case colWarn:
		return t.Warning
	case colOK, colStepDone:
		return t.Success
	case colURL, colStepActive:
		return t.Primary
	case colStepPending:
		return t.Muted
	default:
		return t.Text
	}
}

// renderView 是 mygo 的声明式界面：每帧从状态构建控件，静态标签每次都调用 T()，
// 所以语言切换后无需逐个控件刷新。
func (app *GUIApp) renderView(c *ui.Context) {
	t := nui.App(c, app.nui.config)
	c.OnShortcut(ui.Cmd, ui.KeyL, func() { app.clearLog() })
	c.OnShortcut(ui.Cmd, ui.KeyF, func() {
		app.postTask(func() {
			app.nui.mainTab = "logs"
			app.focusSearch = true
		})
	})
	c.OnShortcut(ui.Cmd, ui.KeyEnter, func() {
		if !app.busy.Load() {
			app.startOperation(app.handleAuto)
		}
	})

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		app.renderHeader(c, t)
		nui.Separator(c.Key("header-separator"), t, nui.SeparatorOptions{})
		nui.Tabs(c.Key("main-tabs"), t, &app.nui.mainTab, []nui.TabItem{
			{
				ID:    "deploy",
				Label: T("tab_deploy"),
				Icon:  lucide.LayoutDashboard(),
				Content: func(tabContext *ui.Context, tabTheme nui.Theme) {
					app.renderDeployTab(tabContext, tabTheme)
				},
			},
			{
				ID:    "logs",
				Label: T("tab_logs"),
				Icon:  lucide.Logs(),
				Badge: fmt.Sprintf("%d", len(app.logLines)),
				Content: func(tabContext *ui.Context, tabTheme nui.Theme) {
					app.renderLogsTab(tabContext, tabTheme)
				},
			},
		}, nui.TabsOptions{
			Label:       T("main_navigation"),
			KeepMounted: true,
			Content:     nui.Set(true),
			Color:       nui.Primary,
		}).Grow(1).MinHeight(0)
		nui.Separator(c.Key("footer-separator"), t, nui.SeparatorOptions{})
		app.renderFooter(c, t)
		app.renderSettingsModal(c, t)
		app.renderAboutModal(c, t)
		app.renderConfirmationModal(c, t)
	})
}

func (app *GUIApp) renderHeader(c *ui.Context, t nui.Theme) {
	ui.Row(c).Padding(14, 18).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Icon(c.Key("app-mark"), lucide.ShieldCheck()).Size(24, 24).TextColor(t.Primary)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, T("win_title")).FontSize(17).FontWeight(650).TextColor(t.Highlighted).SingleLine()
			ui.Text(c, T("app_subtitle")).FontSize(12).TextColor(t.Muted).SingleLine()
		})
		state := T("state_ready")
		color := nui.Success
		icon := lucide.CircleCheck()
		if app.hasError.Load() {
			state = T("state_error")
			color = nui.Error
			icon = lucide.CircleX()
		} else if app.busy.Load() {
			state = T("state_running")
			color = nui.Info
			icon = lucide.Activity()
		}
		nui.Badge(c.Key("app-state"), t, state, nui.BadgeOptions{
			Color: color, Variant: nui.Soft, Leading: icon,
		})
	})
}

func (app *GUIApp) renderDeployTab(c *ui.Context, t nui.Theme) {
	ui.Scroll(c).Grow(1).FillWidth().Padding(14, 16).Children(func() {
		ui.Column(c).Gap(12).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
				app.renderLocalStatusCard(c, t)
				app.renderMatchedStatusCard(c, t)
			})
			app.renderOptionsCard(c, t)
			if app.lastError != "" {
				nui.Alert(c.Key("operation-error"), t, nui.AlertOptions{
					Title:       T("state_error"),
					Description: app.lastError,
					Color:       nui.Error,
					Variant:     nui.Subtle,
					Icon:        lucide.TriangleAlert(),
					Orientation: nui.Set(nui.Horizontal),
					Actions: func() {
						nui.Button(c.Key("retry-operation"), t, T("btn_retry"), nui.ButtonOptions{
							Size: nui.SM, Variant: nui.Soft, Color: nui.Error, Leading: lucide.RotateCw(),
						}).OnClick(app.retryLast)
						nui.Button(c.Key("dismiss-operation-error"), t, T("btn_dismiss"), nui.ButtonOptions{
							Size: nui.SM, Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.X(),
						}).OnClick(app.dismissError)
					},
				})
			}
			app.renderProgressCard(c, t)
		})
	})
}

func (app *GUIApp) renderLocalStatusCard(c *ui.Context, t nui.Theme) {
	statusColor := nui.Neutral
	statusIcon := lucide.Monitor()
	if app.gpuDetected {
		if app.gpuNeedsUpgrade {
			statusColor = nui.Error
			statusIcon = lucide.TriangleAlert()
		} else {
			statusColor = nui.Success
			statusIcon = lucide.CircleCheck()
		}
	}
	nui.Card(c.Key("local-status-card"), t, nui.CardOptions{
		Title: T("group_local"), Variant: nui.Outline,
	}, func() {
		ui.Column(c).Gap(8).Children(func() {
			app.renderInfoLine(c, t, "gpu-model", T("lbl_gpu_model"), app.gpuName, t.Text)
			app.renderInfoLine(c, t, "gpu-driver", T("lbl_gpu_driver"), app.gpuDriver, t.Text)
			nui.Badge(c.Key("gpu-baseline"), t, app.gpuStatus, nui.BadgeOptions{
				Color: statusColor, Variant: nui.Soft, Leading: statusIcon,
			}).AlignSelf(ui.Start)
		})
	}).Grow(1).MinWidth(0)
}

func (app *GUIApp) renderMatchedStatusCard(c *ui.Context, t nui.Theme) {
	nui.Card(c.Key("matched-status-card"), t, nui.CardOptions{
		Title: T("group_match"), Variant: nui.Outline,
	}, func() {
		ui.Column(c).Gap(8).Children(func() {
			app.renderInfoLine(c, t, "match-model", T("lbl_match_model"), app.matchModel, t.Text)
			app.renderInfoLine(c, t, "match-version", T("lbl_match_ver"), app.matchVer, t.Primary)
			app.renderInfoLine(c, t, "match-size", T("lbl_match_size"), app.matchSize, t.Text)
		})
	}).Grow(1).MinWidth(0)
}

func (app *GUIApp) renderInfoLine(c *ui.Context, t nui.Theme, key, label, value string, color ui.Color) {
	ui.Column(c.Key(key)).Gap(2).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.Muted)
		valueText := ui.Text(c.Key("value"), value).FontSize(13).TextColor(color).SingleLine().Selectable()
		nui.Tooltip(c.Key("value-tooltip"), t, valueText, value, nui.TooltipOptions{})
	})
}

func (app *GUIApp) renderOptionsCard(c *ui.Context, t nui.Theme) {
	nui.Card(c.Key("deploy-options-card"), t, nui.CardOptions{
		Title: T("group_options"), Variant: nui.Soft,
	}, func() {
		ui.Column(c).Gap(10).Children(func() {
			ui.Row(c).Wrap().Gap(16).AlignItems(ui.Start).Children(func() {
				nui.Switch(c.Key("clean-install"), t, &app.nui.cleanInstall, nui.SwitchOptions{
					Label: T("chk_clean"), Color: nui.Primary,
					OnChange: func(value bool) { app.cleanInstall.Store(value) },
				})
				nui.Switch(c.Key("tdr-enabled"), t, &app.nui.tdrEnabled, nui.SwitchOptions{
					Label: T("chk_tdr"), Color: nui.Primary,
					OnChange: func(value bool) { app.tdrEnabled.Store(value) },
				})
			})
			ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				app.nuiButton(c, t, "apply-stability", T("btn_stab"), T("tip_apply_stability"), nui.ButtonOptions{
					Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.Wrench(),
					Disabled: !app.controlsEnabled || app.busy.Load(),
				}, func() { app.startOperation(app.handleStability) })
				app.nuiButton(c, t, "restore-tdr", T("btn_tdr_restore"), app.tdrState, nui.ButtonOptions{
					Variant: nui.Outline, Color: nui.Warning, Leading: lucide.RotateCcw(),
					Disabled: !app.tdrRestoreReady || app.busy.Load(),
				}, func() { app.startOperation(app.handleRestoreTDR) })
				nui.Badge(c.Key("tdr-state"), t, app.tdrState, nui.BadgeOptions{
					Color: nui.Neutral, Variant: nui.Subtle,
				})
			})
		})
	})
}

func (app *GUIApp) renderProgressCard(c *ui.Context, t nui.Theme) {
	nui.Card(c.Key("progress-card"), t, nui.CardOptions{
		Title: T("lbl_progress"), Variant: nui.Outline,
	}, func() {
		ui.Column(c).Gap(12).Children(func() {
			app.mu.Lock()
			hasGPU := app.detectedGPU != nil
			hasDriver := app.driverInfo != nil
			app.mu.Unlock()
			ui.Row(c).Gap(8).Children(func() {
				app.renderStep(c, t, 0, T("btn_step_detect"), "", lucide.Scan(), false, app.handleDetect)
				app.renderStep(c, t, 1, T("btn_step_query"), T("prereq_need_detect"), lucide.PackageSearch(), !hasGPU, app.handleQuery)
				app.renderStep(c, t, 2, T("btn_step_download"), T("prereq_need_query"), lucide.HardDriveDownload(), !hasDriver, app.handleDownload)
				app.renderStep(c, t, 3, T("btn_step_install"), T("tip_install_driver"), lucide.Upload(), false, app.handleInstall)
			})
			ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				nui.Button(c.Key("auto-deploy"), t, T("btn_auto"), nui.ButtonOptions{
					Variant: nui.Solid, Color: nui.Primary, Leading: lucide.Rocket(),
					Disabled: !app.controlsEnabled || app.busy.Load(), Block: true,
				}).Grow(1).OnClick(func() { app.startOperation(app.handleAuto) })
				if app.downloadControl.Load() != nil {
					app.nuiButton(c, t, "cancel-download", T("btn_cancel_op"), T("tip_cancel_download"), nui.ButtonOptions{
						Variant: nui.Soft, Color: nui.Error, Leading: lucide.CircleStop(),
					}, app.cancelDownload)
				} else if app.installPhase.Load() {
					app.nuiButton(c, t, "cancel-install", T("btn_cancel_op"), T("cancel_install_hint"), nui.ButtonOptions{
						Variant: nui.Soft, Color: nui.Neutral, Leading: lucide.Ban(), Disabled: true,
					}, func() {})
				}
				if app.pauseVisible {
					icon := lucide.Pause()
					if app.downloadPaused.Load() {
						icon = lucide.Play()
					}
					app.nuiButton(c, t, "pause-download", app.pauseLabel, T("tip_pause_download"), nui.ButtonOptions{
						Variant: nui.Outline, Color: nui.Neutral, Leading: icon,
					}, app.togglePauseDownload)
				}
			})
		})
	})
}

func (app *GUIApp) renderStep(c *ui.Context, t nui.Theme, idx int, label, tip string, icon *ui.SVG, blocked bool, operation func()) {
	state := app.stepStateOf(idx)
	color := nui.Neutral
	if state == stepActive {
		color = nui.Primary
	} else if state == stepDone {
		color = nui.Success
	}
	displayLabel := stepGlyph(state) + label
	if state == stepActive {
		if pct := app.stepPctOf(idx); pct > 0 {
			displayLabel += fmt.Sprintf(" %d%%", pct)
		}
	}
	if tip == "" {
		tip = app.stepBaseOf(idx)
	}
	ui.Column(c.Key(fmt.Sprintf("step-%d", idx))).Grow(1).MinWidth(0).Gap(5).Children(func() {
		button := nui.Button(c.Key("button"), t, displayLabel, nui.ButtonOptions{
			Variant: nui.Soft, Color: color, Leading: icon, Block: true,
			Disabled: !app.controlsEnabled || app.busy.Load() || blocked,
		}).FillWidth()
		button.OnClick(func() { app.startOperation(operation) })
		nui.Tooltip(c.Key("tooltip"), t, button, tip, nui.TooltipOptions{})
		fill := app.segmentFill(idx)
		nui.Progress(c.Key("progress"), t, fill*100, nui.ProgressOptions{
			Label: label, Max: nui.Set(float64(100)), Color: color, Indeterminate: fill < 0, Size: nui.SM,
		}).FillWidth()
	})
}

func (app *GUIApp) nuiButton(c *ui.Context, t nui.Theme, key, label, tip string, options nui.ButtonOptions, onClick func()) ui.Element {
	button := nui.Button(c.Key(key), t, label, options).OnClick(onClick)
	if tip != "" {
		nui.Tooltip(c.Key(key+"-tooltip"), t, button, tip, nui.TooltipOptions{})
	}
	return button
}

func (app *GUIApp) renderLogsTab(c *ui.Context, t nui.Theme) {
	ui.Column(c).Grow(1).MinHeight(0).Padding(12, 16).Gap(10).Children(func() {
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			search := nui.Input(c.Key("log-search"), t, &app.logSearch, nui.InputOptions{
				Placeholder: T("log_search_placeholder"), Clearable: true, Leading: lucide.Search(),
				Style: func(_ ui.Element, editor ui.Element, _ ui.Element, _ ui.Element) {
					if app.focusSearch {
						editor.Focus()
						app.focusSearch = false
					}
				},
			}).Grow(1).MinWidth(260)
			nui.Tooltip(c.Key("log-search-tooltip"), t, search, T("tip_search_logs"), nui.TooltipOptions{Kbds: []string{"CmdOrCtrl", "F"}})
			nui.Select(c.Key("log-level"), t, &app.nui.logLevelValue, &app.nui.logLevelSelect, nui.SelectOptions{
				Label: T("log_level_label"), Leading: lucide.List(),
				OnChange: func() {
					switch app.nui.logLevelValue {
					case "all":
						app.logLevel = 0
					case "warn":
						app.logLevel = 1
					case "error":
						app.logLevel = 2
					default:
						// 选项值只来自固定 SetOptions 列表，理论不可达；
						// 兜底回退到「全部」并记日志，不 panic 退出应用。
						bad := app.nui.logLevelValue
						app.nui.logLevelValue = "all"
						app.logLevel = 0
						app.appendLog("未知日志级别 " + bad + "，已回退为全部")
					}
				},
			}).Width(190)
			app.nuiButton(c, t, "open-download-dir", T("btn_open_dir"), T("lbl_download_dir"), nui.ButtonOptions{
				Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.FolderOpen(),
			}, app.openDownloadDir)
			app.nuiButton(c, t, "copy-log", T("btn_copy_log"), T("tip_copy_log"), nui.ButtonOptions{
				Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.Copy(),
			}, app.copyLog)
			app.nuiButton(c, t, "clear-log", T("btn_clear_log"), T("tip_clear_log"), nui.ButtonOptions{
				Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.Eraser(),
			}, app.clearLog)
			app.nuiButton(c, t, "export-log", T("btn_export_log"), T("tip_export_log"), nui.ButtonOptions{
				Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.FileDown(),
			}, func() { go app.exportLog() })
		})

		visible := app.filteredLogs()
		ui.List(c.Key("log-list"), &app.logList, len(visible), func(i int) {
			line := visible[i]
			row := ui.Text(c.Key(fmt.Sprintf("log-%d", line.id)), line.at.Format("15:04:05")+"  "+line.text).
				TextColor(nuiLogColor(line.token, t)).FontSize(12).Font(t.MonoFont).Selectable()
			row.ContextMenu(func(menu *ui.Menu) {
				if menu.Item(T("menu_copy_line")).Chosen() {
					app.copyLogLine(line)
				}
				if menu.Item(T("menu_copy_all")).Chosen() {
					app.copyLog()
				}
			})
		}).Grow(1).Shrink(0).MinHeight(240).Background(t.MutedBackground).
			Border(1, t.Border).Radius(t.Radius).Padding(10).KeepScrollbars(true)
	})
}

func (app *GUIApp) renderFooter(c *ui.Context, t nui.Theme) {
	ui.Row(c).Padding(9, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		privilege := T("privilege_user")
		if app.elevated {
			privilege = T("privilege_admin")
		}
		nui.Badge(c.Key("footer-version"), t, fmt.Sprintf("v%s · %s", appVersion, privilege), nui.BadgeOptions{
			Color: nui.Neutral, Variant: nui.Subtle,
		})
		if app.downloadControl.Load() != nil {
			if app.downloadPaused.Load() {
				nui.Badge(c.Key("footer-download-paused"), t, T("state_paused"), nui.BadgeOptions{Color: nui.Warning, Variant: nui.Soft})
			} else {
				speed := float64(app.dlSpeedKB.Load()) / 1024
				remain := time.Duration(app.dlRemainSec.Load()) * time.Second
				nui.Badge(c.Key("footer-download"), t, fmt.Sprintf(T("footer_download"), fmt.Sprintf("%.1f MB/s", speed), formatDuration(remain)), nui.BadgeOptions{
					Color: nui.Info, Variant: nui.Soft,
				})
			}
		}
		ui.Spacer(c)
		settingsButton := nui.Button(c.Key("open-settings"), t, T("btn_settings"), nui.ButtonOptions{
			Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.Settings(),
		}).Bind(&app.nui.settingsTrigger).OnClick(func() { app.settingsOpen = true })
		nui.Tooltip(c.Key("open-settings-tooltip"), t, settingsButton, T("settings_title"), nui.TooltipOptions{})
		aboutButton := nui.Button(c.Key("open-about"), t, T("btn_about"), nui.ButtonOptions{
			Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.Info(),
		}).Bind(&app.nui.aboutTrigger).OnClick(func() { app.aboutOpen = true })
		nui.Tooltip(c.Key("open-about-tooltip"), t, aboutButton, T("btn_about"), nui.TooltipOptions{})
		nui.Select(c.Key("language-select"), t, &app.nui.languageValue, &app.nui.languageSelect, nui.SelectOptions{
			Label: T("lbl_lang"), Leading: lucide.Languages(),
			// busy（下载/安装）期间 switchLanguage 会拒绝切换；禁用选择器，
			// 避免绑定值已变而界面语言未变、两者长期脱钩（#675）。
			Disabled: app.busy.Load(),
			OnChange: func() {
				switch Lang(app.nui.languageValue) {
				case LangZH:
					app.switchLanguage(LangZH)
				case LangEN:
					app.switchLanguage(LangEN)
				default:
					// 选项值只来自固定 SetOptions 列表，理论不可达；
					// 兜底复位为当前实际语言并记日志，不 panic 退出应用。
					bad := app.nui.languageValue
					app.refreshNuxtOptions()
					app.appendLog("未知界面语言 " + bad + "，已复位为当前语言")
				}
			},
		}).Width(150)
	})
}

func (app *GUIApp) renderSettingsModal(c *ui.Context, t nui.Theme) {
	nui.ModalWithOptions(c.Key("settings-modal"), t, &app.settingsOpen, nui.ModalOptions{
		Title:       T("settings_title"),
		Description: T("settings_description"),
		Width:       nui.Set(float32(640)),
		ReturnFocus: &app.nui.settingsTrigger,
		OnClose: func() {
			if app.proxyDirty || app.speedLimitDirty {
				app.closeSettings()
			}
		},
		Footer: func(footerContext *ui.Context, inner nui.Theme) {
			nui.Button(footerContext.Key("reset-settings"), inner, T("btn_reset_settings"), nui.ButtonOptions{
				Variant: nui.Ghost, Color: nui.Error, Leading: lucide.RotateCcw(),
			}).OnClick(app.resetSettings)
			nui.Button(footerContext.Key("test-proxy"), inner, T("btn_test_proxy"), nui.ButtonOptions{
				Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.Activity(),
			}).OnClick(app.testProxy)
			nui.Button(footerContext.Key("close-settings"), inner, T("btn_close"), nui.ButtonOptions{
				Variant: nui.Solid, Color: nui.Primary,
			}).OnClick(app.closeSettings)
		},
	}, func(inner nui.Theme) {
		ui.Column(c).Gap(14).Children(func() {
			nui.FormField(c.Key("download-directory-field"), inner, nui.FormFieldOptions{
				Label: T("lbl_download_dir"), Help: app.downloadDir,
			}, func(fieldTheme nui.Theme) {
				ui.Row(c).Gap(8).Children(func() {
					nui.Input(c.Key("download-directory"), fieldTheme, &app.downloadDir, nui.InputOptions{
						ReadOnly: true, Leading: lucide.Folder(), Label: T("lbl_download_dir"),
					}).Grow(1)
					nui.Button(c.Key("browse-download-directory"), fieldTheme, T("btn_browse"), nui.ButtonOptions{
						Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.FolderOpen(),
					}).OnClick(func() { go app.browseDownloadDir() })
					nui.Button(c.Key("open-download-directory"), fieldTheme, T("btn_open_dir"), nui.ButtonOptions{
						Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.ExternalLink(),
					}).OnClick(app.openDownloadDir)
				})
			})
			nui.FormField(c.Key("proxy-mode-field"), inner, nui.FormFieldOptions{Label: T("proxy_mode_label")}, func(fieldTheme nui.Theme) {
				nui.Select(c.Key("proxy-mode"), fieldTheme, &app.proxyMode, &app.nui.proxyModeSelect, nui.SelectOptions{
					Leading:  lucide.SlidersHorizontal(),
					OnChange: func() { app.proxyDirty = true },
				}).FillWidth()
			})
			nui.FormField(c.Key("proxy-address-field"), inner, nui.FormFieldOptions{
				Label: T("lbl_proxy"), Help: T("proxy_placeholder"), Disabled: app.proxyMode != "manual",
			}, func(fieldTheme nui.Theme) {
				ui.Row(c).Gap(8).Children(func() {
					nui.Input(c.Key("proxy-address"), fieldTheme, &app.proxyInput, nui.InputOptions{
						Placeholder: T("proxy_placeholder"), Clearable: true,
						OnChange: func(string) { app.proxyDirty = true },
					}).Grow(1)
					nui.Button(c.Key("save-proxy"), fieldTheme, T("btn_save"), nui.ButtonOptions{
						Variant: nui.Soft, Color: nui.Primary, Leading: lucide.Save(),
						Disabled: !app.proxyDirty,
					}).OnClick(app.saveProxy)
				})
			})
			nui.FormField(c.Key("speed-limit-field"), inner, nui.FormFieldOptions{
				Label: T("lbl_speed_limit"), Help: T("speed_limit_placeholder"),
			}, func(fieldTheme nui.Theme) {
				ui.Row(c).Gap(8).Children(func() {
					nui.Input(c.Key("speed-limit"), fieldTheme, &app.speedLimitInput, nui.InputOptions{
						Placeholder: T("speed_limit_placeholder"), Clearable: true, Leading: lucide.Gauge(),
						OnChange: func(string) { app.speedLimitDirty = true },
					}).Grow(1)
					nui.Button(c.Key("save-speed-limit"), fieldTheme, T("btn_save"), nui.ButtonOptions{
						Variant: nui.Soft, Color: nui.Primary, Leading: lucide.Save(),
						Disabled: !app.speedLimitDirty,
					}).OnClick(app.saveSpeedLimit)
				})
			})
			nui.Switch(c.Key("close-to-tray"), inner, &app.closeToTray, nui.SwitchOptions{
				Label: T("chk_close_to_tray"), Color: nui.Primary,
				OnChange: func(value bool) { SaveCloseToTray(value) },
			})
		})
	})
}

func (app *GUIApp) renderAboutModal(c *ui.Context, t nui.Theme) {
	nui.ModalWithOptions(c.Key("about-modal"), t, &app.aboutOpen, nui.ModalOptions{
		Title:       T("win_title"),
		Description: fmt.Sprintf(T("about_version"), appVersion, BaselineVersion),
		Width:       nui.Set(float32(640)),
		ReturnFocus: &app.nui.aboutTrigger,
		Footer: func(footerContext *ui.Context, inner nui.Theme) {
			nui.Button(footerContext.Key("check-driver-update"), inner, T("btn_check_update"), nui.ButtonOptions{
				Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.RefreshCw(), Loading: app.updateChecking.Load(),
			}).OnClick(app.checkDriverUpdate)
			nui.Button(footerContext.Key("check-app-update"), inner, T("btn_check_app_update"), nui.ButtonOptions{
				Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.Download(),
			}).OnClick(updater.CheckForUpdates)
			nui.Button(footerContext.Key("close-about"), inner, T("btn_close"), nui.ButtonOptions{
				Variant: nui.Solid, Color: nui.Primary,
			}).OnClick(func() { app.aboutOpen = false })
		},
	}, func(inner nui.Theme) {
		ui.Column(c).Gap(12).Children(func() {
			nui.Alert(c.Key("about-runtime"), inner, nui.AlertOptions{
				Title: T("about_components_label"), Description: T("about_components"),
				Color: nui.Info, Variant: nui.Subtle, Icon: lucide.Cpu(),
			})
			app.renderAboutPath(c, inner, "about-download", T("lbl_download_dir"), app.downloadDir)
			app.renderAboutPath(c, inner, "about-log", T("lbl_log_dir"), logDir())
			app.renderAboutPath(c, inner, "about-installer-log", T("lbl_installer_log"), installerLogDir)
			app.renderInfoLine(c, inner, "about-last-result", T("lbl_last_result"), app.lastResultText(), inner.Text)
			app.renderInfoLine(c, inner, "about-shortcuts", T("about_shortcuts_label"), T("about_shortcuts"), inner.Text)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, T("about_driver_page_label")).FontSize(12).TextColor(inner.Muted)
				nui.Button(c.Key("open-driver-page"), inner, "nvidia.cn/Download", nui.ButtonOptions{
					Variant: nui.LinkVariant, Color: nui.Primary, Trailing: lucide.SquareArrowOutUpRight(),
				}).OnClick(func() {
					if err := mygo.Shell.OpenExternal("https://www.nvidia.cn/Download/index.aspx"); err != nil {
						app.appendLog(fmt.Sprintf(T("err_open_url"), err))
					}
				})
			})
			ui.Text(c, T("about_copyright")).FontSize(12).TextColor(inner.Muted)
		})
	})
}

func (app *GUIApp) renderAboutPath(c *ui.Context, t nui.Theme, key, label, path string) {
	ui.Row(c.Key(key)).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, label).FontSize(11).TextColor(t.Muted)
			pathText := ui.Text(c.Key("path"), path).FontSize(12).TextColor(t.Text).SingleLine().Selectable()
			nui.Tooltip(c.Key("path-tooltip"), t, pathText, path, nui.TooltipOptions{})
		})
		nui.Button(c.Key("open"), t, T("btn_open_dir"), nui.ButtonOptions{
			Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.ExternalLink(),
		}).OnClick(func() { app.openPath(path) })
	})
}

func (app *GUIApp) renderConfirmationModal(c *ui.Context, t nui.Theme) {
	request := app.nui.confirm
	options := nui.ModalOptions{
		CloseButton: nui.Set(false),
		Dismissible: nui.Set(true),
		Width:       nui.Set(float32(560)),
		OnClose: func() {
			if app.nui.confirm != nil {
				app.resolveConfirmation(confirmCancel)
			}
		},
	}
	if request != nil {
		options.Title = request.title
		options.Footer = func(footerContext *ui.Context, inner nui.Theme) {
			if request.secondaryLabel != "" {
				nui.Button(footerContext.Key("secondary"), inner, request.secondaryLabel, nui.ButtonOptions{
					Variant: nui.Outline, Color: nui.Neutral,
				}).OnClick(func() { app.resolveConfirmation(confirmSecondary) })
			}
			nui.Button(footerContext.Key("cancel"), inner, request.cancelLabel, nui.ButtonOptions{
				Variant: nui.Ghost, Color: nui.Neutral,
			}).OnClick(func() { app.resolveConfirmation(confirmCancel) })
			primaryColor := nui.Primary
			if request.danger {
				primaryColor = nui.Error
			}
			nui.Button(footerContext.Key("primary"), inner, request.primaryLabel, nui.ButtonOptions{
				Variant: nui.Solid, Color: primaryColor,
			}).OnClick(func() { app.resolveConfirmation(confirmPrimary) })
		}
	}
	nui.ModalWithOptions(c.Key("confirmation-modal"), t, &app.nui.confirmOpen, options, func(inner nui.Theme) {
		if request == nil {
			return
		}
		ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
			ui.Icon(c.Key("confirmation-icon"), lucide.TriangleAlert()).Size(24, 24).TextColor(inner.Warning).Shrink(0)
			ui.Text(c, request.message).FontSize(inner.FontSize).TextColor(inner.Text).Selectable()
		})
	})
}
