$r = @{
    Build = 0; Wireless = 'unavailable'; WiFi = @(); Routes = @()
    IPv4 = 'unavailable'; IPv6 = 'unavailable'; AddressStatus = 'unavailable'; Addresses = @()
}
try {
    $r.Build = [uint32](Get-ItemPropertyValue -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion' -Name CurrentBuildNumber)
} catch {}

try {
    Import-Module (Join-Path $PSHOME 'Modules\NetAdapter\NetAdapter.psd1')
    $r.WiFi = @(Get-NetAdapter | Where-Object { $_.InterfaceType -eq 71 -and [string]$_.Status -ne 'Not Present' } | ForEach-Object {
        @{
            Index = [uint32]$_.InterfaceIndex
            Physical = [bool]$_.HardwareInterface
            DriverVersion = [string]$_.DriverVersionString
        }
    })
    $r.Wireless = 'ok'
} catch {}

try {
    Import-Module (Join-Path $PSHOME 'Modules\NetTCPIP\NetTCPIP.psd1')
} catch {}
foreach ($family in @('IPv4', 'IPv6')) {
    try {
        $metrics = @{}
        Get-NetIPInterface -AddressFamily $family -PolicyStore ActiveStore | ForEach-Object {
            $index = [uint32]$_.InterfaceIndex
            if ($null -ne $_.InterfaceMetric) {
                $metrics[$index] = [uint64]$_.InterfaceMetric
            }
        }
        $prefix = '0.0.0.0/0'
        $number = 4
        if ($family -eq 'IPv6') {
            $prefix = '::/0'
            $number = 6
        }
        $rows = @(Get-NetRoute -AddressFamily $family -PolicyStore ActiveStore | Where-Object {
            $_.DestinationPrefix -eq $prefix
        } | ForEach-Object {
            $index = [uint32]$_.InterfaceIndex
            $cost = $null
            if ($metrics.ContainsKey($index) -and $null -ne $_.RouteMetric) {
                $cost = [uint64]$_.RouteMetric + $metrics[$index]
            }
            @{ Index = $index; Family = $number; Metric = $cost }
        })
        $r.Routes += $rows
        $r[$family] = 'ok'
    } catch {}
}
try {
    $r.Addresses = @(Get-NetIPAddress -AddressFamily IPv4 -PolicyStore ActiveStore | Where-Object {
        $_.AddressState -eq 'Preferred' -or $_.AddressState -eq 'Deprecated'
    } | ForEach-Object { @{ Index = [uint32]$_.InterfaceIndex; IP = [string]$_.IPAddress } })
    $r.AddressStatus = 'ok'
} catch {}
ConvertTo-Json -InputObject $r -Compress -Depth 5
