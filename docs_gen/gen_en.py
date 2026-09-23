# -*- coding: utf-8 -*-
"""Build the English manual."""
import sys, os
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _manual_common import *

CN = False
doc = base_doc(CN)

cover_page(doc,
    "NVIDIA Official Driver Downloader & Deployer",
    "User  Manual",
    ['Version v1.0  Revised 23 September 2026',
     "",
     "Copyright: Shanghai Ruiyu Biotech Co., Ltd."],
    CN)

# 1. Introduction
h1(doc, "1. Introduction", CN)
body(doc, 'This manual helps field support staff identify the GPU, select the correct official driver branch, download and install it, and troubleshoot network failures. Prefer the step-by-step workflow for routine deployment. TDR changes are a targeted diagnostic measure, not a guarantee against GPU resets.', CN)
for s in [
    "No Python, no external DLL runtimes, no Chrome browser required - a single portable exe.",
    'Intended for desktop NVIDIA GeForce, RTX and Quadro GPUs, subject to official metadata availability. The current matcher excludes notebook entries. On multi-GPU systems, only the first detected NVIDIA GPU is processed.',
    'Matches the official product category and model, distinguishing workstation entries from same-name data-center entries and standard models from SFF variants. Ambiguous names cause an error; specify the complete model.',
    'GeForce requests explicitly select NVIDIA Studio Driver and verify the Studio flag, with no automatic fallback to Game Ready. Workstation RTX PRO / Quadro models use the professional category. The interface displays the actual official driver name.',
    'Optional TDR changes set TdrDelay and TdrDdiDelay to 60 seconds. They may help particular timeout cases but cannot repair hardware, power or driver hangs and do not guarantee prevention of BSODs. The current checkbox is still enabled by default; clear it for routine deployment.',
    "One-click Chinese / English UI switching for international teams.",
    'Transient query failures receive up to three attempts. Downloads prefer the official China node, followed by US and international nodes, with up to three attempts per node. Resumable downloads replace the previous automatic third-party relay.',
    "Color-coded log: errors in red, warnings in orange, success in green, download progress and links in blue.",
    "Log URLs are clickable - one click opens the link in your default browser.",
    "Before downloading or installing, the tool detects programs that may be using the GPU (imaging software, inference services, browsers, conferencing) and prompts you to close them.",
    "Both GUI and CLI modes, ready for automated deployment scripts.",
]:
    body(doc, s, CN, style='List Bullet')

# 2. Requirements
h1(doc, "2. Requirements & Preparation", CN)
make_table(doc, ["Item", "Requirement / Notes"], [
    ["Operating system", 'Windows 10 / 11 64-bit desktop drivers. The matcher prefers a Windows 11 entry, then Windows 10 64-bit. Check the package support list; Windows Server and all GPU variants are not guaranteed.'],
    ["Launch", "Double-click NvidiaDriverTool.exe; no installation needed"],
    ["Privileges", "Run as Administrator (registry injection and driver installation require admin rights)"],
    ["Network", 'Access to www.nvidia.com, gfwsl.geforce.com and official NVIDIA download nodes is required. Opening the website alone does not prove that API and download access work. HTTP_PROXY / HTTPS_PROXY / NO_PROXY environment variables are supported; browser proxy or PAC settings are not imported automatically.'],
    ["Driver baseline", '572.60 is the built-in comparison threshold only. Meeting it does not establish compatibility with every CUDA version, algorithm or GPU; check the algorithm vendor requirements.'],
], CN, widths=[3.6, 11.6])
note(doc, "Right-click the exe and choose \"Run as administrator\", otherwise registry tweaks and driver installation may fail.", CN)

