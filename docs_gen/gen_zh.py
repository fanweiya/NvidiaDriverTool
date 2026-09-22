# -*- coding: utf-8 -*-
"""Build the Chinese manual."""
import sys, os
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _manual_common import *

CN = True
doc = base_doc(CN)

cover_page(doc,
    "NVIDIA 官方驱动下载与部署工具",
    "操  作  说  明",
    ["版本：v1.0（支持中 / 英文双语界面）",
     "",
     "版权所有：上海睿钰生物科技有限公司"],
    CN)

# 一、工具简介
h1(doc, "一、工具简介", CN)
body(doc, "本工具是面向高内涵显微成像、视觉分析与深度学习部署场景开发的 NVIDIA 显卡驱动独立拉取与稳态部署工具。核心特点如下：", CN)
for s in [
    "无需安装 Python、无需任何外部 DLL 运行库、无需 Chrome 浏览器，单个 exe 即开即用。",
    "全面支持 NVIDIA GeForce / RTX / Quadro 全系列显卡与计算卡。",
    "自动识别本机显卡型号，直连 NVIDIA 官方元数据库（23,000+ 产品），毫秒级匹配官方驱动直链 CDN。",
    "消费卡自动匹配最新 Studio / Game Ready DCH 驱动；专业卡与工控卡自动匹配 Quadro / Enterprise 企业级认证生产分支驱动。",
    "内置系统防崩溃稳态优化：一键注入 TdrDelay = 60 秒、TdrDdiDelay = 60 秒注册表，彻底解决大模型 / 多通道批量推理超过 2 秒导致显卡掉驱动、画面卡死甚至蓝屏的隐患；并自动锁定显卡为持久高性能模式。",
    "中 / 英文双语界面一键切换，方便外籍工程师与国际化部署环境使用。",
    "下载内置智能容错：官方 CDN 直连失败时自动经边缘代理重试；连续失败时给出官网手动下载指引作为备用渠道。",
    "支持 GUI 图形界面与 CLI 命令行两种运行模式，可无缝嵌入自动化部署脚本。",
]:
    body(doc, s, CN, style='List Bullet')

# 二、运行环境
h1(doc, "二、运行环境与准备工作", CN)
make_table(doc, ["项目", "要求 / 说明"], [
    ["操作系统", "Windows 10 / Windows 11（64 位）、Windows Server"],
    ["运行方式", "双击 NvidiaDriverTool.exe 即可，无需安装"],
    ["权限要求", "以管理员身份运行（注入 TdrDelay 注册表与安装驱动需要管理员权限）"],
    ["网络要求", "可访问 NVIDIA 官网（www.nvidia.com），用于检索与下载驱动"],
    ["驱动基线", "推荐驱动版本 ≥ 572.60，低于该版本部分 AI 算法可能无法运行"],
], CN, widths=[3.2, 12])
note(doc, "建议右键选择“以管理员身份运行”，否则稳态配置注册表注入与驱动安装可能失败。", CN)

# 三、界面说明
h1(doc, "三、界面说明", CN)
body(doc, "双击 NvidiaDriverTool.exe 后自动弹出主窗口，程序启动时会自动检测本机显卡。界面从上到下分为若干功能区，下图中红色编号与后文表格一一对应：", CN)
add_picture_center(doc, r"D:\NvidiaDriverTool\docs_gen\zh_annotated.png", 15.5, "图 3-1  工具主界面与区域划分示意图（中文界面）", CN)
make_table(doc, ["编号", "名称", "内容说明"], [
    ["①", "本机硬件与驱动状态", "显示检测到的显卡型号（含探测来源）、当前驱动版本与基线比对结果（绿色合格 / 红色需升级）。"],
    ["②", "NVIDIA 官网驱动实时匹配结果", "点击“检索官方驱动”后显示官网匹配型号、最新驱动版本、驱动类型、安装包大小与发布日期。"],
    ["③", "部署与稳态选项", "两个复选框：全新清洁安装模式（-clean，默认勾选）与自动应用系统稳态配置（默认勾选）。"],
    ["④", "进度条 / 日志区", "实时显示下载进度百分比、速度与已下载大小，以及各步骤执行日志。"],
    ["⑤", "操作按钮区", "① 重新检测显卡 → ② 检索官方驱动 → ③ 开始拉取驱动 → ④ 执行驱动安装 → ⑤ 应用稳态配置，以及 ⚡ 一键全自动部署。"],
    ["⑥", "语言切换按钮", "位于界面右上角，一键在“中文 / English”之间切换全部界面文字。"],
], CN, widths=[1.2, 4.2, 10])

# 四、GUI 标准操作流程
h1(doc, "四、图形界面（GUI）标准操作流程", CN)
body(doc, "按照按钮编号 ①→②→③→④ 顺序依次执行即可：", CN)

