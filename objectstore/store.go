// Package objectstore defines tenant-safe binary object storage contracts.
package objectstore

import (
	"context"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
)

const (
	TypeScreenshot = "screenshot"
	TypeImage      = "image"
	TypeAudio      = "audio"
	TypeVideo      = "video"
	TypeDocument   = "document"
	TypeArchive    = "archive"
	TypeTrace      = "trace"
	TypeHAR        = "har"
	TypeConsoleLog = "console_log"
	TypeNetworkLog = "network_log"
)

type Object struct {
	Key          string
	Mime         string
	Size         int64
	TenantID     string
	Type         string
	SHA256       string
	ETag         string
	LastModified time.Time
	ExpiresAt    time.Time
}

type PutOptions struct {
	TenantID    string
	Type        string
	Mime        string
	TTL         time.Duration
	Size        int64
	SHA256      string
	Metadata    map[string]string
	RetentionTo time.Time
}

type PresignPutOptions struct {
	TenantID string
	Type     string
	Mime     string
	Size     int64
	SHA256   string
	TTL      time.Duration
	Metadata map[string]string
}

type PresignedRequest struct {
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
}

type Store interface {
	Put(context.Context, string, io.Reader, PutOptions) (Object, error)
	Get(context.Context, string, string) (io.ReadCloser, Object, error)
	Head(context.Context, string, string) (Object, error)
	PresignPut(context.Context, string, PresignPutOptions) (PresignedRequest, error)
	PresignGet(context.Context, string, string, time.Duration) (string, error)
	Delete(context.Context, string, string) error
	PurgeExpired(context.Context, time.Time) (int, error)
}

// Readiness is implemented by stores that can verify their backing service.
type Readiness interface {
	Check(context.Context) error
}

func Key(tenantID, objectID, ext string) string {
	if ext != "" && ext[0] != '.' {
		ext = "." + ext
	}
	return tenantID + "/" + strings.TrimPrefix(objectID, "/") + ext
}

func AIKey(tenantID, runID, artifactID string, version int, ext string) string {
	return Key(tenantID, path.Join("ai", runID, artifactID, fmt.Sprintf("v%d", version)), ext)
}

func ValidateTenantKey(tenantID, key string) error {
	tenantID = strings.TrimSpace(tenantID)
	key = strings.TrimSpace(key)
	if tenantID == "" {
		return fmt.Errorf("objectstore: tenant ID required")
	}
	lowerKey := strings.ToLower(key)
	if key == "" || strings.Contains(key, "\\") || strings.Contains(key, "\x00") || strings.Contains(lowerKey, "%2f") || strings.Contains(lowerKey, "%5c") {
		return fmt.Errorf("objectstore: valid key required")
	}
	clean := path.Clean(key)
	if clean != key || strings.HasPrefix(clean, "/") || !strings.HasPrefix(clean, tenantID+"/") {
		return fmt.Errorf("objectstore: key is outside tenant scope")
	}
	return nil
}

func ValidatePresignTTL(ttl time.Duration) error {
	if ttl <= 0 || ttl > 24*time.Hour {
		return fmt.Errorf("objectstore: presign TTL must be between 1ns and 24h")
	}
	return nil
}
