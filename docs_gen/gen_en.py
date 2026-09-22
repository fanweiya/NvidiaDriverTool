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
    ["Version: v1.0 (Chinese / English UI supported)",
     "",
     "Copyright: Shanghai Ruiyu Biotech Co., Ltd."],
    CN)

# 1. Introduction
h1(doc, "1. Introduction", CN)
body(doc, "This tool is a standalone NVIDIA driver fetcher and stability deployer designed for high-content microscopy imaging, machine-vision analysis and deep-learning deployment. Key features:", CN)
for s in [
    "No Python, no external DLL runtimes, no Chrome browser required - a single portable exe.",
    "Full support for the entire NVIDIA GeForce / RTX / Quadro GPU and compute-card family.",
    "Automatically identifies the local GPU and matches it against NVIDIA's official metadata database (23,000+ products) for direct CDN download links.",
    "Consumer cards get the latest Studio / Game Ready DCH driver; professional and industrial cards automatically get Quadro / Enterprise Certified Production Branch drivers.",
    "Built-in crash-proof stability optimization: one click injects TdrDelay = 60 s and TdrDdiDelay = 60 s registry values, eliminating driver timeouts, freezes and BSODs caused by long AI inference (> 2 s GPU stalls); locks persistence/performance mode automatically.",
    "One-click Chinese / English UI switching for international teams.",
    "Smart download fault tolerance: if the official CDN fails, it retries automatically through an edge proxy; after repeated failures it offers the official manual-download page as a fallback.",
    "Color-coded log: errors in red, warnings in orange, success in green, download progress and links in blue.",
    "Log URLs are clickable - one click opens the link in your default browser.",
    "Before downloading or installing, the tool detects programs that may be using the GPU (imaging software, inference services, browsers, conferencing) and prompts you to close them.",
    "Both GUI and CLI modes, ready for automated deployment scripts.",
]:
    body(doc, s, CN, style='List Bullet')

# 2. Requirements
h1(doc, "2. Requirements & Preparation", CN)
make_table(doc, ["Item", "Requirement / Notes"], [
    ["Operating system", "Windows 10 / Windows 11 (64-bit), Windows Server"],
    ["Launch", "Double-click NvidiaDriverTool.exe; no installation needed"],
    ["Privileges", "Run as Administrator (registry injection and driver installation require admin rights)"],
    ["Network", "Access to www.nvidia.com for driver lookup and download"],
    ["Driver baseline", "Driver version >= 572.60 recommended; older versions may break some AI features"],
], CN, widths=[3.6, 11.6])
note(doc, "Right-click the exe and choose \"Run as administrator\", otherwise registry tweaks and driver installation may fail.", CN)

# 3. UI overview
h1(doc, "3. Interface Overview", CN)
body(doc, "The main window opens on launch and auto-detects the local GPU. The red numbers in the figure correspond to the table below:", CN)
add_picture_center(doc, r"D:\NvidiaDriverTool\docs_gen\en_annotated.png", 15.5, "Figure 3-1  Main window and region map (English UI)", CN)
make_table(doc, ["No.", "Name", "Description"], [
    ["1", "Local GPU & Driver Status", "Detected GPU model (with probe source), current driver version, and baseline check (green = OK / red = upgrade needed)."],
    ["2", "NVIDIA Official Driver Match", "After \"Query Driver\": matched model, latest driver version, driver type, package size and release date."],
    ["3", "Deployment & Stability Options", "Two checkboxes: Clean install (-clean, checked by default) and Apply stability tweaks (checked by default)."],
    ["4", "Progress bar / Log", "Live download progress, speed and size, plus step-by-step execution logs. The log is color-coded (red = error, orange = warning, green = success, blue = progress/links) and URLs are clickable - clicking one opens the link in your default browser."],
    ["5", "Action buttons", "1. Detect GPU -> 2. Query Driver -> 3. Download -> 4. Install Driver -> 5. Apply Stability, plus \"Auto Deploy All\"."],
    ["6", "Language toggle", "Top-right corner; switches all UI text between Chinese and English."],
], CN, widths=[1.2, 4.2, 9.8])