# 3. UI overview
h1(doc, "3. Interface Overview", CN)
body(doc, "The main window opens on launch and auto-detects the local GPU. The red numbers in the figure correspond to the table below:", CN)
add_picture_center(doc, r"D:\NvidiaDriverTool\docs_gen\en_annotated.png", 13, 'Figure 3-1  English interface region guide  Results shown are illustrative and may differ from the current query', CN)
make_table(doc, ["No.", "Name", "Description"], [
    ["1", "Local GPU & Driver Status", "Detected GPU model (with probe source), current driver version, and baseline check (green = OK / red = upgrade needed)."],
    ["2", "NVIDIA Official Driver Match", "After \"Query Driver\": matched model, latest driver version, driver type, package size and release date."],
    ["3", "Deployment & Stability Options", 'Clean install and TDR are both checked in the current program. Clear the TDR checkbox for routine deployment; test it only after investigating the timeout and planning a maintenance window.'],
    ["4", "Progress bar / Log", "Live download progress, speed and size, plus step-by-step execution logs. The log is color-coded (red = error, orange = warning, green = success, blue = progress/links) and URLs are clickable - clicking one opens the link in your default browser."],
    ["5", "Action buttons", "1. Detect GPU -> 2. Query Driver -> 3. Download -> 4. Install Driver -> 5. Apply Stability, plus \"Auto Deploy All\"."],
    ["6", "Language toggle", 'Top-right language switch. Action and language buttons are temporarily disabled during operations to avoid overlapping tasks.'],
], CN, widths=[1.2, 4.2, 9.8])

# 4. GUI workflow
h1(doc, "4. Standard GUI Workflow", CN)
body(doc, "Follow the numbered buttons 1 -> 2 -> 3 -> 4 in order:", CN)

h2(doc, "Step 1: Detect GPU (1. Detect GPU)", CN)
body(doc, "Detection runs automatically on launch; click the button only to rescan.", CN, style='List Number')
body(doc, "The \"Local GPU & Driver Status\" area shows the GPU model and current driver version.", CN, style='List Number')
body(doc, 'Green means the installed version meets the built-in 572.60 threshold; red means it is below that threshold. This is not a hardware health check or comprehensive CUDA compatibility test.', CN, style='List Number')

h2(doc, "Step 2: Query Driver (2. Query Driver)", CN)
body(doc, "Connects to NVIDIA's official metadata service and matches the local GPU automatically.", CN, style='List Number')
body(doc, 'Shows the latest version within the selected branch, actual official driver name, size and release date, plus the download URL. GeForce should show NVIDIA Studio Driver. Identical version numbers do not make Studio and Game Ready packages interchangeable.', CN, style='List Number')
note(doc, "If the log says \"Please run step 1 (Detect GPU) first\", perform Step 1 first.", CN)

h2(doc, "Step 3: Download (3. Download)", CN)
body(doc, "Before downloading, the tool scans for programs that may be holding the GPU (Python inference, imaging software, browsers, video conferencing) and warns you in the log; close them if listed.", CN, style='List Number')
body(doc, 'Downloads the installer from official NVIDIA nodes, with progress and speed shown in the interface and log. Actual speed depends on the network.', CN, style='List Number')
body(doc, 'If the China node fails, the tool tries the official US and international nodes. A request is retried after 45 seconds without download data. Healthy ongoing transfers have no 30-minute total limit. Server Retry-After instructions are honored; waits longer than 30 seconds stop the operation and are reported.', CN, style='List Number')
body(doc, 'The installer is saved under the current user profile in Downloads; use the exact path printed in the log. Known file length and the EXE header are checked before completion. These basic checks are not an automatic digital-signature verification.', CN, style='List Number')
note(doc, 'Keep both .downloading and .downloading.json files after interruption. A retry can resume a valid partial file, including after restarting the tool. A changed source, changed file identity or unsupported range request may require a fresh download. After three failed complete download operations, a dialog offers the official manual-download page. Read the actual error first.', CN)

h2(doc, "Step 4: Install Driver (4. Install Driver)", CN)
body(doc, 'Review both checkboxes, which remain checked by default. For routine installation, clear Apply stability tweaks. Also review Clean install if existing NVIDIA custom settings must be retained.', CN, style='List Number')
body(doc, 'TDR settings are applied only if selected. The tool warns about GPU-consuming processes but does not close them automatically. It launches the official wizard with -noreboot and includes -clean only when selected.', CN, style='List Number')
body(doc, "Finish the installation in the popup NVIDIA wizard, then reboot.", CN, style='List Number')
note(doc, 'Installation uses the file successfully downloaded in the current workflow. If none is available, a single-file picker opens for explicit selection; Downloads is no longer scanned to guess an installer. Re-detection or querying clears previous match and installer records. Verify the selected package model, OS and branch.', CN)

