$r = @{ ProfileStatus = 'unavailable'; PreferredState = 'unavailable'; Profiles = @() }
try {
    [void][Windows.Networking.Connectivity.NetworkInformation,Windows,ContentType=WindowsRuntime]
} catch {
    ConvertTo-Json -InputObject $r -Compress -Depth 5
    return
}

function Get-ProfileObservation($profile, [bool]$preferred) {
    $observation = @{ GUID = ''; Preferred = $preferred; Connectivity = $null; Capability = $null }
    try {
        if ($null -ne $profile.NetworkAdapter) {
            $observation.GUID = ([guid]$profile.NetworkAdapter.NetworkAdapterId).ToString('B')
        }
    } catch {}
    try {
        $observation.Connectivity = [int]$profile.GetNetworkConnectivityLevel()
    } catch {}
    try {
        [void][Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager,Windows,ContentType=WindowsRuntime]
        $observation.Capability = [int][Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager]::GetTetheringCapabilityFromConnectionProfile($profile)
    } catch {}
    $observation
}

try {
    $r.Profiles = @(foreach ($profile in [Windows.Networking.Connectivity.NetworkInformation]::GetConnectionProfiles()) {
        Get-ProfileObservation $profile $false
    })
    $r.ProfileStatus = 'ok'
} catch {}
try {
    $candidate = [Windows.Networking.Connectivity.NetworkInformation]::GetInternetConnectionProfile()
    if ($null -ne $candidate) {
        $r.Profiles += Get-ProfileObservation $candidate $true
    }
    $r.PreferredState = 'ok'
} catch {}
ConvertTo-Json -InputObject $r -Compress -Depth 5
