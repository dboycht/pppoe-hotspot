package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/dboycht/pppoe-hotspot/experiments"
	"github.com/dboycht/pppoe-hotspot/internal/control"
)

func experimentBackend() (*experimentAdapter, error) {
	system, err := systemDirectory()
	if err != nil {
		return nil, err
	}
	script, err := experiments.Files.ReadFile("winrt-control.ps1")
	if err != nil {
		return nil, err
	}
	const bootstrap = "$source = [Console]::ReadLine(); & ([ScriptBlock]::Create([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($source))))"
	words := utf16.Encode([]rune(bootstrap))
	encoded := make([]byte, len(words)*2)
	for i, word := range words {
		binary.LittleEndian.PutUint16(encoded[2*i:], word)
	}

	root := filepath.Join(system, "WindowsPowerShell", "v1.0")
	cmd := exec.Command(filepath.Join(root, "powershell.exe"), "-NoProfile", "-NonInteractive",
		"-Mta", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded))
	cmd.Dir = system
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x200} // CREATE_NEW_PROCESS_GROUP
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "PSMODULEPATH=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "PSModulePath="+filepath.Join(root, "Modules"))
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}
	requests := make(chan helperJob, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cmd.Wait()
		defer input.Close()
		reader := bufio.NewScanner(output)
		reader.Buffer(make([]byte, 4096), 128<<10)
		if _, err := io.WriteString(input, base64.StdEncoding.EncodeToString(script)+"\n"); err != nil {
			return
		}
		writer := json.NewEncoder(input)
		for job := range requests {
			if job.ctx.Err() != nil {
				job.result <- helperResult{err: job.ctx.Err()}
				continue
			}
			var reply helperReply
			err := writer.Encode(job.request)
			if err == nil && (!reader.Scan() || json.Unmarshal(reader.Bytes(), &reply) != nil) {
				err = io.ErrUnexpectedEOF
			}
			job.result <- helperResult{reply: reply, err: err}
			if err != nil {
				return
			}
		}
	}()

	return &experimentAdapter{
		discover: func(ctx context.Context, candidate control.Candidate) (targetEvidence, error) {
			type result struct {
				targetEvidence
				err error
			}
			finished := make(chan result, 1)
			go func() {
				in, err := collectContext(ctx)
				if err != nil {
					finished <- result{err: err}
					return
				}
				target, err := selectUpstream(in, candidate)
				if err == nil {
					err = verifyIPv4Routes(system, target.index)
				}
				finished <- result{target, err}
			}()
			select {
			case value := <-finished:
				return value.targetEvidence, value.err
			case <-ctx.Done():
				return targetEvidence{}, ctx.Err()
			}
		},
		request: func(ctx context.Context, request helperRequest) (helperReply, error) {
			result := make(chan helperResult, 1)
			select {
			case requests <- helperJob{ctx: ctx, request: request, result: result}:
			case <-ctx.Done():
				return helperReply{}, ctx.Err()
			case <-done:
				return helperReply{}, io.ErrUnexpectedEOF
			}
			select {
			case value := <-result:
				return value.reply, value.err
			case <-ctx.Done():
				return helperReply{}, ctx.Err()
			case <-done:
				select {
				case value := <-result:
					return value.reply, value.err
				default:
					return helperReply{}, io.ErrUnexpectedEOF
				}
			}
		},
		close: func() {
			close(requests)
			// Closing the pipe lets the helper perform its guarded EOF cleanup.
			input.Close()
		},
	}, nil
}

type helperJob struct {
	ctx     context.Context
	request helperRequest
	result  chan helperResult
}

type helperResult struct {
	reply helperReply
	err   error
}

func verifyIPv4Routes(system string, index uint32) error {
	get := syscall.NewLazyDLL(filepath.Join(system, "iphlpapi.dll")).NewProc("GetBestRoute")
	if err := get.Find(); err != nil {
		return errors.New("Windows IPv4 route lookup is unavailable.")
	}
	// MIB_IPFORWARDROW has 14 DWORD fields; dwForwardIfIndex is the fifth.
	for _, destination := range [][4]byte{{1, 1, 1, 1}, {208, 67, 222, 222}} {
		var row [14]uint32
		address := binary.LittleEndian.Uint32(destination[:])
		result, _, _ := get.Call(uintptr(address), 0, uintptr(unsafe.Pointer(&row[0])))
		if result != 0 || row[4] != index {
			return errors.New("A local destination route lookup did not select the reviewed upstream interface.")
		}
	}
	return nil
}