h2(doc, "Step 5: Apply Stability (5. Apply Stability)", CN)
body(doc, 'This button independently sets TdrDelay and TdrDdiDelay to 60 seconds and attempts nvidia-smi -pm 1. Persistence Mode does not mean locking maximum performance and may be unsupported by the platform or device. The button acts independently of the checkbox; use it only for targeted troubleshooting.', CN, style='List Number')

h2(doc, 'Auto Deploy All during a maintenance window', CN)
body(doc, 'Auto Deploy All detects the GPU, queries and downloads its driver, applies TDR only if selected, then starts silent installation. Detection, query or download failure stops the pipeline. TDR write failures are logged as warnings and installation may still proceed. Review the options and stop algorithm workloads first.', CN)
note(doc, 'Auto Deploy passes -s to the installer. A started-installation message only confirms process launch; the tool does not wait for or verify the installation result. Confirm completion, reboot, then re-detect the driver and test the algorithm.', CN)

# 5. Options
h1(doc, "5. Deployment & Stability Options", CN)
make_table(doc, ["Option", "Default", "Description"], [
    ["Clean install (-clean)", "Checked", 'Passes -clean to the installer and may reset existing driver customization. It does not guarantee resolution of all driver conflicts or black-screen problems.'],
    ["Apply stability tweaks", "Checked", 'Sets both TDR values to 60 seconds and attempts Persistence Mode. Clear this option for routine deployment; it is not a universal stability or performance optimization.'],
], CN, widths=[4.2, 1.8, 9.2])

# 6. CLI
h1(doc, "6. Command Line (CLI) Mode", CN)
note(doc, "The current CLI --auto path applies TDR unconditionally and has no switch to skip it. For a driver-only update, use the GUI steps with TDR cleared. Do not run --auto while customer workloads are active.", CN)
body(doc, 'These examples use PowerShell; | Out-Host is PowerShell syntax and should be omitted in CMD. Queries and downloads require a network connection. --gpu on its own only queries; it does not pre-download or install.', CN)
cli_rows = [
    ("1. Show local GPU and latest official driver info only:", ".\\NvidiaDriverTool.exe --cli | Out-Host"),
    ('2. Query information and a download URL for a specific model only:', ".\\NvidiaDriverTool.exe --gpu \"RTX 4000 Ada\" | Out-Host"),
    ("3. Fully automatic detect, download, tweak and silent clean install:", ".\\NvidiaDriverTool.exe --auto --silent"),
    ('4. Apply TDR-related diagnostic settings only and exit (administrator rights required):', ".\\NvidiaDriverTool.exe --tdr-only"),
    ("5. Run with English output (combinable with any command):", ".\\NvidiaDriverTool.exe --cli --lang en | Out-Host"),
]
for desc, cmd in cli_rows:
    body(doc, desc, CN)
    mono(doc, cmd, CN)
doc.add_paragraph()
make_table(doc, ["Switch", "Description"], [
    ["--cli", "Headless CLI mode; prints GPU and driver info"],
    ["--gpu \"model\"", 'Specify the complete GPU model. Alone, this only performs an online query. Combined with --auto it proceeds to installation on this machine; it is not a download-only mode.'],
    ["--auto", "Full pipeline: detect -> query -> download -> tweaks -> install"],
    ["--silent", "Requests silent installation (-s); permission prompts or errors may still need attention"],
    ["--tdr-only", "Only inject TdrDelay / TdrDdiDelay = 60s registry values, then exit"],
    ["--lang en", 'Select English GUI and localized messages. Some fixed CLI text and system errors are not translated by this option.'],
], CN, widths=[3.2, 12])

