// Package objectstore wraps MinIO (S3-compatible) storage for sensitive blobs
// such as identity-verification selfies. Uploads are proxied through the server
// (so mobile clients only ever talk to the API), while admin review uses a
// short-lived pre-signed GET URL that the operator's browser fetches directly.
package objectstore

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Config configures the object store.
type Config struct {
	// Endpoint the SERVER uses to reach MinIO (e.g. "minio:9000" in compose).
	Endpoint string
	// PublicEndpoint the operator BROWSER uses to fetch pre-signed URLs
	// (e.g. "localhost:9000"). Falls back to Endpoint when empty.
	PublicEndpoint string
	AccessKey      string
	SecretKey      string
	Bucket         string
	UseSSL         bool
	// Region pins the signing region (defaults to "us-east-1") to avoid a
	// GetBucketLocation lookup during pre-signing.
	Region string
}

// Store is a MinIO-backed blob store.
type Store struct {
	// rw performs real network operations from inside the server network.
	rw *minio.Client
	// signer only generates pre-signed URLs (no network I/O); it is configured
	// with the browser-facing endpoint so the signature host matches.
	signer *minio.Client
	bucket string
}

// New connects to MinIO, ensures the bucket exists, and returns a Store.
func New(ctx context.Context, cfg Config) (*Store, error) {
	// Pin a region so the pre-sign path never issues a GetBucketLocation network
	// call. The signer points at the browser-facing (public) endpoint, which is
	// unreachable from inside the server network; without a fixed region the
	// minio SDK would try to resolve the bucket location there and fail.
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	rw, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
		Region: region,
	})
	if err != nil {
		return nil, fmt.Errorf("objectstore: client: %w", err)
	}
	pub := cfg.PublicEndpoint
	if pub == "" {
		pub = cfg.Endpoint
	}
	signer, err := minio.New(pub, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
		Region: region,
	})
	if err != nil {
		return nil, fmt.Errorf("objectstore: signer: %w", err)
	}
	exists, err := rw.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("objectstore: bucket check: %w", err)
	}
	if !exists {
		if err := rw.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{}); err != nil {
			return nil, fmt.Errorf("objectstore: make bucket: %w", err)
		}
	}
	return &Store{rw: rw, signer: signer, bucket: cfg.Bucket}, nil
}

// Put streams an object into the private bucket.
func (s *Store) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := s.rw.PutObject(ctx, s.bucket, key, r, size, minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fmt.Errorf("objectstore: put: %w", err)
	}
	return nil
}

// PresignGet returns a short-lived URL the operator browser can GET directly.
func (s *Store) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	u, err := s.signer.PresignedGetObject(ctx, s.bucket, key, ttl, url.Values{})
	if err != nil {
		return "", fmt.Errorf("objectstore: presign get: %w", err)
	}
	return u.String(), nil
}
