# Installs Slipstream, opens it, updates it and removes it again, checking each step.
# It changes the current user's programs, so it is meant for a throwaway computer.
param([Parameter(Mandatory)][string]$Installer)
$ErrorActionPreference = 'Stop'

$dir = Join-Path $env:LOCALAPPDATA 'Programs\Slipstream'
$exe = Join-Path $dir 'slipstream.exe'
$link = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\Slipstream.lnk'
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\SlipstreamSlipstream'

function Confirm-That($what, $ok) {
    if (-not $ok) { throw "FAILED: $what" }
    Write-Host "ok: $what"
}
function Install { (Start-Process $Installer '/S' -PassThru -Wait).ExitCode }

if (Test-Path $dir) { throw 'Slipstream is already installed here. Run this on another computer.' }

Confirm-That 'installs' ((Install) -eq 0)
Confirm-That 'puts the app in place' (Test-Path $exe)
Confirm-That 'includes the licences' ((Test-Path (Join-Path $dir 'LICENSE.txt')) -and (Test-Path (Join-Path $dir 'THIRD-PARTY-NOTICES.txt')))
Confirm-That 'adds it to the Start menu' (Test-Path $link)
$entry = Get-ItemProperty $key
Confirm-That 'is listed in Windows settings' ($entry.DisplayName -eq 'Slipstream' -and $entry.InstallLocation -eq $dir)
Confirm-That 'has the same version everywhere' ($entry.DisplayVersion -eq (Get-Item $exe).VersionInfo.ProductVersion.Trim())

# Open it with nothing set up, and look at what it shows.
$env:SLIPSTREAM_CONFIG_DIR = Join-Path $env:TEMP 'slipstream-test'
$app = Start-Process $exe -PassThru
$text = & (Join-Path $PSScriptRoot 'read-window.ps1') -ProcessId $app.Id -Until 'Clone from GitHub'
Write-Host "The window says: $text"
Confirm-That 'opens to the start screen' ($text -match 'Open a repository to get started' -and $text -match 'Clone from GitHub')

Confirm-That 'refuses to update while it is open' ((Install) -eq 5)
Confirm-That 'leaves the open app running' (-not $app.HasExited)
Stop-Process -Id $app.Id
$app.WaitForExit()
Start-Sleep 2
Confirm-That 'updates once it is closed' ((Install) -eq 0)

# Somebody else's file in the same folder has to survive.
$other = Join-Path $dir 'my notes.txt'
Set-Content $other 'keep me'
Start-Process (Join-Path $dir 'uninstall.exe') '/S' -Wait
for ($i = 0; $i -lt 60 -and ((Test-Path $key) -or (Test-Path $exe)); $i++) { Start-Sleep -Milliseconds 500 }
Start-Sleep 1
Confirm-That 'uninstalls the app' (-not (Test-Path $exe) -and -not (Test-Path $key) -and -not (Test-Path $link))
Confirm-That 'removes the uninstaller' (-not (Test-Path (Join-Path $dir 'uninstall.exe')))
Confirm-That 'keeps files that are not its own, and nothing else' ((Get-ChildItem $dir -Name) -join '|' -eq 'my notes.txt')
Write-Host 'The installer works.'
