package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"strings"
	"testing"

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
