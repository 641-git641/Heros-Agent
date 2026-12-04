package config

import (
	"testing"
	"time"

	"github.com/641-git641/Hero-Agent/internal/task"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("HERO_HTTP_ADDR", "")
	t.Setenv("GITHUB_APP_WEBHOOK_SECRET", "")
	t.Setenv("TEMPORAL_ADDRESS", "")
	t.Setenv("TEMPORAL_NAMESPACE", "")
	t.Setenv("HERO_TASK_QUEUE", "")
	t.Setenv("HERO_WEBHOOK_START_TIMEOUT", "")

	cfg := Load()

	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.TemporalAddress != "127.0.0.1:7233" {
		t.Errorf("TemporalAddress = %q, want 127.0.0.1:7233", cfg.TemporalAddress)
	}
	if cfg.TemporalNamespace != "default" {
		t.Errorf("TemporalNamespace = %q, want default", cfg.TemporalNamespace)
	}
	if cfg.TemporalTaskQueue != task.TaskQueue {
		t.Errorf("TemporalTaskQueue = %q, want %q", cfg.TemporalTaskQueue, task.TaskQueue)
	}
	if cfg.WebhookStartTimeout != 5*time.Second {
		t.Errorf("WebhookStartTimeout = %v, want 5s", cfg.WebhookStartTimeout)
	}
	if err := cfg.ValidateWebhook(); err == nil {
		t.Error("ValidateWebhook() = nil, want an error when the secret is missing")
	}
}

func TestLoadFromEnv(t *testing.T) {
	t.Setenv("HERO_HTTP_ADDR", ":9090")
	t.Setenv("GITHUB_APP_WEBHOOK_SECRET", "secret")
	t.Setenv("TEMPORAL_ADDRESS", "temporal:7233")
	t.Setenv("TEMPORAL_NAMESPACE", "heros")
	t.Setenv("HERO_TASK_QUEUE", "custom-queue")
	t.Setenv("HERO_WEBHOOK_START_TIMEOUT", "3s")

	cfg := Load()

	if cfg.HTTPAddr != ":9090" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.TemporalAddress != "temporal:7233" {
		t.Errorf("TemporalAddress = %q", cfg.TemporalAddress)
	}
	if cfg.TemporalNamespace != "heros" {
		t.Errorf("TemporalNamespace = %q", cfg.TemporalNamespace)
	}
	if cfg.TemporalTaskQueue != "custom-queue" {
		t.Errorf("TemporalTaskQueue = %q", cfg.TemporalTaskQueue)
	}
	if cfg.WebhookStartTimeout != 3*time.Second {
		t.Errorf("WebhookStartTimeout = %v", cfg.WebhookStartTimeout)
	}
	if err := cfg.ValidateWebhook(); err != nil {
		t.Errorf("ValidateWebhook() = %v, want nil", err)
	}
}

func TestInvalidDurationFallsBack(t *testing.T) {
	t.Setenv("HERO_WEBHOOK_START_TIMEOUT", "not-a-duration")

	if got := Load().WebhookStartTimeout; got != 5*time.Second {
		t.Errorf("WebhookStartTimeout = %v, want the 5s fallback", got)
	}
}
