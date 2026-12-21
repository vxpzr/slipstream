# Gives the words in a program's window, read the way a screen reader does.
param([Parameter(Mandatory)][int]$ProcessId, [string]$Until = '.')
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$ofProcess = [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ProcessIdProperty, $ProcessId)
$text = ''
for ($i = 0; $i -lt 40 -and $text -notmatch $Until; $i++) {
    Start-Sleep -Milliseconds 750
    $window = [System.Windows.Automation.AutomationElement]::RootElement.FindFirst('Children', $ofProcess)
    if ($window) {
        $all = $window.FindAll('Descendants', [System.Windows.Automation.Condition]::TrueCondition)
        $text = (@($all | ForEach-Object { $_.Current.Name }) | Where-Object { $_ }) -join ' | '
    }
}
$text
