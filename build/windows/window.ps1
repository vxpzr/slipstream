# Reads and clicks things in a window, the way a screen reader does.
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, System.Windows.Forms, System.Drawing
$ui = [System.Windows.Automation.AutomationElement]

function Find-Parts($title) {
    $named = [System.Windows.Automation.PropertyCondition]::new($ui::NameProperty, $title)
    foreach ($window in $ui::RootElement.FindAll('Children', $named)) {
        $window.FindAll('Descendants', [System.Windows.Automation.Condition]::TrueCondition)
    }
}

# Gives the words in a window, once they include the ones asked for or time runs out.
function Read-Window($title, $until) {
    $text = ''
    for ($i = 0; $i -lt 60 -and $text -notmatch $until; $i++) {
        Start-Sleep -Milliseconds 500
        $text = (@(Find-Parts $title | ForEach-Object { try { $_.Current.Name } catch {} }) | Where-Object { $_ }) -join ' | '
    }
    Write-Host "  $title says: $text"
    $text
}

function Find-Part($title, $name, $type) {
    $part = Find-Parts $title | Where-Object { $_.Current.Name -eq $name -and $_.Current.ControlType.ProgrammaticName -eq "ControlType.$type" } | Select-Object -Last 1
    if (-not $part) { throw "There is no $type called $name in $title" }
    $part
}

function Push-Button($title, $name) {
    (Find-Part $title $name 'Button').GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
}

function Set-Box($title, $name) {
    (Find-Part $title $name 'CheckBox').GetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern).Toggle()
}

function Save-Picture($file) {
    $area = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
    $picture = [System.Drawing.Bitmap]::new($area.Width, $area.Height)
    $canvas = [System.Drawing.Graphics]::FromImage($picture)
    $canvas.CopyFromScreen($area.Location, [System.Drawing.Point]::Empty, $area.Size)
    $picture.Save($file)
    $canvas.Dispose()
    $picture.Dispose()
}
