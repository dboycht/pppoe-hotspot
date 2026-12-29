package wizard

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

type Scenario string

const (
	WiFi    Scenario = "wifi"
	PPPoE   Scenario = "pppoe"
	Offline Scenario = "offline"
)

type Snapshot struct {
	Report  diagnostic.Report
	Source  string
	HTTPS   string
	Hotspot string
}

type ComparisonRow struct {
	Label  string
	Values [3]string
}

type Finding struct {
	Level  string
	Title  string
	Detail string
	Next   string
}

type Comparison struct {
	Rows     []ComparisonRow
	Findings []Finding
}

const (
	rasProbe       = "ras_pppoe"
	addressProbe   = "ipv4_address_match"
	wifiProbe      = "wifi_inventory"
	ipv4Probe      = "ipv4_default_routes"
	ipv6Probe      = "ipv6_default_routes"
	profileProbe   = "winrt_profiles"
	preferredProbe = "winrt_preferred_profile"
	sharingProbe   = "classic_ics"
)

func Compare(snapshots map[Scenario]Snapshot) Comparison {
	scenarios := [...]Scenario{WiFi, PPPoE, Offline}
	out := Comparison{Rows: comparisonRows(snapshots, scenarios)}
	missing, synthetic := 0, 0
	builds := make(map[uint32]bool)
	for _, scenario := range scenarios {
		snapshot, found := snapshots[scenario]
		if !found {
			missing++
			continue
		}
		if snapshot.Report.Simulated {
			synthetic++
		}
		if snapshot.Report.WindowsBuild > 0 {
			builds[snapshot.Report.WindowsBuild] = true
		}
	}
	if missing != 0 {
		out.add("Unresolved", "Comparison is incomplete",
			"The comparison needs a Wi-Fi, PPPoE, and offline snapshot.",
			"Load one report for each scenario.")
		return out
	}
	if synthetic > 0 && synthetic < len(scenarios) {
		out.add("Unresolved", "Live and simulated snapshots are mixed",
			"A Windows comparison requires live controls.",
			"Use all live reports from the target computer or all simulated reports.")
		return out
	}
	if len(builds) > 1 {
		out.add("Unresolved", "Windows builds differ",
			"The snapshots may reflect different Windows networking behavior.",
			"Collect all three again on the same Windows build.")
		return out
	}

	wifi := snapshots[WiFi]
	pppoe := snapshots[PPPoE]
	offline := snapshots[Offline]
	if synthetic == len(scenarios) {
		out.add("Observed", "Simulated comparison",
			"All three reports contain synthetic observations.",
			"Repeat the comparison with reports from the Windows target.")
	}

	wifiReady := wifiControl(wifi)
	offlineReady := offlineControl(offline)
	if !wifiReady {
		out.add("Unresolved", "Wi-Fi control needs a stable baseline",
			"The control requires a physical Wi-Fi preferred profile, PPPoE disconnected, and consistent IPv4 routing.",
			"Disconnect PPPoE, verify host HTTPS over Wi-Fi, and collect again after the connection stabilizes.")
	}
	if !offlineReady {
		out.add("Unresolved", "Offline control has residual or unknown connectivity",
			"The control requires a completed PPPoE and preferred-profile check, with both default route lists empty.",
			"Check the remaining route or provider status while preserving existing VPN and virtual adapters.")
	}

	link := pppoeCandidate(pppoe)
	profileGap := false
	if link == "" {
		out.add("Unresolved", "PPPoE IPv4 uplink is unresolved",
			"Verify one connected PPPoE session on the sole lowest-cost IPv4 default interface.",
			"Verify host HTTPS over PPPoE, wait for a stable dial session, and check IPv4 address matching and route costs.")
	} else {
		out.add("Observed", "PPPoE matches the IPv4 default candidate",
			"One connected PPPoE session matches the sole lowest-cost IPv4 default interface in its snapshot.",
			"Verify actual client egress separately with a controlled Windows test.")
		addIPv6Finding(&out, pppoe.Report, link)
		if pppoe.HTTPS == "fails" {
			out.add("Unresolved", "Host HTTPS failed over PPPoE",
				"The report identifies a route candidate and the recorded host connectivity check failed.",
				"Confirm host HTTPS over PPPoE before trying hotspot tethering.")
		} else if wifiReady && offlineReady {
			profileGap = addProfileFinding(&out, pppoe.Report, link)
		}
	}

	if wifiReady && link != "" && wifi.HTTPS == "works" && pppoe.HTTPS == "works" &&
		wifi.Hotspot == "works" && pppoe.Hotspot == "rejected" {
		out.add("Observed", "Reported hotspot behavior differs",
			"Host HTTPS worked in both scenarios. Windows Settings accepted the Wi-Fi uplink and rejected the PPPoE uplink.",
			"Repeat both cases from the same app declaring wiFiControl and record its status codes.")
		if profileGap {
			out.add("Candidate", "Missing PPPoE profile could explain hotspot rejection",
				"The shell found no profile associated with the PPPoE interface even though host HTTPS worked through that scenario. The same observation with a packaged app is still needed.",
				"Compare the explicit profile in the packaged app with the working Wi-Fi control before investigating Wi-Fi Direct and ICS.")
		}
	}
	addSharingFinding(&out, pppoe.Report)
	return out
}

