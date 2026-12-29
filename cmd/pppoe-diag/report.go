package main

import (
	"fmt"
	"net/netip"

	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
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
	IPv4           diagnostic.ProbeStatus
	IPv6           diagnostic.ProbeStatus
	Wireless       diagnostic.ProbeStatus
	Routes         []route
	Profiles       []profile
	Sharing        []sharing
	RAS            []link
	RASCode        uint32
	RASStatus      diagnostic.ProbeStatus
	ProfileStatus  diagnostic.ProbeStatus
	PreferredState diagnostic.ProbeStatus
	SharingStatus  diagnostic.ProbeStatus
	Addresses      map[netip.Addr][]uint32
	AddressStatus  diagnostic.ProbeStatus
}

func matchInterface(address netip.Addr, in inventory) (uint32, string) {
	if !address.IsValid() || address.IsUnspecified() || in.AddressStatus != diagnostic.OK {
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

func validStatus(status diagnostic.ProbeStatus) diagnostic.ProbeStatus {
	switch status {
	case diagnostic.OK, diagnostic.Partial, diagnostic.Unavailable, diagnostic.Timeout:
		return status
	default:
		return diagnostic.Unavailable
	}
}

func buildReport(in inventory, simulated bool) diagnostic.Report {
	out := diagnostic.NewReport(simulated)
	out.WindowsBuild, out.RASCode = in.Build, in.RASCode
	out.Probes["ras_pppoe"] = validStatus(in.RASStatus)
	out.Probes["ipv4_address_match"] = validStatus(in.AddressStatus)
	out.Probes["wifi_inventory"] = validStatus(in.Wireless)
	out.Probes["ipv4_default_routes"] = validStatus(in.IPv4)
	out.Probes["ipv6_default_routes"] = validStatus(in.IPv6)
	out.Probes["winrt_profiles"] = validStatus(in.ProfileStatus)
	out.Probes["winrt_preferred_profile"] = validStatus(in.PreferredState)
	out.Probes["classic_ics"] = validStatus(in.SharingStatus)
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
	for _, item := range in.RAS {
		index, state := matchInterface(item.Address, in)
		out.PPPoE = append(out.PPPoE, diagnostic.LinkReport{Interface: alias(index), Mapping: state, Error: item.Error})
	}
	for _, item := range in.WiFi {
		if item.Index != 0 {
			out.WiFi = append(out.WiFi, diagnostic.WirelessReport{Interface: alias(item.Index), Physical: item.Physical, DriverVersion: diagnostic.DriverVersion(item.DriverVersion)})
		}
	}
	for _, item := range in.Routes {
		if item.Index != 0 && (item.Family == 4 || item.Family == 6) {
			out.DefaultRoutes = append(out.DefaultRoutes, diagnostic.DefaultRoute{Family: item.Family, Interface: alias(item.Index), Cost: item.Metric})
		}
	}
	for _, item := range in.Profiles {
		out.Profiles = append(out.Profiles, diagnostic.ProfileReport{Interface: alias(item.Index), Preferred: item.Preferred, Connectivity: item.Connectivity, Capability: item.Capability})
	}
	for _, item := range in.Sharing {
		role := "unknown"
		switch item.Role {
		case 0:
			role = "public"
		case 1:
			role = "private"
		}
		out.Sharing = append(out.Sharing, diagnostic.SharingReport{Interface: alias(item.Index), Role: role})
	}
	out.PPPoEIPv4Default = diagnostic.RouteEvidence(out)
	return out
}
