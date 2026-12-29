package diagnostic

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"unicode/utf16"
	"unicode/utf8"
)

const MaxReportBytes = 256 << 10

var (
	ErrReportSize   = errors.New("The report exceeds 256 KiB.")
	ErrReportFormat = errors.New("Select a redacted JSON report created by PPPoE Hotspot.")
	aliasPattern    = regexp.MustCompile(`^if[1-9][0-9]{0,4}$`)
)

var probeNames = []string{
	"ras_pppoe", "ipv4_address_match", "wifi_inventory", "ipv4_default_routes",
	"ipv6_default_routes", "winrt_profiles", "winrt_preferred_profile", "classic_ics",
}

func Import(input io.Reader) (Report, error) {
	data, err := io.ReadAll(io.LimitReader(input, MaxReportBytes+1))
	if err != nil {
		return Report{}, ErrReportFormat
	}
	if len(data) > MaxReportBytes {
		return Report{}, ErrReportSize
	}
	data, valid := decodeReportText(data)
	if !valid || !checkJSON(data) || !checkReportShape(data) {
		return Report{}, ErrReportFormat
	}
	var result Report
	if json.Unmarshal(data, &result) != nil || !validateReport(result) {
		return Report{}, ErrReportFormat
	}
	result.PPPoEIPv4Default = RouteEvidence(result)
	return result, nil
}

// Windows PowerShell 5.1 redirects native stdout as UTF-16LE. Accept that
// format alongside UTF-8 while rejecting incomplete surrogate pairs.
func decodeReportText(data []byte) ([]byte, bool) {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if len(data) < 2 || (data[0] != 0xff || data[1] != 0xfe) {
		return data, utf8.Valid(data)
	}
	data = data[2:]
	if len(data)%2 != 0 {
		return nil, false
	}
	var decoded []byte
	for i := 0; i < len(data); i += 2 {
		word := rune(binary.LittleEndian.Uint16(data[i:]))
		if utf16.IsSurrogate(word) {
			if i+4 > len(data) {
				return nil, false
			}
			word = utf16.DecodeRune(word, rune(binary.LittleEndian.Uint16(data[i+2:])))
			if word == utf8.RuneError {
				return nil, false
			}
			i += 2
		}
		decoded = utf8.AppendRune(decoded, word)
	}
	return decoded, true
}

