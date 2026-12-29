package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

func TestCLISimulationAndProbeFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer
	failed := func() (diagnostic.Report, error) { return diagnostic.Report{}, errors.New("SECRET_FROM_PROVIDER") }
	if code := run([]string{"--simulate", "--json"}, &stdout, &stderr, failed); code != 0 {
		t.Fatalf("simulate exit %d: %s", code, &stderr)
	}
	var got diagnostic.Report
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
