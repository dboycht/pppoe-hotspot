package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/dboycht/pppoe-hotspot/internal/control"
)

var hotspotPassword = regexp.MustCompile(`^[!-~][ -~]{6,61}[!-~]$`)

type startSettings struct {
	Band     string `json:"band"`
	Password string `json:"password"`
}

func parseStartSettings(payload string) (startSettings, error) {
	var s startSettings
	if err := json.Unmarshal([]byte(payload), &s); err != nil ||
		(s.Band != "auto" && s.Band != "2.4" && s.Band != "5") ||
		(s.Password != "" && !hotspotPassword.MatchString(s.Password)) {
		return startSettings{}, errors.New("Invalid hotspot band or password.")
	}
	return s, nil
}

type desktopReply struct {
	Upstream       control.Candidate `json:"upstream,omitempty"`
	Phase          control.Phase     `json:"phase"`
	Error          string            `json:"error,omitempty"`
	SSID           string            `json:"ssid,omitempty"`
	Password       string            `json:"password,omitempty"`
	QR             []byte            `json:"qr,omitempty"`
	DiagnosticJSON string            `json:"diagnostic_json,omitempty"`
	Clients        *[]desktopClient  `json:"clients,omitempty"`
	Speed          *trafficSpeed     `json:"speed,omitempty"`
}

type desktopClient struct {
	Name      string   `json:"name"`
	MAC       string   `json:"mac"`
	Addresses []string `json:"addresses"`
}

type trafficCounters struct {
	Sent     uint64 `json:"sent"`
	Received uint64 `json:"received"`
}

type trafficSpeed struct {
	Upload   float64 `json:"upload"`
	Download float64 `json:"download"`
}

type trafficSampler struct {
	previous *trafficCounters
	at       time.Time
}

func (s *trafficSampler) sample(counters *trafficCounters, at time.Time) *trafficSpeed {
	previous, elapsed := s.previous, at.Sub(s.at).Seconds()
	s.previous, s.at = counters, at
	if previous == nil || counters == nil || elapsed <= 0 ||
		counters.Sent < previous.Sent || counters.Received < previous.Received {
		return nil
	}
	return &trafficSpeed{
		Upload:   float64(counters.Sent-previous.Sent) * 8 / elapsed,
		Download: float64(counters.Received-previous.Received) * 8 / elapsed,
	}
}

func desktopMain(args []string) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if len(args) == 1 && args[0] == "--diagnose" {
		return writeDesktopDiagnostic(os.Stdout, captureReport)
	}
	if len(args) == 1 && args[0] == "--simulate" {
		return runDesktop(ctx, os.Stdin, os.Stdout, simulatedExperiment(), true)
	}
	if len(args) != 0 {
		return 2
	}
	adapter, err := experimentBackend()
	if err != nil {
		_ = json.NewEncoder(os.Stdout).Encode(desktopReply{Phase: control.Idle, Error: err.Error()})
		return 1
	}
	return runDesktop(ctx, os.Stdin, os.Stdout, adapter, desktopAdministrator())
}

// The GUI and worker share only inherited pipes. The worker retains the
// original controller and adapter for the lifetime of the hotspot session.
func runDesktop(ctx context.Context, input io.Reader, output io.Writer, adapter *experimentAdapter, administrator bool) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer adapter.close()
	controller := newExperimentController(adapter)
	defer func() {
		if controller.Status().Phase != control.Idle {
			finishExperiment(controller, adapter, io.Discard)
		}
	}()

	lines := readExperimentLines(ctx, input)
	writer := json.NewEncoder(output)
	if err := writer.Encode(desktopReply{Phase: control.Idle}); err != nil {
		return 1
	}
	var plan control.Plan
	var timer *time.Timer
	var deadline <-chan time.Time
	var qr []byte
	var notice string
	var traffic trafficSampler
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
			timer, deadline = nil, nil
		}
	}
	defer stopTimer()
	for {
		select {
		case <-ctx.Done():
			return 0
		case <-deadline:
			stopTimer()
			var details bytes.Buffer
			if finishExperiment(controller, adapter, &details) == 0 {
				notice = "Session expired and the hotspot was stopped."
			} else {
				notice = details.String()
			}
		case command, open := <-lines:
			if !open {
				return 0
			}
			command = strings.TrimPrefix(command, "\ufeff")
			var err error
			var details bytes.Buffer
			payload, configured := strings.CutPrefix(command, "start ")
			if configured {
				command = "start"
			}
			switch command {
			case "prepare", "prepare-wifi", "prepare-ethernet":
				candidate := pppoeChoice
				if command == "prepare-wifi" {
					candidate = wifiChoice
				} else if command == "prepare-ethernet" {
					candidate = ethernetChoice
				}
				notice = ""
				plan, err = controller.Prepare(ctx, candidate)
			case "start":
				if !administrator {
					err = errors.New("Administrator permission is required to start the hotspot.")
					break
				}
				var settings startSettings
				if configured {
					settings, err = parseStartSettings(payload)
					if err != nil {
						break
					}
				}
				adapter.band, adapter.password = settings.Band, settings.Password
				err = controller.Start(ctx, control.Confirmation{PlanID: plan.ID, Candidate: plan.Candidate})
				adapter.password = ""
				switch controller.Status().Phase {
				case control.Running, control.UnknownOutcome:
					if timer == nil {
						timer = time.NewTimer(experimentDuration)
						deadline = timer.C
					}
				}
			case "status":
				err = controller.Reconcile(ctx)
			case "stop":
				err = controller.Stop(ctx)
			case "quit":
				notice = ""
				finishExperiment(controller, adapter, &details)
			case "snapshot":
			default:
				err = fmt.Errorf("unrecognized desktop command")
			}
			writeExperimentError(&details, adapter, err)
			reply := desktopReply{Upstream: controller.Status().Candidate, Phase: controller.Status().Phase, Error: notice + details.String()}
			if reply.Phase != control.Running {
				traffic = trafficSampler{}
			}
			switch reply.Phase {
			case control.Running:
				if qr == nil {
					qr, _ = qrcode.Encode(wifiPayload(adapter.ssid, adapter.key), qrcode.Medium, 240)
				}
				reply.SSID, reply.Password, reply.QR = adapter.ssid, adapter.key, qr
				if command == "start" || command == "status" || command == "snapshot" {
					queryCtx, cancelQuery := context.WithTimeout(ctx, 3*time.Second)
					data, queryErr := adapter.request(queryCtx, helperRequest{Action: "telemetry"})
					cancelQuery()
					if queryErr != nil || !data.OK || !data.Owned || data.Code != "running" {
						data = helperReply{}
					}
					reply.Clients = data.Clients
					reply.Speed = traffic.sample(data.Traffic, time.Now())
				}
			case control.UnknownOutcome:
				reply.SSID = adapter.ssid
			case control.Idle:
				stopTimer()
				qr = nil
			}
			if err := writer.Encode(reply); err != nil {
				return 1
			}
			if command == "quit" && reply.Phase == control.Idle {
				return 0
			}
		}
	}
}
