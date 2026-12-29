package main

import (
	"fmt"
	"io"
	"net/netip"
	"slices"
)

const version = "1.0.1"

type probeStatus string

const (
	ok          probeStatus = "ok"
	partial     probeStatus = "partial"
	unavailable probeStatus = "unavailable"
	timeout     probeStatus = "timeout"
)

type route struct {
	Index  uint32
	Family uint8
	Metric *uint64
}

type profile struct {
	Index        uint32
	Preferred    bool
	Connectivity *uint8
	Capability   *uint8
}

type sharing struct {
	Index uint32
	Role  uint8
}

type link struct {
	Address netip.Addr
	Error   uint32
}

type wireless struct {
	Index         uint32
	Physical      bool
	DriverVersion string
}

type inventory struct {
	Build          uint32
	WiFi           []wireless
	IPv4           probeStatus
	IPv6           probeStatus
	Wireless       probeStatus
	Routes         []route
	Profiles       []profile
	Sharing        []sharing
	RAS            []link
	RASCode        uint32
	RASStatus      probeStatus
	ProfileStatus  probeStatus
	PreferredState probeStatus
	SharingStatus  probeStatus
	Addresses      map[netip.Addr][]uint32
	AddressStatus  probeStatus
}

type defaultRoute struct {
	Family    uint8   `json:"family"`
	Interface string  `json:"interface"`
	Cost      *uint64 `json:"cost"`
}

type linkReport struct {
	Interface string `json:"interface,omitempty"`
	Mapping   string `json:"mapping"`
	Error     uint32 `json:"windows_error,omitempty"`
}

type profileReport struct {
	Interface    string `json:"interface,omitempty"`
	Preferred    bool   `json:"preferred"`
	Connectivity *uint8 `json:"connectivity_code"`
	Capability   *uint8 `json:"shell_tethering_capability_code"`
}

type sharingReport struct {
	Interface string `json:"interface,omitempty"`
	Role      string `json:"role"`
}

type wirelessReport struct {
	Interface     string `json:"interface"`
	Physical      bool   `json:"physical"`
	DriverVersion string `json:"driver_version,omitempty"`
}

type report struct {
	Version          string                 `json:"version"`
	Simulated        bool                   `json:"simulated"`
	WindowsBuild     uint32                 `json:"windows_build,omitempty"`
	Probes           map[string]probeStatus `json:"probes"`
	RASCode          uint32                 `json:"ras_windows_error,omitempty"`
	PPPoE            []linkReport           `json:"pppoe"`
	WiFi             []wirelessReport       `json:"wifi"`
	DefaultRoutes    []defaultRoute         `json:"default_routes"`
	Profiles         []profileReport        `json:"winrt_profiles"`
	Sharing          []sharingReport        `json:"classic_ics"`
	PPPoEIPv4Default string                 `json:"pppoe_ipv4_default"`
}

func matchInterface(address netip.Addr, in inventory) (uint32, string) {
	if !address.IsValid() || address.IsUnspecified() || in.AddressStatus != ok {
		return 0, "unknown"
	}
	matches := in.Addresses[address]
	if len(matches) == 1 && matches[0] != 0 {
		return matches[0], "matched_ipv4"
	}
	if len(matches) > 1 {
		return 0, "ambiguous"
	}
	return 0, "unmatched"
}

func validStatus(status probeStatus) probeStatus {
	switch status {
	case ok, partial, unavailable, timeout:
		return status
	default:
		return unavailable
	}
}

func driverVersion(value string) string {
	if len(value) == 0 || len(value) > 32 {
		return ""
	}
	parts := 1
	digits := 0
	for _, char := range value {
		switch {
		case char >= '0' && char <= '9':
			digits++
		case char == '.' && digits > 0:
			parts++
			digits = 0
		default:
			return ""
		}
	}
	if parts < 2 || parts > 4 || digits == 0 {
		return ""
	}
	return value
}

