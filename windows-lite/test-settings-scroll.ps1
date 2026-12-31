param([Parameter(Mandatory)][string]$Executable)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$assembly = [Reflection.Assembly]::LoadFrom((Resolve-Path $Executable).Path)
$window = [Activator]::CreateInstance($assembly.GetType('HotspotForm', $true), [object[]]@($false))
$flags = [Reflection.BindingFlags]'NonPublic, Instance'
$page = $window.GetType().GetField('preferences', $flags).GetValue($window)
$hostForm = New-Object Windows.Forms.Form
try {
    # Exercise the actual settings controls without launching the worker.
    $hostForm.Controls.Add($page)
    $hostForm.Show()
    foreach ($size in @(@(680, 350), @(900, 1400), @(425, 410), @(720, 500))) {
        $hostForm.ClientSize = New-Object Drawing.Size($size[0], $size[1])
        $page.PerformLayout()
        [Windows.Forms.Application]::DoEvents()
        $page.AutoScrollPosition = New-Object Drawing.Point(0, 100000)
        [Windows.Forms.Application]::DoEvents()
        $last = $page.Controls[$page.Controls.Count - 1]
        $gap = $page.ClientSize.Height - $last.Bottom
        if ($page.HorizontalScroll.Visible) { throw "Unexpected horizontal scroll at $size" }
        if ($page.VerticalScroll.Visible) {
            if ($page.AutoScrollPosition.Y -ge 0 -or $last.Bottom -le 0 -or
                $gap -lt -2 -or $gap -gt ($last.Margin.Bottom + $page.Padding.Bottom + 4)) {
                throw "Invalid scroll end at $size (gap=$gap)"
            }
        } elseif ($last.Bottom -gt $page.ClientSize.Height) {
            throw "Last settings card is clipped at $size"
        }
    }
} finally {
    $hostForm.Dispose()
    $window.Dispose()
}