h2(doc, "第 1 步：检测显卡（① 重新检测显卡）", CN)
body(doc, "程序启动后会自动执行一次检测，通常无需手动点击；需要重新扫描时点击该按钮。", CN, style='List Number')
body(doc, "检测完成后，“本机硬件与驱动状态”区域显示显卡型号、当前驱动版本。", CN, style='List Number')
body(doc, "查看基线比对结果：绿色“当前版本符合基线标准 (>= 572.60)”表示驱动合格；红色“当前版本过低”表示需要升级驱动。", CN, style='List Number')

h2(doc, "第 2 步：检索官方驱动（② 检索官方驱动）", CN)
body(doc, "点击后程序连接 NVIDIA 官方驱动元数据库，自动匹配本机显卡对应的官方型号。", CN, style='List Number')
body(doc, "匹配成功后显示最新驱动版本号、驱动类型（GeForce 官方驱动 / Quadro・Enterprise 企业级认证驱动）、安装包大小与发布日期，同时在日志区打印官方直链 CDN 地址。", CN, style='List Number')
note(doc, "若日志提示“请先检测显卡”，请先执行第 1 步。", CN)

h2(doc, "第 3 步：下载驱动（③ 开始拉取驱动）", CN)
body(doc, "点击后从 NVIDIA 官方 CDN 高速下载驱动安装包，进度条与日志区实时显示进度与速度。", CN, style='List Number')
body(doc, "若官方 CDN 直连失败（如触发风控），程序会自动经 EdgeMirror 边缘代理重试，无需人工干预。", CN, style='List Number')
body(doc, "下载完成后驱动包自动保存到系统“下载（Downloads）”目录，日志区显示完整文件路径。", CN, style='List Number')
note(doc, "为避免触发 NVIDIA 官方风控，请勿短时间内反复拉取驱动。若连续多次失败，日志区会给出 NVIDIA 官方驱动检索页（https://www.nvidia.com/en-us/drivers/）作为手动下载备用渠道，并提示应下载的型号与版本。", CN)

h2(doc, "第 4 步：安装驱动（④ 执行驱动安装）", CN)
body(doc, "确认“部署与稳态选项”中两个复选框的勾选状态（默认全部勾选）。", CN, style='List Number')
body(doc, "点击后程序先注入稳态配置（如勾选），随后拉起 NVIDIA 官方安装向导（图形界面），携带 -clean 清洁安装与 -noreboot 参数。", CN, style='List Number')
body(doc, "在弹出的 NVIDIA 安装界面中按提示完成安装，安装完毕后重启电脑生效。", CN, style='List Number')
note(doc, "智能识别：若本工具未下载过驱动，点击该按钮后会先在“下载”目录自动识别已手动下载的驱动包；仍未找到时弹出文件选择框，由您手动指定安装文件。因此从官网手动下载的驱动同样可通过本按钮安装。", CN)

h2(doc, "第 5 步：应用稳态配置（⑤ 应用稳态配置）", CN)
body(doc, "单独注入系统稳态优化：TdrDelay = 60 秒、TdrDdiDelay = 60 秒注册表，并锁定显卡持久高性能模式，无需执行驱动安装即可单独使用。", CN, style='List Number')

h2(doc, "推荐方式：⚡ 一键全自动部署", CN)
body(doc, "直接点击“⚡ 一键全自动部署”按钮，程序自动按顺序流水线执行：探测显卡 → 匹配官网驱动 → 下载驱动包 → 注入稳态优化 → 静默安装驱动。全程无 NVIDIA 安装窗口弹出、无需任何人工点击，适合新机部署与批量装机。", CN)
note(doc, "一键部署采用静默安装（-s 参数），安装在后台完成；若需看到安装向导界面，请改用 ①→④ 分步操作。", CN)

# 五、选项说明
h1(doc, "五、部署与稳态选项说明", CN)
make_table(doc, ["选项", "默认", "作用说明"], [
    ["全新清洁安装模式 (-clean)", "勾选", "安装前自动彻底清除旧驱动的残留配置与冲突文件，避免新旧驱动混装引起的黑屏、掉驱动。"],
    ["自动应用系统稳态配置", "勾选", "写入注册表 TdrDelay = 60、TdrDdiDelay = 60（单位：秒），并通过 nvidia-smi 锁定持久高性能模式。"],
], CN, widths=[4.5, 1.5, 9.5])

