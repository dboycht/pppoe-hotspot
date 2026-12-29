package diagnostic

import "errors"

var ErrWindowsRequired = errors.New("live diagnostics require Windows")

func NewReport(simulated bool) Report {
	return Report{
		Version: Version, Simulated: simulated, Probes: make(map[string]ProbeStatus),
		PPPoE: []LinkReport{}, WiFi: []WirelessReport{}, DefaultRoutes: []DefaultRoute{},
		Profiles: []ProfileReport{}, Sharing: []SharingReport{}, PPPoEIPv4Default: "unknown",
	}
}

func Simulate() Report {
	r := demoBase("if2")
	low, high := uint64(25), uint64(75)
	internet, manifestRestricted := uint8(3), uint8(7)
	r.PPPoE = []LinkReport{{Interface: "if1", Mapping: "matched_ipv4"}}
	r.DefaultRoutes = []DefaultRoute{{Family: 4, Interface: "if1", Cost: &low}, {Family: 6, Interface: "if2", Cost: &high}}
	r.Profiles = []ProfileReport{{Interface: "if1", Preferred: true, Connectivity: &internet, Capability: &manifestRestricted}}
	r.PPPoEIPv4Default = RouteEvidence(r)
	return r
}

func DemoReport(scenario string) Report {
	if scenario == "pppoe" {
		r := Simulate()
		r.DefaultRoutes = r.DefaultRoutes[:1]
		r.Profiles = []ProfileReport{}
		return r
	}
	r := demoBase("if1")
	if scenario == "wifi" {
		cost, internet := uint64(25), uint8(3)
		r.DefaultRoutes = []DefaultRoute{{Family: 4, Interface: "if1", Cost: &cost}}
		r.Profiles = []ProfileReport{{Interface: "if1", Preferred: true, Connectivity: &internet}}
	}
	r.PPPoEIPv4Default = RouteEvidence(r)
	return r
}

func demoBase(wifi string) Report {
	r := NewReport(true)
	r.WindowsBuild = 26200
	r.WiFi = []WirelessReport{{Interface: wifi, Physical: true, DriverVersion: "1.2.3.4"}}
	for _, key := range probeNames {
		r.Probes[key] = OK
	}
	return r
}
