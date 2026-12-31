#requires -Version 5.1
<#
Internal adapter. Start with powershell.exe -NoProfile -NonInteractive -Mta -File.
Reads one newline-delimited JSON request at a time from stdin and writes one
JSON response to stdout. The caller must supply a verified upstream IPv4 interface
index. The inspect action binds the reviewed profile for a following start.
The start action requires interface_index, ssid and passphrase. The status,
stop, telemetry and quit actions require no other fields. EOF attempts verified cleanup.
Keep stdin local and avoid logging raw requests because they carry a password.
#>
[CmdletBinding()]
param()

Set-StrictMode -Version 3.0
$ErrorActionPreference = 'Stop'
$WarningPreference = 'SilentlyContinue'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)

$script:review = $null
$script:owner = $null
$script:startUncertain = $false
$script:revisionSalt = [guid]::NewGuid().ToString('N')
$script:initializationCode = 'requires_windows_powershell'
$script:initializationHResult = $null

function Get-ExceptionCode([System.Exception]$exception) {
    return '0x{0:X8}' -f $exception.GetBaseException().HResult
}

function Get-ProfileRevision($candidate) {
    # Comparable only within this process. Never emit the underlying identifiers.
    $material = '{0}:{1}:{2}' -f $script:revisionSalt, $candidate.guid, $candidate.name
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try {
        $digest = $sha.ComputeHash([System.Text.Encoding]::UTF8.GetBytes($material))
        return [BitConverter]::ToString($digest).Replace('-', '').ToLowerInvariant()
    } finally {
        $sha.Dispose()
    }
}

function Initialize-WinRT {
    if ($PSVersionTable.PSEdition -ne 'Desktop' -or [Environment]::OSVersion.Platform -ne 'Win32NT') {
        return
    }

    $script:initializationCode = 'api_unavailable'
    $api = [Windows.Foundation.Metadata.ApiInformation,Windows,ContentType=WindowsRuntime]
    $managerName = 'Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager'
    $configurationName = 'Windows.Networking.NetworkOperators.NetworkOperatorTetheringSessionAccessPointConfiguration'
    if (-not ($api::IsTypePresent($configurationName) -and $api::IsMethodPresent($managerName, 'StartTetheringAsync', [uint32]1))) {
        $script:initializationCode = 'session_api_unavailable'
        return
    }

    $script:networkInformation = [Windows.Networking.Connectivity.NetworkInformation,Windows,ContentType=WindowsRuntime]
    $script:managerType = [Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager,Windows,ContentType=WindowsRuntime]
    $script:configurationType = [Windows.Networking.NetworkOperators.NetworkOperatorTetheringSessionAccessPointConfiguration,Windows,ContentType=WindowsRuntime]
    $script:authType = [Windows.Networking.NetworkOperators.TetheringWiFiAuthenticationKind,Windows,ContentType=WindowsRuntime]
    $script:bandType = [Windows.Networking.NetworkOperators.TetheringWiFiBand,Windows,ContentType=WindowsRuntime]
    $resultType = [Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult,Windows,ContentType=WindowsRuntime]
    Add-Type -AssemblyName System.Runtime.WindowsRuntime
    $taskMethods = @([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
        $_.Name -eq 'AsTask' -and $_.IsGenericMethodDefinition -and
            $_.GetGenericArguments().Length -eq 1 -and $_.GetParameters().Length -eq 1 -and
            $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1'
    })
    if ($taskMethods.Count -ne 1) { return }
    $script:asOperationTask = $taskMethods[0].MakeGenericMethod($resultType)
    $script:initializationCode = 'ready'
}

function Get-OperationStatus($operation) {
    $task = $script:asOperationTask.Invoke($null, @($operation))
    $task.Wait()
    return [int]$task.Result.Status
}

