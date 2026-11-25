# 生成 Windows 安装包、免安装便携版可执行文件并发布更新包。
# 在目录执行：.\build.ps1 [-Upload]
param(
    [switch]$Upload
)

$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

if ($Upload -and (-not $env:AWS_ACCESS_KEY_ID -or -not $env:AWS_SECRET_ACCESS_KEY)) {
    throw '上传前必须设置 AWS_ACCESS_KEY_ID 与 AWS_SECRET_ACCESS_KEY'
}

# 上传脚本存在性在构建前就校验：缺失时直接失败，不浪费一次完整构建。
$uploader = 'C:\workspace\fanweiya相关\upload_r2.py'
if ($Upload -and -not (Test-Path -LiteralPath $uploader)) {
    throw "上传脚本缺失: $uploader"
}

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
        (Join-Path $env:APPDATA 'mygo\update-keys\mygo-update.key')
    )
    foreach ($cand in $keyCandidates) {
        if (Test-Path $cand) {
            $env:MYGO_UPDATER_PRIVATE_KEY = (Get-Content $cand -Raw).Trim()
            break
        }
    }
}

if ($Upload -and -not $env:MYGO_UPDATER_PRIVATE_KEY) {
    throw '上传前必须提供更新签名私钥'
}
if ($Upload -and -not $env:AWS_REGION) {
    $env:AWS_REGION = 'auto'
}

$buildArgs = @('build')
if ($Upload) {
    $buildArgs += '-upload'
}

# 正式构建由 mygo 根据当前配置生成 PE 图标与版本资源。
$legacyResource = Join-Path $PSScriptRoot 'version.syso'
$savedResource = $null
if (Test-Path -LiteralPath $legacyResource -PathType Leaf) {
    $buildDir = Join-Path $PSScriptRoot 'build'
    New-Item -Path $buildDir -ItemType Directory -Force | Out-Null
    $savedResource = Join-Path $buildDir (".local-version-$([guid]::NewGuid()).syso")
    Move-Item -LiteralPath $legacyResource -Destination $savedResource
}
try {
    & mygo @buildArgs
    if ($LASTEXITCODE -ne 0) {
        throw "mygo build 失败，退出码 $LASTEXITCODE"
    }
} finally {
    if ($savedResource) {
        Move-Item -LiteralPath $savedResource -Destination $legacyResource
    }
}

# 复制一份主可执行文件到根目录，供用户直接运行。
$builtExe = 'build\windows-amd64\NvidiaDriverTool.exe'
if (-not (Test-Path -LiteralPath $builtExe)) {
    throw "主可执行文件缺失: $builtExe"
}
Copy-Item -LiteralPath $builtExe -Destination '.\NvidiaDriverTool.exe' -Force

# 打包免安装便携版 ZIP。
$mygoConfig = Get-Content 'mygo.json' -Raw | ConvertFrom-Json
$ver = $mygoConfig.version
$portableZipName = "nvidiadrivertool-$ver-windows-amd64-portable.zip"
$portableZipPath = "build\windows-amd64\$portableZipName"
if (Test-Path -LiteralPath $portableZipPath) {
    Remove-Item -LiteralPath $portableZipPath -Force
}
Compress-Archive -LiteralPath $builtExe -DestinationPath $portableZipPath
Write-Host "已生成免安装便携版: $portableZipPath"

if ($Upload) {
    Write-Host '正在上传免安装便携版至 Cloudflare R2...'
    & python $uploader $portableZipPath "nvidiadrivertool/$portableZipName" 'application/zip'
    if ($LASTEXITCODE -ne 0) {
        throw "上传 R2 失败，退出码 $LASTEXITCODE"
    }
}

Write-Host '=== 构建完成，产物列表:'
Get-ChildItem -Path 'build' -Recurse -File | Select-Object FullName, Length
