package diagnostic

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestImportAcceptsExistingReportEncodings(t *testing.T) {
	data, err := json.Marshal(Simulate())
	if err != nil {
		t.Fatal(err)
	}
	wide := []byte{0xff, 0xfe}
	for _, word := range utf16.Encode([]rune(string(data))) {
		wide = binary.LittleEndian.AppendUint16(wide, word)
	}
	for name, encoding := range map[string][]byte{"utf8": data, "utf8 BOM": append([]byte{0xef, 0xbb, 0xbf}, data...), "utf16LE": wide} {
		t.Run(name, func(t *testing.T) {
			r, err := Import(bytes.NewReader(encoding))
			if err != nil || !r.Simulated || r.PPPoEIPv4Default != "pppoe_lowest_cost" {
				t.Fatalf("unexpected import: %+v, %v", r, err)
			}
		})
	}
}

func TestImportRejectsUnsafeOrIncompleteReports(t *testing.T) {
	data, err := json.Marshal(Simulate())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for name, bad := range map[string]string{
		"duplicate":          strings.Replace(text, `"simulated":true`, `"simulated":false,"simulated":true`, 1),
		"missing provenance": strings.Replace(text, `"simulated":true,`, "", 1),
		"unknown field":      strings.Replace(text, `"simulated":true`, `"simulated":true,"host":"PRIVATE"`, 1),
		"unknown probe":      strings.Replace(text, `"ras_pppoe"`, `"PRIVATE"`, 1),
		"unknown nested":     strings.Replace(text, `"physical":true`, `"physical":true,"host":"PRIVATE"`, 1),
		"unsafe alias":       strings.Replace(text, `"if1"`, `"PRIVATE"`, 1),
		"null array":         strings.Replace(text, `"classic_ics":[]`, `"classic_ics":null`, 1),
		"second object":      text + "{}",
		"malformed UTF-16":   string([]byte{0xff, 0xfe, 0x00, 0xd8}),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Import(strings.NewReader(bad))
			if !errors.Is(err, ErrReportFormat) || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatalf("expected a generic rejection, got %v", err)
			}
		})
	}
	if _, err := Import(strings.NewReader(strings.Repeat(" ", MaxReportBytes+1))); !errors.Is(err, ErrReportSize) {
		t.Fatalf("large import: %v", err)
	}
}

func TestImportRecomputesRouteEvidence(t *testing.T) {
	r := Simulate()
	r.PPPoEIPv4Default = "other_interface"
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Import(bytes.NewReader(data))
	if err != nil || got.PPPoEIPv4Default != "pppoe_lowest_cost" {
		t.Fatalf("unexpected import: %+v, %v", got, err)
	}
}

func TestRouteEvidenceCandidates(t *testing.T) {
	low, high := uint64(10), uint64(20)
	for _, tc := range []struct {
		name   string
		routes []DefaultRoute
		status ProbeStatus
		want   string
	}{
		{"pppoe", []DefaultRoute{{4, "if1", &low}, {4, "if2", &high}}, OK, "pppoe_lowest_cost"},
		{"other interface", []DefaultRoute{{4, "if1", &high}, {4, "if2", &low}}, OK, "other_interface"},
		{"tied", []DefaultRoute{{4, "if1", &low}, {4, "if2", &low}}, OK, "pppoe_tied"},
		{"duplicate routes on one interface", []DefaultRoute{{4, "if1", &low}, {4, "if1", &low}}, OK, "pppoe_lowest_cost"},
		{"ipv6 does not participate", []DefaultRoute{{4, "if1", &high}, {6, "if2", &low}}, OK, "pppoe_lowest_cost"},
		{"ipv6 only", []DefaultRoute{{6, "if2", &low}}, OK, "no_default_route"},
		{"missing metric", []DefaultRoute{{4, "if1", &low}, {4, "if2", nil}}, OK, "unknown"},
		{"query failed", []DefaultRoute{{4, "if1", &low}}, Unavailable, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Simulate()
			r.DefaultRoutes = tc.routes
			r.Probes["ipv4_default_routes"] = tc.status
			if got := RouteEvidence(r); got != tc.want {
				t.Fatalf("RouteEvidence = %q; want %q", got, tc.want)
			}
		})
	}
}
