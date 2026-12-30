#requires -Version 5.1
<#
.SYNOPSIS
Checks exact classic ICS endpoint identity without changing networking.
.DESCRIPTION
Public-only usage in Windows PowerShell 5.1:
  powershell.exe -NoProfile -NonInteractive -File .\experiments\ics-endpoints.ps1 -PublicInterfaceIndex 12

Private inspection requires the same runspace as the owning GO experiment.
Before the publisher starts:
  $baseline = & .\experiments\ics-endpoints.ps1 -CaptureBaseline -PublicInterfaceIndex 12 -OwnedPublisher $publisher
After the owner accepts a test peer on that publisher:
  & .\experiments\ics-endpoints.ps1 -Baseline $baseline -PublicInterfaceIndex 12 -OwnedPublisher $publisher -OwnedDevice $acceptedPeer

Use the accepted WiFiDirectDevice from the owner's ConnectionRequested flow.
Do not serialize the baseline. Endpoint observations do not authorize changes.
#>
[CmdletBinding(DefaultParameterSetName = 'Public')]
param(
    [Parameter(Mandatory = $true)]
    [ValidateRange(1, 4294967295)]
    [uint32]$PublicInterfaceIndex,

    [Parameter(Mandatory = $true, ParameterSetName = 'Baseline')]
    [switch]$CaptureBaseline,

    [Parameter(Mandatory = $true, ParameterSetName = 'Baseline')]
    [Parameter(Mandatory = $true, ParameterSetName = 'Private')]
    [object]$OwnedPublisher,

    [Parameter(Mandatory = $true, ParameterSetName = 'Private')]
    [object]$Baseline,

    [Parameter(Mandatory = $true, ParameterSetName = 'Private')]
    [object]$OwnedDevice
)

Set-StrictMode -Version 3.0
$ErrorActionPreference = 'Stop'

function Initialize-IdentityTypes {
    if ('PppoeHotspot.IcsIdentity' -as [type]) { return }
    Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;

namespace PppoeHotspot {
    public static class IcsIdentity {
        [DllImport("iphlpapi.dll", ExactSpelling = true)]
        [DefaultDllImportSearchPaths(DllImportSearchPath.System32)]
        private static extern uint ConvertInterfaceIndexToLuid(uint index, out ulong luid);

        [DllImport("iphlpapi.dll", ExactSpelling = true)]
        [DefaultDllImportSearchPaths(DllImportSearchPath.System32)]
        private static extern uint ConvertInterfaceLuidToGuid(ref ulong luid, out Guid guid);

        public static Guid GetGuid(uint index) {
            ulong luid;
            Guid guid;
            if (ConvertInterfaceIndexToLuid(index, out luid) != 0 ||
                ConvertInterfaceLuidToGuid(ref luid, out guid) != 0) {
                return Guid.Empty;
            }
            return guid;
        }
    }

    public sealed class IcsBaseline {
        private readonly object publisher;
        private readonly Guid publicGuid;
        private readonly HashSet<string> addresses;

        public IcsBaseline(object publisher, Guid publicGuid, string[] addresses) {
            this.publisher = publisher;
            this.publicGuid = publicGuid;
            this.addresses = new HashSet<string>(addresses, StringComparer.Ordinal);
        }

        public bool Matches(object candidate, Guid currentPublicGuid) {
            return Object.ReferenceEquals(this.publisher, candidate) && this.publicGuid == currentPublicGuid;
        }

        public bool Contained(string address) {
            return this.addresses.Contains(address);
        }
    }
}
'@
}

function Get-InterfaceIdentity([uint32]$index) {
    return [PppoeHotspot.IcsIdentity]::GetGuid($index)
}

