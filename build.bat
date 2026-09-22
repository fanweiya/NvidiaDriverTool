@echo off
chcp 65001 > nul
echo ====================================================
echo   Building NVIDIA Official Driver Tool (Go Native)
echo ====================================================
cd /d "%~dp0"

echo [1/2] Compiling Windows icon resource with official NVIDIA branding...
windres -i version.rc -O coff -o version.syso
if %ERRORLEVEL% neq 0 (
    echo Warning: windres failed, building without embedded icon.
)

echo [2/2] Compiling standalone executable...
"C:\Program Files\Go\bin\go.exe" build -ldflags "-s -w -H windowsgui" -o "..\NvidiaDriverTool.exe" .

if %ERRORLEVEL% equ 0 (
    echo.
    echo ====================================================
    echo [BUILD SUCCESS] Executable generated at:
    echo %~dp0..\NvidiaDriverTool.exe
    echo ====================================================
) else (
    echo.
    echo [BUILD FAILED] Error code: %ERRORLEVEL%
)
pause