func (c *Comparison) add(level, title, detail, next string) {
	c.Findings = append(c.Findings, Finding{level, title, detail, next})
}

func comparisonRows(snapshots map[Scenario]Snapshot, scenarios [3]Scenario) []ComparisonRow {
	rows := []ComparisonRow{
		{Label: "Windows build"},
		{Label: "Physical Wi-Fi interfaces"},
		{Label: "Connected PPPoE sessions"},
		{Label: "IPv4 default candidate"},
		{Label: "IPv6 default candidate"},
		{Label: "Preferred WinRT profile"},
		{Label: "Shell tethering capability"},
		{Label: "Classic ICS"},
		{Label: "Host HTTPS (manual)"},
		{Label: "Windows hotspot (manual)"},
	}
	for column, scenario := range scenarios {
		snapshot, found := snapshots[scenario]
		if !found {
			for index := range rows {
				rows[index].Values[column] = "No report"
			}
			continue
		}
		r := snapshot.Report
		build := "Unknown"
		if r.WindowsBuild > 0 {
			build = fmt.Sprint(r.WindowsBuild)
		}
		physical := 0
		for _, adapter := range r.WiFi {
			if adapter.Physical {
				physical++
			}
		}
		values := [...]string{
			build,
			countObservation(physical, r.Probes[wifiProbe]),
			countObservation(len(r.PPPoE), r.Probes[rasProbe]),
			routeObservation(r, 4, ipv4Probe),
			routeObservation(r, 6, ipv6Probe),
			preferredObservation(r),
			capabilityObservation(r),
			sharingObservation(r),
			manualObservation(snapshot.HTTPS, "fails"),
			manualObservation(snapshot.Hotspot, "rejected"),
		}
		for index, value := range values {
			rows[index].Values[column] = value
		}
	}
	return rows
}

func countObservation(count int, status diagnostic.ProbeStatus) string {
	if status == diagnostic.OK {
		return fmt.Sprint(count)
	}
	return fmt.Sprintf("%d observed / %s", count, probeText(status))
}

func probeText(status diagnostic.ProbeStatus) string {
	switch status {
	case diagnostic.OK:
		return "available"
	case diagnostic.Partial:
		return "partial"
	case diagnostic.Timeout:
		return "timed out"
	default:
		return "unavailable"
	}
}

func routeObservation(r diagnostic.Report, family uint8, probe string) string {
	if r.Probes[probe] != diagnostic.OK {
		return probeText(r.Probes[probe])
	}
	interfaces, complete := lowestDefaults(r.DefaultRoutes, family)
	switch {
	case !complete:
		return "Unknown cost or interface"
	case len(interfaces) == 0:
		return "None"
	case len(interfaces) > 1:
		return "Lowest cost tie / " + strings.Join(interfaces, ", ")
	default:
		return "Lowest cost / " + interfaces[0]
	}
}

