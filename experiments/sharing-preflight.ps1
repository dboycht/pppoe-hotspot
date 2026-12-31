#requires -Version 5.1
<#
.SYNOPSIS
Reads Wi-Fi Direct API metadata and classic ICS state.
.DESCRIPTION
Run in Windows PowerShell 5.1. The emitted JSON contains observations from
the current process only. Empty role counts do not establish an idle system.
#>
[CmdletBinding()]
param()

Set-StrictMode -Version 3.0
$ErrorActionPreference = 'Stop'

function Get-WiFiDirectMetadata {
    $result = [ordered]@{
        metadata_status = 'unavailable'
        legacy_controls_present = $null
    }
    try {
        $api = [Windows.Foundation.Metadata.ApiInformation, Windows, ContentType=WindowsRuntime]
        $publisher = 'Windows.Devices.WiFiDirect.WiFiDirectAdvertisementPublisher'
        $advertisement = 'Windows.Devices.WiFiDirect.WiFiDirectAdvertisement'
        $legacySettings = 'Windows.Devices.WiFiDirect.WiFiDirectLegacySettings'

        # API presence is an OS contract check. It does not exercise the radio or driver.
        $result.legacy_controls_present = (
            $api::IsPropertyPresent($publisher, 'Advertisement') -and
            $api::IsMethodPresent($publisher, 'Start', 0) -and
            $api::IsMethodPresent($publisher, 'Stop', 0) -and
            $api::IsPropertyPresent($advertisement, 'IsAutonomousGroupOwnerEnabled') -and
            $api::IsPropertyPresent($advertisement, 'LegacySettings') -and
            $api::IsPropertyPresent($legacySettings, 'IsEnabled') -and
            $api::IsPropertyPresent($legacySettings, 'Ssid') -and
            $api::IsPropertyPresent($legacySettings, 'Passphrase')
        )
        $result.metadata_status = 'ok'
    } catch {
        $result.legacy_controls_present = $null
    }
    return $result
}

function Get-ClassicIcsObservations {
    $result = [ordered]@{
        status = 'unavailable'
        sharing_installed = $null
        connections_observed = 0
        public_roles_observed = 0
        private_roles_observed = 0
        connected_pppoe_observed = 0
        connected_pppoe_outbound_observed = 0
        wifi_direct_connections_observed = 0
        row_read_errors = 0
    }
    # Windows SDK netcon.h constants. PowerShell COM visibility can omit RAS connections.
    $pppoeMediaType = 6
    $connectedStatus = 2
    $incomingOnlyFlag = 0x20
    $wifiDirectFlag = 0x40000
    try {
        $manager = New-Object -ComObject HNetCfg.HNetShare.1
        $installed = $manager.SharingInstalled
        if ($null -eq $installed) { throw 'SharingInstalled unavailable' }
        $result.sharing_installed = [bool]$installed
        if (-not $result.sharing_installed) {
            $result.status = 'not_installed'
            return $result
        }

        $connections = $manager.EnumEveryConnection
        if ($null -eq $connections) { throw 'Connection enumeration unavailable' }
        foreach ($connection in $connections) {
            $result.connections_observed++
            $rowReadError = $false
            try {
                $properties = $manager.NetConnectionProps.Invoke($connection)
                $mediaType = $properties.MediaType
                $flags = $properties.Characteristics
                $state = $properties.Status
                if ($null -eq $mediaType -or $null -eq $flags -or $null -eq $state) {
                    throw 'Connection properties unavailable'
                }
                if (($flags -band $wifiDirectFlag) -ne 0) {
                    $result.wifi_direct_connections_observed++
                }
                if ($mediaType -eq $pppoeMediaType -and $state -eq $connectedStatus) {
                    $result.connected_pppoe_observed++
                    if (($flags -band $incomingOnlyFlag) -eq 0) {
                        $result.connected_pppoe_outbound_observed++
                    }
                }
            } catch {
                $rowReadError = $true
            }

            try {
                $configuration = $manager.INetSharingConfigurationForINetConnection.Invoke($connection)
                $enabled = $configuration.SharingEnabled
                if ($null -eq $enabled) { throw 'Shared connection state unavailable' }
                if ($enabled) {
                    $role = $configuration.SharingConnectionType
                    if ($null -eq $role) { throw 'Shared connection role unavailable' }
                    switch ($role) {
                        0 { $result.public_roles_observed++ }
                        1 { $result.private_roles_observed++ }
                        default { throw 'Shared connection role unavailable' }
                    }
                }
            } catch {
                $rowReadError = $true
            }
            if ($rowReadError) { $result.row_read_errors++ }
        }
        if ($result.connections_observed -gt 0) {
            $result.status = 'ok'
            if ($result.row_read_errors -gt 0) { $result.status = 'partial' }
        }
    } catch {
        if ($result.connections_observed -gt 0) { $result.status = 'partial' }
    }
    return $result
}

$report = [ordered]@{
    schema_version = 1
    mode = 'read_only'
    wifi_direct = Get-WiFiDirectMetadata
    classic_ics = Get-ClassicIcsObservations
}
ConvertTo-Json -InputObject $report -Compress -Depth 4
