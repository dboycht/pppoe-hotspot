package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"

	"github.com/dboycht/pppoe-hotspot/internal/control"
	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

const pppoeChoice control.Candidate = "PPPoE-1"

const wifiChoice control.Candidate = "Wi-Fi"
const ethernetChoice control.Candidate = "Ethernet"

type targetEvidence struct {
	index    uint32
	revision string
}

func selectTarget(in inventory) (targetEvidence, error) {
	return selectUpstream(in, pppoeChoice)
}

func selectUpstream(in inventory, candidate control.Candidate) (targetEvidence, error) {
	var index uint32
	var identity string
	switch candidate {
	case pppoeChoice:
		if in.RASStatus != diagnostic.OK || len(in.RAS) != 1 {
			return targetEvidence{}, errors.New("Exactly one stable, connected RAS PPPoE session is required.")
		}
		index, _ = matchInterface(in.RAS[0].Address, in)
		if index == 0 || in.RAS[0].Error != 0 {
			return targetEvidence{}, errors.New("The PPPoE session could not be uniquely mapped to an IPv4 interface.")
		}
		identity = in.RAS[0].Address.String()
	case wifiChoice:
		for _, adapter := range in.WiFi {
			if adapter.Physical {
				index = adapter.Index
			}
		}
		identity = string(wifiChoice)
	case ethernetChoice:
		// The WinRT helper verifies the winning route belongs to an Ethernet interface.
		identity = string(ethernetChoice)
	default:
		return targetEvidence{}, errors.New("Unknown upstream type.")
	}
	if in.Wireless != diagnostic.OK {
		return targetEvidence{}, errors.New("The Wi-Fi interface inventory was unavailable.")
	}
	physical := 0
	for _, adapter := range in.WiFi {
		if adapter.Physical {
			physical++
		}
	}
	if physical != 1 {
		return targetEvidence{}, errors.New("This experiment requires exactly one physical Wi-Fi interface.")
	}
	if in.SharingStatus != diagnostic.OK || len(in.Sharing) != 0 {
		return targetEvidence{}, errors.New("Classic ICS visibility is incomplete or sharing is already configured.")
	}
	if in.IPv4 != diagnostic.OK || in.IPv6 != diagnostic.OK {
		return targetEvidence{}, errors.New("The IPv4 and IPv6 default route baselines must both be readable.")
	}
	var lowest *uint64
	holders := make(map[uint32]bool)
	hasTargetIPv4 := false
	for _, entry := range in.Routes {
		if entry.Metric == nil || (entry.Family != 4 && entry.Family != 6) {
			return targetEvidence{}, errors.New("A default route has unknown cost.")
		}
		if entry.Family != 4 {
			continue
		}
		if entry.Index == index {
			hasTargetIPv4 = true
		}
		if lowest == nil || *entry.Metric < *lowest {
			lowest = entry.Metric
			holders = map[uint32]bool{entry.Index: true}
		} else if *entry.Metric == *lowest {
			holders[entry.Index] = true
		}
	}
	if candidate == ethernetChoice && len(holders) == 1 {
		for holder := range holders {
			index = holder
		}
		hasTargetIPv4 = index != 0
	}
	if !hasTargetIPv4 || index == 0 {
		return targetEvidence{}, errors.New("The selected interface has no observed IPv4 default route.")
	}
	if len(holders) != 1 || !holders[index] {
		return targetEvidence{}, errors.New("The selected interface does not carry the uniquely lowest-cost IPv4 default route.")
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d/%s", index, identity)))
	return targetEvidence{index, hex.EncodeToString(digest[:])}, nil
}

type helperRequest struct {
	Action   string            `json:"action"`
	Upstream control.Candidate `json:"upstream,omitempty"`
	Band     string            `json:"band,omitempty"`
	Index    uint32            `json:"interface_index,omitempty"`
	SSID     string            `json:"ssid,omitempty"`
	Key      string            `json:"passphrase,omitempty"`
}

type helperReply struct {
	OK         bool             `json:"ok"`
	Code       string           `json:"code"`
	HResult    string           `json:"hresult"`
	Capability *int             `json:"capability"`
	State      *int             `json:"state"`
	Operation  *int             `json:"operation_status"`
	Started    bool             `json:"started"`
	Owned      bool             `json:"owned"`
	Attempted  bool             `json:"attempted"`
	Revision   string           `json:"revision"`
	Clients    *[]desktopClient `json:"clients"`
	Traffic    *trafficCounters `json:"traffic"`
}

var (
	winCode = regexp.MustCompile(`^[a-z_]{1,48}$`)
	hexCode = regexp.MustCompile(`^0[xX][0-9A-Fa-f]{8}$`)
)

func (r helperReply) failure() error {
	if !winCode.MatchString(r.Code) {
		return errors.New("The WinRT provider returned an unrecognized response.")
	}
	message := "WinRT " + r.Code
	if r.Capability != nil {
		message += fmt.Sprintf(", capability %d", *r.Capability)
	}
	if r.Operation != nil {
		message += fmt.Sprintf(", operation %d", *r.Operation)
	}
	if hexCode.MatchString(r.HResult) {
		message += ", HRESULT " + r.HResult
	}
	if r.Capability != nil && *r.Capability == 7 {
		message += ". The Windows caller lacks the wiFiControl application capability."
	}
	return errors.New(message)
}

type experimentAdapter struct {
	band     string
	password string
	discover func(context.Context, control.Candidate) (targetEvidence, error)
	request  func(context.Context, helperRequest) (helperReply, error)
	close    func()
	active   string
	ssid     string
	key      string
	detail   error
}

func (a *experimentAdapter) Preflight(ctx context.Context, candidate control.Candidate) (_ control.Baseline, outcome error) {
	defer func() { a.detail = outcome }()
	evidence, err := a.inspectTarget(ctx, candidate)
	if err != nil {
		return control.Baseline{}, err
	}
	return control.Baseline{Revision: evidence.revision, Available: true}, nil
}

func (a *experimentAdapter) inspectTarget(ctx context.Context, candidate control.Candidate) (targetEvidence, error) {
	if candidate != pppoeChoice && candidate != wifiChoice && candidate != ethernetChoice {
		return targetEvidence{}, errors.New("Select an upstream explicitly.")
	}
	evidence, err := a.discover(ctx, candidate)
	if err != nil {
		return targetEvidence{}, err
	}
	r, err := a.request(ctx, helperRequest{Action: "inspect", Upstream: candidate, Index: evidence.index})
	if err != nil {
		return targetEvidence{}, err
	}
	if !r.OK || r.Code != "ready" || r.State == nil || *r.State != 2 {
		return targetEvidence{}, r.failure()
	}
	if r.Revision == "" {
		return targetEvidence{}, errors.New("The WinRT profile could not be correlated.")
	}
	evidence.revision += "/" + r.Revision
	return evidence, nil
}

func (a *experimentAdapter) Start(ctx context.Context, candidate control.Candidate, operation, expectedRevision string) (_ control.Observation, outcome error) {
	defer func() { a.detail = outcome }()
	evidence, err := a.inspectTarget(ctx, candidate)
	if err != nil {
		return control.Observation{Presence: control.Absent}, err
	}
	if evidence.revision != expectedRevision {
		return control.Observation{Presence: control.Absent}, errors.New("Upstream session or interface changed since review.")
	}

	var secret [14]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return control.Observation{Presence: control.Absent}, err
	}
	a.active = operation
	a.ssid = "PPPoE-" + hex.EncodeToString(secret[:4])
	a.key = hex.EncodeToString(secret[4:])
	if candidate != pppoeChoice {
		a.ssid = "Hotspot-" + hex.EncodeToString(secret[:4])
	}
	if a.password != "" {
		a.key = a.password
	}
	r, err := a.request(ctx, helperRequest{Action: "start", Upstream: candidate, Band: a.band, Index: evidence.index, SSID: a.ssid, Key: a.key})
	if err != nil {
		return control.Observation{Presence: control.Unknown}, err
	}
	switch {
	case r.OK && r.Started && r.Owned && r.Code == "started":
		return a.Inspect(ctx, operation)
	case r.Code == "already_on":
		return control.Observation{Presence: control.Foreign}, r.failure()
	case r.Code == "start_rejected" && !r.Owned && r.State != nil && *r.State == 2:
		return control.Observation{Presence: control.Absent}, r.failure()
	case r.Owned && r.Code == "owner_unconfirmed":
		return control.Observation{Presence: control.Unknown}, r.failure()
	case !r.Attempted && !r.Owned && winCode.MatchString(r.Code):
		return control.Observation{Presence: control.Absent}, r.failure()
	default:
		return control.Observation{Presence: control.Unknown}, r.failure()
	}
}

