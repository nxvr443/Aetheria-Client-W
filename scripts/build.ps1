param(
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64",
    [switch]$SkipCore,
    [switch]$SkipDesktop
)

$ErrorActionPreference = "Stop"
$Root = Resolve-Path (Join-Path $PSScriptRoot "..")
$CoreRepo = Resolve-Path (Join-Path $Root "..\aetheria")
$OutDir = Join-Path $Root "build\bin"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

if (-not $SkipCore) {
    Write-Host "Building core binary (aetheria.exe, windows/$Arch)..."
    $env:GOOS = "windows"
    $env:GOARCH = $Arch
    $env:CGO_ENABLED = "0"
    go -C $CoreRepo build -trimpath -ldflags="-s -w" -o (Join-Path $OutDir "aetheria.exe") ./app
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

if (-not $SkipDesktop) {
    Write-Host "Building desktop app (Aetheria-Desktop.exe, windows/$Arch)..."
    Push-Location $Root
    try {
        wails build -clean -platform "windows/$Arch"
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    } finally {
        Pop-Location
    }
}

Write-Host "Done. Output directory: $OutDir"