func preferredObservation(r diagnostic.Report) string {
	if r.Probes[preferredProbe] != diagnostic.OK {
		return probeText(r.Probes[preferredProbe])
	}
	profile, count := preferredProfile(r)
	switch {
	case count == 0:
		return "None returned"
	case count > 1:
		return "Multiple preferred rows"
	case !validInterface(profile.Interface):
		return "Present / interface unresolved"
	default:
		return "Present / " + profile.Interface
	}
}

func capabilityObservation(r diagnostic.Report) string {
	if r.Probes[preferredProbe] != diagnostic.OK {
		return probeText(r.Probes[preferredProbe])
	}
	profile, count := preferredProfile(r)
	if count != 1 || profile.Capability == nil {
		return "No code returned"
	}
	switch code := *profile.Capability; code {
	case 0:
		return "Enabled in shell / 0"
	case 7:
		return "App capability missing / 7"
	default:
		return fmt.Sprintf("Windows code %d", code)
	}
}

func sharingObservation(r diagnostic.Report) string {
	if r.Probes[sharingProbe] == diagnostic.OK && len(r.Sharing) == 0 {
		return "No enabled rows seen"
	}
	return countObservation(len(r.Sharing), r.Probes[sharingProbe])
}

func manualObservation(value, negative string) string {
	switch value {
	case "works":
		return "Works"
	case negative:
		if negative == "fails" {
			return "Fails"
		}
		return "Rejected"
	default:
		return "Not recorded"
	}
}

func wifiControl(snapshot Snapshot) bool {
	r := snapshot.Report
	if snapshot.HTTPS == "fails" || r.Probes[rasProbe] != diagnostic.OK || len(r.PPPoE) != 0 ||
		r.Probes[wifiProbe] != diagnostic.OK || r.Probes[preferredProbe] != diagnostic.OK ||
		r.Probes[ipv4Probe] != diagnostic.OK {
		return false
	}
	profile, count := preferredProfile(r)
	if count != 1 || !validInterface(profile.Interface) {
		return false
	}
	lowest, known := lowestDefaults(r.DefaultRoutes, 4)
	if !known || len(lowest) != 1 || lowest[0] != profile.Interface {
		return false
	}
	for _, wifi := range r.WiFi {
		if wifi.Physical && wifi.Interface == profile.Interface {
			return true
		}
	}
	return false
}

func offlineControl(snapshot Snapshot) bool {
	r := snapshot.Report
	if snapshot.HTTPS == "works" || r.Probes[rasProbe] != diagnostic.OK || len(r.PPPoE) != 0 ||
		r.Probes[preferredProbe] != diagnostic.OK || r.Probes[ipv4Probe] != diagnostic.OK ||
		r.Probes[ipv6Probe] != diagnostic.OK {
		return false
	}
	_, count := preferredProfile(r)
	return count == 0 && len(r.DefaultRoutes) == 0
}

func pppoeCandidate(snapshot Snapshot) string {
	r := snapshot.Report
	if r.Probes[rasProbe] != diagnostic.OK || r.Probes[addressProbe] != diagnostic.OK ||
		r.Probes[ipv4Probe] != diagnostic.OK || len(r.PPPoE) != 1 {
		return ""
	}
	link := r.PPPoE[0]
	if link.Mapping != "matched_ipv4" || link.Error != 0 || !validInterface(link.Interface) {
		return ""
	}
	lowest, known := lowestDefaults(r.DefaultRoutes, 4)
	if !known || len(lowest) != 1 || lowest[0] != link.Interface {
		return ""
	}
	return link.Interface
}

func preferredProfile(r diagnostic.Report) (diagnostic.ProfileReport, int) {
	var preferred diagnostic.ProfileReport
	count := 0
	for _, profile := range r.Profiles {
		if profile.Preferred {
			count++
			preferred = profile
		}
	}
	return preferred, count
}

