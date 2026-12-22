# Installs Slipstream, opens it, updates it and removes it again, checking each step.
# Older is a copy built to think it is version 0.0.1 and to look for updates on this
# computer, as .github/workflows/build.yml does.
# It changes the current user's programs, so it is meant for a throwaway computer.
param([Parameter(Mandatory)][string]$Installer, [Parameter(Mandatory)][string]$Older, [string]$Pictures = $env:TEMP)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'window.ps1')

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
New-Item -ItemType Directory -Force $env:SLIPSTREAM_CONFIG_DIR | Out-Null
$settings = Join-Path $env:SLIPSTREAM_CONFIG_DIR 'settings.json'
[IO.File]::WriteAllText($settings, '{"autoUpdate":false}') # until it is time to test that
$app = Start-Process $exe -PassThru
$text = Read-Window 'Slipstream' 'Clone from GitHub'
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
Remove-Item $other
Remove-Item $dir

# Now the way people do it, by clicking through the windows.
$desktop = Join-Path ([Environment]::GetFolderPath('Desktop')) 'Slipstream.lnk'
$setup = Start-Process $Installer -PassThru
Confirm-That 'opens its own setup window' ((Read-Window 'Slipstream Setup' 'Add a desktop shortcut') -match 'Install Slipstream')
Start-Sleep 2
Save-Picture (Join-Path $Pictures 'install.png')
Set-Box 'Slipstream Setup' 'Add a desktop shortcut'
Push-Button 'Slipstream Setup' 'Install'
Confirm-That 'installs from the window' ((Read-Window 'Slipstream Setup' 'Slipstream is ready') -match 'Slipstream is ready')
Start-Sleep 1
Save-Picture (Join-Path $Pictures 'ready.png')
Confirm-That 'puts the app and both shortcuts in place' ((Test-Path $exe) -and (Test-Path $link) -and (Test-Path $desktop))
Push-Button 'Slipstream Setup' 'Open Slipstream'
Confirm-That 'opens the app at the end' ((Read-Window 'Slipstream' 'Clone from GitHub') -match 'Clone from GitHub')
Confirm-That 'closes itself' ($setup.WaitForExit(15000))

Start-Process (Join-Path $dir 'uninstall.exe')
$null = Read-Window 'Uninstall Slipstream' 'Uninstall Slipstream\?'
Push-Button 'Uninstall Slipstream' 'Uninstall'
Confirm-That 'asks to close the app before removing it' ((Read-Window 'Uninstall Slipstream' 'Try again') -match 'Slipstream is open')
Get-Process slipstream | Where-Object Path -eq $exe | Stop-Process
Start-Sleep 2
Push-Button 'Uninstall Slipstream' 'Try again'
$null = Read-Window 'Uninstall Slipstream' 'Uninstall Slipstream\?'
Start-Sleep 1
Save-Picture (Join-Path $Pictures 'uninstall.png')
Push-Button 'Uninstall Slipstream' 'Uninstall'
Confirm-That 'removes the app from the window' ((Read-Window 'Uninstall Slipstream' 'is removed') -match 'is removed')
Push-Button 'Uninstall Slipstream' 'Close'
for ($i = 0; $i -lt 40 -and (Get-Process slipstream -ErrorAction SilentlyContinue); $i++) { Start-Sleep -Milliseconds 500 }
Start-Sleep 6
Confirm-That 'leaves nothing behind' (-not ((Test-Path $dir) -or (Test-Path $key) -or (Test-Path $link) -or (Test-Path $desktop)))
Confirm-That 'clears up its temporary files' (-not (Get-ChildItem $env:TEMP -Recurse -Filter 'slipstream.exe' -ErrorAction SilentlyContinue))
# An older copy finds this version, puts it in place while it runs, and restarts when told to.
Confirm-That 'installs again' ((Install) -eq 0)
$current = (Get-FileHash $exe).Hash
Copy-Item $Older $exe
[IO.File]::WriteAllText($settings, '{"autoUpdate":true}')
$server = Start-Process node "`"$(Join-Path $PSScriptRoot '../pretend-release.mjs')`" `"$Installer`"" -PassThru -WindowStyle Hidden
Start-Sleep 1
$old = Start-Process $exe -PassThru
Confirm-That 'gets the update ready' ((Read-Window 'Slipstream' 'Restart to update') -match 'Restart to update')
Start-Sleep 4
Confirm-That 'waits to be told before it restarts' (-not $old.HasExited)
Save-Picture (Join-Path $Pictures 'update-ready.png')
Push-Button 'Slipstream' 'Restart to update'
Confirm-That 'restarts into the new version' ((Read-Window 'Slipstream' 'is now version') -match 'is now version')
Save-Picture (Join-Path $Pictures 'updated.png')
Confirm-That 'closes the older copy' $old.HasExited
Confirm-That 'has the new version in place' ((Get-FileHash $exe).Hash -eq $current)
Start-Sleep 1
Confirm-That 'leaves only its own files after updating' (((Get-ChildItem $dir -Name | Sort-Object) -join '|') -eq 'LICENSE.txt|slipstream.exe|THIRD-PARTY-NOTICES.txt|uninstall.exe')
Stop-Process -Id $server.Id
$app = Get-Process slipstream | Where-Object Path -eq $exe

# And once more from the app's own settings, after it has asked. The changelog is still open.
Push-Button 'Slipstream' 'Back'
$null = Read-Window 'Slipstream' 'Clone from GitHub'
Push-Button 'Slipstream' 'Settings'
$null = Read-Window 'Slipstream' 'Keyboard'
Push-Button 'Slipstream' 'About'
$null = Read-Window 'Slipstream' 'Removes Slipstream'
Push-Button 'Slipstream' 'Uninstall'
Confirm-That 'asks before uninstalling' ((Read-Window 'Slipstream' 'will close') -match 'Uninstall Slipstream\?')
Start-Sleep 1
Save-Picture (Join-Path $Pictures 'settings.png')
Push-Button 'Slipstream' 'Uninstall'
Confirm-That 'removes it without asking again' ((Read-Window 'Uninstall Slipstream' 'is removed') -match 'is removed')
Confirm-That 'closes the app' $app.HasExited
Push-Button 'Uninstall Slipstream' 'Close'
Start-Sleep 6
Confirm-That 'leaves nothing behind' (-not ((Test-Path $dir) -or (Test-Path $key) -or (Test-Path $link)))
Confirm-That 'clears the browser cache' (-not (Test-Path (Join-Path $env:APPDATA 'slipstream.exe')))
Write-Host 'The installer works.'
