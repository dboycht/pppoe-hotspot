$r = @{ SharingStatus = 'unavailable'; Sharing = @() }
try {
    $manager = New-Object -ComObject HNetCfg.HNetShare.1
    $r.SharingStatus = 'ok'
    foreach ($connection in $manager.EnumEveryConnection) {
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
} catch {
    $r.SharingStatus = 'unavailable'
}
ConvertTo-Json -InputObject $r -Compress -Depth 5
