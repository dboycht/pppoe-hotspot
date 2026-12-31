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
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/dboycht/pppoe-hotspot/internal/control"
)

type desktopReply struct {
	Phase          control.Phase `json:"phase"`
	Error          string        `json:"error,omitempty"`
	SSID           string        `json:"ssid,omitempty"`
	Password       string        `json:"password,omitempty"`
	QR             []byte        `json:"qr,omitempty"`
	DiagnosticJSON string        `json:"diagnostic_json,omitempty"`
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
			switch command {
			case "prepare":
				notice = ""
				plan, err = controller.Prepare(ctx, pppoeChoice)
			case "start":
				if !administrator {
					err = errors.New("Administrator permission is required to start the hotspot.")
					break
				}
				err = controller.Start(ctx, control.Confirmation{PlanID: plan.ID, Candidate: pppoeChoice})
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
			reply := desktopReply{Phase: controller.Status().Phase, Error: notice + details.String()}
			switch reply.Phase {
			case control.Running:
				if qr == nil {
					qr, _ = qrcode.Encode(wifiPayload(adapter.ssid, adapter.key), qrcode.Medium, 240)
				}
				reply.SSID, reply.Password, reply.QR = adapter.ssid, adapter.key, qr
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
