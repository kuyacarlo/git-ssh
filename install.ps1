# install.ps1 — install git-ssh on Windows.
#
# Prerequisites: Git for Windows (provides ssh.exe + ssh-keygen.exe) or WSL.
# On native Windows the tool stores config via XDG-style paths under
# $env:USERPROFILE\.config\git-ssh and keys under $env:USERPROFILE\.ssh\git-ssh.
#
# Usage:  powershell -ExecutionPolicy Bypass -File install.ps1
#         .\install.ps1 -Dest "$env:LOCALAPPDATA\Programs\git-ssh"

param(
    [string]$Repo = "kuyacarlo/ssh-profile",
    [string]$Bin  = "git-ssh",
    [string]$Dest = "$env:USERPROFILE\.local\bin"
)

$ErrorActionPreference = "Stop"

# Resolve latest GitHub release tag.
$release = Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest"
$version = $release.tag_name
if (-not $version) { throw "could not resolve latest release" }

$rid = if ([Environment]::Is64BitOperatingSystem) { "amd64" } else { "386" }
# GitHub release assets use GOOS_GOARCH naming; go with windows/amd64.
$url = "https://github.com/$Repo/releases/download/$version/${Bin}_windows_${rid}.zip"
if ($rid -eq "386") { $url = "https://github.com/$Repo/releases/download/$version/${Bin}_windows_386.zip" }

$tmp = Join-Path $env:TEMP ("git-ssh-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    Write-Host "Installing $Bin $version (windows/$rid) to $Dest ..."
    Invoke-WebRequest -Uri $url -OutFile (Join-Path $tmp "pkg.zip")
    Expand-Archive -Path (Join-Path $tmp "pkg.zip") -DestinationPath $tmp -Force

    $exe = Get-ChildItem -Path $tmp -Recurse -Filter "$Bin.exe" | Select-Object -First 1
    if (-not $exe) { throw "git-ssh.exe not found in release archive" }

    New-Item -ItemType Directory -Path $Dest -Force | Out-Null
    Copy-Item $exe.FullName (Join-Path $Dest "$Bin.exe") -Force
    Write-Host "Installed: $(Join-Path $Dest "$Bin.exe")"
    Write-Host "Add $Dest to your PATH if it is not already."
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
