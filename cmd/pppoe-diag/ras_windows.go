package main

import (
	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"

	"net/netip"
	"syscall"
	"unsafe"
)

// The Windows SDK packs RASCONNW on 4-byte boundaries. Split the opaque
// 64-bit handle into two words to preserve that layout on amd64 and arm64.
type rasConnection struct {
	Size          uint32
	Handle        [2]uint32
	Entry         [257]uint16
	DeviceType    [17]uint16
	DeviceName    [129]uint16
	Phonebook     [260]uint16
	SubEntry      uint32
	EntryGUID     [16]byte
	Flags         uint32
	LogonLUID     [2]uint32
	CorrelationID [16]byte
}

type rasTunnelEndpoint struct {
	Type    uint32
	Address [16]byte
}

type rasConnectionStatus struct {
	Size        uint32
	State       uint32
	Error       uint32
	DeviceType  [17]uint16
	DeviceName  [129]uint16
	PhoneNumber [129]uint16
	Local       rasTunnelEndpoint
	Remote      rasTunnelEndpoint
	SubState    uint32
}

type rasPPPIPv4 struct {
	Size          uint32
	Error         uint32
	Client        [16]uint16
	Server        [16]uint16
	Options       uint32
	ServerOptions uint32
}

var (
	_ [1388]byte = [unsafe.Sizeof(rasConnection{})]byte{}
	_ [526]byte  = [unsafe.Offsetof(rasConnection{}.DeviceType)]byte{}
	_ [608]byte  = [unsafe.Sizeof(rasConnectionStatus{})]byte{}
	_ [80]byte   = [unsafe.Sizeof(rasPPPIPv4{})]byte{}
)

func collectRAS(path string) ([]link, diagnostic.ProbeStatus, uint32) {
	const (
		rasBufferTooSmall    = 603
		errorInsufficientBuf = 122
		errorInvalidData     = 13
		rasConnected         = 0x2000
		rasDormant           = 1
		rasReconnecting      = 2
		rasPPPIPv4Projection = 0x8021
	)
	dll := syscall.NewLazyDLL(path)
	enum := dll.NewProc("RasEnumConnectionsW")
	getStatus := dll.NewProc("RasGetConnectStatusW")
	getProjection := dll.NewProc("RasGetProjectionInfoW")
	for _, proc := range []*syscall.LazyProc{enum, getStatus, getProjection} {
		if err := proc.Find(); err != nil {
			return nil, diagnostic.Unavailable, 0
		}
	}
	size := uint32(unsafe.Sizeof(rasConnection{}))
	connections := make([]rasConnection, 1)
	var count uint32
	for attempt := 0; ; attempt++ {
		length := uint32(len(connections)) * size
		connections[0].Size = size
		result, _, _ := enum.Call(uintptr(unsafe.Pointer(&connections[0])),
			uintptr(unsafe.Pointer(&length)), uintptr(unsafe.Pointer(&count)))
		if result == 0 {
			if count > uint32(len(connections)) {
				return nil, diagnostic.Unavailable, errorInvalidData
			}
			break
		}
		if (result != rasBufferTooSmall && result != errorInsufficientBuf) ||
			attempt == 3 || length <= uint32(len(connections))*size || length > 8<<20 {
			return nil, diagnostic.Unavailable, uint32(result)
		}
		connections = make([]rasConnection, (length+size-1)/size)
	}
	status := diagnostic.OK
	var statusCode uint32
	var links []link
	for _, connection := range connections[:count] {
		if syscall.UTF16ToString(connection.DeviceType[:]) != "PPPoE" {
			continue
		}
		handle := uintptr(uint64(connection.Handle[0]) | uint64(connection.Handle[1])<<32)
		state := rasConnectionStatus{Size: uint32(unsafe.Sizeof(rasConnectionStatus{}))}
		result, _, _ := getStatus.Call(handle, uintptr(unsafe.Pointer(&state)))
		if result != 0 || state.Error != 0 {
			status = diagnostic.Partial
			statusCode = uint32(result)
			if statusCode == 0 {
				statusCode = state.Error
			}
			continue
		}
		if state.SubState == rasDormant || state.SubState == rasReconnecting {
			status = diagnostic.Partial
			continue
		}
		if state.State != rasConnected {
			continue
		}
		projection := rasPPPIPv4{Size: uint32(unsafe.Sizeof(rasPPPIPv4{}))}
		length := projection.Size
		result, _, _ = getProjection.Call(handle, rasPPPIPv4Projection,
			uintptr(unsafe.Pointer(&projection)), uintptr(unsafe.Pointer(&length)))
		item := link{Error: uint32(result)}
		if item.Error == 0 {
			item.Error = projection.Error
		}
		if item.Error == 0 {
			address, err := netip.ParseAddr(syscall.UTF16ToString(projection.Client[:]))
			if err == nil && address.Is4() && !address.IsUnspecified() {
				item.Address = address
			} else {
				item.Error = errorInvalidData
			}
		}
		links = append(links, item)
	}
	return links, status, statusCode
}
