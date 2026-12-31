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
go build -trimpath -ldflags "-s -w -H windowsgui" -o NvidiaDriverTool.exe .
.\NvidiaDriverTool.exe --selftest
```

CI（.github/workflows/ci.yml）：windows-latest 跑 gofmt、vet、全部测试与 Windows 编译；
verify 作业确认是计费拒绝且未分配 runner 才回退 240 自托管（ci240-winpub-nvidia），
确认不了就阻断，不无条件降级。正式发布走 build.ps1（MyGo CLI 加签名密钥）。

## 成功标准

已定行为：TDR 备份后设为 15 秒；`--selftest` 报告 UI 后端、GPU 进程检查与翻译计数。

待测（无实测依据，不编造目标值）：驱动查询成功率、下载续传成功率、干净安装耗时。
补测时记录 GPU 型号、驱动分支与网络条件后再定护栏线。