func checkJSON(data []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if !walkJSON(decoder, 0) {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}

func walkJSON(decoder *json.Decoder, depth int) bool {
	if depth > 8 {
		return false
	}
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	kind, container := token.(json.Delim)
	if !container {
		return true
	}
	names := make(map[string]bool)
	for decoder.More() {
		if kind == '{' {
			key, err := decoder.Token()
			name, stringKey := key.(string)
			if err != nil || !stringKey || names[name] {
				return false
			}
			names[name] = true
		}
		if !walkJSON(decoder, depth+1) {
			return false
		}
	}
	_, err = decoder.Token()
	return err == nil
}

func exactKeys(object map[string]json.RawMessage, required, optional []string) bool {
	for _, key := range required {
		if _, exists := object[key]; !exists {
			return false
		}
	}
	for _, key := range optional {
		delete(object, key)
	}
	return len(object) == len(required)
}

func checkReportShape(data []byte) bool {
	var object map[string]json.RawMessage
	if json.Unmarshal(data, &object) != nil || !exactKeys(object,
		[]string{"version", "simulated", "probes", "pppoe", "wifi", "default_routes", "winrt_profiles", "classic_ics", "pppoe_ipv4_default"},
		[]string{"windows_build", "ras_windows_error"}) || bytes.Equal(object["simulated"], []byte("null")) {
		return false
	}
	var probes map[string]json.RawMessage
	if json.Unmarshal(object["probes"], &probes) != nil || !exactKeys(probes, probeNames, nil) {
		return false
	}
	for _, spec := range []struct {
		key      string
		required []string
		optional []string
	}{
		{"pppoe", []string{"mapping"}, []string{"interface", "windows_error"}},
		{"wifi", []string{"interface", "physical"}, []string{"driver_version"}},
		{"default_routes", []string{"family", "interface", "cost"}, nil},
		{"winrt_profiles", []string{"preferred", "connectivity_code", "shell_tethering_capability_code"}, []string{"interface"}},
		{"classic_ics", []string{"role"}, []string{"interface"}},
	} {
		var rows []map[string]json.RawMessage
		if json.Unmarshal(object[spec.key], &rows) != nil || rows == nil || len(rows) > 4096 {
			return false
		}
		for _, row := range rows {
			if !exactKeys(row, spec.required, spec.optional) ||
				bytes.Equal(row["physical"], []byte("null")) || bytes.Equal(row["preferred"], []byte("null")) {
				return false
			}
		}
	}
	return true
}

func validateReport(r Report) bool {
	if r.Version != Version {
		return false
	}
	for _, status := range r.Probes {
		if status != OK && status != Partial && status != Unavailable && status != Timeout {
			return false
		}
	}
	switch r.PPPoEIPv4Default {
	case "unknown", "pppoe_lowest_cost", "pppoe_tied", "other_interface", "no_default_route":
	default:
		return false
	}
	for _, item := range r.PPPoE {
		switch item.Mapping {
		case "matched_ipv4":
			if !aliasPattern.MatchString(item.Interface) || item.Error != 0 || r.Probes["ipv4_address_match"] != OK {
				return false
			}
		case "unknown", "ambiguous", "unmatched":
			if item.Interface != "" {
				return false
			}
		default:
			return false
		}
	}
	for _, item := range r.WiFi {
		if !aliasPattern.MatchString(item.Interface) || DriverVersion(item.DriverVersion) != item.DriverVersion {
			return false
		}
	}
	for _, item := range r.DefaultRoutes {
		if !aliasPattern.MatchString(item.Interface) || (item.Family != 4 && item.Family != 6) ||
			(item.Cost != nil && *item.Cost > 2*((1<<32)-1)) {
			return false
		}
	}
	preferred := 0
	for _, item := range r.Profiles {
		if item.Interface != "" && !aliasPattern.MatchString(item.Interface) {
			return false
		}
		if item.Preferred {
			preferred++
		}
	}
	if preferred > 1 || (preferred == 1 && r.Probes["winrt_preferred_profile"] != OK) {
		return false
	}
	for _, item := range r.Sharing {
		if (item.Interface != "" && !aliasPattern.MatchString(item.Interface)) ||
			(item.Role != "public" && item.Role != "private" && item.Role != "unknown") {
			return false
		}
	}
	return true
}

func RouteEvidence(r Report) string {
	if r.Probes["ras_pppoe"] != OK || r.Probes["ipv4_default_routes"] != OK {
		return "unknown"
	}
	pppoe := make(map[string]bool)
	for _, connection := range r.PPPoE {
		if connection.Mapping != "matched_ipv4" || connection.Interface == "" || connection.Error != 0 {
			return "unknown"
		}
		pppoe[connection.Interface] = true
	}
	var best *uint64
	var lowest []string
	for _, item := range r.DefaultRoutes {
		if item.Family != 4 {
			continue
		}
		if item.Cost == nil || item.Interface == "" {
			return "unknown"
		}
		if best == nil || *item.Cost < *best {
			best = item.Cost
			lowest = lowest[:0]
		}
		if *item.Cost == *best && !slices.Contains(lowest, item.Interface) {
			lowest = append(lowest, item.Interface)
		}
	}
	if len(lowest) == 0 {
		return "no_default_route"
	}
	for _, name := range lowest {
		if pppoe[name] {
			if len(lowest) > 1 {
				return "pppoe_tied"
			}
			return "pppoe_lowest_cost"
		}
	}
	return "other_interface"
}