# 4. GUI workflow
h1(doc, "4. Standard GUI Workflow", CN)
body(doc, "Follow the numbered buttons 1 -> 2 -> 3 -> 4 in order:", CN)

h2(doc, "Step 1: Detect GPU (1. Detect GPU)", CN)
body(doc, "Detection runs automatically on launch; click the button only to rescan.", CN, style='List Number')
body(doc, "The \"Local GPU & Driver Status\" area shows the GPU model and current driver version.", CN, style='List Number')
body(doc, "Check the baseline result: green \"meets baseline (>= 572.60)\" = OK; red \"below baseline\" = upgrade required.", CN, style='List Number')

h2(doc, "Step 2: Query Driver (2. Query Driver)", CN)
body(doc, "Connects to NVIDIA's official metadata service and matches the local GPU automatically.", CN, style='List Number')
body(doc, "Shows the latest driver version, type (GeForce official / Quadro / Enterprise certified), package size and release date; the direct CDN link is printed in the log.", CN, style='List Number')
note(doc, "If the log says \"Please run step 1 (Detect GPU) first\", perform Step 1 first.", CN)

h2(doc, "Step 3: Download (3. Download)", CN)
body(doc, "Before downloading, the tool scans for programs that may be holding the GPU (Python inference, imaging software, browsers, video conferencing) and warns you in the log; close them if listed.", CN, style='List Number')
body(doc, "Downloads the installer from NVIDIA's official CDN at full speed with a live progress bar and log.", CN, style='List Number')
body(doc, "If the direct CDN connection fails (e.g. rate limiting), the tool automatically retries through an EdgeMirror edge proxy - no action needed.", CN, style='List Number')
body(doc, "The finished package is saved to your Downloads folder; the full path is printed in the log.", CN, style='List Number')
note(doc, "Avoid pulling drivers repeatedly in a short time - NVIDIA's CDN rate-limits frequent requests. After several consecutive failures, the log shows the official lookup page in red and pops up a dialog: click Yes to open https://www.nvidia.com/en-us/drivers/ in your browser and download the matching model/version manually.", CN)

h2(doc, "Step 4: Install Driver (4. Install Driver)", CN)
body(doc, "Confirm the two checkboxes under \"Deployment & Stability Options\" (both checked by default).", CN, style='List Number')
body(doc, "Click to apply stability tweaks first (if checked); the tool again warns about GPU-consuming programs before launching the NVIDIA installer wizard (GUI) with -clean and -noreboot flags.", CN, style='List Number')
body(doc, "Finish the installation in the popup NVIDIA wizard, then reboot.", CN, style='List Number')
note(doc, "Smart detection: if this tool has not downloaded a driver yet, it first auto-detects a manually downloaded NVIDIA installer in your Downloads folder; if none is found, a file picker opens so you can locate it. Drivers downloaded manually from the website can therefore be installed through this button too.", CN)

h2(doc, "Step 5: Apply Stability (5. Apply Stability)", CN)
body(doc, "Standalone injection of the stability tweaks: TdrDelay = 60 s, TdrDdiDelay = 60 s registry values, and persistence/high-performance mode - usable without installing any driver.", CN, style='List Number')

h2(doc, "Recommended: Auto Deploy All", CN)
body(doc, "Click \"Auto Deploy All\" to run the full pipeline: detect GPU -> match driver -> download -> stability tweaks -> silent install. No NVIDIA wizard appears and no interaction is needed - ideal for fresh machines and batch deployment.", CN)
note(doc, "Auto Deploy uses silent installation (-s). If you prefer to see the installer wizard, use the step-by-step 1 -> 4 buttons instead.", CN)

# 5. Options
h1(doc, "5. Deployment & Stability Options", CN)
make_table(doc, ["Option", "Default", "Description"], [
    ["Clean install (-clean)", "Checked", "Thoroughly removes old driver leftovers and conflicting files before install, preventing mixed-driver black screens and driver crashes."],
    ["Apply stability tweaks", "Checked", "Writes registry values TdrDelay = 60 and TdrDdiDelay = 60 (seconds) and enables persistence/high-performance mode via nvidia-smi."],
], CN, widths=[4.2, 1.8, 9.2])