function Get-ClassicIcsRows {
    $rows = @()
    $status = 'unavailable'
    try {
        $manager = New-Object -ComObject HNetCfg.HNetShare.1
        if ($manager.SharingInstalled -ne $true) { throw 'Sharing manager unavailable' }
        $connections = $manager.EnumEveryConnection
        if ($null -eq $connections) { throw 'Connection enumeration unavailable' }
        $status = 'ok'
        foreach ($connection in $connections) {
            try {
                $properties = $manager.NetConnectionProps.Invoke($connection)
                $guid = [guid]$properties.Guid
                if ($guid -eq [guid]::Empty) { throw 'Connection identity unavailable' }
                $rows += [pscustomobject]@{
                    Guid = $guid
                    MediaType = $properties.MediaType
                    ConnectionStatus = $properties.Status
                    Flags = $properties.Characteristics
                }
            } catch {
                $status = 'partial'
            }
        }
    } catch {
        $status = 'unavailable'
        if ($rows.Count -gt 0) { $status = 'partial' }
    }
    return @{ Rows = $rows; Status = $status }
}

function Get-PublicMatch($rows, [guid]$guid) {
    $matches = @($rows | Where-Object { $_.Guid -eq $guid })
    if ($matches.Count -eq 0) { return 'not_observed' }
    if ($matches.Count -ne 1) { return 'ambiguous' }
    $row = $matches[0]

    # NETCON_MEDIATYPE NCM_PPPOE, NETCON_STATUS NCS_CONNECTED, NCCF_INCOMING_ONLY.
    if ($null -eq $row.MediaType -or $null -eq $row.ConnectionStatus -or $null -eq $row.Flags) {
        return 'unavailable'
    }
    if ($row.MediaType -ne 6 -or $row.ConnectionStatus -ne 2 -or ($row.Flags -band 0x20) -ne 0) {
        return 'not_connected_outbound_pppoe'
    }
    return 'matched'
}

function Test-OwnerPublisher($publisher, [string]$status) {
    $publisherType = [Windows.Devices.WiFiDirect.WiFiDirectAdvertisementPublisher,Windows,ContentType=WindowsRuntime]
    return ($publisher -is $publisherType -and $publisher.Status.ToString() -ceq $status -and
        $publisher.Advertisement.IsAutonomousGroupOwnerEnabled -and
        $publisher.Advertisement.LegacySettings.IsEnabled)
}

function Get-PrivateAddressMatch($rows, $baseline, [string]$address, [guid]$publicGuid) {
    $mapping = @{ Status = 'address_preexisted'; Index = 0; Guid = [guid]::Empty }
    if ($baseline.Contained($address)) { return $mapping }

    # Include every assignment when checking ambiguity, including tentative rows.
    $localRows = @(Get-NetIPAddress -AddressFamily IPv4 -PolicyStore ActiveStore |
        Where-Object { $_.IPAddress -ceq $address })
    $mapping.Status = 'owner_address_not_observed'
    if ($localRows.Count -eq 0) { return $mapping }
    $mapping.Status = 'ambiguous_address_assignment'
    if ($localRows.Count -ne 1) { return $mapping }
    $mapping.Status = 'owner_address_not_ready'
    if ($localRows[0].AddressState.ToString() -cne 'Preferred') { return $mapping }

    $mapping.Index = [uint32]$localRows[0].InterfaceIndex
    $mapping.Guid = Get-InterfaceIdentity $mapping.Index
    $mapping.Status = 'interface_identity_unavailable'
    if ($mapping.Guid -eq [guid]::Empty) { return $mapping }
    $mapping.Status = 'same_public_and_private'
    if ($mapping.Guid -eq $publicGuid) { return $mapping }

    $matches = @($rows | Where-Object { $_.Guid -eq $mapping.Guid })
    $mapping.Status = 'not_observed'
    if ($matches.Count -eq 0) { return $mapping }
    $mapping.Status = 'ambiguous'
    if ($matches.Count -ne 1) { return $mapping }
    $row = $matches[0]

    # Require a visible and connected NCCF_WIFI_DIRECT row for the exact interface.
    $mapping.Status = 'unavailable'
    if ($null -eq $row.Flags -or $null -eq $row.ConnectionStatus) { return $mapping }
    $mapping.Status = 'not_connected_wifi_direct'
    if (($row.Flags -band 0x40000) -eq 0 -or $row.ConnectionStatus -ne 2) { return $mapping }
    $mapping.Status = 'matched'
    return $mapping
}

