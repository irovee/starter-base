// Package sandbox owns bounded execution for reviewed portable WASM artifacts.
package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const ABIVersion = "pebblemonk.extension.abi.v1"
const maxOutputBytes = 1 << 20
const maxDiagnosticBytes = 4096

type WASMRequest struct {
	Module, Input          []byte
	Entrypoint, ABIVersion string
	Timeout                time.Duration
	MemoryLimitMB          int
}
type WASMResult struct {
	Output     []byte
	Diagnostic string
	Duration   time.Duration
}

func ExecuteWASM(ctx context.Context, request WASMRequest) (WASMResult, error) {
	if request.ABIVersion != ABIVersion {
		return WASMResult{}, fmt.Errorf("unsupported extension ABI %q", request.ABIVersion)
	}
	if len(request.Module) == 0 || request.Entrypoint == "" {
		return WASMResult{}, errors.New("module and entrypoint are required")
	}
	if request.Timeout <= 0 || request.Timeout > 30*time.Second {
		return WASMResult{}, errors.New("timeout must be between 1ms and 30s")
	}
	if request.MemoryLimitMB <= 0 || request.MemoryLimitMB > 256 {
		return WASMResult{}, errors.New("memory limit must be between 1 and 256 MiB")
	}
	runCtx, cancel := context.WithTimeout(ctx, request.Timeout)
	defer cancel()
	started := time.Now()
	memoryPages := uint32((request.MemoryLimitMB*1024*1024 + 65535) / 65536)
	runtime := wazero.NewRuntimeWithConfig(runCtx, wazero.NewRuntimeConfig().WithMemoryLimitPages(memoryPages).WithCloseOnContextDone(true))
	defer runtime.Close(context.Background())
	if _, err := wasi_snapshot_preview1.Instantiate(runCtx, runtime); err != nil {
		return WASMResult{}, fmt.Errorf("instantiate WASI: %w", err)
	}
	compiled, err := runtime.CompileModule(runCtx, request.Module)
	if err != nil {
		return WASMResult{}, fmt.Errorf("compile extension: %w", err)
	}
	defer compiled.Close(context.Background())
	stdout, stderr := &boundedBuffer{limit: maxOutputBytes}, &boundedBuffer{limit: maxDiagnosticBytes}
	config := wazero.NewModuleConfig().WithName("").WithStdin(bytes.NewReader(request.Input)).WithStdout(stdout).WithStderr(stderr).WithStartFunctions(request.Entrypoint)
	_, err = runtime.InstantiateModule(runCtx, compiled, config)
	result := WASMResult{Output: stdout.Bytes(), Diagnostic: string(stderr.Bytes()), Duration: time.Since(started)}
	if stdout.overflow {
		return result, errors.New("extension output exceeded 1 MiB")
	}
	if err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return result, context.DeadlineExceeded
		}
		return result, fmt.Errorf("execute extension: %w", err)
	}
	return result, nil
}

type boundedBuffer struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
}

func (b *boundedBuffer) Write(value []byte) (int, error) {
	original := len(value)
	remaining := b.limit - b.buffer.Len()
	if remaining <= 0 {
		b.overflow = true
		return original, nil
	}
	if len(value) > remaining {
		b.overflow = true
		value = value[:remaining]
	}
	_, _ = b.buffer.Write(value)
	return original, nil
}
func (b *boundedBuffer) Bytes() []byte { return b.buffer.Bytes() }
