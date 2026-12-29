package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
)

var errWindowsRequired = errors.New("live diagnostics require Windows")

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, collect))
}

func run(args []string, stdout, stderr io.Writer, collect func() (inventory, error)) int {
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
	var in inventory
	if *simulate {
		in = simulatedInventory()
	} else {
		var err error
		in, err = collect()
		if err != nil {
			if errors.Is(err, errWindowsRequired) {
				fmt.Fprintln(stderr, "Live diagnostics require Windows. Use --simulate for an offline demonstration.")
			} else {
				fmt.Fprintln(stderr, "Could not initialize the Windows diagnostic providers.")
			}
			return 1
		}
	}
	result := buildReport(in, *simulate)
	var err error
	if *jsonOutput {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		err = encoder.Encode(result)
	} else {
		err = writeSummary(stdout, result)
	}
	if err != nil {
		fmt.Fprintln(stderr, "Could not write the diagnostic report.")
		return 1
	}
	return 0
}

func simulatedInventory() inventory {
	address := netip.MustParseAddr("192.0.2.53")
	low, high := uint64(25), uint64(75)
	internet, manifestRestricted := uint8(3), uint8(7)
	return inventory{
		Build: 26200, RASStatus: ok, AddressStatus: ok, Wireless: ok, IPv4: ok, IPv6: ok,
		ProfileStatus: ok, PreferredState: ok, SharingStatus: ok,
		RAS: []link{{Address: address}}, Addresses: map[netip.Addr][]uint32{address: {1234}},
		WiFi:     []wireless{{Index: 5678, Physical: true, DriverVersion: "1.2.3.4"}},
		Routes:   []route{{1234, 4, &low}, {5678, 6, &high}},
		Profiles: []profile{{1234, true, &internet, &manifestRestricted}},
	}
}
