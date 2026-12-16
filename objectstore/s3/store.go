package s3

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/irovee/starter-base/objectstore"
)

const (
	defaultRegion             = "us-east-1"
	defaultMultipartThreshold = int64(16 << 20)
	defaultPartSize           = int64(8 << 20)
)

type Config struct {
	Endpoint           string
	Region             string
	Bucket             string
	AccessKeyID        string
	SecretAccessKey    string
	SessionToken       string
	PathStyle          bool
	MultipartThreshold int64
	PartSize           int64
}

type Store struct {
	cfg     Config
	client  *awss3.Client
	presign *awss3.PresignClient
	now     func() time.Time
}

func New(ctx context.Context, cfg Config) (*Store, error) {
	if strings.TrimSpace(cfg.Bucket) == "" {
		return nil, fmt.Errorf("objectstore/s3: bucket required")
	}
	if cfg.Region == "" {
		cfg.Region = defaultRegion
	}
	if cfg.MultipartThreshold <= 0 {
		cfg.MultipartThreshold = defaultMultipartThreshold
	}
	if cfg.PartSize < 5<<20 {
		cfg.PartSize = defaultPartSize
	}
	loadOptions := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(cfg.Region)}
	if cfg.AccessKeyID != "" || cfg.SecretAccessKey != "" {
		if cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" {
			return nil, fmt.Errorf("objectstore/s3: access key and secret key must be configured together")
		}
		loadOptions = append(loadOptions, awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, cfg.SessionToken)))
	}
	if cfg.Endpoint != "" {
		loadOptions = append(loadOptions, awsconfig.WithBaseEndpoint(cfg.Endpoint))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, loadOptions...)
	if err != nil {
		return nil, fmt.Errorf("objectstore/s3: load AWS config: %w", err)
	}
	client := awss3.NewFromConfig(awsCfg, func(options *awss3.Options) { options.UsePathStyle = cfg.PathStyle })
	return NewWithClient(cfg, client), nil
}

func NewWithClient(cfg Config, client *awss3.Client) *Store {
	if cfg.MultipartThreshold <= 0 {
		cfg.MultipartThreshold = defaultMultipartThreshold
	}
	if cfg.PartSize < 5<<20 {
		cfg.PartSize = defaultPartSize
	}
	return &Store{cfg: cfg, client: client, presign: awss3.NewPresignClient(client), now: time.Now}
}

func (s *Store) Put(ctx context.Context, key string, body io.Reader, opts objectstore.PutOptions) (objectstore.Object, error) {
	if err := objectstore.ValidateTenantKey(opts.TenantID, key); err != nil {
		return objectstore.Object{}, err
	}
	metadata := objectMetadata(opts.TenantID, opts.Type, opts.SHA256, expiry(opts, s.now()))
	for name, value := range opts.Metadata {
		if strings.HasPrefix(strings.ToLower(name), "objectstore-") {
			continue
		}
		metadata[name] = value
	}
	var digest string
	var size int64
	var err error
	if opts.Size >= s.cfg.MultipartThreshold {
		digest, size, err = s.multipartPut(ctx, key, body, opts.Mime, metadata)
	} else {
		digest, size, err = s.singlePut(ctx, key, body, opts.Mime, metadata)
	}
	if err != nil {
		return objectstore.Object{}, err
	}
	if err := verifyExpected(opts.Size, opts.SHA256, size, digest); err != nil {
		_ = s.Delete(ctx, opts.TenantID, key)
		return objectstore.Object{}, err
	}
	obj, err := s.Head(ctx, opts.TenantID, key)
	if err != nil {
		return objectstore.Object{}, err
	}
	obj.SHA256 = digest
	obj.Size = size
	return obj, nil
}

func (s *Store) singlePut(ctx context.Context, key string, body io.Reader, mime string, metadata map[string]string) (digest string, size int64, err error) {
	counter, err := s.seekableCounter(body)
	if err != nil {
		return "", 0, err
	}
	_, err = s.client.PutObject(ctx, &awss3.PutObjectInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key), Body: counter, ContentType: optionalString(mime), Metadata: metadata})
	if err != nil {
		return "", 0, fmt.Errorf("objectstore/s3: put object: %w", err)
	}
	return counter.digest(), counter.count, nil
}

// seekableCounter wraps body in a hash-counting reader that stays an
// io.Seeker when the input is seekable. The AWS SDK requires a seekable
// body to compute trailing checksums against non-TLS endpoints (plain-HTTP
// MinIO); a TeeReader would hide seekability and fail every small upload.
// Non-seekable inputs are buffered up to the multipart threshold (larger
// streams belong on the multipart path).
func (s *Store) seekableCounter(body io.Reader) (*hashCountingReader, error) {
	if rs, ok := body.(io.ReadSeeker); ok {
		return &hashCountingReader{rs: rs, hash: sha256.New()}, nil
	}
	cap := s.cfg.MultipartThreshold
	if cap <= 0 {
		cap = defaultMultipartThreshold
	}
	data, err := io.ReadAll(io.LimitReader(body, cap+1))
	if err != nil {
		return nil, fmt.Errorf("objectstore/s3: buffer upload body: %w", err)
	}
	if int64(len(data)) > cap {
		return nil, fmt.Errorf("objectstore/s3: non-seekable body exceeds single-put threshold; use multipart upload")
	}
	return &hashCountingReader{rs: bytes.NewReader(data), hash: sha256.New()}, nil
}

