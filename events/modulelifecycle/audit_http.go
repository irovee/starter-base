package modulelifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/irovee/starter-base/scope"
	"github.com/irovee/starter-base/serviceclient"
)

type AuditRetentionClient struct {
	BaseURL, ServiceToken string
	Client                *http.Client
	Target                *serviceclient.Client
}

// ServiceClientScopeBinder is reserved for enterprise deployments that must
// resolve retention decisions through a tenant-aware serviceclient binding.
// The default Target path below already propagates the validated scope via
// serviceclient.StringTenant; only override this hook when the deployment
// requires canonical tenant authority instead of the unscoped value.
var ServiceClientScopeBinder func(ctx context.Context, scopeID string) (context.Context, error)

func (client AuditRetentionClient) ResolveRetentionEvidence(ctx context.Context, input RetentionEvidenceRequest) (RetentionEvidence, error) {
	request, step := input.Request, input.Step
	payload := map[string]any{"job_id": request.JobID, "module_key": request.ModuleKey, "manifest_version": input.ManifestVersion, "manifest_hash": input.ManifestHash, "step_key": step.Key, "table_name": step.Table, "retention_class": step.RetentionClass, "snapshot_anchor": input.SnapshotAnchor.UTC().Format(time.RFC3339Nano)}
	var response *http.Response
	var err error
	if client.Target != nil {
		scopeID, parseErr := scope.Parse(strings.TrimSpace(request.TenantID))
		if parseErr != nil {
			return RetentionEvidence{}, fmt.Errorf("audit retention scope: %w", parseErr)
		}
		if ServiceClientScopeBinder != nil {
			if ctx, err = ServiceClientScopeBinder(ctx, scopeID.String()); err != nil {
				return RetentionEvidence{}, fmt.Errorf("audit retention scope binding: %w", err)
			}
		} else {
			ctx = serviceclient.WithRequestMetadata(ctx, serviceclient.RequestMetadata{TenantID: serviceclient.StringTenant(scopeID.String()), RequestID: request.ExecutionID(), IdempotencyKey: request.ExecutionID(), CorrelationID: request.JobID, CausationID: request.ExecutionID(), Purpose: "module_data_purge"})
		}
		response, err = client.Target.DoJSON(ctx, http.MethodPost, "/v1/internal/retention-decisions:resolve", payload)
	} else {
		if strings.TrimSpace(client.BaseURL) == "" || strings.TrimSpace(client.ServiceToken) == "" {
			return RetentionEvidence{}, fmt.Errorf("audit retention target or URL and service token are required")
		}
		body, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return RetentionEvidence{}, fmt.Errorf("encode audit retention request: %w", marshalErr)
		}
		httpRequest, requestErr := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(client.BaseURL, "/")+"/v1/internal/retention-decisions:resolve", bytes.NewReader(body))
		if requestErr != nil {
			return RetentionEvidence{}, requestErr
		}
		httpRequest.Header.Set("Authorization", "Bearer "+client.ServiceToken)
		httpRequest.Header.Set("X-TENANT-ID", request.TenantID)
		httpRequest.Header.Set("Content-Type", "application/json")
		httpClient := client.Client
		if httpClient == nil {
			httpClient = &http.Client{Timeout: 5 * time.Second}
		}
		response, err = httpClient.Do(httpRequest)
	}
	if err != nil {
		return RetentionEvidence{}, fmt.Errorf("resolve audit retention evidence: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return RetentionEvidence{}, fmt.Errorf("audit retention resolution returned status %d", response.StatusCode)
	}
	var decoded struct {
		DecisionID      string    `json:"decision_id"`
		Decision        string    `json:"decision"`
		Disposition     string    `json:"disposition"`
		PolicyVersionID string    `json:"policy_version_id"`
		EvidenceRef     string    `json:"evidence_ref"`
		DecisionDigest  string    `json:"decision_digest"`
		RetainUntil     time.Time `json:"retain_until"`
		LegalHoldIDs    []string  `json:"legal_hold_ids"`
	}
	decoder := json.NewDecoder(response.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return RetentionEvidence{}, fmt.Errorf("decode audit retention resolution: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return RetentionEvidence{}, fmt.Errorf("decode audit retention resolution: trailing JSON")
	}
	if (decoded.Decision != "retain" && decoded.Decision != "dispose") || (decoded.Disposition != "delete" && decoded.Disposition != "anonymize") || strings.TrimSpace(decoded.EvidenceRef) == "" || strings.TrimSpace(decoded.DecisionDigest) == "" {
		return RetentionEvidence{}, fmt.Errorf("audit returned invalid retention evidence")
	}
	return RetentionEvidence{Reference: strings.TrimSpace(decoded.EvidenceRef), Decision: decoded.Decision, Disposition: decoded.Disposition, DecisionDigest: decoded.DecisionDigest, RetainUntil: decoded.RetainUntil}, nil
}
