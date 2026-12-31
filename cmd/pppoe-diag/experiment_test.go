package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/dboycht/pppoe-hotspot/internal/control"
)

func eligibleInventory() inventory {
	in := testInventory()
	in.Routes = in.Routes[:1]
	return in
}

func TestSelectTargetRejectsAlternateRoutesAndSharing(t *testing.T) {
	in := eligibleInventory()
	if target, err := selectTarget(in); err != nil || target.index != 1234 {
		t.Fatalf("baseline %+v: %v", target, err)
	}
	for _, fixture := range []struct {
		name   string
		change func(*inventory)
	}{
		{"lower-cost other IPv4", func(in *inventory) {
			cost := uint64(12)
			in.Routes = append(in.Routes, route{5678, 4, &cost})
		}},
		{"tied other IPv4", func(in *inventory) {
			cost := uint64(25)
			in.Routes = append(in.Routes, route{5678, 4, &cost})
		}},
		{"unknown route cost", func(in *inventory) { in.Routes = append(in.Routes, route{5678, 4, nil}) }},
		{"active ICS", func(in *inventory) { in.Sharing = []sharing{{1234, 0}} }},
		{"multiple PPPoE", func(in *inventory) { in.RAS = append(in.RAS, in.RAS[0]) }},
		{"ambiguous match", func(in *inventory) { in.Addresses[in.RAS[0].Address] = []uint32{1234, 5678} }},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			in := eligibleInventory()
			fixture.change(&in)
			if _, err := selectTarget(in); err == nil {
				t.Fatal("unsafe baseline accepted")
			}
		})
	}
}

func TestSelectTargetAllowsHigherCostOtherDefaultRoutes(t *testing.T) {
	in := eligibleInventory()
	highIPv4, highIPv6 := uint64(13482), uint64(281)
	in.Routes = append(in.Routes, route{5678, 4, &highIPv4}, route{5678, 6, &highIPv6})
	target, err := selectTarget(in)
	if err != nil || target.index != 1234 {
		t.Fatalf("baseline %+v: %v", target, err)
	}
}

func TestExperimentEntrypointConfirmationAndStop(t *testing.T) {
	noWindows := func() (*experimentAdapter, error) {
		t.Fatal("simulation called the Windows backend")
		return nil, nil
	}
	for _, tc := range []struct{ input, want string }{
		{"NO\n", "Experiment canceled."},
		{"START PPPoE-1\nstatus\nstop\n", "Controller state: idle"},
	} {
		var output, stderr bytes.Buffer
		code := runExperiment(context.Background(), []string{"--simulate"}, strings.NewReader(tc.input), &output, &stderr, noWindows)
		if code != 0 || !strings.Contains(output.String(), tc.want) || stderr.Len() != 0 {
			t.Fatalf("code=%d, output=%q, stderr=%q", code, &output, &stderr)
		}
	}
}

func TestExperimentPreservesRealCapabilityError(t *testing.T) {
	capability := 7
	backend := simulatedExperiment()
	backend.request = func(context.Context, helperRequest) (helperReply, error) {
		return helperReply{Code: "capability_disabled", Capability: &capability}, nil
	}
	var out, stderr bytes.Buffer
	code := runExperiment(context.Background(), nil, strings.NewReader("START PPPoE-1\n"), &out, &stderr,
		func() (*experimentAdapter, error) { return backend, nil })
	if code != 1 || !strings.Contains(stderr.String(), "capability 7") || strings.Contains(out.String(), "authorize") {
		t.Fatalf("code=%d, out=%q, stderr=%q", code, &out, &stderr)
	}
}

func TestExperimentDoesNotBlindlyStopUnconfirmedOwnership(t *testing.T) {
	adapter := simulatedExperiment()
	ctx := context.Background()
	base, err := adapter.Preflight(ctx, pppoeChoice)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Start(ctx, pppoeChoice, "trial", base.Revision); err != nil {
		t.Fatal(err)
	}
	adapter.request = func(_ context.Context, request helperRequest) (helperReply, error) {
		if request.Action != "status" {
			t.Fatalf("unexpected mutation: %s", request.Action)
		}
		return helperReply{Code: "owner_unconfirmed", Owned: true}, nil
	}
	observation, err := adapter.Inspect(ctx, "trial")
	if err == nil || observation.Presence != control.Unknown {
		t.Fatalf("observation %+v, %v", observation, err)
	}
}