// digest returns the hex-encoded SHA-256 of the bytes read so far. Seek(0,0)
// resets the digest so SDK retries hash exactly the bytes sent.
func (r *hashCountingReader) digest() string {
	return hex.EncodeToString(r.hash.Sum(nil))
}

type hashCountingReader struct {
	rs    io.ReadSeeker
	hash  hash.Hash
	count int64
}

func (r *hashCountingReader) Read(p []byte) (int, error) {
	n, err := r.rs.Read(p)
	if n > 0 {
		r.count += int64(n)
		_, _ = r.hash.Write(p[:n])
	}
	return n, err
}

func (r *hashCountingReader) Seek(offset int64, whence int) (int64, error) {
	if offset == 0 && whence == io.SeekStart {
		r.hash.Reset()
		r.count = 0
	}
	return r.rs.Seek(offset, whence)
}

func (s *Store) multipartPut(ctx context.Context, key string, body io.Reader, mime string, metadata map[string]string) (digest string, size int64, err error) {
	created, err := s.client.CreateMultipartUpload(ctx, &awss3.CreateMultipartUploadInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key), ContentType: optionalString(mime), Metadata: metadata})
	if err != nil {
		return "", 0, fmt.Errorf("objectstore/s3: create multipart upload: %w", err)
	}
	uploadID := aws.ToString(created.UploadId)
	completed := make([]types.CompletedPart, 0)
	hash := sha256.New()
	defer func() {
		if err != nil {
			_, _ = s.client.AbortMultipartUpload(context.WithoutCancel(ctx), &awss3.AbortMultipartUploadInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key), UploadId: aws.String(uploadID)})
		}
	}()
	for partNumber := int32(1); ; partNumber++ {
		chunk := make([]byte, s.cfg.PartSize)
		n, readErr := io.ReadFull(body, chunk)
		if errors.Is(readErr, io.EOF) && n == 0 {
			break
		}
		if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			return "", 0, readErr
		}
		chunk = chunk[:n]
		_, _ = hash.Write(chunk)
		size += int64(n)
		uploaded, uploadErr := s.client.UploadPart(ctx, &awss3.UploadPartInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key), UploadId: aws.String(uploadID), PartNumber: aws.Int32(partNumber), Body: bytes.NewReader(chunk), ContentLength: aws.Int64(int64(n))})
		if uploadErr != nil {
			return "", 0, fmt.Errorf("objectstore/s3: upload part %d: %w", partNumber, uploadErr)
		}
		completed = append(completed, types.CompletedPart{ETag: uploaded.ETag, PartNumber: aws.Int32(partNumber)})
		if errors.Is(readErr, io.ErrUnexpectedEOF) {
			break
		}
	}
	if len(completed) == 0 {
		return s.singlePut(ctx, key, bytes.NewReader(nil), mime, metadata)
	}
	_, err = s.client.CompleteMultipartUpload(ctx, &awss3.CompleteMultipartUploadInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key), UploadId: aws.String(uploadID), MultipartUpload: &types.CompletedMultipartUpload{Parts: completed}})
	if err != nil {
		return "", 0, fmt.Errorf("objectstore/s3: complete multipart upload: %w", err)
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

func (s *Store) Get(ctx context.Context, tenantID, key string) (io.ReadCloser, objectstore.Object, error) {
	if err := objectstore.ValidateTenantKey(tenantID, key); err != nil {
		return nil, objectstore.Object{}, err
	}
	result, err := s.client.GetObject(ctx, &awss3.GetObjectInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key)})
	if err != nil {
		return nil, objectstore.Object{}, fmt.Errorf("objectstore/s3: get object: %w", err)
	}
	return result.Body, objectFromMetadata(tenantID, key, result.ContentType, result.ContentLength, result.ETag, result.LastModified, result.Metadata), nil
}

func (s *Store) Head(ctx context.Context, tenantID, key string) (objectstore.Object, error) {
	if err := objectstore.ValidateTenantKey(tenantID, key); err != nil {
		return objectstore.Object{}, err
	}
	result, err := s.client.HeadObject(ctx, &awss3.HeadObjectInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key), ChecksumMode: types.ChecksumModeEnabled})
	if err != nil {
		return objectstore.Object{}, fmt.Errorf("objectstore/s3: head object: %w", err)
	}
	obj := objectFromMetadata(tenantID, key, result.ContentType, result.ContentLength, result.ETag, result.LastModified, result.Metadata)
	if checksum := aws.ToString(result.ChecksumSHA256); checksum != "" {
		if decoded, decodeErr := base64.StdEncoding.DecodeString(checksum); decodeErr == nil {
			obj.SHA256 = hex.EncodeToString(decoded)
		}
	}
	return obj, nil
}

