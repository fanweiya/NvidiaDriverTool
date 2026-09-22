# NVIDIA 官方驱动下载与部署工具

针对高内涵显微成像、视觉分析与深度学习部署开发的独立显卡驱动拉取与稳态部署工具。**无需安装 Python、无需任何外部 DLL 运行库、无需 Chrome 浏览器，即开即用**。

---

## 核心特性

1. **全面支持全系列显卡与计算卡**：
   - **GeForce 消费级全系列**（RTX / GTX 系列）。
   - **RTX & Quadro 专业工作站与企业级计算卡**。
2. **官方原生直连通道**：
   - 自动识别显卡型号并匹配 NVIDIA 官方 23,000+ 产品元数据。
   - GeForce 消费卡明确查询 Studio DCH 驱动，并核对接口的 Studio 标记；没有 Studio 结果时报告错误，不自动回退到 Game Ready。
   - 专业卡与工控卡自动拉取 **Quadro_Certified / Enterprise Certified Production Branch (企业长期稳定版 / 生产分支)** 官方认证驱动。
3. **系统防崩溃稳态优化套件**：
   - 一键注入 Windows 显卡超时重置注册表：`TdrDelay = 60` 秒、`TdrDdiDelay = 60` 秒（彻底解决大模型/多通道批量推理超过 2 秒导致显卡掉驱动蓝屏的致命隐患）。
   - 自动锁定显卡电源模式为持久高性能模式 (`nvidia-smi -pm 1`)。
4. **双运行模式**：
   - **GUI 交互模式**：双击直接弹出原生 Win32 图形窗口，一目了然查看显卡型号、驱动版本与下载进度。
   - **CLI 命令行模式**：支持自动化脚本与离线下载参数。

---

## 快速使用说明

### 1. 图形界面 (GUI) 模式
直接双击桌面上的 `NvidiaDriverTool.exe`，程序将自动启动原生 GUI 窗口：
1. **自动检测**：启动时自动检测本机显卡型号与当前驱动，若低于基线标准 (572.60) 将标红预警。
2. **检索官方驱动**：点击 **“② 检索官方驱动”**，毫秒级获取官方直链 CDN 下载地址。
3. **开始拉取**：点击 **“③ 开始拉取驱动”**，将驱动包高速下载到系统 `Downloads` 目录，进度条实时刷新。
4. **一键安装**：点击 **“④ 执行驱动安装”**，默认携带 `-clean` 清洁安装参数彻底清除老旧冲突驱动。
   - 优先使用本轮下载的安装包；没有安装包时由用户手动选择，不按下载目录中的文件名猜测驱动。自动部署只使用本轮成功下载的安装包。
5. **极速一键完成**：也可直接点击 **“⚡ 一键全自动部署”**，流水线自动执行探测、匹配、拉取、稳态优化与安装！

### 2. 命令行 (CLI) 模式
在 PowerShell 或 CMD 中运行：

```powershell
# 仅查看本机显卡与官方最新驱动信息
.\NvidiaDriverTool.exe --cli | Out-Host

# 提前为客户机的专业卡拉取官方认证驱动 (例如 RTX 4000 Ada)
.\NvidiaDriverTool.exe --gpu "RTX 4000 Ada" | Out-Host

# 全自动拉取并执行静默清洁安装
.\NvidiaDriverTool.exe --auto --silent

# 仅一键注入 TdrDelay=60s 防崩注册表
.\NvidiaDriverTool.exe --tdr-only
```

---

## 源码目录与编译说明

项目源码位于：`C:\Users\wolf\Desktop\NvidiaDriverTool`
- `main.go`：CLI 与 GUI 模式调度分发
- `detector.go`：显卡硬件与当前驱动探测引擎
- `api.go`：NVIDIA 官方元数据与 DCH 驱动直连检索
- `optimizer.go`：系统稳态注册表注入 (TdrDelay) 与电源配置
- `downloader.go`：多块分片流式下载与进度计算
- `installer.go`：NVIDIA 官方安装包清洁静默拉起
- `gui.go`：原生 Win32 现代化卡片式图形界面

若修改代码后需重新生成单文件 exe，直接运行目录下的 `build.bat` 即可。
