package env

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// RuntimeMode selects execution, independently of a logical module's identity.
type RuntimeMode string

const (
	RuntimeAPI      RuntimeMode = "api"
	RuntimeWorker   RuntimeMode = "worker"
	RuntimeCombined RuntimeMode = "combined"
)

func (mode RuntimeMode) ServesHTTP() bool { return mode == RuntimeAPI || mode == RuntimeCombined }
func (mode RuntimeMode) RunsBackground() bool {
	return mode == RuntimeWorker || mode == RuntimeCombined
}

// LoadRuntimeMode validates process configuration before any service starts.
func LoadRuntimeMode() (RuntimeMode, error) {
	mode := RuntimeMode(strings.ToLower(strings.TrimSpace(os.Getenv("DEPLOYMENT_RUNTIME_MODE"))))
	if mode == "" {
		mode = RuntimeAPI
	}
	switch mode {
	case RuntimeAPI, RuntimeWorker, RuntimeCombined:
	default:
		return "", fmt.Errorf("DEPLOYMENT_RUNTIME_MODE must be api, worker, or combined")
	}
	if raw, present := os.LookupEnv("BACKGROUND_WORK_CLAIM_ENABLED"); present {
		claims, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return "", fmt.Errorf("BACKGROUND_WORK_CLAIM_ENABLED must be boolean: %w", err)
		}
		if claims != mode.RunsBackground() {
			return "", fmt.Errorf("BACKGROUND_WORK_CLAIM_ENABLED=%t conflicts with DEPLOYMENT_RUNTIME_MODE=%s", claims, mode)
		}
	}
	return mode, nil
}

// SelectWorkerRuntime is the compatibility entrypoint for dedicated workers.
// Call before bootstrap; explicit conflicting process configuration is rejected.
func SelectWorkerRuntime() error {
	if strings.TrimSpace(os.Getenv("DEPLOYMENT_RUNTIME_MODE")) == "" {
		if err := os.Setenv("DEPLOYMENT_RUNTIME_MODE", string(RuntimeWorker)); err != nil {
			return err
		}
	}
	mode, err := LoadRuntimeMode()
	if err != nil {
		return err
	}
	if mode != RuntimeWorker {
		return fmt.Errorf("worker entrypoint requires DEPLOYMENT_RUNTIME_MODE=worker")
	}
	return nil
}