func (s *Store) PresignPut(ctx context.Context, key string, opts objectstore.PresignPutOptions) (objectstore.PresignedRequest, error) {
	if err := objectstore.ValidateTenantKey(opts.TenantID, key); err != nil {
		return objectstore.PresignedRequest{}, err
	}
	if err := objectstore.ValidatePresignTTL(opts.TTL); err != nil {
		return objectstore.PresignedRequest{}, err
	}
	metadata := objectMetadata(opts.TenantID, opts.Type, opts.SHA256, time.Time{})
	result, err := s.presign.PresignPutObject(ctx, &awss3.PutObjectInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key), ContentType: optionalString(opts.Mime), Metadata: metadata}, func(options *awss3.PresignOptions) { options.Expires = opts.TTL })
	if err != nil {
		return objectstore.PresignedRequest{}, fmt.Errorf("objectstore/s3: presign put: %w", err)
	}
	headers := map[string]string{}
	for name, values := range result.SignedHeader {
		if len(values) > 0 {
			headers[name] = values[0]
		}
	}
	if opts.Mime != "" {
		headers["Content-Type"] = opts.Mime
	}
	return objectstore.PresignedRequest{URL: result.URL, Headers: headers, ExpiresAt: s.now().Add(opts.TTL)}, nil
}

func (s *Store) PresignGet(ctx context.Context, tenantID, key string, ttl time.Duration) (string, error) {
	if err := objectstore.ValidateTenantKey(tenantID, key); err != nil {
		return "", err
	}
	if err := objectstore.ValidatePresignTTL(ttl); err != nil {
		return "", err
	}
	result, err := s.presign.PresignGetObject(ctx, &awss3.GetObjectInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key)}, func(options *awss3.PresignOptions) { options.Expires = ttl })
	if err != nil {
		return "", fmt.Errorf("objectstore/s3: presign get: %w", err)
	}
	return result.URL, nil
}

func (s *Store) Delete(ctx context.Context, tenantID, key string) error {
	if err := objectstore.ValidateTenantKey(tenantID, key); err != nil {
		return err
	}
	_, err := s.client.DeleteObject(ctx, &awss3.DeleteObjectInput{Bucket: aws.String(s.cfg.Bucket), Key: aws.String(key)})
	if err != nil {
		return fmt.Errorf("objectstore/s3: delete object: %w", err)
	}
	return nil
}

func (s *Store) Check(ctx context.Context) error {
	if _, err := s.client.HeadBucket(ctx, &awss3.HeadBucketInput{Bucket: aws.String(s.cfg.Bucket)}); err != nil {
		return fmt.Errorf("objectstore/s3: bucket readiness: %w", err)
	}
	return nil
}

func (s *Store) PurgeExpired(context.Context, time.Time) (int, error) { return 0, nil }

type countingReader struct {
	reader io.Reader
	count  int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.count += int64(n)
	return n, err
}

func verifyExpected(expectedSize int64, expectedHash string, size int64, digest string) error {
	if expectedSize > 0 && expectedSize != size {
		return fmt.Errorf("objectstore: size mismatch")
	}
	if expectedHash != "" && !strings.EqualFold(expectedHash, digest) {
		return fmt.Errorf("objectstore: SHA-256 mismatch")
	}
	return nil
}

func objectMetadata(tenantID, artifactType, digest string, expires time.Time) map[string]string {
	metadata := map[string]string{"objectstore-tenant-id": tenantID}
	if artifactType != "" {
		metadata["objectstore-type"] = artifactType
	}
	if digest != "" {
		metadata["objectstore-sha256"] = digest
	}
	if !expires.IsZero() {
		metadata["objectstore-expires-at"] = expires.UTC().Format(time.RFC3339)
	}
	return metadata
}

func objectFromMetadata(tenantID, key string, contentType *string, size *int64, etag *string, modified *time.Time, metadata map[string]string) objectstore.Object {
	obj := objectstore.Object{TenantID: tenantID, Key: key, Mime: aws.ToString(contentType), Size: aws.ToInt64(size), ETag: strings.Trim(aws.ToString(etag), "\""), LastModified: aws.ToTime(modified), Type: metadata["objectstore-type"], SHA256: metadata["objectstore-sha256"]}
	if value := metadata["objectstore-expires-at"]; value != "" {
		obj.ExpiresAt, _ = time.Parse(time.RFC3339, value)
	}
	return obj
}

func expiry(opts objectstore.PutOptions, now time.Time) time.Time {
	if opts.TTL > 0 {
		return now.Add(opts.TTL)
	}
	return opts.RetentionTo
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return aws.String(value)
}

var _ objectstore.Store = (*Store)(nil)
var _ objectstore.Readiness = (*Store)(nil)