func buildReport(in inventory, simulated bool) report {
	out := report{
		Version: version, Simulated: simulated, WindowsBuild: in.Build, RASCode: in.RASCode,
		PPPoE: []linkReport{}, WiFi: []wirelessReport{}, DefaultRoutes: []defaultRoute{},
		Profiles: []profileReport{}, Sharing: []sharingReport{}, PPPoEIPv4Default: "unknown",
		Probes: map[string]probeStatus{
			"ras_pppoe": validStatus(in.RASStatus), "ipv4_address_match": validStatus(in.AddressStatus),
			"wifi_inventory": validStatus(in.Wireless), "ipv4_default_routes": validStatus(in.IPv4),
			"ipv6_default_routes": validStatus(in.IPv6), "winrt_profiles": validStatus(in.ProfileStatus),
			"winrt_preferred_profile": validStatus(in.PreferredState), "classic_ics": validStatus(in.SharingStatus),
		},
	}
	aliases := make(map[uint32]string)
	alias := func(index uint32) string {
		if index == 0 {
			return ""
		}
		if name := aliases[index]; name != "" {
			return name
		}
		name := fmt.Sprintf("if%d", len(aliases)+1)
		aliases[index] = name
		return name
	}
	pppoe := make(map[uint32]bool)
	allMapped := in.RASStatus == ok
	for _, item := range in.RAS {
		index, state := matchInterface(item.Address, in)
		if index != 0 {
			pppoe[index] = true
		} else {
			allMapped = false
		}
		out.PPPoE = append(out.PPPoE, linkReport{alias(index), state, item.Error})
	}
	for _, item := range in.WiFi {
		if item.Index != 0 {
			out.WiFi = append(out.WiFi, wirelessReport{alias(item.Index), item.Physical, driverVersion(item.DriverVersion)})
		}
	}
	for _, item := range in.Routes {
		if item.Index != 0 && (item.Family == 4 || item.Family == 6) {
			out.DefaultRoutes = append(out.DefaultRoutes, defaultRoute{item.Family, alias(item.Index), item.Metric})
		}
	}
	for _, item := range in.Profiles {
		out.Profiles = append(out.Profiles, profileReport{alias(item.Index), item.Preferred, item.Connectivity, item.Capability})
	}
	for _, item := range in.Sharing {
		role := "unknown"
		switch item.Role {
		case 0:
			role = "public"
		case 1:
			role = "private"
		}
		out.Sharing = append(out.Sharing, sharingReport{alias(item.Index), role})
	}
	if allMapped {
		out.PPPoEIPv4Default = ipv4Default(in.IPv4, in.Routes, pppoe)
	}
	return out
}

func ipv4Default(status probeStatus, routes []route, pppoe map[uint32]bool) string {
	if status != ok {
		return "unknown"
	}
	var best *uint64
	var indices []uint32
	for _, item := range routes {
		if item.Family != 4 {
			continue
		}
		if item.Metric == nil || item.Index == 0 {
			return "unknown"
		}
		if best == nil || *item.Metric < *best {
			best = item.Metric
			indices = indices[:0]
		}
		if *item.Metric == *best && !slices.Contains(indices, item.Index) {
			indices = append(indices, item.Index)
		}
	}
	if len(indices) == 0 {
		return "no_default_route"
	}
	for _, index := range indices {
		if pppoe[index] {
			if len(indices) > 1 {
				return "pppoe_tied"
			}
			return "pppoe_lowest_cost"
		}
	}
	return "other_interface"
}

func writeSummary(w io.Writer, r report) error {
	_, err := fmt.Fprintf(w,
		"PPPoE Hotspot diagnostic %s (simulated: %t)\n"+
			"Windows build: %d\nConnected PPPoE links: %d (%s)\n"+
			"Wi-Fi interfaces: %d (%s)\nIPv4 default-route evidence: %s\n"+
			"WinRT profiles: %d (%s); preferred profile query: %s\n"+
			"Enabled classic ICS entries: %d (%s)\n"+
			"Use --json for per-interface evidence. Default-route costs do not establish client egress.\n",
		r.Version, r.Simulated, r.WindowsBuild, len(r.PPPoE), r.Probes["ras_pppoe"],
		len(r.WiFi), r.Probes["wifi_inventory"], r.PPPoEIPv4Default, len(r.Profiles),
		r.Probes["winrt_profiles"], r.Probes["winrt_preferred_profile"], len(r.Sharing), r.Probes["classic_ics"])
	return err
}
