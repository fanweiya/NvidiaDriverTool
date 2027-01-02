<div align="center">

<img src="resources/icon.png" width="96" height="96" alt="NvidiaDriverTool">

# NvidiaDriverTool

**为 NVIDIA 显卡查找适用的 Windows 驱动**<br>
查看已安装版本，下载安装包，或通过命令行自动部署。

[![最新版本](https://img.shields.io/github/v/release/fanweiya/NvidiaDriverTool?color=2563eb)](https://github.com/fanweiya/NvidiaDriverTool/releases/latest)
[![下载量](https://img.shields.io/github/downloads/fanweiya/NvidiaDriverTool/total)](https://github.com/fanweiya/NvidiaDriverTool/releases)
[![收藏数](https://img.shields.io/github/stars/fanweiya/NvidiaDriverTool?style=flat)](https://github.com/fanweiya/NvidiaDriverTool/stargazers)
[![CI](https://img.shields.io/github/actions/workflow/status/fanweiya/NvidiaDriverTool/ci.yml?branch=main&label=CI)](https://github.com/fanweiya/NvidiaDriverTool/actions/workflows/ci.yml)
<br>
[![Windows x64](https://img.shields.io/badge/Windows-x64-0078D4)](https://github.com/fanweiya/NvidiaDriverTool/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/fanweiya/NvidiaDriverTool?logo=go&logoColor=white)](go.mod)
[![许可证](https://img.shields.io/badge/license-MIT-15803d)](LICENSE)

[English](README.md) · **简体中文** &nbsp; | &nbsp; [下载 EXE](https://github.com/fanweiya/NvidiaDriverTool/releases/latest/download/NvidiaDriverTool.exe) · [安装包与便携版](https://github.com/fanweiya/NvidiaDriverTool/releases/latest) · [更新日志](CHANGELOG.md)

</div>

## 查询显卡驱动

1. 在 Windows x64 上下载并运行 **NvidiaDriverTool.exe**。界面可以切换简体中文和英文。
2. 检测本机显卡，核对识别出的型号与当前驱动版本。
3. 查询 NVIDIA 驱动目录，查看匹配的产品、驱动分支、版本、发布日期和安装包大小。
4. 可以只下载安装包留待以后使用，也可以在停止显卡计算任务后启动安装。

本工具由独立开发者维护，驱动来自 NVIDIA。支持 Studio 驱动的 GeForce 型号会查询 Studio 分支，并核对返回的驱动类型。专业显卡根据型号查询工作站或数据中心对应的驱动。

## 命令行

在程序目录中运行以下命令。第一条只查询本机显卡与可用驱动，第二条仅下载指定型号的安装包。

```powershell
.\NvidiaDriverTool.exe --cli --lang zh
.\NvidiaDriverTool.exe --gpu "RTX 4000 Ada" --download-only
```

| 参数 | 用途 |
| --- | --- |
| `--cli` | 检测本机显卡并输出匹配的驱动信息 |
| `--gpu "型号"` | 按指定型号查询，跳过本机显卡检测 |
| `--download-only` | 下载安装包，输出文件路径后退出 |
| `--lang en` 或 `--lang zh` | 设置界面和日志语言，并保存语言选择 |
| `--selftest` | 检查界面、显卡占用进程和中英文翻译条目数量 |
| `--auto` | 自动检测、下载、设置 TDR 超时并启动驱动清洁安装 |
| `--silent` | 与 `--auto` 配合使用，要求安装程序静默执行 |
| `--tdr-only` / `--tdr-restore` | 单独修改超时设置或从备份恢复原值 |

**使用自动安装前请保存工作并停止显卡计算任务。** `--auto` 会修改 Windows 设置并执行清洁安装。TDR 设置会备份注册表中的 `TdrDelay` 和 `TdrDdiDelay` 原值，再将两项设为 15 秒。修改注册表需要管理员权限，安装完成后可能需要重启。只需下载安装包时请使用 `--download-only`，可以同时指定 `--gpu`。

## 下载与诊断

- 设置中可以更换下载目录、设置限速，并选择跟随系统、直连或手动代理。设置面板提供连接测试。
- 下载器会尝试 NVIDIA 的区域站点和全球站点。保留未完成的下载文件及其配套记录，可以继续下载。
- 日志面板支持按关键字和级别筛选、复制选中内容或导出日志。本地日志保存在 `%LOCALAPPDATA%\NvidiaDriverTool\logs`。
- 托盘菜单可以重新打开窗口或退出程序。设置中可以选择关闭窗口时是否最小化到托盘。

## 工具自身更新

在 [Releases](https://github.com/fanweiya/NvidiaDriverTool/releases) 选择带版本号的 `-portable.zip` 或安装包，可使用签名更新功能。应用更新服务分发工具本身，驱动查询和下载使用 NVIDIA 的服务器。

MyGo 更新器会在后台检查新版本，并校验完整更新包的 Ed25519 签名。如需关闭定期检查，请将 `%APPDATA%\NVIDIA Driver Tool\updater.json` 中的 `automaticChecks` 设为 `false`，保留其他字段。

## 构建与测试

在 Windows x64 上安装 [go.mod](go.mod) 指定的 Go 版本。本地构建可以运行图形界面和命令行查询。

```powershell
go test -count=1 ./...
go build -trimpath -ldflags "-s -w -H windowsgui" -o NvidiaDriverTool.exe .
.\NvidiaDriverTool.exe --selftest
```

[detector.go](detector.go) 识别显卡，[api.go](api.go) 匹配产品，[download_engine.go](download_engine.go) 管理下载，[installer.go](installer.go) 启动安装程序，[optimizer.go](optimizer.go) 备份和恢复 TDR 设置。本地构建无需私钥。推送与版本号匹配的标签后，[发布流程](.github/workflows/release.yml) 仅在签名步骤读取 `update-signing` 环境中的项目专用 Ed25519 私钥，签署更新清单和完整包，自动发布到 GitHub Releases。

检查更新和下载完整包时优先直连 GitHub Releases。下载或验证失败时，依次通过 gh-proxy.com 和 gh-proxy.org 读取同一份公开文件。程序会验证清单签名，并在安装前校验完整包。旧版通过原地址获取过渡更新，安装后重启即可。

CI 额度路由：spending limit/budget 耗尽属额度耗尽、切 240；付款失败/卡异常不切；判定失败/超时默认 route=hosted，不挂发布链。

## 许可证

[MIT](LICENSE)
