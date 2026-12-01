# Changelog

## 1.0.4

- 界面迁移到 nuxt-ui-go（nui）原生组件库，mygo 升级到 v0.10.0；按钮、输入框、下拉选择、开关、进度条、标签页、模态确认框与工具提示全部改用 nui 现成控件。
- 新增「驱动部署 / 运行日志」标签页布局，配色采用 blue/slate，主题跟随系统深浅色，图标使用 Lucide。
- 业务确认框（关闭确认、放弃设置修改、安装预检、重启询问等）改为 nui 模态框；显卡检测、驱动下载与暂停取消、安装与还原、日志过滤与颜色、语言切换、托盘、快捷键与配置持久化行为保持不变。

## 1.0.3

- 支持保存直连、跟随系统和手动代理模式。
- 新增 `--download-only`，可下载指定显卡的官方驱动安装包。
- 更新包使用可执行文件内嵌的图标，便携版更新保留同目录内其他应用的图标文件。
- 正式构建按当前版本生成 Windows 资源，上传从环境变量读取 R2 凭据。

## 1.0.2

- 版本号收敛为单一事实源：窗口标题、CLI 横幅、日志标题统一由 appVersion 常量拼接，与 mygo.json、version.rc 保持一致（新增一致性测试锁定）。
- README 构建主流程改为 build.ps1，build.bat 降为本地编译备选；build.bat 构建失败时以非零码退出。

## 1.0.1

- 集成自动更新功能与更新检查菜单。
- 托盘菜单新增「检查更新」选项。
- 关于对话框新增「检查软件更新」按钮。
- 自动更新仅对 `build.ps1`（`mygo build`）产物有效：只有该构建方式注入更新 feed 地址与签名公钥。纯 `go build` 产物（含 CI 与 GitHub Releases 的 exe/zip）未注入更新端点与公钥，点击「检查软件更新」会弹出无法更新的提示窗口，属预期行为；对外发布以 `build.ps1 -Upload` 上传到 R2 的更新通道为准。
- 披露后台网络行为：可更新产物启动约 10 秒后首次检查更新，默认每 24 小时检查一次，失败时最迟 1 小时后重试；请求目标为 `mygo.json` `updates.url`（`https://pub-a10cccd3a68c4c18a5d4b3937de0dffd.r2.dev/nvidiadrivertool`）。构建侧传入 `updater.Options.DisableAutomaticChecks: true` 可关闭自动检查；用户侧在 `%APPDATA%\NVIDIA Driver Tool\updater.json` 写入 `"automaticChecks": false` 亦可关闭。
- 构建链路修复：主可执行文件缺失、上传脚本缺失或上传失败时 `build.ps1` 立即报错终止；旧便携包在每次打包前无条件删除，不再把上次构建的残留 zip 上传到 R2。
- 版本标识统一为 1.0.1（version.rc、README、中英日志横幅）。
- CI 新增 gofmt 格式校验步骤，未格式化的 Go 文件使流水线失败。
- 托盘「打开下载目录」「打开安装日志」改为后台协程执行，不再阻塞主线程。
