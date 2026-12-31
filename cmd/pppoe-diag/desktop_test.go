package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/dboycht/pppoe-hotspot/internal/control"
	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

func TestDesktopDiagnosticEnvelope(t *testing.T) {
	var output bytes.Buffer
	capture := func() (diagnostic.Report, error) { return diagnostic.Simulate(), nil }
	if code := writeDesktopDiagnostic(&output, capture); code != 0 {
		t.Fatalf("diagnostics returned %d", code)
	}
	var reply struct {
		JSON string `json:"diagnostic_json"`
	}
	if err := json.Unmarshal(output.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	var report diagnostic.Report
	if err := json.Unmarshal([]byte(reply.JSON), &report); err != nil || !report.Simulated || len(report.Probes) == 0 {
		t.Fatalf("invalid diagnostic report: %v", err)
	}
	output.Reset()
	fail := func() (diagnostic.Report, error) { return diagnostic.Report{}, errors.New("unavailable") }
	if code := writeDesktopDiagnostic(&output, fail); code != 1 {
		t.Fatalf("failed diagnostics returned %d", code)
	}
	var failure desktopReply
	if err := json.Unmarshal(output.Bytes(), &failure); err != nil || failure.Error != "unavailable" {
		t.Fatalf("invalid failure response: %v", err)
	}
}

func desktopReplies(t *testing.T, commands string, admin bool) []desktopReply {
	t.Helper()
	var output bytes.Buffer
	if code := runDesktop(context.Background(), strings.NewReader(commands), &output, simulatedExperiment(), admin); code != 0 {
		t.Fatalf("desktop worker returned %d", code)
	}
	var replies []desktopReply
	decoder := json.NewDecoder(&output)
	for decoder.More() {
		var reply desktopReply
		if err := decoder.Decode(&reply); err != nil {
			t.Fatal(err)
		}
		replies = append(replies, reply)
	}
	return replies
}

func TestDesktopConfirmsStartAndClearsCredentialsAfterStop(t *testing.T) {
	replies := desktopReplies(t, "start\nprepare\nstart\nstatus\nstop\nprepare\nquit\n", true)
	expected := []control.Phase{
		control.Idle, control.Idle, control.Planned, control.Running, control.Running, control.Idle, control.Planned, control.Idle,
	}
	if len(replies) != len(expected) {
		t.Fatalf("received %d replies, want %d", len(replies), len(expected))
	}
	for i, phase := range expected {
		reply := replies[i]
		if reply.Phase != phase {
			t.Errorf("reply %d phase = %s, want %s", i, reply.Phase, phase)
		}
		if phase == control.Running {
			if reply.SSID == "" || reply.Password == "" {
				t.Errorf("reply %d is missing credentials", i)
			}
			if _, err := png.Decode(bytes.NewReader(reply.QR)); err != nil {
				t.Errorf("reply %d QR is invalid: %v", i, err)
			}
		} else if reply.SSID != "" || reply.Password != "" || len(reply.QR) != 0 {
			t.Errorf("reply %d unexpectedly contains hotspot credentials", i)
		}
	}
	if replies[1].Error == "" {
		t.Error("start without preparation should fail")
	}
}

func TestDesktopOrdinaryUserCannotStart(t *testing.T) {
	replies := desktopReplies(t, "\ufeffprepare\nstart\nquit\n", false)
	if len(replies) != 4 || replies[1].Phase != control.Planned ||
		replies[2].Phase != control.Planned || !strings.Contains(replies[2].Error, "Administrator") ||
		replies[2].Password != "" || replies[3].Phase != control.Idle {
		t.Fatal("desktop worker failed to retain read-only mode")
	}
}

func TestDesktopTelemetryTracksOwnedSession(t *testing.T) {
	adapter := simulatedExperiment()
	request := adapter.request
	samples := 0
	adapter.request = func(ctx context.Context, req helperRequest) (helperReply, error) {
		if req.Action != "telemetry" {
			return request(ctx, req)
		}
		samples++
		data := helperReply{OK: true, Owned: true, Code: "running",
			Traffic: &trafficCounters{Sent: uint64(samples * 100), Received: uint64(samples * 200)}}
		switch samples {
		case 1:
			data.Clients = &[]desktopClient{}
		case 2:
			data.Clients = &[]desktopClient{{Name: "test.local", Addresses: []string{"192.0.2.1"}}}
		}
		return data, nil
	}
	var output bytes.Buffer
	if code := runDesktop(context.Background(), strings.NewReader("prepare\nstart\nsnapshot\nsnapshot\nstop\nquit\n"),
		&output, adapter, true); code != 0 {
		t.Fatalf("desktop worker returned %d", code)
	}
	decoder := json.NewDecoder(&output)
	replies := make([]desktopReply, 7)
	for i := range replies {
		if err := decoder.Decode(&replies[i]); err != nil {
			t.Fatal(err)
		}
	}
	first, second, third, stopped := replies[2], replies[3], replies[4], replies[5]
	if samples != 3 || first.Clients == nil || len(*first.Clients) != 0 || first.Speed != nil ||
		second.Clients == nil || len(*second.Clients) != 1 || (*second.Clients)[0].Name != "test.local" ||
		second.Speed == nil || third.Clients != nil || third.Speed == nil ||
		stopped.Phase != control.Idle || stopped.Clients != nil || stopped.Speed != nil {
		t.Fatal("telemetry failed to track available data and clear it on stop")
	}
}

func TestTrafficSamplerHandlesMissingAndResetCounters(t *testing.T) {
	var sampler trafficSampler
	at := time.Unix(0, 0)
	initial := &trafficCounters{Sent: 100, Received: 200}
	if sampler.sample(initial, at) != nil {
		t.Fatal("initial sample must establish a baseline")
	}
	speed := sampler.sample(&trafficCounters{Sent: 1100, Received: 3200}, at.Add(2*time.Second))
	if speed == nil || speed.Upload != 4000 || speed.Download != 12000 {
		t.Fatalf("incorrect sample: %+v", speed)
	}
	if sampler.sample(initial, at.Add(3*time.Second)) != nil ||
		sampler.sample(nil, at.Add(4*time.Second)) != nil ||
		sampler.sample(initial, at.Add(5*time.Second)) != nil {
		t.Fatal("missing or reset counters must invalidate the rate")
	}
	speed = sampler.sample(initial, at.Add(6*time.Second))
	if speed == nil || speed.Upload != 0 || speed.Download != 0 {
		t.Fatalf("unchanged counters should represent zero traffic: %+v", speed)
	}
}
func TestWifiUpstreamRequiresMatchingDefaultRoute(t *testing.T) {
	in := eligibleInventory()
	in.RAS = nil
	if _, err := selectUpstream(in, wifiChoice); err == nil {
		t.Fatal("accepted a default route on another interface")
	}
	in.Routes[0].Index = in.WiFi[0].Index
	target, err := selectUpstream(in, wifiChoice)
	if err != nil || target.index != in.WiFi[0].Index {
		t.Fatal("Wi-Fi upstream without RAS was rejected", err)
	}
	if _, err := selectUpstream(in, pppoeChoice); err == nil {
		t.Fatal("Wi-Fi baseline accepted for PPPoE")
	}
}

func TestDesktopWifiSettingsReachHelper(t *testing.T) {
	adapter := simulatedExperiment()
	original := adapter.request
	starts := 0
	adapter.request = func(ctx context.Context, req helperRequest) (helperReply, error) {
		if req.Action == "start" {
			starts++
			if req.Band != "5" || req.Key != "test;key" || req.Upstream != wifiChoice {
				t.Fatal("settings lost in start request")
			}
		}
		return original(ctx, req)
	}
	commands := `prepare-wifi
start {"band":"5","password":"short"}
start {"band":"invalid","password":""}
start {"band":"5","password":"test;key"}
stop
quit
`
	var output bytes.Buffer
	if runDesktop(context.Background(), strings.NewReader(commands), &output, adapter, true) != 0 || starts != 1 {
		t.Fatal("invalid Wi-Fi session sequence")
	}
}
func TestEthernetSelectsUniqueBestRouteForHelperVerification(t *testing.T) {
	in := eligibleInventory()
	in.RAS = nil
	target, err := selectUpstream(in, ethernetChoice)
	if err != nil || target.index != in.Routes[0].Index {
		t.Fatal("missing upstream", err)
	}
	in.Routes = append(in.Routes, route{5678, 4, in.Routes[0].Metric})
	if _, err := selectUpstream(in, ethernetChoice); err == nil {
		t.Fatal("accepted tied routes")
	}
	replies := desktopReplies(t, "prepare-ethernet\nstart\nquit\n", true)
	if len(replies) != 4 || replies[2].Phase != control.Running || replies[2].Upstream != ethernetChoice {
		t.Fatal("ethernet choice lost in desktop session")
	}
}
