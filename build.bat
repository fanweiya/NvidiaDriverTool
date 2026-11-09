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
"C:\Program Files\Go\bin\go.exe" mod tidy
if %ERRORLEVEL% neq 0 (
    echo [BUILD FAILED] go mod tidy failed.
    pause
    exit /b 1
)

echo [3/3] Compiling standalone executable...
"C:\Program Files\Go\bin\go.exe" build -ldflags "-s -w -H windowsgui" -o "NvidiaDriverTool.exe" .

if %ERRORLEVEL% equ 0 (
    echo.
    echo ====================================================
    echo [BUILD SUCCESS] Executable generated at:
    echo %~dp0NvidiaDriverTool.exe
    echo ====================================================
) else (
    echo.
    echo [BUILD FAILED] Error code: %ERRORLEVEL%
)
pause
