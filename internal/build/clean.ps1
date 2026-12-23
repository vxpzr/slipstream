# Runs the clean tests of a release inside Windows Sandbox. Slipstream can't talk to
# programs in there, so everything goes through folders: it reads what they print from
# files in Out, and In has what to run, and later a file called stop.
param([string]$In = 'C:\slipstream', [string]$Code = 'C:\code', [string]$Files = 'C:\files', [string]$Out = 'C:\results', [switch]$Stay)
$ErrorActionPreference = 'Stop'

# Slipstream takes this as a sign of life, and somebody closing Sandbox as the end of it.
$alive = [powershell]::Create().AddScript({
    param($In, $Out, $Stay, $Me)
    for ($i = 1; ; $i++) {
        [IO.File]::WriteAllText("$Out\beat.txt", "$i")
        if (Test-Path "$In\stop") {
            if ($Stay) { Stop-Process -Id $Me -Force } else { shutdown.exe /s /f /t 0 }
        }
        Start-Sleep -Milliseconds 500
    }
}).AddArgument($In).AddArgument($Out).AddArgument([bool]$Stay).AddArgument($PID)
$null = $alive.BeginInvoke()

$end = '1'
try {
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
