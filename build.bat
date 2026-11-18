@echo off
chcp 65001 > nul
echo ====================================================
echo   Building NVIDIA Official Driver Tool (mygo native UI)
echo ====================================================
cd /d "%~dp0"

set GOTOOLCHAIN=auto
set CGO_ENABLED=0
set GOPROXY=https://proxy.golang.org,direct

echo [1/3] Compiling Windows icon resource...
windres -i version.rc -O coff -o version.syso
if %ERRORLEVEL% neq 0 (
    echo Warning: windres failed, keeping existing version.syso.
)

echo [2/3] Resolving Go modules...
where go >nul 2>nul
if %ERRORLEVEL% neq 0 (
    echo [BUILD FAILED] Go toolchain not found in PATH. Install Go 1.27.3+ or add it to PATH.
    pause
    exit /b 1
)
go mod tidy
if %ERRORLEVEL% neq 0 (
    echo [BUILD FAILED] go mod tidy failed.
    pause
    exit /b 1
)

echo [3/3] Compiling standalone executable...
go build -ldflags "-s -w -H windowsgui" -o "NvidiaDriverTool.exe" .

if %ERRORLEVEL% equ 0 (
    echo.
    echo ====================================================
    echo [BUILD SUCCESS] Executable generated at:
    echo %~dp0NvidiaDriverTool.exe
    echo ====================================================
) else (
    echo.
    echo [BUILD FAILED] Error code: %ERRORLEVEL%
    pause
    exit /b 1
)
pause
