package main

import (
	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"

	"bytes"
	"encoding/json"
	"net/netip"
	"testing"
)

func TestPPPoEMappingDoesNotGuessFromDefault(t *testing.T) {
	ip := netip.MustParseAddr("192.0.2.43")
	for _, tc := range []struct {
		name      string
		addresses []uint32
		status    diagnostic.ProbeStatus
		want      string
	}{
		{"missing", nil, diagnostic.OK, "unmatched"},
		{"ambiguous", []uint32{1234, 5678}, diagnostic.OK, "ambiguous"},
		{"incomplete address provider", []uint32{1234}, diagnostic.Partial, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := testInventory()
			in.RAS[0].Address = ip
			in.Addresses = map[netip.Addr][]uint32{ip: tc.addresses}
			in.AddressStatus = tc.status
			got := buildReport(in, false)
			if got.PPPoE[0].Mapping != tc.want || got.PPPoE[0].Interface != "" || got.PPPoEIPv4Default != "unknown" {
				t.Fatalf("unexpected mapping: %+v, route = %s", got.PPPoE[0], got.PPPoEIPv4Default)
			}
		})
	}
}

func TestReportRedactionAndCorrelation(t *testing.T) {
	in := testInventory()
	in.WiFi[0].DriverVersion = "SENSITIVE_DRIVER_DETAILS"
	in.Sharing = []sharing{{1234, 0}, {5678, 1}, {0, 9}}
	in.SharingStatus = diagnostic.Partial
	in.PreferredState = "SENSITIVE_ERROR"
	got := buildReport(in, false)

	if got.PPPoE[0].Interface != got.DefaultRoutes[0].Interface ||
		got.PPPoE[0].Interface != got.Profiles[0].Interface ||
		got.PPPoE[0].Interface != got.Sharing[0].Interface ||
		got.WiFi[0].Interface != got.Sharing[1].Interface {
		t.Fatal("interfaces did not correlate across providers")
	}
	if got.Sharing[2].Role != "unknown" || got.Sharing[2].Interface != "" {
		t.Fatal("unmapped sharing row acquired a role or an interface")
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, sensitive := range []string{"192.0.2.53", "1234", "5678", "SENSITIVE"} {
		if bytes.Contains(encoded, []byte(sensitive)) {
			t.Fatalf("Report exposed %q", sensitive)
		}
	}
}

func testInventory() inventory {
	address := netip.MustParseAddr("192.0.2.53")
	low, high := uint64(25), uint64(75)
	internet, manifestRestricted := uint8(3), uint8(7)
	return inventory{
		Build: 26200, RASStatus: diagnostic.OK, AddressStatus: diagnostic.OK, Wireless: diagnostic.OK,
		IPv4: diagnostic.OK, IPv6: diagnostic.OK, ProfileStatus: diagnostic.OK,
		PreferredState: diagnostic.OK, SharingStatus: diagnostic.OK,
		RAS: []link{{Address: address}}, Addresses: map[netip.Addr][]uint32{address: {1234}},
		WiFi:     []wireless{{Index: 5678, Physical: true, DriverVersion: "1.2.3.4"}},
		Routes:   []route{{1234, 4, &low}, {5678, 6, &high}},
		Profiles: []profile{{1234, true, &internet, &manifestRestricted}},
	}
}