func (a *experimentAdapter) Inspect(ctx context.Context, operation string) (_ control.Observation, outcome error) {
	defer func() { a.detail = outcome }()
	if operation != a.active {
		return control.Observation{Presence: control.Unknown}, errors.New("The WinRT operation cannot be correlated.")
	}
	r, err := a.request(ctx, helperRequest{Action: "status"})
	if err != nil {
		return control.Observation{Presence: control.Unknown}, err
	}
	if r.OK && r.Owned && r.Code == "running" {
		return a.owned(), nil
	}
	if r.OK && !r.Owned && r.Code == "absent" {
		return control.Observation{Presence: control.Absent}, nil
	}
	return control.Observation{Presence: control.Unknown}, r.failure()
}

func (a *experimentAdapter) Stop(ctx context.Context, operation, resource string) (_ control.Observation, outcome error) {
	defer func() { a.detail = outcome }()
	if operation != a.active || resource != operation || resource == "" {
		return control.Observation{Presence: control.Unknown}, errors.New("The WinRT operation cannot be correlated.")
	}
	r, err := a.request(ctx, helperRequest{Action: "stop"})
	if err != nil {
		return control.Observation{Presence: control.Unknown}, err
	}
	if r.OK && !r.Owned && (r.Code == "stopped" || r.Code == "absent") {
		return control.Observation{Presence: control.Absent}, nil
	}
	if r.Owned && r.Code == "stop_rejected" && r.State != nil && *r.State == 1 {
		return a.owned(), r.failure()
	}
	return control.Observation{Presence: control.Unknown}, r.failure()
}

func (a *experimentAdapter) owned() control.Observation {
	return control.Observation{Presence: control.Owned, ResourceID: a.active}
}
