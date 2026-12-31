param(
    [switch]$SkipBuild,
    [switch]$Prepared,
    [string]$ExecutablePath
)

$ErrorActionPreference = 'Stop'
if ($args.Count -gt 0 -or -not (Get-Variable -Name Prepared -Scope Local -ErrorAction SilentlyContinue)) { throw 'Installer parameters were not parsed; version changes are blocked.' }

$root = Split-Path -Parent $PSScriptRoot
$appDir = Join-Path $root 'desktop-wails'
$nsisDir = Join-Path $appDir 'build\windows\nsis'
$payloadDir = Join-Path $appDir 'build\installer\payload'
$distDir = Join-Path $root 'dist'
$exePath = Join-Path $appDir 'bin\xcsave.exe'
if ($ExecutablePath) { $exePath = [System.IO.Path]::GetFullPath($ExecutablePath) }

function Resolve-Tool([string]$preferred, [string]$fallbackName) {
    if ($preferred -and (Test-Path -LiteralPath $preferred)) { return $preferred }
    $command = Get-Command $fallbackName -ErrorAction SilentlyContinue
    if ($command) { return $command.Source }
    throw "找不到 $fallbackName（可修改脚本内路径后重试）"
}

$wails3 = Resolve-Tool '' 'wails3'
$makensis = Resolve-Tool 'C:\Program Files (x86)\NSIS\makensis.exe' 'makensis'

