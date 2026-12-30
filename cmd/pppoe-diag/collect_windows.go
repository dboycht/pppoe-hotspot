package main

import (
	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"

	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

//go:embed network.ps1
var networkScript string

//go:embed profiles.ps1
var profilesScript string

//go:embed sharing.ps1
var sharingScript string

type networkResult struct {
	Build         uint32
	Wireless      diagnostic.ProbeStatus
	WiFi          []wireless
	IPv4          diagnostic.ProbeStatus
	IPv6          diagnostic.ProbeStatus
	Routes        []route
	AddressStatus diagnostic.ProbeStatus
	Addresses     []struct {
		Index uint32
		IP    string
	}
}

type profilesResult struct {
	ProfileStatus  diagnostic.ProbeStatus
	PreferredState diagnostic.ProbeStatus
	Profiles       []struct {
		GUID string
		profile
	}
}

type sharingResult struct {
	SharingStatus diagnostic.ProbeStatus
	Sharing       []struct {
		GUID string
		Role uint8
	}
}

func collect() (inventory, error) {
	return collectContext(context.Background())
}

func collectContext(parent context.Context) (inventory, error) {

	system, err := systemDirectory()
	if err != nil {
		return inventory{}, err
	}
	ctx, cancel := context.WithTimeout(parent, 35*time.Second)
	defer cancel()

	var network networkResult
	var profiles profilesResult
	var share sharingResult
	netDone := make(chan diagnostic.ProbeStatus, 1)
	profilesDone := make(chan diagnostic.ProbeStatus, 1)
	sharingDone := make(chan diagnostic.ProbeStatus, 1)
	go func() { netDone <- runPowerShell(ctx, system, networkScript, &network) }()
	go func() { profilesDone <- runPowerShell(ctx, system, profilesScript, &profiles) }()
	go func() { sharingDone <- runPowerShell(ctx, system, sharingScript, &share) }()

	var in inventory
	in.RAS, in.RASStatus, in.RASCode = collectRAS(filepath.Join(system, "rasapi32.dll"))

	netStatus, profStatus, shareStatus := <-netDone, <-profilesDone, <-sharingDone
	if netStatus == diagnostic.OK {
		in.Build, in.WiFi, in.Routes = network.Build, network.WiFi, network.Routes
		in.Wireless, in.IPv4, in.IPv6 = network.Wireless, network.IPv4, network.IPv6
		in.AddressStatus = network.AddressStatus
		in.Addresses = make(map[netip.Addr][]uint32)
		for _, item := range network.Addresses {
			ip, err := netip.ParseAddr(item.IP)
			if err != nil || !ip.Is4() || item.Index == 0 {
				in.AddressStatus = diagnostic.Partial
				continue
			}
			if !slices.Contains(in.Addresses[ip], item.Index) {
				in.Addresses[ip] = append(in.Addresses[ip], item.Index)
			}
		}
	} else {
		in.Wireless, in.IPv4, in.IPv6, in.AddressStatus = netStatus, netStatus, netStatus, netStatus
	}

	interfaceIndex := interfaceGUIDResolver(system)
	in.ProfileStatus, in.PreferredState = profStatus, profStatus
	if profStatus == diagnostic.OK {
		in.ProfileStatus, in.PreferredState = profiles.ProfileStatus, profiles.PreferredState
		for _, item := range profiles.Profiles {
			item.profile.Index = interfaceIndex(item.GUID)
			in.Profiles = append(in.Profiles, item.profile)
		}
	}
	in.SharingStatus = shareStatus
	if shareStatus == diagnostic.OK {
		in.SharingStatus = share.SharingStatus
		for _, item := range share.Sharing {
			index := interfaceIndex(item.GUID)
			in.Sharing = append(in.Sharing, sharing{index, item.Role})
		}
	}
	return in, nil
}

func systemDirectory() (string, error) {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW")
	buffer := make([]uint16, 32768)
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	if n == 0 || n >= uintptr(len(buffer)) {
		return "", errors.New("Could not resolve the Windows system directory.")
	}
	return syscall.UTF16ToString(buffer[:n]), nil
}

func interfaceGUIDResolver(system string) func(string) uint32 {
	dll := syscall.NewLazyDLL(filepath.Join(system, "iphlpapi.dll"))
	guidToLUID := dll.NewProc("ConvertInterfaceGuidToLuid")
	luidToIndex := dll.NewProc("ConvertInterfaceLuidToIndex")
	parseGUID := syscall.NewLazyDLL(filepath.Join(system, "ole32.dll")).NewProc("CLSIDFromString")
	if guidToLUID.Find() != nil || luidToIndex.Find() != nil || parseGUID.Find() != nil {
		return func(string) uint32 { return 0 }
	}
	return func(value string) uint32 {
		if len(value) != 38 || value[0] != '{' || value[37] != '}' {
			return 0
		}
		text, err := syscall.UTF16PtrFromString(value)
		if err != nil {
			return 0
		}
		var guid syscall.GUID
		result, _, _ := parseGUID.Call(uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(&guid)))
		if result != 0 || guid == (syscall.GUID{}) {
			return 0
		}
		var luid uint64
		result, _, _ = guidToLUID.Call(uintptr(unsafe.Pointer(&guid)), uintptr(unsafe.Pointer(&luid)))
		if result != 0 {
			return 0
		}
		var index uint32
		result, _, _ = luidToIndex.Call(uintptr(unsafe.Pointer(&luid)), uintptr(unsafe.Pointer(&index)))
		if result != 0 {
			return 0
		}
		return index
	}
}

func runPowerShell(ctx context.Context, system, script string, result any) diagnostic.ProbeStatus {
	const header = "$ErrorActionPreference = 'Stop'\n$ProgressPreference = 'SilentlyContinue'\n" +
		"$WarningPreference = 'SilentlyContinue'\n$InformationPreference = 'SilentlyContinue'\n"
	words := utf16.Encode([]rune(header + script))
	encoded := make([]byte, len(words)*2)
	for i, word := range words {
		binary.LittleEndian.PutUint16(encoded[i*2:], word)
	}
	root := filepath.Join(system, "WindowsPowerShell", "v1.0")
	cmd := exec.CommandContext(ctx, filepath.Join(root, "powershell.exe"),
		"-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Dir = system
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "PSMODULEPATH=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "PSModulePath="+filepath.Join(root, "Modules"))
	output := limitedOutput{}
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return diagnostic.Timeout
		}
		return diagnostic.Unavailable
	}
	if err := json.Unmarshal(output.Bytes(), result); err != nil {
		return diagnostic.Unavailable
	}
	return diagnostic.OK
}

type limitedOutput struct {
	bytes.Buffer
}

func (output *limitedOutput) Write(data []byte) (int, error) {
	if output.Len()+len(data) > 1<<20 {
		return 0, errors.New("Diagnostic provider returned too much data.")
	}
	return output.Buffer.Write(data)
}