function Get-PrivateMatch($rows, $baseline, $publisher, $device, [guid]$publicGuid) {
    if ($baseline -isnot [PppoeHotspot.IcsBaseline] -or
        -not $baseline.Matches($publisher, $publicGuid) -or
        -not (Test-OwnerPublisher $publisher 'Started')) {
        return 'owner_or_baseline_unverified'
    }
    $deviceType = [Windows.Devices.WiFiDirect.WiFiDirectDevice,Windows,ContentType=WindowsRuntime]
    if ($device -isnot $deviceType -or $device.ConnectionStatus.ToString() -cne 'Connected') {
        return 'owner_peer_unverified'
    }

    $localAddresses = @{}
    foreach ($pair in $device.GetConnectionEndpointPairs()) {
        $hostName = $pair.LocalHostName
        if ($null -ne $hostName -and $hostName.Type.ToString() -ceq 'Ipv4') {
            $address = $hostName.CanonicalName
            $localAddresses[$address] = $true
        }
    }
    if ($localAddresses.Count -eq 0) { return 'owner_peer_ipv4_missing' }
    if ($localAddresses.Count -ne 1) { return 'ambiguous_owner_peer_ipv4' }
    $localAddress = @($localAddresses.Keys)[0]
    $mapping = Get-PrivateAddressMatch $rows $baseline $localAddress $publicGuid
    if ($mapping.Status -ne 'matched') { return $mapping.Status }
    if ((Get-InterfaceIdentity $mapping.Index) -ne $mapping.Guid -or
        -not (Test-OwnerPublisher $publisher 'Started') -or
        $device.ConnectionStatus.ToString() -cne 'Connected') {
        return 'identity_changed'
    }
    return 'matched'
}

$result = [ordered]@{
    schema_version = 1
    mode = 'read_only'
    status = 'requires_windows_powershell'
    classic_ics_visibility = 'powershell_com_context'
    classic_ics_status = 'unavailable'
    public_endpoint = 'unavailable'
    private_endpoint = 'not_requested'
    baseline = 'not_requested'
}
if ($PSCmdlet.ParameterSetName -eq 'Private') { $result.private_endpoint = 'unavailable' }
if ($CaptureBaseline) { $result.baseline = 'unavailable' }

if ($PSVersionTable.PSEdition -eq 'Desktop' -and [Environment]::OSVersion.Platform -eq 'Win32NT') {
    $result.status = 'unavailable'
    try {
        Initialize-IdentityTypes
        $publicGuid = Get-InterfaceIdentity $PublicInterfaceIndex
        if ($publicGuid -eq [guid]::Empty) {
            $result.public_endpoint = 'interface_identity_unavailable'
        } else {
            $ics = Get-ClassicIcsRows
            $result.classic_ics_status = $ics.Status
            if ($ics.Status -ne 'unavailable') {
                $result.public_endpoint = Get-PublicMatch $ics.Rows $publicGuid
                if ($result.public_endpoint -eq 'matched') {
                    if ($CaptureBaseline -and $ics.Status -eq 'ok' -and (Test-OwnerPublisher $OwnedPublisher 'Created')) {
                        $addresses = @(Get-NetIPAddress -AddressFamily IPv4 -PolicyStore ActiveStore |
                            ForEach-Object { [string]$_.IPAddress })
                        if ((Get-InterfaceIdentity $PublicInterfaceIndex) -eq $publicGuid -and
                            (Test-OwnerPublisher $OwnedPublisher 'Created')) {
                            return [PppoeHotspot.IcsBaseline]::new($OwnedPublisher, $publicGuid, [string[]]$addresses)
                        }
                    }
                    if ($PSCmdlet.ParameterSetName -eq 'Private') {
                        if ($ics.Status -eq 'ok') {
                            $result.private_endpoint = Get-PrivateMatch $ics.Rows $Baseline $OwnedPublisher $OwnedDevice $publicGuid
                        } else {
                            $result.private_endpoint = 'classic_ics_incomplete'
                        }
                    }
                }
                if ((Get-InterfaceIdentity $PublicInterfaceIndex) -ne $publicGuid) {
                    $result.public_endpoint = 'identity_changed'
                    if ($PSCmdlet.ParameterSetName -eq 'Private') { $result.private_endpoint = 'identity_changed' }
                }
                $result.status = $ics.Status
            }
        }
    } catch {
        $result.status = 'unavailable'
    }
}

ConvertTo-Json -InputObject $result -Compress -Depth 4