if ($ExecutablePath -and -not $SkipBuild) { throw '指定预构建程序路径时请同时传入 -SkipBuild。' }
# Package the same artwork for the tray, shell, wizard and uninstaller.
# NSIS loads 24-bit BMP resources with fixed aspect ratios.
$iconPath = Join-Path $appDir 'build\appicon.png'
Copy-Item -LiteralPath $iconPath -Destination (Join-Path $appDir 'frontend\public\brand-icon.png') -Force
Add-Type -AssemblyName System.Drawing
function Write-WizardBitmap([string]$Name, [int]$Width, [int]$Height, [int]$Size) {
    $source = [Drawing.Image]::FromFile($iconPath)
    $bitmap = [Drawing.Bitmap]::new($Width, $Height, [Drawing.Imaging.PixelFormat]::Format24bppRgb)
    $g = [Drawing.Graphics]::FromImage($bitmap)
    try {
        $g.Clear([Drawing.Color]::White)
        $g.InterpolationMode = [Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
        $g.DrawImage($source, [int](($Width-$Size)/2), [int](($Height-$Size)/2), $Size, $Size)
        $bitmap.Save((Join-Path $nsisDir $Name), [Drawing.Imaging.ImageFormat]::Bmp)
    } finally {
        $g.Dispose()
        $bitmap.Dispose()
        $source.Dispose()
    }
}
Write-WizardBitmap 'wizard.bmp' 164 314 128
Write-WizardBitmap 'header.bmp' 150 57 48

$versionScript = Join-Path $PSScriptRoot 'client-version.mjs'
$mode = if ($SkipBuild -or $Prepared) { '--check' } else { '--next' }
& node $versionScript $mode
if ($LASTEXITCODE -ne 0) { throw '版本检查失败，已停止打包。' }
$release = Get-Content -LiteralPath (Join-Path $appDir 'beta\channel.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$displayVersion = $release.version
$appBuild = $release.build
$numericVersion = "$displayVersion.$([int]$appBuild)"
$installerName = "$($release.artifactPrefix)-v$displayVersion-windows-amd64-setup.exe"
$installerPath = Join-Path $distDir $installerName
$stagedPath = Join-Path $distDir ".$installerName.$PID.exe"
if (Test-Path -LiteralPath $installerPath) { throw "已存在 $installerName，禁止覆盖已生成的版本。" }

function Assert-ClientBinary([string]$path) {
    $info = (Get-Item -LiteralPath $path).VersionInfo
    $fixed = "$($info.FileMajorPart).$($info.FileMinorPart).$($info.FileBuildPart).$($info.FilePrivatePart)"
    if ($info.ProductVersion -ne $displayVersion -or $fixed -ne $numericVersion) {
        throw "$path 的文件版本为 $fixed，应为 $numericVersion。"
    }
}

if (-not $SkipBuild) {
    $binDir = "bin/release-$appBuild"
    $exePath = Join-Path $appDir "$binDir/$($release.exeName)"
    $running = Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exePath }
    if ($running) { throw '该构建的程序正在使用中，请保存并退出后使用 -Prepared 重试。' }
    Push-Location $appDir
    try {
        & $wails3 build "BIN_DIR=$binDir"
        if ($LASTEXITCODE -ne 0) { throw "wails3 build 失败（exit $LASTEXITCODE），请修复后使用 -Prepared 重试。" }
    } finally {
        Pop-Location
    }
}
if (-not (Test-Path -LiteralPath $exePath)) { throw "找不到主程序：$exePath" }
Assert-ClientBinary $exePath
$appVersionLine = (& $exePath -version | Out-String).Trim()
$expected = "$($release.artifactPrefix) v$displayVersion (build $appBuild, channel $($release.channel),"
if ($LASTEXITCODE -ne 0 -or -not $appVersionLine.StartsWith($expected)) {
    throw "主程序报告的版本不一致，已停止打包。$appVersionLine"
}
& $exePath -selftest
if ($LASTEXITCODE -ne 0) { throw '主程序自检失败，已停止打包。' }

$bootstrapper = Join-Path $nsisDir 'MicrosoftEdgeWebview2Setup.exe'
if (-not (Test-Path -LiteralPath $bootstrapper)) {
    & $wails3 generate webview2bootstrapper -dir $nsisDir
    if (-not (Test-Path -LiteralPath $bootstrapper)) {
        throw '无法生成 WebView2 bootstrapper（MicrosoftEdgeWebview2Setup.exe）'
    }
}

# Stage only the runtime files needed by the installed app. The host no longer
# ships a built-in game module; module payloads are integrated separately.
$resolvedPayload = [System.IO.Path]::GetFullPath($payloadDir)
$allowedPayloadRoot = [System.IO.Path]::GetFullPath((Join-Path $appDir 'build\installer')).TrimEnd('\') + '\'
if (-not $resolvedPayload.StartsWith($allowedPayloadRoot, [System.StringComparison]::OrdinalIgnoreCase)) { throw '安装包载荷目录越出预期目录，已停止。' }
if (Test-Path -LiteralPath $resolvedPayload) { Remove-Item -LiteralPath $resolvedPayload -Recurse -Force }
New-Item -ItemType Directory -Path $payloadDir -Force | Out-Null
$licenseDir = Join-Path $payloadDir 'licenses'
New-Item -ItemType Directory -Path $licenseDir -Force | Out-Null
foreach ($name in @('LICENSE', 'NOTICE')) {
    $source = Join-Path $root $name
    if (-not (Test-Path -LiteralPath $source)) { throw "Missing required license: $name" }
    Copy-Item -LiteralPath $source -Destination (Join-Path $licenseDir "$name.txt") -Force
}

New-Item -ItemType Directory -Path $distDir -Force | Out-Null

Push-Location $nsisDir
try {
    & $makensis `
        /INPUTCHARSET UTF8 `
        /V2 `
        "/DWAILS_INSTALL_SCOPE=user" `
        "/DXC_INSTALLER_OUTPUT=$stagedPath" `
        "/DINFO_PRODUCTVERSION=$numericVersion" `
        "/DINFO_DISPLAY_VERSION=$displayVersion" `
        "/DARG_WAILS_AMD64_BINARY=$exePath" `
        project.nsi
    if ($LASTEXITCODE -ne 0) { throw "makensis 失败（exit $LASTEXITCODE）" }
    Assert-ClientBinary $stagedPath
    # The two-argument Move refuses to replace an existing installer.
    [System.IO.File]::Move($stagedPath, $installerPath)
} finally {
    Pop-Location
    if (Test-Path -LiteralPath $stagedPath) { Remove-Item -LiteralPath $stagedPath -Force }
    Remove-Item -LiteralPath $resolvedPayload -Recurse -Force
}

$hash = (Get-FileHash -LiteralPath $installerPath -Algorithm SHA256).Hash.ToLowerInvariant()
$hashFile = Join-Path $distDir 'SHA256SUMS-windows-installer.txt'
"$hash  $installerName" | Set-Content -LiteralPath "$installerPath.sha256" -Encoding ASCII
Copy-Item -LiteralPath "$installerPath.sha256" -Destination $hashFile -Force

# Keep the repository's usual launch path in sync without interrupting an open editor.
if (-not $SkipBuild) {
    $latest = Join-Path $appDir "bin/$($release.exeName)"
    try {
        [System.IO.File]::Copy($exePath, $latest, $true)
    } catch [System.IO.IOException] {
        Write-Warning "未能刷新本地启动副本，请从 $exePath 运行新版。"
    }
}

$sizeMb = [math]::Round((Get-Item -LiteralPath $installerPath).Length / 1MB, 2)
Write-Output "Installer: $installerPath"
Write-Output "Size: $sizeMb MB"
Write-Output "SHA256: $hash"
Write-Output "Checksum file: $hashFile"
