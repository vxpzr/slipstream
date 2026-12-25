# Runs the clean tests of a release inside Windows Sandbox. Slipstream can't talk to
# programs in there, so everything goes through folders: it reads what they print from
# files in Out, and In has what to run, and later a file called stop.
param([string]$In = 'C:\slipstream', [string]$Code = 'C:\code', [string]$Files = 'C:\files', [string]$Out = 'C:\results', [switch]$Stay)
$ErrorActionPreference = 'Stop'

# Slipstream takes this as a sign of life, and somebody closing Sandbox as the end of it.
$alive = [powershell]::Create().AddScript({
    param($In, $Out, $Stay, $Me)
    $here = ''; $quiet = 0
    for ($i = 1; ; $i++) {
        [IO.File]::WriteAllText("$Out\beat.txt", "$i")
        # Slipstream counts in this file. After a minute without a new number it is gone.
        $now = try { [IO.File]::ReadAllText("$In\here") } catch { $here }
        if ($now -ne $here) { $here = $now; $quiet = 0 } else { $quiet++ }
        if ((Test-Path "$In\stop") -or $quiet -gt 120) {
            if ($Stay) { Stop-Process -Id $Me -Force } else { shutdown.exe /s /f /t 0 }
        }
        Start-Sleep -Milliseconds 500
    }
}).AddArgument($In).AddArgument($Out).AddArgument([bool]$Stay).AddArgument($PID)
$null = $alive.BeginInvoke()

$end = '1'
try {
    # Sandbox borrows WebView2 from the computer, but remembers the version from when Sandbox
    # was set up. After an update, programs would look for a folder that is gone.
    $id = '{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}'
    $edge = 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate'
    $there = Get-ChildItem "${env:ProgramFiles(x86)}\Microsoft\EdgeWebView\Application" -Directory -ErrorAction SilentlyContinue |
        Where-Object { $_.Name -match '^\d+(\.\d+){3}$' -and (Test-Path "$($_.FullName)\msedgewebview2.exe") } | Sort-Object { [version]$_.Name } | Select-Object -Last 1
    $known = Get-ItemProperty "$edge\ClientState\$id" -ErrorAction SilentlyContinue
    if (-not $Stay -and $there -and $known.EBWebView -and -not (Test-Path $known.EBWebView)) {
        Set-ItemProperty "$edge\ClientState\$id" EBWebView $there.FullName
        foreach ($key in "$edge\ClientState\$id", "$edge\Clients\$id") {
            if (Test-Path $key) { Set-ItemProperty $key pv $there.Name }
        }
    }
    $work = Get-Content "$In\work.json" -Raw -Encoding UTF8 | ConvertFrom-Json
    foreach ($name in $work.env.PSObject.Properties.Name) { Set-Item "env:$name" $work.env.$name }
    $env:SLIPSTREAM_FILES = $Files
    $number = 0
    $end = '0'
    foreach ($command in $work.commands) {
        $number++
        # The same way of starting a command as outside of here.
        $p = Start-Process cmd.exe -ArgumentList ('/d /s /c "' + $command + '"') -WorkingDirectory $Code -NoNewWindow -PassThru `
            -RedirectStandardOutput "$Out\$number.out" -RedirectStandardError "$Out\$number.err"
        $null = $p.Handle # or the exit code gets lost
        $p.WaitForExit()
        if ($p.ExitCode -ne 0) { $end = "$($p.ExitCode)"; break }
    }
} catch {
    [IO.File]::WriteAllText("$Out\problem.txt", "$_")
}
[IO.File]::WriteAllText("$Out\end.tmp", $end)
[IO.File]::Move("$Out\end.tmp", "$Out\end.txt")
while (-not $Stay) { Start-Sleep 1 } # until told to stop
