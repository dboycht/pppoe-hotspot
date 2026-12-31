param([Parameter(Mandatory)][string]$Executable)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$assembly = [Reflection.Assembly]::LoadFrom((Resolve-Path $Executable).Path)
$window = [Activator]::CreateInstance($assembly.GetType('HotspotForm', $true), [object[]]@($false))
$flags = [Reflection.BindingFlags]'NonPublic, Instance'
$page = $window.GetType().GetField('preferences', $flags).GetValue($window)
$hostForm = New-Object Windows.Forms.Form
try {
    $upstream = $window.GetType().GetField('upstream', $flags).GetValue($window)
    $band = $page.Controls[1].GetControlFromPosition(0, 1)
    foreach ($inputControl in @($upstream, $band)) {
        if ($inputControl.Margin.Bottom -le $inputControl.Margin.Top) {
            throw "Insufficient spacing below $($inputControl.AccessibleName)"
        }
    }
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
        $lastRow = $last.GetControlFromPosition(0, $last.RowCount - 1)
        $contentBottom = $last.Top + $lastRow.Bottom
        if ($page.HorizontalScroll.Visible) { throw "Unexpected horizontal scroll at $size" }
        if ($page.VerticalScroll.Visible) {
            # WinForms can stop before the card's bottom padding is fully visible.
            # The final row must still fit, with no large blank space below the card.
            if ($page.AutoScrollPosition.Y -ge 0 -or $last.Bottom -le 0 -or
                $contentBottom -gt $page.ClientSize.Height -or
                $gap -gt ($last.Margin.Bottom + $page.Padding.Bottom + 4)) {
                throw "Invalid scroll end at $size (gap=$gap, contentBottom=$contentBottom)"
            }
        } elseif ($contentBottom -gt $page.ClientSize.Height) {
            throw "Last settings card is clipped at $size"
        }
    }

    $overview = $window.GetType().GetField('overview', $flags).GetValue($window)
    $grid = $window.GetType().GetField('overviewCards', $flags).GetValue($window)
    $joinCard = $window.GetType().GetField('joinCard', $flags).GetValue($window)
    $hostForm.Controls.Remove($page)
    $hostForm.Controls.Add($overview)
    $breakpoint = [int](700 * $window.DeviceDpi / 96.0)
    foreach ($columns in @(1, 2, 1)) {
        $width = if ($columns -eq 1) { $breakpoint - 100 } else { $breakpoint + 100 }
        $hostForm.ClientSize = New-Object Drawing.Size($width, 410)
        [Windows.Forms.Application]::DoEvents()
        $joinCell = $grid.GetCellPosition($joinCard)
        if ($grid.ColumnStyles.Count -ne $columns -or $joinCell.Column -ne ($columns - 1) -or
            $joinCell.Row -ne (2 - $columns) -or $overview.HorizontalScroll.Visible) {
            throw "Unexpected overview layout at width $width"
        }
    }
} finally {
    $hostForm.Dispose()
    $window.Dispose()
}
