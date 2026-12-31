package diagnostic

import (
	"fmt"
	"io"
)

const Version = "1.0.2"

type ProbeStatus string

const (
	OK          ProbeStatus = "ok"
	Partial     ProbeStatus = "partial"
	Unavailable ProbeStatus = "unavailable"
	Timeout     ProbeStatus = "timeout"
)

type DefaultRoute struct {
	Family    uint8   `json:"family"`
	Interface string  `json:"interface"`
	Cost      *uint64 `json:"cost"`
}

type LinkReport struct {
	Interface string `json:"interface,omitempty"`
	Mapping   string `json:"mapping"`
	Error     uint32 `json:"windows_error,omitempty"`
}

type ProfileReport struct {
	Interface    string `json:"interface,omitempty"`
	Preferred    bool   `json:"preferred"`
	Connectivity *uint8 `json:"connectivity_code"`
	Capability   *uint8 `json:"shell_tethering_capability_code"`
}

type SharingReport struct {
	Interface string `json:"interface,omitempty"`
	Role      string `json:"role"`
}

type WirelessReport struct {
	Interface     string `json:"interface"`
	Physical      bool   `json:"physical"`
	DriverVersion string `json:"driver_version,omitempty"`
}

type Report struct {
	Version          string                 `json:"version"`
	Simulated        bool                   `json:"simulated"`
	WindowsBuild     uint32                 `json:"windows_build,omitempty"`
	Probes           map[string]ProbeStatus `json:"probes"`
	RASCode          uint32                 `json:"ras_windows_error,omitempty"`
	PPPoE            []LinkReport           `json:"pppoe"`
	WiFi             []WirelessReport       `json:"wifi"`
	DefaultRoutes    []DefaultRoute         `json:"default_routes"`
	Profiles         []ProfileReport        `json:"winrt_profiles"`
	Sharing          []SharingReport        `json:"classic_ics"`
	PPPoEIPv4Default string                 `json:"pppoe_ipv4_default"`
}

func DriverVersion(value string) string {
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

func WriteSummary(w io.Writer, r Report) error {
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
