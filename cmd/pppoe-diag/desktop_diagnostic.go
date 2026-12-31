package main

import (
	"encoding/json"
	"io"

	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

// A separate, read-only process keeps diagnostics independent of session cleanup.
func writeDesktopDiagnostic(output io.Writer, capture func() (diagnostic.Report, error)) int {
	report, err := capture()
	if err == nil {
		var data []byte
		data, err = json.MarshalIndent(report, "", "  ")
		if err == nil {
			if json.NewEncoder(output).Encode(desktopReply{Phase: "idle", DiagnosticJSON: string(data)}) == nil {
				return 0
			}
			return 1
		}
	}
	_ = json.NewEncoder(output).Encode(desktopReply{Phase: "idle", Error: err.Error()})
	return 1
}
