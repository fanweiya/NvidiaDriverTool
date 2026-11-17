# 生成 Windows 安装包、免安装便携版可执行文件并发布更新包。
# 在目录执行：.\build.ps1 [-Upload]
param(
    [switch]$Upload
)

$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

$candidates = @(
    (Join-Path $env:USERPROFILE 'sdk\go\bin'),
    (Join-Path $env:USERPROFILE 'go\bin'),
    (Join-Path $env:USERPROFILE '.bun\bin'),
    'C:\Program Files\Go\bin'
)
foreach ($dir in $candidates) {
    if ((Test-Path $dir) -and ($env:Path -notlike "*$dir*")) {
        $env:Path = "$dir;$env:Path"
    }
}

if (-not $env:MYGO_UPDATER_PRIVATE_KEY) {
    $keyCandidates = @(
        'C:\workspace\fanweiya相关\mygo-update-keys\mygo-update.key',
        'C:\workspace\fanweiya相关\snapbridge-keys\mygo-update.key',
        (Join-Path $env:APPDATA 'mygo\update-keys\mygo-update.key')
    )
    foreach ($cand in $keyCandidates) {
        if (Test-Path $cand) {
            $env:MYGO_UPDATER_PRIVATE_KEY = (Get-Content $cand -Raw).Trim()
            break
        }
    }
}

if (-not $env:AWS_ACCESS_KEY_ID) {
    $env:AWS_ACCESS_KEY_ID = '59b0703c210b3deab1766050b2ec05f4'
}
if (-not $env:AWS_SECRET_ACCESS_KEY) {
    $env:AWS_SECRET_ACCESS_KEY = '6d8496aef904d64791129eeb4e45c5d0e9886afa4abaf80f6fb061a8e820d45c'
}
if (-not $env:AWS_REGION) {
    $env:AWS_REGION = 'auto'
}

$buildArgs = @('build')
if ($Upload) {
    $buildArgs += '-upload'
}

& mygo @buildArgs
if ($LASTEXITCODE -ne 0) {
    throw "mygo build 失败，退出码 $LASTEXITCODE"
}

# 复制一份主可执行文件到根目录，提供免安装单文件执行入口；缺失时立即报错终止
$builtExe = 'build\windows-amd64\NvidiaDriverTool.exe'
if (-not (Test-Path $builtExe)) {
    throw "主可执行文件缺失: $builtExe（mygo build 未产出预期产物）"
}
Copy-Item -Path $builtExe -Destination '.\NvidiaDriverTool.exe' -Force

# 打包免安装便携版 zip 压缩包
$mygoConfig = Get-Content 'mygo.json' -Raw | ConvertFrom-Json
$ver = $mygoConfig.version
$portableZipName = "nvidiadrivertool-$ver-windows-amd64-portable.zip"
$portableZipPath = "build\windows-amd64\$portableZipName"

# 每次构建无条件先删旧包，避免打包或上传失败时残留上次构建的 zip
if (Test-Path $portableZipPath) {
    Remove-Item $portableZipPath -Force
}
Compress-Archive -Path $builtExe -DestinationPath $portableZipPath
Write-Host "已生成免安装便携版: $portableZipPath"

# 上传便携版压缩包到 R2 对象存储
if ($Upload) {
    Write-Host "正在上传免安装便携版至 Cloudflare R2..."
    $uploader = 'C:\workspace\fanweiya相关\upload_r2.py'
    if (-not (Test-Path $uploader)) {
        throw "上传脚本缺失: $uploader"
    }
    & python $uploader $portableZipPath "nvidiadrivertool/$portableZipName" 'application/zip'
    if ($LASTEXITCODE -ne 0) {
        throw "上传 R2 失败，退出码 $LASTEXITCODE"
    }
}

Write-Host '=== 构建完成，产物列表:'
Get-ChildItem -Path 'build' -Recurse -File | Select-Object FullName, Length
