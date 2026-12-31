package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/dboycht/pppoe-hotspot/internal/control"
)

const experimentDuration = 10 * time.Minute

func newExperimentController(adapter *experimentAdapter) *control.Controller {
	return control.New(adapter, control.Options{
		PlanTTL: 3 * time.Minute, ProbeTimeout: 50 * time.Second, ActionTimeout: 65 * time.Second,
	})
}

func experimentMain(args []string) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	return runExperiment(ctx, args, os.Stdin, os.Stdout, os.Stderr, experimentBackend)
}

func runExperiment(ctx context.Context, args []string, input io.Reader, output, stderr io.Writer, backend func() (*experimentAdapter, error)) int {
	flags := flag.NewFlagSet("pppoe-experiment", flag.ContinueOnError)
	flags.SetOutput(stderr)
	live := flags.Bool("live", false, "allow a user-confirmed experiment in an interactive Windows console")
	simulate := flags.Bool("simulate", false, "use an isolated simulator without Windows network calls")
	checkHost := flags.Bool("host-check", false, "query WinRT capability on the current preferred profile without starting")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil || flags.NArg() != 0 || (*checkHost && *live) {
		return 2
	}
	var adapter *experimentAdapter
	if *simulate {
		adapter = simulatedExperiment()
		fmt.Fprintln(output, "SIMULATION | no network changes")
	} else {
		if *live {
			file, ok := input.(*os.File)
			if !ok {
				fmt.Fprintln(stderr, "Live operation requires an interactive console.")
				return 2
			}
			info, err := file.Stat()
			if err != nil || info.Mode()&os.ModeCharDevice == 0 {
				fmt.Fprintln(stderr, "Live operation requires an interactive console.")
				return 2
			}
		}
		var err error
		adapter, err = backend()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	defer adapter.close()
	if *checkHost {
		if adapter.packaged {
			fmt.Fprintln(output, "Mode: MSIX in-process Windows PowerShell host")
		} else if !*simulate {
			fmt.Fprintln(output, "Mode: system Windows PowerShell")
		}
		probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		reply, err := adapter.request(probeCtx, helperRequest{Action: "host_check"})
		if err == nil && (!reply.OK || reply.Code != "ready" || reply.Capability == nil || *reply.Capability != 0) {
			err = reply.failure()
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintln(output, "WinRT capability 0 (Enabled) for the current preferred profile. Hotspot startup remains untested.")
		return 0
	}
	controller := newExperimentController(adapter)
	fmt.Fprintln(output, "Inspecting the WinRT session route for PPPoE-1.")
	plan, err := controller.Prepare(ctx, pppoeChoice)
	if err != nil {
		writeExperimentError(stderr, adapter, err)
		return 1
	}
	fmt.Fprintln(output, "PPPoE-1 | connected RAS PPPoE | uniquely mapped IPv4 interface")
	fmt.Fprintln(output, "Route choice | explicit WinRT profile on the existing PPPoE route; no route changes")
	fmt.Fprintln(output, "Preflight | hotspot Off, Wi-Fi present, classic ICS returned no enabled entries")
	fmt.Fprintln(output, "Risk | Windows may temporarily alter sharing and addressing. PPPoE client egress requires separate verification.")
	fmt.Fprintln(output, "Recovery | Stop checks ownership and waits for Off. If ownership is unclear, verify in Windows Mobile Hotspot settings.")
	if !*live && !*simulate {
		fmt.Fprintln(output, "Read-only inspection complete. Run with --live in a console to review and authorize a start.")
		return 0
	}

	lines := readExperimentLines(ctx, input)
	fmt.Fprintln(output, "Type y to select this upstream and authorize the session. Enter cancels.")
	var answer string
	select {
	case answer = <-lines:
	case <-ctx.Done():
		return 0
	}
	if !strings.EqualFold(strings.TrimSpace(answer), "y") {
		fmt.Fprintln(output, "Experiment canceled.")
		return 0
	}
	if err := controller.Start(ctx, control.Confirmation{PlanID: plan.ID, Candidate: pppoeChoice}); err != nil {
		writeExperimentError(stderr, adapter, err)
		if controller.Status().Phase != control.UnknownOutcome {
			return 1
		}
		if adapter.ssid != "" {
			fmt.Fprintln(stderr, "The requested experiment SSID was", adapter.ssid)
		}
	} else {
		fmt.Fprintln(output, "WinRT confirmed hotspot On. Client connectivity is awaiting verification.")
		fmt.Fprintf(output, "SSID: %s\nSession passphrase: %s\n", adapter.ssid, adapter.key)
		printJoinQRCode(output, adapter.ssid, adapter.key)
	}
	timer := time.NewTimer(experimentDuration)
	defer timer.Stop()
	for controller.Status().Phase != control.Idle {
		fmt.Fprintln(output, "Commands: status, stop, quit. Session cleanup is attempted after ten minutes.")
		select {
		case <-ctx.Done():
			return finishExperiment(controller, adapter, stderr)
		case <-timer.C:
			fmt.Fprintln(output, "Experiment timer expired.")
			return finishExperiment(controller, adapter, stderr)
		case line, open := <-lines:
			if !open {
				return finishExperiment(controller, adapter, stderr)
			}
			switch strings.TrimSpace(line) {
			case "status":
				writeExperimentError(stderr, adapter, controller.Reconcile(ctx))
				fmt.Fprintln(output, "Controller state:", controller.Status().Phase)
			case "stop":
				writeExperimentError(stderr, adapter, controller.Stop(ctx))
				fmt.Fprintln(output, "Controller state:", controller.Status().Phase)
			case "quit":
				return finishExperiment(controller, adapter, stderr)
			}
		}
	}
	return 0
}

func finishExperiment(controller *control.Controller, adapter *experimentAdapter, stderr io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if controller.Status().Phase == control.UnknownOutcome {
		writeExperimentError(stderr, adapter, controller.Reconcile(ctx))
	}
	if err := controller.Stop(ctx); err != nil {
		writeExperimentError(stderr, adapter, err)
		if adapter.ssid != "" {
			fmt.Fprintln(stderr, "Review Windows Mobile Hotspot and verify the experiment network by SSID:", adapter.ssid)
		}
		return 1
	}
	return 0
}

func writeExperimentError(writer io.Writer, adapter *experimentAdapter, err error) {
	if err == nil {
		return
	}
	fmt.Fprintln(writer, err)
	if adapter.detail != nil {
		fmt.Fprintln(writer, adapter.detail)
	}
}

func readExperimentLines(ctx context.Context, input io.Reader) <-chan string {
	lines := make(chan string)
	go func() {
		defer close(lines)
		reader := bufio.NewScanner(input)
		reader.Buffer(make([]byte, 128), 1024)
		for reader.Scan() {
			select {
			case lines <- reader.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	return lines
}

func simulatedExperiment() *experimentAdapter {
	off, on := 2, 1
	running := false
	return &experimentAdapter{
		discover: func(context.Context) (targetEvidence, error) { return targetEvidence{1, "simulated-route"}, nil },
		close:    func() {},
		request: func(_ context.Context, req helperRequest) (helperReply, error) {
			switch req.Action {
			case "host_check":
				enabled := 0
				return helperReply{OK: true, Code: "ready", Capability: &enabled}, nil
			case "inspect":
				return helperReply{OK: !running, Code: "ready", State: &off, Revision: "simulation"}, nil
			case "start":
				running = true
				return helperReply{OK: true, Code: "started", Started: true, Owned: true, Attempted: true, State: &on}, nil
			case "status":
				if running {
					return helperReply{OK: true, Code: "running", Owned: true, State: &on}, nil
				}
			case "stop":
				running = false
				return helperReply{OK: true, Code: "stopped", State: &off, Attempted: true}, nil
			}
			return helperReply{OK: true, Code: "absent", State: &off}, nil
		},
	}
}