function Get-Candidate([uint32]$index, [string]$nicType) {
    $nics = @([System.Net.NetworkInformation.NetworkInterface]::GetAllNetworkInterfaces() | Where-Object {
        $_.NetworkInterfaceType -eq $nicType -and $_.OperationalStatus -eq 'Up' -and
            $_.Supports([System.Net.NetworkInformation.NetworkInterfaceComponent]::IPv4) -and
            $_.GetIPProperties().GetIPv4Properties().Index -eq $index
    })
    if ($nics.Count -ne 1) { return @{ code = 'upstream_interface_unconfirmed' } }
    $guid = [guid]::Empty
    if (-not [guid]::TryParse($nics[0].Id, [ref]$guid) -or $guid -eq [guid]::Empty) {
        return @{ code = 'upstream_interface_unconfirmed' }
    }

    $profile = $script:networkInformation::GetInternetConnectionProfile()
    if ($null -eq $profile -or $null -eq $profile.NetworkAdapter -or
        [guid]$profile.NetworkAdapter.NetworkAdapterId -ne $guid -or
        [int]$profile.GetNetworkConnectivityLevel() -ne 3) {
        return @{ code = 'preferred_profile_unconfirmed' }
    }

    $known = @(foreach ($item in $script:networkInformation::GetConnectionProfiles()) {
        if ($null -ne $item.NetworkAdapter -and [guid]$item.NetworkAdapter.NetworkAdapterId -eq $guid) {
            # Known Wi-Fi profiles can include saved networks on this adapter.
            # Only profiles with Internet access can compete with the preferred one.
            if ($nicType -eq 'Wireless80211' -and [int]$item.GetNetworkConnectivityLevel() -ne 3) { continue }
            $item
        }
    })
    if ($known.Count -gt 1 -or ($known.Count -eq 1 -and $known[0].ProfileName -cne $profile.ProfileName)) {
        return @{ code = 'profile_ambiguous' }
    }
    if ([string]::IsNullOrEmpty($profile.ProfileName)) { return @{ code = 'preferred_profile_unconfirmed' } }

    return @{ code = 'ready'; profile = $profile; guid = $guid; name = $profile.ProfileName; index = $index }
}

function Test-SameCandidate($candidate, $expected) {
    return ($candidate.code -eq 'ready' -and $candidate.index -eq $expected.index -and
        $candidate.guid -eq $expected.guid -and $candidate.name -ceq $expected.name)
}

function Get-ClassicSharingState {
    # Classic ICS can refute a clean baseline. Tethering state has its own check.
    $sharing = New-Object -ComObject HNetCfg.HNetShare.1
    $connections = $sharing.EnumEveryConnection
    if ($null -eq $connections) { return 'sharing_unconfirmed' }
    $seen = 0
    foreach ($connection in $connections) {
        $config = $sharing.INetSharingConfigurationForINetConnection.Invoke($connection)
        if ($null -eq $config -or $config.SharingEnabled -isnot [bool]) { return 'sharing_unconfirmed' }
        if ($config.SharingEnabled) { return 'sharing_active' }
        $seen++
    }
    if ($seen -eq 0) { return 'sharing_unconfirmed' }
    return 'ready'
}

function Test-Ready($candidate, $reply) {
    $reply.capability = [int]$script:managerType::GetTetheringCapabilityFromConnectionProfile($candidate.profile)
    if ($reply.capability -ne 0) {
        $reply.code = 'capability_disabled'
        return $null
    }
    $manager = $script:managerType::CreateFromConnectionProfile($candidate.profile)
    $reply.state = [int]$manager.TetheringOperationalState
    if ($reply.state -ne 2) {
        $reply.code = 'hotspot_not_off'
        return $null
    }
    $reply.code = Get-ClassicSharingState
    if ($reply.code -ne 'ready') { return $null }
    return $manager
}

function Get-OwnedStatus($reply) {
    $owner = $script:owner
    if ($null -eq $owner) {
        if ($script:startUncertain) {
            $reply.code = 'owner_unconfirmed'
            return
        }
        $reply.ok = $true
        $reply.code = 'absent'
        return
    }

    $reply.code = 'owner_unconfirmed'
    $reply.state = [int]$owner.manager.TetheringOperationalState
    if ($reply.state -eq 2) {
        $script:owner = $null
        $reply.ok = $true
        $reply.code = 'absent'
        return
    }
    if ($reply.state -ne 1) { return }

    # The getter may expose persistent settings instead of the current session.
    # Refuse cleanup unless the live configuration matches the unique request.
    $configuration = $owner.manager.GetCurrentAccessPointConfiguration()
    if ($null -eq $configuration -or $configuration.Ssid -cne $owner.ssid -or
        $configuration.Passphrase -cne $owner.passphrase) { return }

    $reply.state = [int]$owner.manager.TetheringOperationalState
    if ($reply.state -eq 1) {
        $reply.ok = $true
        $reply.code = 'running'
    } elseif ($reply.state -eq 2) {
        $script:owner = $null
        $reply.ok = $true
        $reply.code = 'absent'
    }
}

