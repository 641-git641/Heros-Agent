// Command send-webhook posts a signed GitHub issues webhook to the local
// control plane. It is a smoke-test tool for the P0 loop and doubles as the
// bad-signature check.
//
// Usage:
//
//	go run ./scripts/send-webhook -delivery 11111111-1111-1111-1111-111111111111
//	go run ./scripts/send-webhook -delivery 11111111-1111-1111-1111-111111111111  # replay
//	go run ./scripts/send-webhook -bad-signature                                  # expect 400
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func main() {
	url := flag.String("url", "http://127.0.0.1:8080/webhooks/github", "control plane webhook URL")
	secret := flag.String("secret", os.Getenv("GITHUB_APP_WEBHOOK_SECRET"), "webhook secret (defaults to $GITHUB_APP_WEBHOOK_SECRET)")
	delivery := flag.String("delivery", "", "X-GitHub-Delivery value; generated when empty, reuse it to test dedupe")
	event := flag.String("event", "issues", "X-GitHub-Event value")
	action := flag.String("action", "opened", "issues action")
	repo := flag.String("repo", "acme/demo", "repository full name")
	number := flag.Int("number", 1, "issue number")
	title := flag.String("title", "Hero-Agent P0 smoke test", "issue title")
	sender := flag.String("sender", "heros-smoke", "sender login")
	badSignature := flag.Bool("bad-signature", false, "send an invalid X-Hub-Signature-256 to check rejection")
	flag.Parse()

	if *secret == "" {
		fail("webhook secret is required: pass -secret or set GITHUB_APP_WEBHOOK_SECRET")
	}
	if *delivery == "" {
		*delivery = randomDeliveryID()
	}

	payload := map[string]any{
		"action": *action,
		"issue": map[string]any{
			"number":   *number,
			"title":    *title,
			"html_url": fmt.Sprintf("https://github.com/%s/issues/%d", *repo, *number),
		},
		"repository": map[string]any{"full_name": *repo},
		"sender":     map[string]any{"login": *sender},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		fail("encode payload: %v", err)
	}

	mac := hmac.New(sha256.New, []byte(*secret))
	_, _ = mac.Write(body)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if *badSignature {
		signature = "sha256=0000000000000000000000000000000000000000000000000000000000000000"
	}

	req, err := http.NewRequest(http.MethodPost, *url, bytes.NewReader(body))
	if err != nil {
		fail("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", *event)
	req.Header.Set("X-GitHub-Delivery", *delivery)
	req.Header.Set("X-Hub-Signature-256", signature)
	req.Header.Set("User-Agent", "heros-send-webhook")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fail("post webhook: %v", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	fmt.Printf("delivery=%s\nstatus=%d\nbody=%s\n", *delivery, resp.StatusCode, bytes.TrimSpace(respBody))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		os.Exit(1)
	}
}

func randomDeliveryID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		fail("generate delivery ID: %v", err)
	}
	return "smoke-" + hex.EncodeToString(b[:])
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(2)
}
