package wizard

import (
	"strings"
	"testing"

	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

func comparisonFixture() map[Scenario]Snapshot {
	makeReport := func() diagnostic.Report {
		return diagnostic.Report{
			Version: diagnostic.Version, WindowsBuild: 26200,
			Probes: map[string]diagnostic.ProbeStatus{
				rasProbe: diagnostic.OK, addressProbe: diagnostic.OK, wifiProbe: diagnostic.OK,
				ipv4Probe: diagnostic.OK, ipv6Probe: diagnostic.OK, profileProbe: diagnostic.OK,
				preferredProbe: diagnostic.OK, sharingProbe: diagnostic.OK,
			},
		}
	}
	cost, higherCost := uint64(10), uint64(40)
	internet, shellRestricted := uint8(3), uint8(7)
	wifi, pppoe := makeReport(), makeReport()
	wifi.WiFi = []diagnostic.WirelessReport{{Interface: "if1", Physical: true}}
	wifi.DefaultRoutes = []diagnostic.DefaultRoute{{Family: 4, Interface: "if1", Cost: &cost}}
	wifi.Profiles = []diagnostic.ProfileReport{{Interface: "if1", Preferred: true, Connectivity: &internet}}
	pppoe.WiFi = []diagnostic.WirelessReport{{Interface: "if1", Physical: true}}
	pppoe.PPPoE = []diagnostic.LinkReport{{Interface: "if2", Mapping: "matched_ipv4"}}
	pppoe.DefaultRoutes = []diagnostic.DefaultRoute{
		{Family: 4, Interface: "if2", Cost: &cost},
		{Family: 4, Interface: "if1", Cost: &higherCost},
	}
	pppoe.Profiles = []diagnostic.ProfileReport{{
		Interface: "if2", Preferred: true, Connectivity: &internet, Capability: &shellRestricted,
	}}
	return map[Scenario]Snapshot{
		WiFi:    {Report: wifi, HTTPS: "works", Hotspot: "works"},
		PPPoE:   {Report: pppoe, HTTPS: "works", Hotspot: "rejected"},
		Offline: {Report: makeReport(), HTTPS: "fails"},
	}
}

func findComparisonFinding(comparison Comparison, level, title string) bool {
	for _, finding := range comparison.Findings {
		if finding.Level == level && finding.Title == title {
			return true
		}
	}
	return false
}

func TestPreferredPPPoEProfileEvidenceUsesLocalAliases(t *testing.T) {
	snapshots := comparisonFixture()
	result := Compare(snapshots)
	if !findComparisonFinding(result, "Candidate", "Test the preferred PPPoE WinRT profile") {
		t.Fatalf("missing candidate: %+v", result.Findings)
	}
	if !findComparisonFinding(result, "Observed", "Reported hotspot behavior differs") {
		t.Fatalf("missing manual contrast: %+v", result.Findings)
	}
	rows := make(map[string][3]string)
	for _, row := range result.Rows {
		rows[row.Label] = row.Values
	}
	if got, want := rows["Preferred WinRT profile"], [3]string{"Present / if1", "Present / if2", "None returned"}; got != want {
		t.Fatalf("profile row = %+v; want %+v", got, want)
	}
	if got, want := rows["Shell tethering capability"], [3]string{"No code returned", "App capability missing / 7", "No code returned"}; got != want {
		t.Fatalf("shell capability row = %+v; want %+v", got, want)
	}
}

func TestPPPoEProfileSearchDistinguishesKnownMissingAndIncomplete(t *testing.T) {
	for _, test := range []struct {
		name     string
		profiles []diagnostic.ProfileReport
		status   diagnostic.ProbeStatus
		level    string
		title    string
	}{
		{"known", []diagnostic.ProfileReport{{Interface: "if2"}}, diagnostic.OK,
			"Candidate", "Test explicit PPPoE profile selection"},
		{"missing across completed providers", []diagnostic.ProfileReport{{Interface: "if1", Preferred: true}},
			diagnostic.OK, "Unresolved", "No matching PPPoE WinRT profile was observed"},
		{"unresolved GUID", []diagnostic.ProfileReport{{}}, diagnostic.OK,
			"Unresolved", "PPPoE WinRT profile visibility is unclear"},
		{"enumeration failed", nil, diagnostic.Unavailable,
			"Unresolved", "PPPoE WinRT profile visibility is unclear"},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshots := comparisonFixture()
			pppoe := snapshots[PPPoE]
			pppoe.Report.Profiles = test.profiles
			pppoe.Report.Probes[profileProbe] = test.status
			snapshots[PPPoE] = pppoe
			result := Compare(snapshots)
			if !findComparisonFinding(result, test.level, test.title) {
				t.Fatalf("missing %s: %+v", test.title, result.Findings)
			}
			wantGap := test.name == "missing across completed providers"
			if findComparisonFinding(result, "Candidate", "Missing PPPoE profile could explain hotspot rejection") != wantGap {
				t.Fatalf("unexpected profile visibility cause: %+v", result.Findings)
			}
		})
	}
}

