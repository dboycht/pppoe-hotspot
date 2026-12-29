package wizard

import (
	"fmt"
	"strings"

	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

type planStep struct {
	Name        string
	Mode        string
	Requirement string
	Procedure   string
	Risk        string
	Restore     string
	Verify      string
}

type plan struct {
	Mode     string
	Baseline string
	Findings []Finding
	Steps    []planStep
}

func previewPlan(snapshots map[Scenario]Snapshot, demo bool) plan {
	p := plan{Mode: "Preview only", Findings: Compare(snapshots).Findings}
	target, recorded := snapshots[PPPoE]
	switch {
	case demo || (recorded && target.Report.Simulated):
		p.Baseline = "Contains simulated evidence. Collect fresh Windows reports before planning a target experiment."
	case !recorded:
		p.Baseline = "The PPPoE snapshot is missing. Capture a target report and confirm host HTTPS before a target experiment."
	case target.Report.Probes["classic_ics"] != diagnostic.OK || len(target.Report.Sharing) > 0:
		p.Baseline = "Existing classic ICS sharing is present or unknown. Keep the target changes on hold until an independent baseline confirms no conflict."
	default:
		p.Baseline = "This report is a point-in-time observation. Verify current hotspot, ICS, route, VPN and virtual-adapter state on the target immediately before any change."
	}
	p.Steps = []planStep{
		{
			Name: "Establish the Windows baseline", Mode: "Read only",
			Requirement: "Record Wi-Fi upstream, PPPoE upstream and no upstream on the same Windows machine. Retain existing VPN and virtual adapters.",
			Procedure:   "Run the included winrt-preflight.ps1 and sharing-preflight.ps1 on the target. Compare the report, live Settings state and host HTTPS. Keep adapter names, credentials and addresses local.",
			Risk:        "PowerShell capability and classic COM visibility depend on the caller. A missing or empty result is incomplete evidence of hotspot ownership.",
			Restore:     "Close the preflight process. These scripts only query state.",
			Verify:      "One stable PPPoE session has an unambiguous IPv4 interface match. Record available WinRT profiles, current hotspot state, and any ICS public/private role.",
		},
		{
			Name: "Try an explicit WinRT PPPoE profile", Mode: "Manual network change",
			Requirement: "Future packaged helper with wiFiControl. Run the same helper with Wi-Fi upstream first. Confirm the target PPPoE profile, hotspot Off, no active or indeterminate sharing and an operator ready to undo the change.",
			Procedure:   "In the target helper, call GetTetheringCapabilityFromConnectionProfile and then CreateFromConnectionProfile for the matched profile. Use the Windows 11 session configuration overload of StartTetheringAsync. Wait for a successful operation and re-read operational state. If the result indicates AlreadyOn, leave the pre-existing hotspot alone.",
			Risk:        "Starting a hotspot may change local addresses and interrupt sharing or network clients. A capability result alone cannot establish that PPPoE works.",
			Restore:     "After an app-owned successful start, call StopTetheringAsync on the owning manager and await completion. When ownership is ambiguous, avoid a blind stop and inspect Settings against the recorded baseline.",
			Verify:      "On a phone or iPad without cellular fallback, confirm password join, DHCP address and gateway, DNS and fresh IPv4 HTTPS. Verify the requests actually exit over PPPoE. Compare network state after stopping.",
		},
		{
			Name: "Validate Wi-Fi Direct Legacy AP independently", Mode: "Manual network change",
			Requirement: "Future test helper, hotspot Off, and no competing AP. Retain a baseline of the Wi-Fi and virtual interface inventory.",
			Procedure:   "Use WiFiDirectAdvertisementPublisher with IsAutonomousGroupOwnerEnabled and LegacySettings.IsEnabled. Subscribe to StatusChanged and ConnectionRequested before starting, and retain accepted WiFiDirectDevice sessions. Verify ordinary Wi-Fi association and local reachability with a temporary password.",
			Risk:        "The adapter or driver can reject concurrent operation. Association and local access establish only the wireless leg.",
			Restore:     "Stop the publisher created by the test. Dispose its device sessions and subscriptions. Recheck the Wi-Fi inventory and native hotspot state.",
			Verify:      "Publisher reaches Started, a phone can join, and the new private endpoint is distinguishable from existing VPN and virtual interfaces.",
		},
		{
			Name: "Evaluate classic ICS with the new private endpoint", Mode: "Manual network change",
			Requirement: "Run only after the Legacy AP test succeeds. Require fresh complete sharing, firewall, bridge and address baselines, no pre-existing sharing, uniquely identified public PPPoE/private AP, and a verified restoration procedure for each affected setting.",
			Procedure:   "In a future helper, initialize COM security for RAS visibility. Resolve the two interfaces with INetSharingManager, then inspect their INetSharingConfiguration. A deliberate write experiment can try EnableSharing(PUBLIC) on PPPoE and EnableSharing(PRIVATE) on the owned AP, one step at a time with immediate post-step checks.",
			Risk:        "Enabling public sharing can displace an existing public role and change firewall or address state. DisableSharing can remove mappings and leaves firewall and bridge changes behind.",
			Restore:     "On failure or completion, unwind owned role changes in reverse order, then restore any recorded address, firewall or bridge deltas that the experiment created. If any inverse is unavailable or an unrelated change occurred, hold the experiment or stop and reconcile the baseline manually.",
			Verify:      "Verify client DHCP, DNS and PPPoE egress. Before declaring cleanup complete, compare sharing, mappings, routes, addresses, firewall and bridge state, and check VPN and virtual networking.",
		},
	}
	return p
}

func (p plan) text() string {
	var text strings.Builder
	fmt.Fprintf(&text, "PPPoE Hotspot experiment plan\n%s\n\n%s\n", p.Mode, p.Baseline)
	for _, item := range p.Findings {
		fmt.Fprintf(&text, "\n[%s] %s\n%s\nNext: %s\n", item.Level, item.Title, item.Detail, item.Next)
	}
	for _, step := range p.Steps {
		fmt.Fprintf(&text, "\n%s [%s]\nBefore: %s\nProcedure: %s\nRisk: %s\nRestore: %s\nVerify: %s\n",
			step.Name, step.Mode, step.Requirement, step.Procedure, step.Risk, step.Restore, step.Verify)
	}
	return text.String()
}
