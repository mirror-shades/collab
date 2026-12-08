# Builds collab: dist\collab.exe, one file you double-click.
# (Plain `go build` cannot: Wails needs its build tags, or the exe only shows an error.)
#
#   .\build.ps1             build it
#   .\build.ps1 -Shortcut   build it and put a shortcut on your desktop
#
# Needs Go and Node.js. windres (MinGW) is only needed after changing the
# icon or build\app.rc; otherwise the committed .syso is used.
param([switch]$Shortcut)
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot

Push-Location "$root\frontend"
try {
    if (-not (Test-Path node_modules)) { npm install; if ($LASTEXITCODE) { throw 'npm install failed' } }
    npm run build; if ($LASTEXITCODE) { throw 'frontend build failed' }
} finally { Pop-Location }

$rc = "$root\build\app.rc"
$syso = "$root\rsrc_windows_amd64.syso"
if (Get-Command windres -ErrorAction SilentlyContinue) {
    $stale = -not (Test-Path $syso) -or
        (Get-ChildItem "$root\build" -File | Where-Object { $_.LastWriteTime -gt (Get-Item $syso).LastWriteTime })
    if ($stale) {
        Push-Location "$root\build"
        try { windres -O coff -F pe-x86-64 -i app.rc -o $syso; if ($LASTEXITCODE) { throw 'windres failed' } }
        finally { Pop-Location }
    }
}

New-Item -ItemType Directory -Force "$root\dist" | Out-Null
$exe = "$root\dist\collab.exe"
Push-Location $root
try {
    # desktop,production: Wails' release mode. -H windowsgui: no console window.
    go build -tags desktop,production -trimpath -ldflags '-H windowsgui -s -w' -o $exe .
    if ($LASTEXITCODE) { throw 'go build failed' }
} finally { Pop-Location }
Write-Host "Built $exe"

if ($Shortcut) {
    $desk = [Environment]::GetFolderPath('Desktop')
    $s = (New-Object -ComObject WScript.Shell).CreateShortcut("$desk\collab.lnk")
    $s.TargetPath = $exe
    $s.WorkingDirectory = Split-Path $exe
    $s.IconLocation = "$exe,0"
    $s.Description = 'Make games together'
    $s.Save()
    Write-Host "Shortcut added to $desk"
}
