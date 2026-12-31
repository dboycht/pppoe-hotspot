$r = @{ SharingStatus = 'unavailable'; Sharing = @() }
try {
    $manager = New-Object -ComObject HNetCfg.HNetShare.1
    $connections = $manager.EnumEveryConnection
    if ($null -ne $connections) {
        $seen = 0
        foreach ($connection in $connections) {
            $seen++
            try {
                $config = $manager.INetSharingConfigurationForINetConnection.Invoke($connection)
                if ($null -eq $config) { throw 'Missing ICS configuration' }
                $enabled = $config.SharingEnabled
                if ($null -eq $enabled) { throw 'Missing ICS sharing state' }
                if ($enabled) {
                    $role = $config.SharingConnectionType
                    $properties = $manager.NetConnectionProps.Invoke($connection)
                    if ($null -eq $properties -or $role -notin @(0, 1)) { throw 'Invalid ICS observation' }
                    $r.Sharing += @{ GUID = ([guid]$properties.Guid).ToString('B'); Role = [int]$role }
                }
            } catch {
                $r.SharingStatus = 'partial'
            }
        }
        if ($seen -gt 0 -and $r.SharingStatus -ne 'partial') {
            $r.SharingStatus = 'ok'
        }
    }
} catch {
    $r.SharingStatus = 'unavailable'
}
ConvertTo-Json -InputObject $r -Compress -Depth 5
