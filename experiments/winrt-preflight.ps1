#requires -Version 5.1
<#
.SYNOPSIS
Reads Windows mobile hotspot capabilities without changing network settings.
.DESCRIPTION
Run from the project root in Windows PowerShell 5.1:
  powershell.exe -NoProfile -NonInteractive -File .\experiments\winrt-preflight.ps1

The script emits one JSON snapshot. Known profiles and the preferred profile
are separate observations and may overlap. Row positions do not identify a
profile across snapshots. An interface type of 23 identifies PPP, which can
also be used by VPNs. Compare with pppoe-diag and a controlled Wi-Fi uplink.

The result applies to the current PowerShell process. Capability 7 can indicate
the missing wiFiControl manifest capability. The presence of a session API is
an OS feature check. A start test requires the intended packaged app context,
a separately verified PPPoE profile, and an off and unoccupied hotspot. Treat
any unknown or competing owner as a reason to defer that test. This snapshot
does not authorize a start and makes no Internet connectivity probes.
#>
[CmdletBinding()]
param()

Set-StrictMode -Version 3.0
$ErrorActionPreference = 'Stop'

function Get-ExceptionCode([System.Exception]$exception) {
    # Keep a numeric HRESULT and suppress user-controlled exception text.
    return '0x{0:X8}' -f $exception.GetBaseException().HResult
}

function Get-ProfileObservation($profile, [type]$managerType) {
    $observation = [ordered]@{
        interface_type = $null
        connectivity = $null
        capability = $null
        operational_state = $null
        errors = [ordered]@{}
    }

    try {
        $adapter = $profile.NetworkAdapter
        if ($null -ne $adapter) {
            $observation.interface_type = [uint32]$adapter.IanaInterfaceType
        }
    } catch {
        $observation.errors['interface_type'] = Get-ExceptionCode $_.Exception
    }

    try {
        $observation.connectivity = [int]$profile.GetNetworkConnectivityLevel()
    } catch {
        $observation.errors['connectivity'] = Get-ExceptionCode $_.Exception
    }

    if ($null -ne $managerType) {
        try {
            $observation.capability = [int]$managerType::GetTetheringCapabilityFromConnectionProfile($profile)
        } catch {
            $observation.errors['capability'] = Get-ExceptionCode $_.Exception
        }

        if ($null -ne $observation.capability -and $observation.capability -eq 0) {
            try {
                # Bind an object for the state getter only. No tethering operation is called.
                $manager = $managerType::CreateFromConnectionProfile($profile)
                $observation.operational_state = [int]$manager.TetheringOperationalState
            } catch {
                $observation.errors['operational_state'] = Get-ExceptionCode $_.Exception
            }
        }
    }

    return $observation
}

$snapshot = [ordered]@{
    schema_version = 1
    mode = 'read_only'
    host_status = 'ok'
    session_start_api = $null
    explicit_private_adapter_api = $null
    known_profiles_status = 'unavailable'
    known_profiles = @()
    preferred_profile_status = 'unavailable'
    preferred_profile = $null
    errors = [ordered]@{}
}

if ($PSVersionTable.PSEdition -ne 'Desktop' -or [Environment]::OSVersion.Platform -ne 'Win32NT') {
    $snapshot.host_status = 'requires_windows_powershell'
    ConvertTo-Json -InputObject $snapshot -Depth 6
    return
}

try {
    $metadata = [Windows.Foundation.Metadata.ApiInformation,Windows,ContentType=WindowsRuntime]
    $managerName = 'Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager'
    $sessionName = 'Windows.Networking.NetworkOperators.NetworkOperatorTetheringSessionAccessPointConfiguration'
    $snapshot.session_start_api = ($metadata::IsTypePresent($sessionName) -and
        $metadata::IsMethodPresent($managerName, 'StartTetheringAsync', [uint32]1))
    $snapshot.explicit_private_adapter_api = $metadata::IsMethodPresent(
        $managerName, 'CreateFromConnectionProfile', [uint32]2)
} catch {
    $snapshot.errors['api_metadata'] = Get-ExceptionCode $_.Exception
}

$managerType = $null
try {
    $managerType = [Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager,Windows,ContentType=WindowsRuntime]
} catch {
    $snapshot.errors['tethering_manager'] = Get-ExceptionCode $_.Exception
}

try {
    $networkInformation = [Windows.Networking.Connectivity.NetworkInformation,Windows,ContentType=WindowsRuntime]
} catch {
    $snapshot.errors['network_information'] = Get-ExceptionCode $_.Exception
    ConvertTo-Json -InputObject $snapshot -Depth 6
    return
}

try {
    $snapshot.known_profiles = @(foreach ($profile in $networkInformation::GetConnectionProfiles()) {
        Get-ProfileObservation $profile $managerType
    })
    $snapshot.known_profiles_status = 'ok'
} catch {
    $snapshot.errors['known_profiles'] = Get-ExceptionCode $_.Exception
}

try {
    $profile = $networkInformation::GetInternetConnectionProfile()
    $snapshot.preferred_profile_status = 'none'
    if ($null -ne $profile) {
        $snapshot.preferred_profile = Get-ProfileObservation $profile $managerType
        $snapshot.preferred_profile_status = 'ok'
    }
} catch {
    $snapshot.preferred_profile_status = 'unavailable'
    $snapshot.errors['preferred_profile'] = Get-ExceptionCode $_.Exception
}

ConvertTo-Json -InputObject $snapshot -Depth 6
