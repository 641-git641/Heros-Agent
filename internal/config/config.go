// Package config loads control plane settings from environment variables.
//
// GitHub-related variable names follow go-githubapp's GITHUB_APP_* convention
// so existing GitHub App dashboards and .env files stay compatible.
package config

import (
	"fmt"
	"os"
	"time"

	"github.com/641-git641/Hero-Agent/internal/task"
)

const (
	defaultHTTPAddr          = ":8080"
	defaultTemporalAddress   = "127.0.0.1:7233"
	defaultTemporalNamespace = "default"
	defaultWebhookTimeout    = 5 * time.Second
	defaultDeliveryLease     = 2 * time.Minute
	defaultAgentAdapterURL   = "http://127.0.0.1:8090"
	defaultAgentTaskTimeout  = 5 * time.Minute
	defaultAgentdAddr        = ":8090"
	defaultAgentdTaskTimeout = 5 * time.Minute
)

// Config is the resolved control plane configuration.
type Config struct {
	// HTTPAddr is the listen address of the public control plane HTTP server.
	HTTPAddr string
	// GitHubWebhookSecret is the GitHub App webhook secret used to verify
	// X-Hub-Signature-256. Required by the HTTP entrypoint.
	GitHubWebhookSecret string
	// TemporalAddress is the Temporal frontend host:port.
	TemporalAddress string
	// TemporalNamespace is the Temporal namespace the workflows run in.
	TemporalNamespace string
	// TemporalTaskQueue is the task queue polled by cmd/worker.
	TemporalTaskQueue string
	// WebhookStartTimeout bounds how long a webhook handler waits for
	// Temporal to acknowledge a workflow start. GitHub times deliveries out
	// after 10s, so this must stay well below that.
	WebhookStartTimeout time.Duration
	// DatabaseURL is the Postgres ledger DSN. Empty disables the durable
	// ledger and falls back to Temporal-only dedupe (P0 behavior).
	DatabaseURL string
	// DeliveryLease is how long a claimed delivery is owned before another
	// request may retry it. It must exceed the webhook start timeout.
	DeliveryLease time.Duration
	// AgentAdapterURL is the data-plane adapter base URL.
	AgentAdapterURL string
	// AgentAdapterToken is the shared secret sent to the adapter. Empty is
	// acceptable only for local development.
	AgentAdapterToken string
	// AgentTaskTimeout bounds one adapter task from the worker's perspective.
	AgentTaskTimeout time.Duration
}

// AgentdConfig is the data-plane adapter configuration.
type AgentdConfig struct {
	Addr        string
	AuthToken   string
	Runtime     string
	TaskTimeout time.Duration
}

// Load reads the configuration from the environment and applies defaults.
// It does not fail on missing values that only some roles need; see
// ValidateWebhook.
func Load() Config {
	return Config{
		HTTPAddr:            envString("HERO_HTTP_ADDR", defaultHTTPAddr),
		GitHubWebhookSecret: os.Getenv("GITHUB_APP_WEBHOOK_SECRET"),
		TemporalAddress:     envString("TEMPORAL_ADDRESS", defaultTemporalAddress),
		TemporalNamespace:   envString("TEMPORAL_NAMESPACE", defaultTemporalNamespace),
		TemporalTaskQueue:   envString("HERO_TASK_QUEUE", task.TaskQueue),
		WebhookStartTimeout: envDuration("HERO_WEBHOOK_START_TIMEOUT", defaultWebhookTimeout),
		DatabaseURL:         os.Getenv("HERO_DATABASE_URL"),
		DeliveryLease:       envDuration("HERO_DELIVERY_LEASE", defaultDeliveryLease),
		AgentAdapterURL:     envString("HERO_AGENT_ADAPTER_URL", defaultAgentAdapterURL),
		AgentAdapterToken:   os.Getenv("HERO_AGENT_ADAPTER_TOKEN"),
		AgentTaskTimeout:    envDuration("HERO_AGENT_TASK_TIMEOUT", defaultAgentTaskTimeout),
	}
}

// LoadAgentd reads the data-plane adapter configuration.
func LoadAgentd() AgentdConfig {
	return AgentdConfig{
		Addr:        envString("HERO_AGENTD_ADDR", defaultAgentdAddr),
		AuthToken:   os.Getenv("HERO_AGENTD_AUTH_TOKEN"),
		Runtime:     envString("HERO_AGENTD_RUNTIME", "echo"),
		TaskTimeout: envDuration("HERO_AGENTD_TASK_TIMEOUT", defaultAgentdTaskTimeout),
	}
}

// ValidateWebhook fails closed when the secret required to verify webhook
// signatures is missing. The control plane must never accept unsigned
// deliveries.
func (c Config) ValidateWebhook() error {
	if c.GitHubWebhookSecret == "" {
		return fmt.Errorf("GITHUB_APP_WEBHOOK_SECRET must be set to verify webhook signatures")
	}
	return nil
}

func envString(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}