func lowestDefaults(routes []diagnostic.DefaultRoute, family uint8) ([]string, bool) {
	var best *uint64
	var interfaces []string
	for _, route := range routes {
		if route.Family != family {
			continue
		}
		if route.Cost == nil || !validInterface(route.Interface) {
			return nil, false
		}
		if best == nil || *route.Cost < *best {
			best = route.Cost
			interfaces = interfaces[:0]
		}
		if *route.Cost == *best && !slices.Contains(interfaces, route.Interface) {
			interfaces = append(interfaces, route.Interface)
		}
	}
	return interfaces, true
}

func validInterface(name string) bool {
	if len(name) < 3 || len(name) > 12 || !strings.HasPrefix(name, "if") || name[2] == '0' {
		return false
	}
	for _, digit := range name[2:] {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func addIPv6Finding(out *Comparison, r diagnostic.Report, link string) {
	if r.Probes[ipv6Probe] != diagnostic.OK {
		out.add("Unresolved", "IPv6 egress is unknown",
			"The PPPoE match applies to IPv4. The IPv6 route probe did not complete.",
			"Check IPv6 routing on the target before any client test.")
		return
	}
	lowest, complete := lowestDefaults(r.DefaultRoutes, 6)
	if !complete || (len(lowest) > 0 && (len(lowest) != 1 || lowest[0] != link)) {
		out.add("Unresolved", "IPv6 may use another path",
			"The PPPoE match applies to IPv4. The IPv6 defaults have unknown costs, a tie, or a different lowest-cost interface.",
			"Verify the chosen route for both address families before checking client egress.")
	}
}

// addProfileFinding reports whether completed, resolved shell queries showed
// no associated PPPoE profile.
func addProfileFinding(out *Comparison, r diagnostic.Report, link string) bool {
	preferred, preferredCount := preferredProfile(r)
	if r.Probes[preferredProbe] == diagnostic.OK && preferredCount == 1 && preferred.Interface == link {
		out.add("Candidate", "Test the preferred PPPoE WinRT profile",
			"The preferred WinRT profile shares the same interface alias as the PPPoE IPv4 default candidate. Shell capability codes describe the collector context.",
			"Compare profile availability over PPPoE and Wi-Fi in the same app declaring wiFiControl.")
		return false
	}
	unresolved := preferredCount > 1 || r.Probes[preferredProbe] != diagnostic.OK ||
		(preferredCount == 1 && !validInterface(preferred.Interface))
	for _, profile := range r.Profiles {
		if profile.Preferred {
			continue
		}
		if r.Probes[profileProbe] == diagnostic.OK && profile.Interface == link {
			out.add("Candidate", "Test explicit PPPoE profile selection",
				"A known WinRT profile matches the PPPoE interface. This records an association and the profile may be inactive.",
				"Check whether the matching profile is active in an app declaring wiFiControl.")
			return false
		}
		unresolved = unresolved || !validInterface(profile.Interface)
	}
	if unresolved || r.Probes[profileProbe] != diagnostic.OK {
		out.add("Unresolved", "PPPoE WinRT profile visibility is unclear",
			"At least one query or interface association is incomplete.",
			"Repeat profile enumeration on Windows and verify interface correlation in the test app.")
		return false
	}
	out.add("Unresolved", "No matching PPPoE WinRT profile was observed",
		"The completed shell queries returned no profile associated with the mapped PPPoE interface.",
		"Check profile visibility in the Windows test app before considering Wi-Fi Direct with ICS.")
	return true
}

func addSharingFinding(out *Comparison, r diagnostic.Report) {
	switch {
	case len(r.Sharing) > 0:
		out.add("Observed", "Classic ICS has enabled entries",
			"At least one enabled sharing entry was observed on the PPPoE snapshot.",
			"Verify ownership of existing sharing and preserve it during further testing.")
	case r.Probes[sharingProbe] != diagnostic.OK:
		out.add("Unresolved", "Classic ICS baseline is unreadable",
			"The incomplete classic ICS query leaves the shared state unknown.",
			"Verify current sharing and hotspot state directly on Windows.")
	default:
		out.add("Observed", "Classic ICS returned no enabled entries",
			"The current process saw an empty list of enabled entries. Hotspot and sharing availability still need direct verification.",
			"Get a fresh Windows baseline before any configuration experiment.")
	}
}
