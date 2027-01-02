# AGENTS.md — NvidiaDriverTool 决策原则

Windows x64 Go 工具：检测本机 NVIDIA GPU 与已装驱动版本，查询 NVIDIA 目录，
下载驱动包或在命令行自动部署。细节正主：用法与命令行参数在 README.md /
README.zh-CN.md，版本变化在 CHANGELOG.md。与细节文档冲突时以细节文档为准并回来改这里；
原则之间冲突时按编号小的优先。

## 原则（带优先级）

1. **下载与安装分开确认**：默认只检测、查询、下载；真正安装（`--auto` 干净安装、
   改 TDR 注册表）必须由用户显式触发，自动化前提醒停 GPU 任务、可能重启。
   注册表改动先备份原值（TdrDelay / TdrDdiDelay），`--tdr-restore` 能还原。
2. **驱动只从 NVIDIA 官方目录取**：查询结果核对型号、驱动分支、版本、发布日期与包大小
   再下载；工作站/数据中心卡走对应类别，Studio 查询先核分支再接受包。
   断点续传的部分文件与元数据成对保留，不单独删一边。
3. **应用更新验签不可降级**：MyGo 更新器后台检查并验完整包 Ed25519 签名，
   验不过不装；本地未签名构建不得冒充官方更新。驱动来自 NVIDIA、应用更新来自
   本仓 Release，两条来源不混。
4. **代理与日志不出本机**：下载支持系统/直连/手动代理，设置页可测连接；
   本地日志只存 `%LOCALAPPDATA%\NvidiaDriverTool\logs`，不随请求上传。
5. **中英双语同源**：界面与 CLI 支持 English / 简体中文，翻译计数由 `--selftest`
   核对，新增文案两边一起补，不留单语缺口。

## 构建与验证

Windows x64，Go 版本以 go.mod 为准：

```powershell
go test -count=1 ./...
go build -trimpath -ldflags "-s -w -H windowsgui" -o .verification/NvidiaDriverTool.exe .
.\.verification\NvidiaDriverTool.exe --selftest
```

CI 检查格式、依赖、静态分析、全部测试和 Windows 编译。验证应用升级用 `--selftest`，不启动驱动安装。

## 发布和跨机协作

- 从 `origin/main` 同步最新提交，保留本地改动。动手前确认其他维护者的工作范围。源码归档和便携 EXE 不代表当前分支，Git 会忽略部分构建产物。
- 常规 CI 和正式构建优先使用 GitHub 托管 Windows。只有 `windows-result.yml` 确认同一次任务明确耗尽额度、尚未分配 Runner 且未执行步骤时，才允许 `ci240-winpub-nvidia` 测试和构建。拉取请求、付款失败/卡异常、超时、取消或测试失败均不得切换（spending limit/budget 耗尽属额度耗尽、切 240；付款失败/卡异常不切；判定失败/超时默认 route=hosted，不挂发布链）。240 不接收私钥和发布写权限。
- 手动运行 `release.yml` 只测试打包。正式发布前核对 CI、应用版本、`mygo.json`、更新日志和已有 Release。在 `main` 当前提交推送未使用的 `vX.Y.Z` 标签。工作流通过 `./build.ps1 -ForRelease` 构建，独立的 GitHub 托管任务在 `update-signing` 环境用本项目密钥签名、验签，随后发布。说明或维护工具变更无需创建应用版本。
- 仅使用 GitHub Releases，保留历史版本，不向 R2 上传。旧客户端若仍请求停用的更新地址，应从本仓库最新正式 Release 手动升级一次。打包其他产品前核对便携 EXE 的版本与 GitHub 附件 SHA-256，排除旧版和备份。
- 发布后在 PowerShell 设置 `$env:MYGO_VERIFY_ROUTES='1'`，运行 `go test -count=1 -v -run '^(TestPublishedUpdateIntegrity|TestPublishedReleaseRoutes)$' .`，核验 GitHub 直连、`gh-proxy.com` 和 `gh-proxy.org` 的清单、完整包及签名。

## 成功标准

已定行为：TDR 备份后设为 15 秒；`--selftest` 报告 UI 后端、GPU 进程检查与翻译计数。

待测（无实测依据，不编造目标值）：驱动查询成功率、下载续传成功率、干净安装耗时。
补测时记录 GPU 型号、驱动分支与网络条件后再定护栏线。
