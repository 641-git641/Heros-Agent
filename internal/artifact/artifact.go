// Package artifact stores large agent outputs (patches, logs, trajectories,
// review reports) in S3-compatible object storage.
//
// The control plane only passes IDs and URIs through Temporal; bytes live here.
package artifact

import (
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

var lookupEnv = os.LookupEnv

// DefaultBucket is the local-development bucket name.
const DefaultBucket = "heros-artifacts"

var keySegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// Config describes an S3-compatible endpoint. It is intentionally provider
// neutral so SeaweedFS, external S3 or another compatible server can be used.
type Config struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	UseSSL    bool
	Region    string
}

// LoadConfig reads the S3 settings from the environment.
func LoadConfig() Config {
	return Config{
		Endpoint:  strings.TrimSpace(env("HERO_S3_ENDPOINT", "")),
		AccessKey: env("HERO_S3_ACCESS_KEY", ""),
		SecretKey: env("HERO_S3_SECRET_KEY", ""),
		Bucket:    env("HERO_S3_BUCKET", DefaultBucket),
		UseSSL:    envBool("HERO_S3_USE_SSL", false),
		Region:    env("HERO_S3_REGION", "us-east-1"),
	}
}

// Enabled reports whether object storage is configured at all.
func (c Config) Enabled() bool {
	return c.Endpoint != "" && c.Bucket != ""
}

// Validate fails closed when storage is partially configured. A missing
// endpoint means "storage disabled", which is valid for P0.
func (c Config) Validate() error {
	if !c.Enabled() {
		return nil
	}
	if c.AccessKey == "" || c.SecretKey == "" {
		return fmt.Errorf("HERO_S3_ACCESS_KEY and HERO_S3_SECRET_KEY are required when HERO_S3_ENDPOINT is set")
	}
	return nil
}

// Object is the metadata returned by the store.
type Object struct {
	Key         string
	URI         string
	ETag        string
	ContentType string
	Size        int64
}

// Store is the artifact port. The S3 implementation is the only production
// implementation; tests use an in-memory fake.
type Store interface {
	EnsureBucket(ctx context.Context) error
	PresignPut(ctx context.Context, key string, expiry time.Duration) (string, error)
	PresignGet(ctx context.Context, key string, expiry time.Duration) (string, error)
	Stat(ctx context.Context, key string) (Object, error)
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) (Object, error)
	Get(ctx context.Context, key string) (io.ReadCloser, Object, error)
}

// Key builds a flat, validated object key under tasks/<taskID>/.
func Key(taskID, name string) (string, error) {
	if !keySegment.MatchString(taskID) {
		return "", fmt.Errorf("invalid task id %q", taskID)
	}
	if !keySegment.MatchString(name) {
		return "", fmt.Errorf("invalid artifact name %q", name)
	}
	return "tasks/" + taskID + "/" + name, nil
}

// URI returns the canonical s3:// reference for an object.
func URI(bucket, key string) string {
	return "s3://" + bucket + "/" + key
}

func env(key, fallback string) string {
	if v, ok := lookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v, ok := lookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