# 六、CLI 模式
h1(doc, "六、命令行（CLI）模式", CN)
body(doc, "在 PowerShell 或 CMD 中运行以下命令，适合自动化脚本与离线下载：", CN)
cli_rows = [
    ("1. 仅查看本机显卡与官方最新驱动信息：", ".\\NvidiaDriverTool.exe --cli | Out-Host"),
    ("2. 为其他机型的指定显卡查询官方驱动（离线预下载）：", ".\\NvidiaDriverTool.exe --gpu \"RTX 4000 Ada\" | Out-Host"),
    ("3. 全自动检测、下载、稳态优化并静默清洁安装：", ".\\NvidiaDriverTool.exe --auto --silent"),
    ("4. 仅一键注入 TdrDelay = 60s 防崩注册表：", ".\\NvidiaDriverTool.exe --tdr-only"),
    ("5. 以英文界面 / 输出运行（任意命令可叠加）：", ".\\NvidiaDriverTool.exe --cli --lang en | Out-Host"),
]
for desc, cmd in cli_rows:
    body(doc, desc, CN)
    mono(doc, cmd, CN)
doc.add_paragraph()
make_table(doc, ["参数", "说明"], [
    ["--cli", "命令行模式，仅打印显卡与官方驱动信息"],
    ["--gpu \"型号名\"", "手动指定目标显卡型号（如 \"RTX 4000 Ada\"），用于离线查询下载"],
    ["--auto", "全自动执行：检测 → 检索 → 下载 → 稳态优化 → 安装"],
    ["--silent", "静默安装驱动（携带 -s 参数，无人工交互）"],
    ["--tdr-only", "仅注入 TdrDelay / TdrDdiDelay = 60s 注册表后退出"],
    ["--lang en", "使用英文界面与英文日志输出（默认为中文）"],
], CN, widths=[3.5, 11.5])

# 七、FAQ
h1(doc, "七、常见问题（FAQ）", CN)
faq = [
    ("Q：稳态注入时报错“please run as Administrator”？",
     "A：注册表写入与驱动安装需要管理员权限，请右键 exe 选择“以管理员身份运行”后重试。"),
    ("Q：启动时窗口会闪一下黑框？",
     "A：v1.0 起已修复。仅当从终端（PowerShell / CMD）启动时才会附加控制台用于输出日志；双击启动不会出现任何黑框。"),
    ("Q：驱动版本显示红色，代表什么？",
     "A：当前驱动低于基线标准 572.60，部分 AI 算法可能无法运行，请执行第 2~4 步升级驱动。"),
    ("Q：检索官方驱动 / 下载失败？",
     "A：先检查网络能否访问 www.nvidia.com。下载失败时程序会自动经边缘代理重试；若连续多次失败（可能触发官方风控），请稍等几分钟再试，或按日志提示前往 NVIDIA 官方驱动检索页手动下载。"),
    ("Q：从官网手动下载的驱动能用本工具安装吗？",
     "A：可以。将驱动包放入“下载”目录后点击【④ 执行驱动安装】即可自动识别；不在该目录时，程序会弹出文件选择框由您指定。"),
    ("Q：一键全自动部署和④ 执行驱动安装有什么区别？",
     "A：一键部署为静默安装，全程无窗口、无需点击；④ 为向导安装，会弹出 NVIDIA 安装界面由您逐步确认。"),
    ("Q：安装完成后需要重启吗？",
     "A：需要。安装器携带 -noreboot 参数不会自动重启，请在安装完成后手动重启电脑使驱动与注册表配置完全生效。"),
    ("Q：驱动包下载到了哪里？",
     "A：默认保存到当前用户的“下载（Downloads）”目录，日志区会打印完整文件路径。"),
    ("Q：专业卡（Quadro / RTX 计算卡）与游戏卡下载的驱动一样吗？",
     "A：不一样。工具自动区分：消费卡拉取 Game Ready / Studio DCH 驱动，专业卡与计算卡自动拉取 Quadro / Enterprise 企业级认证生产分支驱动。"),
    ("Q：支持哪些 Windows 版本？",
     "A：64 位 Windows 10 与 Windows 11 全部兼容，无需区分系统版本；不支持 32 位系统。"),
]
for q, a in faq:
    body(doc, q, CN, bold=True)
    body(doc, a, CN)

# 八、注意事项
h1(doc, "八、注意事项", CN)
for s in [
    "执行驱动安装前建议关闭其他正在使用 GPU 的程序（推理服务、成像软件等），避免安装冲突。",
    "清洁安装（-clean）会清除旧驱动个性化设置（如 NVIDIA 控制面板自定义配置），请提前知悉。",
    "TdrDelay 注册表配置在驱动重装后依然保留，但驱动大版本升级后建议重新执行一次稳态注入确认生效。",
    "请勿短时间内频繁拉取驱动，以免触发 NVIDIA 官方 CDN 风控导致下载失败。",
    "请通过官方渠道获取本工具 exe，勿从第三方站点下载，避免被捆绑修改。",
]:
    body(doc, s, CN, style='List Number')

out = r"D:\NvidiaDriverTool\NVIDIA驱动部署工具操作说明.docx"
doc.save(out)
print("saved:", out)