function Stop-OwnedHotspot($reply) {
    Get-OwnedStatus $reply
    if ($reply.code -ne 'running') { return }

    $reply.ok = $false
    $reply.code = 'stop_uncertain'
    $reply.attempted = $true
    $owner = $script:owner
    $reply.operation_status = Get-OperationStatus ($owner.manager.StopTetheringAsync())
    $reply.state = [int]$owner.manager.TetheringOperationalState
    if ($reply.state -eq 2) {
        $script:owner = $null
        $reply.ok = $true
        $reply.code = 'stopped'
    } elseif ($reply.operation_status -ne 0 -and $reply.state -eq 1) {
        Get-OwnedStatus $reply
        if ($reply.code -eq 'running') {
            $reply.ok = $false
            $reply.code = 'stop_rejected'
        }
    }
}

function Read-OwnedTelemetry($reply) {
    Get-OwnedStatus $reply
    if ($reply.code -ne 'running') { return }

    $owner = $script:owner
    $nicType = $owner.nicType
    try {
        $reply.clients = @(foreach ($client in $owner.manager.GetTetheringClients()) {
            $names = @($client.HostNames)
            @{
                mac = [string]$client.MacAddress
                name = (@($names | Where-Object { $_.Type -eq 'DomainName' } |
                    ForEach-Object { $_.CanonicalName } | Select-Object -Unique) -join ', ')
                addresses = @($names | Where-Object { $_.Type -eq 'Ipv4' -or $_.Type -eq 'Ipv6' } |
                    ForEach-Object { $_.CanonicalName } | Select-Object -Unique)
            }
        })
    } catch {
        $reply.clients = $null
    }

    try {
        $nics = @([System.Net.NetworkInformation.NetworkInterface]::GetAllNetworkInterfaces() | Where-Object {
            $_.NetworkInterfaceType -eq $nicType -and $_.OperationalStatus -eq 'Up' -and
                [guid]$_.Id -eq $owner.guid -and $_.Supports([System.Net.NetworkInformation.NetworkInterfaceComponent]::IPv4) -and
                $_.GetIPProperties().GetIPv4Properties().Index -eq $owner.index
        })
        if ($nics.Count -eq 1) {
            $statistics = $nics[0].GetIPStatistics()
            if ($statistics.BytesSent -ge 0 -and $statistics.BytesReceived -ge 0) {
                $reply.traffic = @{ sent = $statistics.BytesSent; received = $statistics.BytesReceived }
            }
        }
    } catch {
        $reply.traffic = $null
    }
}

