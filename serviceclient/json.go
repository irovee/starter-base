package serviceclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"sort"
	"strings"
)

const (
	// DefaultMaxJSONResponseBytes is the default upper bound for a service JSON
	// response. Larger owner contracts must opt in explicitly.
	DefaultMaxJSONResponseBytes int64 = 1 << 20
	remoteBodyPreviewBytes            = 1024
)

// JSONResponseContract defines one exact HTTP response contract.
type JSONResponseContract struct {
	SuccessStatuses []int
	MaxBodyBytes    int64
	AllowEmpty      bool
}

// RemoteContractError reports deterministic cross-service response drift.
// BodyPreview is bounded and must be handled as sensitive operational data.
type RemoteContractError struct {
	Target         string
	Kind           string
	StatusCode     int
	BodySHA256     string
	BodyPreview    string
	ExpectedStatus []int
}

func (e *RemoteContractError) Error() string {
	if e == nil {
		return "remote service contract error"
	}
	if e.BodyPreview != "" {
		return fmt.Sprintf("service target %q response contract %s (status %d): %s", e.Target, e.Kind, e.StatusCode, e.BodyPreview)
	}
	return fmt.Sprintf("service target %q response contract %s (status %d)", e.Target, e.Kind, e.StatusCode)
}

// DoJSON encodes exactly one JSON value, applies the configured service token
// and trusted RequestMetadata through NewRequest, and sends it through the
// factory-configured HTTP client.
func (c *Client) DoJSON(ctx context.Context, method, relativePath string, value any) (*http.Response, error) {
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("encode service JSON request: %w", err)
	}
	request, err := c.NewRequest(ctx, method, relativePath, &body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := c.httpClient.Do(request)
	c.invalidateRejectedToken(ctx, response)
	return response, err
}

// DoJSONStrict sends one JSON request and decodes one exact JSON response.
// It owns and closes the response body on every path.
func (c *Client) DoJSONStrict(ctx context.Context, method, relativePath string, requestValue, responseValue any, contract JSONResponseContract) (int, error) {
	response, err := c.DoJSON(ctx, method, relativePath, requestValue)
	if err != nil {
		return 0, err
	}
	if response == nil {
		return 0, &RemoteContractError{Target: c.target.Name, Kind: "nil_response"}
	}
	defer response.Body.Close()

	statuses, maxBytes, err := normalizeJSONResponseContract(contract)
	if err != nil {
		return response.StatusCode, err
	}
	body, tooLarge, err := readBoundedResponse(response.Body, maxBytes)
	if err != nil {
		return response.StatusCode, fmt.Errorf("read service target %q response: %w", c.target.Name, err)
	}
	if tooLarge {
		return response.StatusCode, newRemoteContractError(c.target.Name, "body_too_large", response.StatusCode, body, statuses)
	}
	if !containsStatus(statuses, response.StatusCode) {
		return response.StatusCode, newRemoteContractError(c.target.Name, "unexpected_status", response.StatusCode, body, statuses)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		if contract.AllowEmpty && responseValue == nil {
			return response.StatusCode, nil
		}
		return response.StatusCode, newRemoteContractError(c.target.Name, "empty_body", response.StatusCode, body, statuses)
	}
	mediaType, _, parseErr := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if parseErr != nil || mediaType != "application/json" {
		return response.StatusCode, newRemoteContractError(c.target.Name, "unsupported_media_type", response.StatusCode, body, statuses)
	}
	if responseValue == nil {
		return response.StatusCode, newRemoteContractError(c.target.Name, "unexpected_body", response.StatusCode, body, statuses)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(responseValue); err != nil {
		return response.StatusCode, newRemoteContractError(c.target.Name, "invalid_json", response.StatusCode, body, statuses)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return response.StatusCode, newRemoteContractError(c.target.Name, "trailing_json", response.StatusCode, body, statuses)
	}
	return response.StatusCode, nil
}

func normalizeJSONResponseContract(contract JSONResponseContract) ([]int, int64, error) {
	statuses := append([]int(nil), contract.SuccessStatuses...)
	if len(statuses) == 0 {
		statuses = []int{http.StatusOK}
	}
	seen := make(map[int]struct{}, len(statuses))
	for _, status := range statuses {
		if status < 100 || status > 599 {
			return nil, 0, fmt.Errorf("service JSON response status %d is invalid", status)
		}
		if _, exists := seen[status]; exists {
			return nil, 0, fmt.Errorf("service JSON response status %d is duplicated", status)
		}
		seen[status] = struct{}{}
	}
	sort.Ints(statuses)
	maxBytes := contract.MaxBodyBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxJSONResponseBytes
	}
	if maxBytes < 1 {
		return nil, 0, fmt.Errorf("service JSON response max body bytes must be positive")
	}
	return statuses, maxBytes, nil
}

func readBoundedResponse(reader io.Reader, maxBytes int64) ([]byte, bool, error) {
	body, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(body)) > maxBytes {
		return body[:maxBytes], true, nil
	}
	return body, false, nil
}

func newRemoteContractError(target, kind string, status int, body []byte, expected []int) *RemoteContractError {
	sum := sha256.Sum256(body)
	preview := strings.TrimSpace(string(body))
	if len(preview) > remoteBodyPreviewBytes {
		preview = preview[:remoteBodyPreviewBytes]
	}
	return &RemoteContractError{
		Target: target, Kind: kind, StatusCode: status,
		BodySHA256: fmt.Sprintf("%x", sum[:]), BodyPreview: preview,
		ExpectedStatus: append([]int(nil), expected...),
	}
}

func containsStatus(statuses []int, status int) bool {
	for _, candidate := range statuses {
		if candidate == status {
			return true
		}
	}
	return false
}