# 6. CLI
h1(doc, "6. Command Line (CLI) Mode", CN)
body(doc, "Run the following commands in PowerShell or CMD - ideal for automation and offline pre-download:", CN)
cli_rows = [
    ("1. Show local GPU and latest official driver info only:", ".\\NvidiaDriverTool.exe --cli | Out-Host"),
    ("2. Query the official driver for a specific GPU (offline pre-download):", ".\\NvidiaDriverTool.exe --gpu \"RTX 4000 Ada\" | Out-Host"),
    ("3. Fully automatic detect, download, tweak and silent clean install:", ".\\NvidiaDriverTool.exe --auto --silent"),
    ("4. Only inject the TdrDelay = 60s anti-crash registry values:", ".\\NvidiaDriverTool.exe --tdr-only"),
    ("5. Run with English output (combinable with any command):", ".\\NvidiaDriverTool.exe --cli --lang en | Out-Host"),
]
for desc, cmd in cli_rows:
    body(doc, desc, CN)
    mono(doc, cmd, CN)
doc.add_paragraph()
make_table(doc, ["Switch", "Description"], [
    ["--cli", "Headless CLI mode; prints GPU and driver info"],
    ["--gpu \"model\"", "Manually specify the target GPU model (e.g. \"RTX 4000 Ada\") for offline lookup"],
    ["--auto", "Full pipeline: detect -> query -> download -> tweaks -> install"],
    ["--silent", "Silent driver installation (-s flag, zero interaction)"],
    ["--tdr-only", "Only inject TdrDelay / TdrDdiDelay = 60s registry values, then exit"],
    ["--lang en", "Use English UI/log output (Chinese by default)"],
], CN, widths=[3.2, 12])

# 7. FAQ
h1(doc, "7. FAQ", CN)
faq = [
    ("Q: Stability tweak fails with \"please run as Administrator\"?",
     "A: Registry writes and driver installation need admin rights. Right-click the exe and \"Run as administrator\"."),
    ("Q: A console window flashes on launch?",
     "A: Fixed since v1.0. A console is only attached when launched from a terminal (PowerShell / CMD); double-clicking never shows a console flash."),
    ("Q: The driver version shows red - what does that mean?",
     "A: The current driver is below the 572.60 baseline and some AI features may fail. Follow Steps 2-4 to upgrade."),
    ("Q: Driver query or download fails?",
     "A: First check access to www.nvidia.com. Failed downloads automatically retry via the edge proxy; if it keeps failing (likely rate limiting), wait a few minutes or follow the log hint to the official driver page for a manual download."),
    ("Q: Can a driver downloaded manually from the website be installed with this tool?",
     "A: Yes. Put the installer in your Downloads folder and click [4. Install Driver] - it is detected automatically; otherwise a file picker lets you locate it."),
    ("Q: Difference between \"Auto Deploy All\" and \"4. Install Driver\"?",
     "A: Auto Deploy installs silently with no window and no clicks; button 4 opens the NVIDIA wizard so you can confirm each step."),
    ("Q: Is a reboot required after installation?",
     "A: Yes. The installer uses -noreboot, so restart the computer manually to make the driver and registry tweaks take full effect."),
    ("Q: Where is the downloaded package saved?",
     "A: In the current user's Downloads folder; the full path is printed in the log."),
    ("Q: Do professional cards (Quadro / RTX compute) get the same driver as gaming cards?",
     "A: No. The tool distinguishes them automatically: consumer cards get Game Ready / Studio DCH drivers, while professional and compute cards get Quadro / Enterprise Certified Production Branch drivers."),
    ("Q: Which Windows versions are supported?",
     "A: All 64-bit Windows 10 and Windows 11 editions, no version distinction needed; 32-bit systems are not supported."),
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
    "TdrDelay registry values survive driver reinstalls, but re-apply the stability tweaks after a major driver upgrade.",
    "Do not pull drivers repeatedly in a short period to avoid NVIDIA CDN rate limiting.",
    "Obtain this tool only from official channels; do not download it from third-party sites.",
]:
    body(doc, s, CN, style='List Number')

out = r"D:\NvidiaDriverTool\NVIDIA Driver Downloader & Deployer - User Manual (EN).docx"
doc.save(out)
print("saved:", out)
