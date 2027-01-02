<div align="center">

<img src="resources/icon.png" width="96" height="96" alt="NvidiaDriverTool">

# NvidiaDriverTool

**Find a Windows driver for your NVIDIA GPU.**<br>
Check the installed version, download an installer or automate deployment from the command line.

[![Release](https://img.shields.io/github/v/release/fanweiya/NvidiaDriverTool?color=2563eb)](https://github.com/fanweiya/NvidiaDriverTool/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/fanweiya/NvidiaDriverTool/total)](https://github.com/fanweiya/NvidiaDriverTool/releases)
[![Stars](https://img.shields.io/github/stars/fanweiya/NvidiaDriverTool?style=flat)](https://github.com/fanweiya/NvidiaDriverTool/stargazers)
[![CI](https://img.shields.io/github/actions/workflow/status/fanweiya/NvidiaDriverTool/ci.yml?branch=main&label=CI)](https://github.com/fanweiya/NvidiaDriverTool/actions/workflows/ci.yml)
<br>
[![Windows x64](https://img.shields.io/badge/Windows-x64-0078D4)](https://github.com/fanweiya/NvidiaDriverTool/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/fanweiya/NvidiaDriverTool?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/license-MIT-15803d)](LICENSE)

**English** · [简体中文](README.zh-CN.md) &nbsp; | &nbsp; [Download EXE](https://github.com/fanweiya/NvidiaDriverTool/releases/latest/download/NvidiaDriverTool.exe) · [Installer and ZIP](https://github.com/fanweiya/NvidiaDriverTool/releases/latest) · [Changelog](CHANGELOG.md)

</div>

## Check your driver

1. Download **NvidiaDriverTool.exe** and run it on Windows x64. Choose English or Simplified Chinese in the app.
2. Detect the GPU and check the reported model and installed driver version.
3. Query NVIDIA's catalog. Review the matched product, driver branch, version, release date and package size.
4. Download the package to keep it for later, or start installation when your GPU workloads have stopped.

This independent utility retrieves drivers from NVIDIA. It searches for Studio drivers on supported GeForce models and uses the appropriate workstation or data center category for professional GPUs. A Studio query checks the returned branch before accepting a package.

## Command line

Run these examples from the directory containing the executable. The first command only queries the catalog. The second downloads a driver for a named model without installing it.

```powershell
.\NvidiaDriverTool.exe --cli --lang en
.\NvidiaDriverTool.exe --gpu "RTX 4000 Ada" --download-only
```

| Option | Behavior |
| --- | --- |
| `--cli` | Detect the local GPU and print the matching driver information |
| `--gpu "model"` | Query a specific GPU instead of detecting the local card |
| `--download-only` | Download the installer, print its path and exit |
| `--lang en` or `--lang zh` | Set the language and save the preference |
| `--selftest` | Report the UI backend, GPU process check and translation counts |
| `--auto` | Detect, download, apply the TDR settings and start a clean driver installation |
| `--silent` | Request silent installation when used with `--auto` |
| `--tdr-only` / `--tdr-restore` | Apply the timeout settings alone or restore the saved values |

**Before using automation:** `--auto` changes Windows settings and starts a clean installation. The TDR step backs up the original `TdrDelay` and `TdrDdiDelay` values and sets both to 15 seconds. Registry changes require administrator privileges. Save your work, stop GPU tasks and allow time for a possible restart. For a download alone, use `--download-only` with an optional `--gpu` argument.

## Downloads and diagnostics

- Choose a download folder, set a speed limit and select system, direct or manual proxy mode. The settings panel includes a connection test.
- The downloader tries NVIDIA's regional and global endpoints. Keep the partial download and its metadata together to resume an interrupted transfer.
- Filter the on-screen log by keyword or severity, copy selected lines or export the log. Local logs are stored in `%LOCALAPPDATA%\NvidiaDriverTool\logs`.
- The tray menu reopens the window or exits the app. Closing to the tray is optional.

## App updates

Choose the versioned `-portable.zip` or the installer on [Releases](https://github.com/fanweiya/NvidiaDriverTool/releases) for a build with signed app updates. The update service distributes the utility itself. Driver queries and downloads use NVIDIA's servers.

The MyGo updater checks for new versions in the background and verifies the full package's Ed25519 signature. Set `automaticChecks` to `false` in `%APPDATA%\NVIDIA Driver Tool\updater.json` to turn off scheduled checks. Preserve the other fields in that file.

## Build and test

Use Windows x64 and the Go version in [go.mod](go.mod). The local build can run the GUI and command-line queries.

```powershell
go test -count=1 ./...
go build -trimpath -ldflags "-s -w -H windowsgui" -o NvidiaDriverTool.exe .
.\NvidiaDriverTool.exe --selftest
```

[detector.go](detector.go) identifies the GPU, [api.go](api.go) matches products, [download_engine.go](download_engine.go) manages transfers and [installer.go](installer.go) starts the installer. [optimizer.go](optimizer.go) handles TDR backup and restoration. Local builds need no signing key. Push a matching version tag to run the [release workflow](.github/workflows/release.yml). Only the signing step reads the project's Ed25519 key from the `update-signing` environment. The workflow signs the manifest and full package and publishes them to GitHub Releases.

The updater tries GitHub Releases directly, then gh-proxy.com and gh-proxy.org for the same public assets if a download or verification fails. It verifies the signed manifest and the package before installation. Older installations use their original address to find the transition release. Restart after updating.

CI quota routing: spending-limit/budget exhaustion counts as exhausted quota and switches to 240; payment failure/card problems do not switch; a failed or timed-out quota check defaults to route=hosted and does not block the release chain.

## License

[MIT](LICENSE)