# 7. FAQ
h1(doc, "7. FAQ", CN)
h2(doc, "TDR and GPU resets", CN)
body(doc, "TDR concerns whether GPU work can finish or be preempted promptly, not the total duration of a CUDA job. TdrDelay changes the preemption timeout threshold. TdrDdiDelay is the time allowed for threads to leave the driver; it is not extra CUDA execution time.", CN)
body(doc, "First update only the selected driver branch, reboot and reproduce the affected workload. If resets continue, collect Windows events and CUDA errors before testing TDR separately. Longer timeouts cannot repair hardware, power or thermal faults or a genuine hang. Record GPU resets, self-recovery events and completed jobs; a surviving application alone does not prove that resets have stopped.", CN)
body(doc, "Microsoft reserves these registry keys for targeted driver-development testing and debugging, rather than routine changes by end users or applications. Follow the approved maintenance procedure and record original settings.", CN)
body(doc, "References Microsoft Learn", CN)
body(doc, "https://learn.microsoft.com/en-us/windows-hardware/drivers/display/tdr-registry-keys", CN)
body(doc, "https://learn.microsoft.com/en-us/windows-hardware/drivers/display/timeout-detection-and-recovery", CN)
faq = [
    ("Q: Stability tweak fails with \"please run as Administrator\"?",
     "A: Registry writes and driver installation need admin rights. Right-click the exe and \"Run as administrator\"."),
    ("Q: A console window flashes on launch?",
     "A: Fixed since v1.0. A console is only attached when launched from a terminal (PowerShell / CMD); double-clicking never shows a console flash."),
    ("Q: The driver version shows red - what does that mean?",
     'A: It is below the built-in 572.60 threshold. Decide whether to upgrade based on the actual GPU and algorithm requirements.'),
    ("Q: Driver query or download fails?",
     'A: Read the exact error and [NETWORK] messages. Transient service errors and timeouts get limited retries; wait as directed for HTTP 429. Complete network login if a login page is returned. Check time/proxy settings for certificate errors and disk space/permissions for write failures. Not all failures are rate limiting.'),
    ("Q: Can a driver downloaded manually from the website be installed with this tool?",
     'A: Yes. If no current tool download is available, click Install Driver and choose the correct official package in the file picker. It need not be in Downloads; the folder is not scanned automatically.'),
    ("Q: Difference between \"Auto Deploy All\" and \"4. Install Driver\"?",
     "A: Auto Deploy requests silent installation; button 4 opens the installer wizard. Permission prompts or installer errors may still require attention. Verify the final installation result."),
    ("Q: Is a reboot required after installation?",
     "A: Yes. The installer uses -noreboot, so restart the computer manually to make the driver and registry tweaks take full effect."),
    ("Q: Where is the downloaded package saved?",
     "A: In the current user's Downloads folder; the full path is printed in the log."),
    ("Q: Do professional cards (Quadro / RTX compute) get the same driver as gaming cards?",
     'A: No. GeForce explicitly requests Studio without falling back to Game Ready. Workstation RTX PRO / Quadro models use the professional product category. Check the branch name, not just the version number; a higher-version data-center driver is not a substitute for a workstation package.'),
    ("Q: Which Windows versions are supported?",
     'A: Matching currently targets Windows 10 / 11 64-bit desktop drivers. Check official package support. Windows Server, 32-bit systems and notebook models are not guaranteed.'),
    ("Q: The window shows \"Not Responding\" when I close the program?",
     "A: Fixed in the current build. Closing the window now destroys it properly and the app exits immediately; any pending background task winds down within seconds instead of leaving a hung window."),
    ("Q: Are the URLs in the log clickable?",
     "A: Yes. The log is color-coded by severity, and the official CDN link and lookup-page URLs are clickable hyperlinks - one click opens them in your default browser."),
    ("Q: It warns that some programs are using the GPU - what should I do?",
     "A: Close the listed programs (imaging software, inference services, browsers, conferencing) before installing; otherwise installation may fail, files may be locked, or a forced reboot may be required."),
]
for q, a in faq:
    body(doc, q, CN, bold=True)
    body(doc, a, CN)

# 8. Notes
h1(doc, "8. Important Notes", CN)
for s in [
    "Close other GPU-consuming programs (inference services, imaging software) before installing the driver.",
    "Clean install (-clean) resets old driver personalization (e.g. NVIDIA Control Panel custom settings).",
    'TDR values do not automatically revert after an installation. Record original values or their absence before changes, then restore them through the maintenance procedure after testing and reboot if needed. Do not reapply these values unconditionally after every driver upgrade.',
    "Do not pull drivers repeatedly in a short period to avoid NVIDIA CDN rate limiting.",
    "Obtain this tool only from official channels; do not download it from third-party sites.",
]:
    body(doc, s, CN, style='List Bullet')

finalize_manual(doc, CN)
out = r"D:\NvidiaDriverTool\NVIDIA Driver Downloader & Deployer - User Manual (EN).docx"
doc.save(out)
print("saved:", out)
