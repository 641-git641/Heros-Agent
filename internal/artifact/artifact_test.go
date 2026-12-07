package artifact

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		taskID  string
		file    string
		want    string
		wantErr bool
	}{
		{name: "valid", taskID: "delivery-1", file: "patch.diff", want: "tasks/delivery-1/patch.diff"},
		{name: "valid dotted", taskID: "a.b_c-1", file: "run.log", want: "tasks/a.b_c-1/run.log"},
		{name: "empty task", taskID: "", file: "patch.diff", wantErr: true},
		{name: "slash in task", taskID: "a/b", file: "patch.diff", wantErr: true},
		{name: "dot dot in task", taskID: "..", file: "patch.diff", wantErr: true},
		{name: "empty file", taskID: "delivery-1", file: "", wantErr: true},
		{name: "slash in file", taskID: "delivery-1", file: "logs/run.log", wantErr: true},
		{name: "dot dot in file", taskID: "delivery-1", file: "..", wantErr: true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Key(tt.taskID, tt.file)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Key(%q, %q) = %q, want error", tt.taskID, tt.file, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Key(%q, %q) error: %v", tt.taskID, tt.file, err)
			}
			if got != tt.want {
				t.Fatalf("Key(%q, %q) = %q, want %q", tt.taskID, tt.file, got, tt.want)
			}
		})
	}
}

func TestURI(t *testing.T) {
	t.Parallel()
	if got, want := URI("heros-artifacts", "tasks/t1/patch.diff"), "s3://heros-artifacts/tasks/t1/patch.diff"; got != want {
		t.Fatalf("URI = %q, want %q", got, want)
	}
}

func TestLoadConfig(t *testing.T) {
	t.Setenv("HERO_S3_ENDPOINT", "seaweedfs:8333")
	t.Setenv("HERO_S3_ACCESS_KEY", "heros")
	t.Setenv("HERO_S3_SECRET_KEY", "secret")
	t.Setenv("HERO_S3_BUCKET", "artifacts")
	t.Setenv("HERO_S3_USE_SSL", "true")
	t.Setenv("HERO_S3_REGION", "local")

	cfg := LoadConfig()
	if cfg.Endpoint != "seaweedfs:8333" || cfg.AccessKey != "heros" || cfg.SecretKey != "secret" {
		t.Fatalf("unexpected credentials config: %+v", cfg)
	}
	if cfg.Bucket != "artifacts" || !cfg.UseSSL || cfg.Region != "local" {
		t.Fatalf("unexpected bucket config: %+v", cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
}

func TestConfigDisabledIsValid(t *testing.T) {
	t.Setenv("HERO_S3_ENDPOINT", "")
	cfg := LoadConfig()
	if cfg.Enabled() {
		t.Fatal("empty endpoint must disable storage")
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("disabled config should be valid, got %v", err)
	}
}

func TestConfigRequiresCredentials(t *testing.T) {
	cfg := Config{Endpoint: "s3:8333", Bucket: "b"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() = nil, want credentials error")
	}
}

func TestS3Integration(t *testing.T) {
	endpoint := os.Getenv("HERO_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("set HERO_TEST_S3_ENDPOINT and credentials to run the S3 integration test")
	}
	cfg := Config{
		Endpoint:  endpoint,
		AccessKey: os.Getenv("HERO_TEST_S3_ACCESS_KEY"),
		SecretKey: os.Getenv("HERO_TEST_S3_SECRET_KEY"),
		Bucket:    envOr("HERO_TEST_S3_BUCKET", "heros-test"),
		UseSSL:    os.Getenv("HERO_TEST_S3_USE_SSL") == "true",
		Region:    envOr("HERO_TEST_S3_REGION", "us-east-1"),
	}
	store, err := NewS3Store(cfg)
	if err != nil {
		t.Fatalf("NewS3Store: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := store.EnsureBucket(ctx); err != nil {
		t.Fatalf("EnsureBucket: %v", err)
	}

	key, err := Key("delivery-"+time.Now().Format("20060102150405"), "patch.diff")
	if err != nil {
		t.Fatalf("Key: %v", err)
	}
	body := "diff --git a/a b/a\n"
	obj, err := store.Put(ctx, key, strings.NewReader(body), int64(len(body)), "text/plain")
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if obj.URI == "" || obj.Size == 0 {
		t.Fatalf("Put object = %+v", obj)
	}

	rc, got, err := store.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != body {
		t.Fatalf("body = %q, want %q", data, body)
	}
	if got.Size != int64(len(body)) {
		t.Fatalf("size = %d, want %d", got.Size, len(body))
	}

	putURL, err := store.PresignPut(ctx, key, time.Minute)
	if err != nil || putURL == "" {
		t.Fatalf("PresignPut = %q, %v", putURL, err)
	}
	getURL, err := store.PresignGet(ctx, key, time.Minute)
	if err != nil || getURL == "" {
		t.Fatalf("PresignGet = %q, %v", getURL, err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