func TestComparisonWithholdsProfileCandidateForUnresolvedControlsAndRoutes(t *testing.T) {
	cost := uint64(10)
	for _, test := range []struct {
		name     string
		scenario Scenario
		update   func(*Snapshot)
		title    string
	}{
		{"Wi-Fi probe partial", WiFi, func(s *Snapshot) { s.Report.Probes[wifiProbe] = diagnostic.Partial },
			"Wi-Fi control needs a stable baseline"},
		{"offline IPv6 route", Offline, func(s *Snapshot) {
			s.Report.DefaultRoutes = []diagnostic.DefaultRoute{{Family: 6, Interface: "if1", Cost: &cost}}
		}, "Offline control has residual or unknown connectivity"},
		{"PPPoE tie", PPPoE, func(s *Snapshot) { s.Report.DefaultRoutes[1].Cost = &cost },
			"PPPoE IPv4 uplink is unresolved"},
		{"PPPoE metric unavailable", PPPoE, func(s *Snapshot) { s.Report.DefaultRoutes[1].Cost = nil },
			"PPPoE IPv4 uplink is unresolved"},
		{"PPPoE ambiguous address", PPPoE, func(s *Snapshot) {
			s.Report.PPPoE[0] = diagnostic.LinkReport{Mapping: "ambiguous"}
		}, "PPPoE IPv4 uplink is unresolved"},
		{"PPPoE multiple sessions", PPPoE, func(s *Snapshot) {
			s.Report.PPPoE = append(s.Report.PPPoE, diagnostic.LinkReport{Interface: "if1", Mapping: "matched_ipv4"})
		}, "PPPoE IPv4 uplink is unresolved"},
		{"PPPoE HTTPS failed", PPPoE, func(s *Snapshot) { s.HTTPS = "fails" }, "Host HTTPS failed over PPPoE"},
		{"mixed sample", PPPoE, func(s *Snapshot) { s.Report.Simulated = true },
			"Live and simulated snapshots are mixed"},
		{"mixed Windows build", Offline, func(s *Snapshot) { s.Report.WindowsBuild = 26100 }, "Windows builds differ"},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshots := comparisonFixture()
			snapshot := snapshots[test.scenario]
			test.update(&snapshot)
			snapshots[test.scenario] = snapshot
			result := Compare(snapshots)
			if !findComparisonFinding(result, "Unresolved", test.title) {
				t.Fatalf("missing %s: %+v", test.title, result.Findings)
			}
			for _, finding := range result.Findings {
				if finding.Level == "Candidate" {
					t.Fatalf("found candidate with unresolved evidence: %+v", finding)
				}
			}
		})
	}
}

func TestAlternateIPv6AndUnreadableSharingRemainUnresolved(t *testing.T) {
	snapshots := comparisonFixture()
	pppoe := snapshots[PPPoE]
	pppoe.Report.DefaultRoutes = append(pppoe.Report.DefaultRoutes, diagnostic.DefaultRoute{
		Family: 6, Interface: "if1", Cost: pppoe.Report.DefaultRoutes[0].Cost,
	})
	pppoe.Report.Probes[sharingProbe] = diagnostic.Partial
	snapshots[PPPoE] = pppoe
	result := Compare(snapshots)
	if !findComparisonFinding(result, "Candidate", "Test the preferred PPPoE WinRT profile") ||
		!findComparisonFinding(result, "Unresolved", "IPv6 may use another path") ||
		!findComparisonFinding(result, "Unresolved", "Classic ICS baseline is unreadable") {
		t.Fatalf("missing scope or baseline evidence: %+v", result.Findings)
	}
}

func TestComparisonOmitsUntrustedStrings(t *testing.T) {
	snapshots := comparisonFixture()
	pppoe := snapshots[PPPoE]
	pppoe.Source = "PRIVATE_PATH"
	pppoe.Hotspot = "PRIVATE_HOTSPOT"
	pppoe.Report.DefaultRoutes[0].Interface = "PRIVATE_ALIAS"
	pppoe.Report.Profiles[0].Interface = "PRIVATE_PROFILE"
	pppoe.Report.Probes[sharingProbe] = "PRIVATE_ERROR"
	snapshots[PPPoE] = pppoe
	result := Compare(snapshots)
	for _, row := range result.Rows {
		for _, value := range row.Values {
			if strings.Contains(value, "PRIVATE_") {
				t.Fatalf("row exposed an untrusted value: %+v", row)
			}
		}
	}
	for _, finding := range result.Findings {
		if strings.Contains(finding.Title+finding.Detail+finding.Next, "PRIVATE_") {
			t.Fatalf("finding exposed an untrusted value: %+v", finding)
		}
	}
}
