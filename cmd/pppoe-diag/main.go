package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

// The desktop build selects wizard as the default without changing the CLI entry point.
var defaultMode = "cli"

func main() {
	args := os.Args[1:]
	if defaultMode == "desktop-worker" {
		os.Exit(desktopMain(args))
	}
	if defaultMode == "experiment" || defaultMode == "packaged-experiment" {
		os.Exit(experimentMain(args))
	}
	if len(args) > 0 && args[0] == "--experiment" {
		os.Exit(experimentMain(args[1:]))
	}

	if defaultMode == "wizard" {
		os.Exit(runWizard(args))
	}
	if len(args) > 0 && args[0] == "--wizard" {
		os.Exit(runWizard(args[1:]))
	}
	os.Exit(run(args, os.Stdout, os.Stderr, captureReport))
}

func captureReport() (diagnostic.Report, error) {
	in, err := collect()
	if err != nil {
		return diagnostic.Report{}, err
	}
	return buildReport(in, false), nil
}

func run(args []string, stdout, stderr io.Writer, collect func() (diagnostic.Report, error)) int {
	flags := flag.NewFlagSet("pppoe-diag", flag.ContinueOnError)
	flags.SetOutput(stderr)
	jsonOutput := flags.Bool("json", false, "write the redacted report as JSON")
	simulate := flags.Bool("simulate", false, "show a synthetic PPPoE scenario without system probes")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "Unexpected positional arguments. See --help.")
		return 2
	}
	var result diagnostic.Report
	if *simulate {
		result = diagnostic.Simulate()
	} else {
		var err error
		result, err = collect()
		if err != nil {
			if errors.Is(err, diagnostic.ErrWindowsRequired) {
				fmt.Fprintln(stderr, "Live diagnostics require Windows. Use --simulate for an offline demonstration.")
			} else {
				fmt.Fprintln(stderr, "Could not initialize the Windows diagnostic providers.")
			}
			return 1
		}
	}
	var err error
	if *jsonOutput {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		err = encoder.Encode(result)
	} else {
		err = diagnostic.WriteSummary(stdout, result)
	}
	if err != nil {
		fmt.Fprintln(stderr, "Could not write the diagnostic report.")
		return 1
	}
	return 0
}
