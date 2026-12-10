# NVIDIA 官方驱动下载与部署工具 (NvidiaDriverTool)

[![Go](https://img.shields.io/badge/Language-Go%201.27.3+-00ADD8?style=flat&logo=go)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-Windows%20x64-0078D6?style=flat&logo=windows)](https://microsoft.com)
[![Architecture](https://img.shields.io/badge/Subsystem-mygo%20native%20UI%20%2F%20CLI-success)](#)
[![Dependencies](https://img.shields.io/badge/Dependencies-Zero%20External%20DLLs-brightgreen)](#)
[![License](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

专为**高内涵显微成像、工业视觉分析与深度学习科研/生产环境**打造的高稳定性独立显卡驱动拉取与自动化部署工具。

**纯 Go + mygo 原生 UI 研发**，无需 Python、无需外部 DLL 运行库、无需 WebView2 / Electron / Chrome 浏览器驱动，无 cgo，双击单文件即可运行。

---

## 目录

- [核心特性](#核心特性)
- [支持硬件范围](#支持硬件范围)
- [界面与使用指南](#界面与使用指南)
  - [1. 图形界面 (GUI) 模式](#1-图形界面-gui-模式)
  - [2. 命令行 (CLI) 自动化模式](#2-命令行-cli-自动化模式)
- [系统防崩溃稳态优化 (TDR)](#系统防崩溃稳态优化-tdr)
- [源码结构与模块职责](#源码结构与模块职责)
- [编译与构建指南](#编译与构建指南)
- [常见问题与安全提示](#常见问题与安全提示)
- [自动更新与网络行为说明](#自动更新与网络行为说明)

---

## 核心特性

1. **全链路官方原生直连**：
   - 内置解析 NVIDIA 官方 23,000+ 产品元数据库，精准匹配硬件架构与驱动发布。
   - **消费级 GeForce 卡**：严格锁定 **Studio DCH** 创意/科研长期稳定版，确保 API 严格校验，杜绝自动回退到频繁更新的 Game Ready 驱动。
   - **工作站与企业级计算卡**：自动匹配 **Quadro / Enterprise Certified Production Branch (生产分支/长期稳定版)** 认证驱动。
2. **多节点故障切换与断点续传**：
   - 优先拉取 NVIDIA 中国区镜像节点，异常时自动平滑切换至全球及美国官方 CDN。
   - 针对瞬时网络抖动自动实施指数退避重试（遵循官方 `Retry-After` 限流协议）。
   - 完备的断点续传机制（保留 `.downloading` 与校验配置），支持窗口随时暂停/恢复或下次重新拉取。
   - 智能下载完整性校验：核对标头与二进制特征，自动剔除重定向网页异常。
3. **mygo 原生 UI 架构**：
   - 界面由 mygo 在 GPU 上绘制（Windows 使用 Direct3D 11），不启动网页视图，启动极速、内存占用低。
   - 声明式界面自动跟随系统明暗主题与高 DPI 缩放，日志按语义着色、可选中复制、自动跟随末尾。
   - 无障碍树暴露全部控件与分组，屏幕阅读器可读取。
   - 通知区域托盘图标提供「显示主窗口 / 退出」，托盘提示随任务栏进度同步；设置里可开启「关闭时最小化到托盘」。
4. **系统防崩溃稳态增强 (TDR Tuning)**：
   - 针对长时间跑大模型推理或复杂 3D 渲染易触发的驱动超时，提供一键写入 `TdrDelay = 15s` 与 `TdrDdiDelay = 15s` 容差保护，自动备份原始注册表值。
5. **智能运行态探测**：
   - 部署前自动探测并警示正在独占 GPU 的前台程序（如实时成像软件、推理服务、浏览器等），避免安装过程中出现设备锁死。
6. **中英双语无缝切换**：
   - 内置 222 键的国际化（i18n），中英文案一一对应，语言偏好持久化，运行时一键热切换界面与日志语言。
7. **可诊断的运行日志**：
   - 每行带时间戳，按级别着色；支持关键字搜索、级别过滤、一键清空与导出。
   - 日志同时写入 `%LOCALAPPDATA%\NvidiaDriverTool\logs`，窗口关闭后仍可回溯。
8. **可调整的部署设置**：
   - 设置弹窗内可更换下载目录、选择代理模式（跟随系统 / 直连 / 手动）、设置下载限速，保存后立即生效。
   - 提供「测试代理」「重置默认」，重置会同时把运行时的限速恢复为不限速。
9. **关键操作的确认与善后**：
   - 修改或还原 TDR 注册表前说明影响并要求确认；驱动安装完成且需要重启时提供「立即重启」。
   - 安装与下载失败时，界面顶部给出错误摘要与「重试」入口。
   - 下载前检查目标盘剩余空间，发生异常时把堆栈写入 `logs\crash-时间.log`。


---

## 支持硬件范围

| 系列 | 目标适用场景 | 默认拉取驱动分支 |
|------|-------------|-----------------|
| **GeForce RTX / GTX** | 桌面端/移动端计算终端、图像采集机 | **NVIDIA Studio Driver (SD)** |
| **RTX 专业工作站** | 医疗影像、高内涵流式细胞仪、工作站 | **Enterprise Production Branch (PB)** |
| **Quadro 系列** | 工业检测机、高精度 3D 视觉分析 | **Quadro Certified ODE / PB** |
| **Tesla / Data Center** | 本地推理服务器、企业集群 | **Data Center Production Driver** |

---

## 界面与使用指南

### 1. 图形界面 (GUI) 模式

直接双击 `NvidiaDriverTool.exe` 即可进入原生视窗：

```
+----------------------------------------------------------------------------------+
|  NVIDIA Official Driver Downloader & Deployer                       [中/EN]       |
+----------------------------------------------------------------------------------+
|  [硬件探测] NVIDIA RTX 4090 (当前驱动: 560.94)  基线要求: >= 572.60 [需升级]        |
|  [官方驱动] 版本: v572.70 (Studio DCH) | 大小: 712.5 MB | 发布: 2025-03-05         |
|                                                                                  |
|  [流水线] [1.检测完成] -> [2.匹配成功] -> [3.正在高速拉取...] -> [4.待安装]        |
|  进度条:  [===========================>-----------------------] 55.4% (8.2 MB/s) |
|                                                                                  |
|  控制台实时日志:                                                                  |
|  [11:02:15] [INFO] Matched GPU: NVIDIA GeForce RTX 4090                         |
|  [11:02:16] [INFO] Official URL: https://cn.download.nvidia.com/.../572.70.exe  |
|  [11:02:20] [DOWNLOAD] Chunk received: 394.7 MB / 712.5 MB (Speed: 12.4 MB/s)   |
|                                                                                  |
|  [① 检测显卡]   [② 查询驱动]   [③ 下载驱动]   [④ 执行清洁安装]    [⚡ 一键全自动]  |
+----------------------------------------------------------------------------------+
```

- **分步操作**：点击 ① 探测硬件 → ② 查询官方最新稳定版 → ③ 开始拉取 → ④ 执行清洁安装。
- **极速流水线**：直接点击 **“⚡ 一键全自动部署”**，工具将按序全自动静默完成探测、拉取与驱动部署。
- **暂停与恢复**：下载过程中随时可点击 **“暂停”** / **“恢复”**，支持断点续传。

---

### 2. 命令行 (CLI) 自动化模式

工具已内置控制台智能附加功能（通过 `AttachConsole`），在 PowerShell 或 CMD 批处理脚本中开箱即用：

```powershell
# 1. 查询本机显卡驱动状态与官方最新可用版本（仅查询输出，不触发下载）
.\NvidiaDriverTool.exe --cli

# 2. 为 RTX 4000 Ada 工控机下载官方驱动安装包
.\NvidiaDriverTool.exe --gpu "RTX 4000 Ada" --download-only

# 3. 生产无人值守模式：自动探测、自动拉取并静默执行 -clean 清洁安装
.\NvidiaDriverTool.exe --auto --silent

# 4. 纯净系统调优：仅写入 TdrDelay=15s 超时容错注册表（需管理员权限，修改后需重启）
.\NvidiaDriverTool.exe --tdr-only

# 5. 从备份还原 TDR 原始注册表值（撤销 --tdr-only 的修改，需管理员权限）
.\NvidiaDriverTool.exe --tdr-restore

# 6. 指定英文输出（可自由与其他参数组合）
.\NvidiaDriverTool.exe --cli --lang en
```

#### CLI 参数速查表

| 参数名 | 默认值 | 说明 |
|--------|--------|------|
| `--cli` | `false` | 启用无窗口命令行输出模式 |
| `--auto` | `false` | 启用全流程全自动流水线（自动检测、拉取与部署） |
| `--download-only` | `false` | 下载官方安装包，可与 `--gpu` 一起使用。下载完成后退出 |
| `--silent` | `false` | 驱动安装包携带静默安装参数后台执行 |
| `--gpu "<型号>"` | `""` | 手动指定目标显卡名称，跳过本地硬件探测 |
| `--tdr-only` | `false` | 仅执行显卡超时恢复 (TDR) 稳态配置并退出 |
| `--tdr-restore` | `false` | 从备份还原 TDR 原始注册表值并退出 |
| `--lang <zh\|en>` | `""` | 指定运行与日志语言；缺省时跟随 Windows 显示语言 |
| `--selftest` | `false` | 自检运行环境（原生 UI 后端、GPU 占用进程探测、i18n 映射表等） |

---

## 系统防崩溃稳态优化 (TDR)

在高通量图像采集、连续推理或批量渲染场景下，Windows 默认仅允许 2 秒的显卡内核超时响应，极易误触发 **TDR (Timeout Detection and Recovery)** 导致主程序崩溃或系统蓝屏。

本工具提供针对性的工业级稳态配置：
- **`TdrDelay = 15` 秒**：将操作系统判定 GPU 超时的等待时间提升至 15 秒（微软推荐工业稳定区间为 8~20 秒）。
- **`TdrDdiDelay = 15` 秒**：同步提升 DirectX 驱动接口层的超时阈值。
- **安全审计与回滚**：修改前自动读取并备份原始注册表数值，如需恢复默认值可直接清除对应注册表项。
- ⚠️ **生效要求**：注册表参数写入后**必须重启计算机**方可被 Windows 内核加载。

---

## 源码结构与模块职责

```
D:\NvidiaDriverTool/
├── main.go                # 程序入口：CLI 参数解析、子系统分发、控制台附着调度
├── gui.go                 # 状态模型、UI 线程编组与业务编排
├── gui_nuxt_view.go       # nui 声明式界面
├── nuxt_ui.go             # nui 主题配置、选择器状态与确认框桥接
├── i18n.go                # 中英双语映射字典，支持热切换与偏好持久化
├── detector.go            # 硬件检测引擎：nvidia-smi -> Win32 API -> 注册表 -> WMI 四级容灾
├── api.go                 # NVIDIA 官方元数据库匹配与 DCH / Studio / PB 直连检索
├── network.go             # 节点选择与自适应调度、重试策略、多地域 CDN 容灾
├── download_engine.go     # 流式断点续传下载核心、暂停/恢复/平滑速度平算
├── downloader.go          # 下载进度统计、瞬时速度与 ETA 平滑计算
├── installer.go           # 官方安装包静默执行引擎、UAC 提权执行与进程监听
├── optimizer.go           # Windows TDR 超时注册表写入与安全备份机制
├── win32_compat.go        # 后端仍需的 Win32 系统调用声明
├── types.go               # 数据结构体定义 (GPUInfo, ProductMeta, DriverInfo 等)
├── app_icon_32.png        # 托盘与窗口图标（通过 go:embed 内嵌）
├── version.rc             # Windows 原生 PE 资源描述文件 (包含官方图标与程序版本号)
├── build.ps1              # 正式构建与发布脚本（mygo build 打包；-Upload 发布更新包）
├── build.bat              # 备选本地编译脚本（纯 go build，不含自动更新注入）
└── .gitignore             # 预先配置的大文件与临时文件忽略规则
```

---

## 编译与构建指南

### 依赖环境
- **Go 1.27.3+**：mygo 要求 Go 1.27.3（需支持 `windows/amd64`）。本机 Go 版本较低时设置 `GOTOOLCHAIN=auto` 自动获取对应工具链。
- **mygo 命令行工具**（主流程需要）：`build.ps1` 通过 `mygo build` 打包，须保证 `mygo` 在 PATH 中。
- **windres**（可选，仅备选编译需要）：包含在 MinGW / TDM-GCC 工具链中，用于重新编译嵌入 Windows 图标与元信息；缺失时沿用已有的 `version.syso`。

### 编译步骤

#### 主流程：正式构建与发布（build.ps1）

在项目根目录下运行：
```powershell
.\build.ps1
```

脚本通过 `mygo build` 按 `mygo.json` 打包：注入更新元数据端点与签名公钥（自动更新仅对这种产物有效），在 `build\windows-amd64\` 下产出可执行文件与安装包，同时把主程序复制到项目根目录，并打包一份免安装便携版 zip。

发布更新时使用 `-Upload`，脚本通过统一发布器上传并核验当前产物，然后清理 R2 历史文件：
```powershell
.\build.ps1 -Upload
```

发布器为 `C:\workspace\fanweiya相关\publish_mygo_r2.py`，Python 依赖通过同目录的 `requirements-mygo-r2.txt` 安装，R2 凭据通过环境变量提供。发布器核验更新包、差分包、主程序、安装包、便携包和安装脚本，更新清单与校验文件后清理历史文件。R2 仅保留最新版本和当前清单引用的差分包，GitHub Releases 保留历史发布。

#### 备选：普通本地编译（build.bat）

只需本地编译一个单文件试跑时，可双击运行：
```powershell
.\build.bat
```

注意：`build.bat` 是纯 `go build` 产物，未注入更新端点与公钥，「检查软件更新」会提示无法更新（属预期表现），不作为正式发布渠道。

脚本将自动执行以下三步：
1. **生成资源对象**（windres 可用时）：
   ```cmd
   windres -i version.rc -O coff -o version.syso
   ```
2. **解析模块依赖**：
   ```cmd
   go mod tidy
   ```
3. **构建无黑框轻量单文件**：
   ```cmd
   go build -ldflags "-s -w -H windowsgui" -o "NvidiaDriverTool.exe" .
   ```
最终在当前目录生成约 14MB 的独立可执行程序 `NvidiaDriverTool.exe`（含 mygo 原生 UI 运行时）。

---

## 常见问题与安全提示

1. **为什么选择 Studio / Enterprise Production 分支，而不是 Game Ready 驱动？**
   - 生产与实验环境追求严苛的计算精度和长期稳定性。Studio 与 Enterprise 认证分支经历更加周密的科学计算与创作套件稳定性回归测试，避免频繁更新带来的兼容性退化。
2. **下载速度变慢或提示 HTTP 429？**
   - NVIDIA 官方服务器对单 IP 短时间高频请求有限流策略。工具已内置退避与重试机制，若频繁被限流，建议等待数分钟后再试。
3. **驱动安装过程黑屏/闪烁？**
   - 安装显示驱动过程中，显卡驱动程序重新加载会导致显示器短暂黑屏或闪烁 1~2 次，属正常现象。
4. **安全声明**：
   - 本工具所有驱动包下载链接均取自 NVIDIA 官方 CDN 服务器（`*.download.nvidia.com`），绝不经过任何第三方镜像或二次封装。

---

## 许可证与维护

- **开发维护**：fanweiya
- **版本标识**：v1.0.3 Stable
- **许可证**：[MIT](LICENSE)，版权归属上海睿钰生物科技有限公司
- **商标声明**：NVIDIA、GeForce、Quadro、Tesla 等名称与标志归 NVIDIA Corporation 所有，不在本许可证的授权范围内；`app.ico` 仅用于标识本工具部署的官方驱动来源。

---

## 自动更新与网络行为说明

1. **更新机制与有效渠道**：
   - 自动更新功能仅对 `build.ps1`（使用 `mygo build`）产出的可执行文件有效，该构建流程会注入更新元数据端点与签名公钥。
   - GitHub Releases 中名称带版本号的 `-portable.zip` 为可检查更新的便携包。工作流生成的 `NvidiaDriverTool-win64.zip` 用于独立运行。
   - 官方发布的更新包以 `build.ps1 -Upload` 上传至 Cloudflare R2 的通道为准。

2. **后台网络行为披露**：
   - 具备自动更新功能的可执行文件启动后约 10 秒执行首次更新检查，此后默认每 24 小时检查一次。检查失败时最迟 1 小时后再次重试。
   - 更新检查请求目标为 `https://pub-a10cccd3a68c4c18a5d4b3937de0dffd.r2.dev/nvidiadrivertool`（读取自 `mygo.json` 的 `updates.url` 配置）。

3. **关闭自动更新检查**：
   - 构建阶段：在源码中配置 `updater.Options.DisableAutomaticChecks: true` 即可在编译时禁用自动检查。
   - 运行阶段：在配置文件 `%APPDATA%\NVIDIA Driver Tool\updater.json` 中将 `automaticChecks` 字段设置为 `false`（即 `{"automaticChecks": false}`）即可关闭周期性自动检查。
