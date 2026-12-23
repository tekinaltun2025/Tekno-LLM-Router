# LLM Router installer for Windows (current user). No admin rights required.
$ErrorActionPreference = "Stop"

$dest = Join-Path $env:LOCALAPPDATA "LLM Router\bin"
New-Item -ItemType Directory -Force -Path $dest | Out-Null

$here = Split-Path -Parent $MyInvocation.MyCommand.Path
# Package edition: desktop | cli | desktop-cli (full build if the file is missing).
$edition = "desktop-cli"
$edFile = Join-Path $here "EDITION"
if (Test-Path $edFile) { $edition = (Get-Content $edFile -Raw).Trim() }
Copy-Item (Join-Path $here "llm-router.exe") (Join-Path $dest "llm-router.exe") -Force
Copy-Item (Join-Path $here "llm-router-connect.exe") (Join-Path $dest "llm-router-connect.exe") -Force

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($null -eq $userPath) { $userPath = "" }
$parts = $userPath.Split(";") | Where-Object { $_ -ne "" }
if ($parts -notcontains $dest) {
    $newPath = (($parts + $dest) -join ";")
    [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
    Write-Host "Added to your user PATH. Open a new terminal for it to take effect."
}

Write-Host ""
Write-Host "Installed to $dest"
Write-Host "Start:      llm-router"
if ($edition -eq "cli") {
    Write-Host "Manage:     llm-router tui   (no browser interface in this edition; no password needed on this machine)"
} else {
    Write-Host "Admin:      http://127.0.0.1:8788   (you choose the password on first run)"
}
if ($edition -eq "desktop-cli") {
    Write-Host "Terminal:   llm-router tui   (no password needed on this machine)"
}
Write-Host "API:        http://127.0.0.1:8787/v1"
Write-Host "Reset pass: llm-router --reset-admin   (asks for a new one)"
Write-Host ""
Write-Host "If Windows Defender SmartScreen appears, choose 'More info' then 'Run anyway'."
Write-Host "The binary is not code-signed in this build."