function Invoke-Request($request, $reply) {
    $action = $request.action
    if ($action -ceq 'status') { Get-OwnedStatus $reply; return }
    if ($action -ceq 'telemetry') { Read-OwnedTelemetry $reply; return }
    if ($action -ceq 'stop' -or $action -ceq 'quit') { Stop-OwnedHotspot $reply; return }
    if ($action -cne 'inspect' -and $action -cne 'start') { $reply.code = 'invalid_action'; return }
    if ($script:initializationCode -ne 'ready') {
        $reply.code = $script:initializationCode
        $reply.hresult = $script:initializationHResult
        return
    }
    if ($null -ne $script:owner -or $script:startUncertain) { $reply.code = 'owner_unconfirmed'; return }

    if ($action -ceq 'inspect') { $script:review = $null }
    $index = [uint32]0
    if ($null -eq $request.PSObject.Properties['interface_index'] -or
        $request.interface_index -isnot [ValueType] -or
        -not [uint32]::TryParse([string]$request.interface_index, [ref]$index) -or $index -eq 0) {
        $reply.code = 'invalid_interface_index'
        return
    }
    $nicType = 'Ppp'
    if ($null -ne $request.PSObject.Properties['upstream']) {
        switch -CaseSensitive ($request.upstream) {
            'Wi-Fi' { $nicType = 'Wireless80211' }
            'Ethernet' { $nicType = 'Ethernet' }
            'PPPoE-1' { }
            default { $reply.code = 'invalid_upstream'; return }
        }
    }
    if ($nicType -eq 'Ethernet') {
        $physical = @(Get-NetAdapter -Physical | Where-Object { $_.InterfaceIndex -eq $index -and $_.InterfaceType -eq 6 })
        if ($physical.Count -ne 1) { $reply.code = 'upstream_interface_unconfirmed'; return }
    }
    $candidate = Get-Candidate $index $nicType
    $reply.code = $candidate.code
    if ($candidate.code -ne 'ready') { return }

    if ($action -ceq 'inspect') {
        $manager = Test-Ready $candidate $reply
        if ($null -ne $manager) {
            $script:review = $candidate
            $reply.revision = Get-ProfileRevision $candidate
            $reply.ok = $true
        }
        return
    }

    $review = $script:review
    $script:review = $null
    if ($null -eq $review -or -not (Test-SameCandidate $candidate $review)) {
        $reply.code = 'profile_changed'
        return
    }
    if ($null -eq $request.PSObject.Properties['ssid'] -or $request.ssid -isnot [string] -or
        $request.ssid -cnotmatch '\A[A-Za-z0-9_-]{1,32}\z' -or
        $null -eq $request.PSObject.Properties['passphrase'] -or $request.passphrase -isnot [string] -or
        $request.passphrase -cnotmatch '\A[!-~][ -~]{6,61}[!-~]\z') {
        $reply.code = 'invalid_session_configuration'
        return
    }

    $manager = Test-Ready $candidate $reply
    if ($null -eq $manager) { return }
    $configuration = [Activator]::CreateInstance($script:configurationType)
    $configuration.Ssid = $request.ssid
    $configuration.Passphrase = $request.passphrase
    $configuration.AuthenticationKind = $script:authType::Wpa2
    $band = $script:bandType::TwoPointFourGigahertz
    if ($null -ne $request.PSObject.Properties['band']) {
        switch -CaseSensitive ($request.band) {
            'auto' { $band = $script:bandType::Auto }
            '2.4' { }
            '5' { $band = $script:bandType::FiveGigahertz }
            default { $reply.code = 'invalid_band'; return }
        }
    }
    if ($band -ne $script:bandType::Auto -and -not $configuration.IsBandSupported($band)) {
        $reply.code = 'band_unsupported'
        return
    }
    $configuration.Band = $band
    $current = $manager.GetCurrentAccessPointConfiguration()
    if ($null -eq $current -or $current.Ssid -ceq $configuration.Ssid) {
        $reply.code = 'session_identity_unconfirmed'
        return
    }
    if (-not (Test-SameCandidate (Get-Candidate $index $nicType) $candidate)) {
        $reply.code = 'profile_changed'
        return
    }
    $reply.state = [int]$manager.TetheringOperationalState
    if ($reply.state -ne 2) { $reply.code = 'hotspot_not_off'; return }

    $reply.code = 'start_uncertain'
    $reply.attempted = $true
    $script:startUncertain = $true
    $reply.operation_status = Get-OperationStatus ($manager.StartTetheringAsync($configuration))
    if ($reply.operation_status -eq 0) {
        $script:owner = @{ manager = $manager; ssid = $request.ssid; passphrase = $request.passphrase
            guid = $candidate.guid; index = $candidate.index; nicType = $nicType }
        $script:startUncertain = $false
    }

    if ($reply.operation_status -eq 9) {
        $script:startUncertain = $false
        $reply.code = 'already_on'
        $reply.state = $null
        return
    }
    if ($reply.operation_status -ne 0) {
        $reply.state = [int]$manager.TetheringOperationalState
        if ($reply.state -eq 2) {
            $script:startUncertain = $false
            $reply.code = 'start_rejected'
        }
        return
    }
    $reply.state = [int]$manager.TetheringOperationalState
    if ($reply.state -eq 1) {
        $reply.ok = $true
        $reply.started = $true
        $reply.code = 'started'
    }
}

try { Initialize-WinRT } catch { $script:initializationHResult = Get-ExceptionCode $_.Exception }

$quit = $false
try {
    while ($null -ne ($line = [Console]::ReadLine())) {
        $reply = [ordered]@{
            ok = $false; code = 'invalid_request'; hresult = $null; capability = $null
            state = $null; operation_status = $null; started = $false; owned = $false; attempted = $false
            revision = $null; clients = $null; traffic = $null
        }
        $quit = $false
        try {
            if ($line.Length -le 4096 -and $line -match '^\s*\{') {
                $request = ConvertFrom-Json -InputObject $line
                if ($null -ne $request -and $null -ne $request.PSObject.Properties['action'] -and $request.action -is [string]) {
                    $quit = $request.action -ceq 'quit'
                    $reply.code = 'query_failed'
                    Invoke-Request $request $reply
                }
            }
        } catch {
            $reply.ok = $false
            if (-not $reply.attempted -and $reply.code -ne 'invalid_request' -and $reply.code -ne 'owner_unconfirmed') {
                $reply.code = 'query_failed'
            }
            $reply.hresult = Get-ExceptionCode $_.Exception
        }
        $reply.owned = $null -ne $script:owner
        [Console]::WriteLine((ConvertTo-Json -InputObject $reply -Compress -Depth 5))
        if ($quit) { break }
    }
} finally {
    if (-not $quit -and $null -ne $script:owner) {
        # A broken pipe still gets one best-effort cleanup through the owner check.
        $ignored = @{ ok = $false; code = ''; state = $null; operation_status = $null; attempted = $false }
        try { Stop-OwnedHotspot $ignored } catch {}
    }
}
