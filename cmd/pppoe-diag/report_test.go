package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func TestIPv4DefaultEvidence(t *testing.T) {
	low, high := uint64(10), uint64(20)
	for _, tc := range []struct {
		name   string
		routes []route
		status probeStatus
		want   string
	}{
		{"pppoe", []route{{11, 4, &low}, {22, 4, &high}}, ok, "pppoe_lowest_cost"},
		{"other interface", []route{{11, 4, &high}, {22, 4, &low}}, ok, "other_interface"},
		{"tied", []route{{11, 4, &low}, {22, 4, &low}}, ok, "pppoe_tied"},
		{"duplicate routes on one interface", []route{{11, 4, &low}, {11, 4, &low}}, ok, "pppoe_lowest_cost"},
		{"ipv6 does not participate", []route{{11, 4, &high}, {22, 6, &low}}, ok, "pppoe_lowest_cost"},
		{"ipv6 only", []route{{22, 6, &low}}, ok, "no_default_route"},
		{"missing metric", []route{{11, 4, &low}, {22, 4, nil}}, ok, "unknown"},
		{"query failed", []route{{11, 4, &low}}, unavailable, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ipv4Default(tc.status, tc.routes, map[uint32]bool{11: true}); got != tc.want {
				t.Fatalf("ipv4Default = %q; want %q", got, tc.want)
			}
		})
	}
}

func TestPPPoEMappingDoesNotGuessFromDefault(t *testing.T) {
	ip := netip.MustParseAddr("192.0.2.43")
	for _, tc := range []struct {
		name      string
		addresses []uint32
		status    probeStatus
		want      string
	}{
		{"missing", nil, ok, "unmatched"},
		{"ambiguous", []uint32{1234, 5678}, ok, "ambiguous"},
		{"incomplete address provider", []uint32{1234}, partial, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := simulatedInventory()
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
	in := simulatedInventory()
	in.WiFi[0].DriverVersion = "SENSITIVE_DRIVER_DETAILS"
	in.Sharing = []sharing{{1234, 0}, {5678, 1}, {0, 9}}
	in.SharingStatus = partial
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
			t.Fatalf("report exposed %q", sensitive)
		}
	}
}

func TestCLISimulationAndProbeFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer
	failed := func() (inventory, error) { return inventory{}, errors.New("SECRET_FROM_PROVIDER") }
	if code := run([]string{"--simulate", "--json"}, &stdout, &stderr, failed); code != 0 {
		t.Fatalf("simulate exit %d: %s", code, &stderr)
	}
	var got report
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Simulated || got.PPPoEIPv4Default != "pppoe_lowest_cost" || got.Sharing == nil {
		t.Fatalf("unexpected simulation: %+v", got)
	}
	stdout.Reset()
	if code := run(nil, &stdout, &stderr, failed); code != 1 || stdout.Len() != 0 ||
		strings.Contains(stderr.String(), "SECRET_FROM_PROVIDER") {
		t.Fatalf("failed provider exit=%d stdout=%q stderr=%q", code, &stdout, &stderr)
	}
}
