package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Outcome describes what Roʻzgʻor did with a forwarded bank bot message.
type Outcome string

const (
	OutcomeDraftSent Outcome = "draft_sent"
	OutcomeDuplicate Outcome = "duplicate"
	OutcomeSkipped   Outcome = "skipped_unrecognized"
	OutcomeDryRun    Outcome = "dry_run"
	OutcomeUnknown   Outcome = "unknown" // a status this version does not know: taken as handled
)

// ErrUnauthorized means ROZGOR_INGEST_TOKEN was rejected (401) — retrying will not help.
var ErrUnauthorized = errors.New("rozgor rejected the ingest token (401 unauthorized)")

// ErrRefused means the server answered, but could not handle this message (such
// as a 500). Every other error means it is away for now: no connection, a proxy
// answering in its place during a deploy (404, 502–504), a rate limit.
var ErrRefused = errors.New("refused")

// errNotShown: the message was read, but its draft did not reach the chat
// ("parsed"): Telegram failed, or the bot is not ready yet — the first seconds
// after a deploy. Nothing keeps that draft, so the message is sent again; for a
// while only, as the bot may be off or blocked by its user (ErrRefused).
var errNotShown = fmt.Errorf("ingest %w: the draft did not reach the chat", ErrRefused)

// IngestClient pushes incoming bank notifications to POST /api/v1/ingest/bank.
// It never includes raw message text or the bearer token in returned errors.
type IngestClient struct {
	endpoint string
	token    string
	client   *http.Client
	retries  int
	backoff  time.Duration
}

func newIngestClient(baseURL, token string, client *http.Client) *IngestClient {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &IngestClient{
		endpoint: baseURL + "/api/v1/ingest/bank",
		token:    token,
		client:   client,
		retries:  3,
		backoff:  time.Second,
	}
}

func (c *IngestClient) Send(ctx context.Context, text string) (Outcome, error) {
	payload, err := json.Marshal(struct {
		Text string `json:"text"`
	}{Text: text})
	if err != nil {
		return "", errors.New("marshal ingest payload failed")
	}

	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if attempt > 0 {
			wait := c.backoff * time.Duration(1<<(attempt-1))
			if err := sleepCtx(ctx, wait); err != nil {
				return "", err
			}
		}
		out, retryAfter, retry, err := c.doOnce(ctx, payload)
		if err == nil {
			return out, nil
		}
		if errors.Is(err, ErrUnauthorized) || !retry {
			return "", err
		}
		lastErr = err
		if retryAfter > 0 && attempt < c.retries {
			if err := sleepCtx(ctx, retryAfter); err != nil {
				return "", err
			}
		}
	}
	return "", lastErr
}

func (c *IngestClient) doOnce(ctx context.Context, payload []byte) (Outcome, time.Duration, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", 0, false, errors.New("build ingest request failed")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.client.Do(req)
	if err != nil {
		// Never return raw transport error text if it might contain URLs or details.
		return "", 0, true, fmt.Errorf("ingest network error: %T", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))

	switch resp.StatusCode {
	case http.StatusOK:
		var res struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return "", 0, false, errors.New("ingest: invalid JSON response")
		}
		switch res.Status {
		case "draft_sent":
			return OutcomeDraftSent, 0, false, nil
		case "parsed":
			return "", 0, true, errNotShown
		case "duplicate":
			return OutcomeDuplicate, 0, false, nil
		default:
			return OutcomeUnknown, 0, false, nil
		}
	case http.StatusUnprocessableEntity:
		// Not a financial transaction (e.g. menu prompt, blocked card, ad, balance list).
		return OutcomeSkipped, 0, false, nil
	case http.StatusUnauthorized:
		return "", 0, false, ErrUnauthorized
	case http.StatusTooManyRequests:
		wait := parseRetryAfter(resp.Header.Get("Retry-After"))
		return "", wait, true, errors.New("ingest rate limited (429)")
	case http.StatusNotFound, http.StatusRequestTimeout, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "", 0, resp.StatusCode >= 500, fmt.Errorf("ingest unavailable: HTTP status %d", resp.StatusCode)
	default:
		return "", 0, resp.StatusCode >= 500, fmt.Errorf("ingest %w: HTTP status %d", ErrRefused, resp.StatusCode)
	}
}

func parseRetryAfter(h string) time.Duration {
	if h == "" {
		return 0
	}
	sec, err := strconv.Atoi(h)
	if err != nil || sec <= 0 {
		return 0
	}
	if sec > 60 {
		sec = 60
	}
	return time.Duration(sec) * time.Second
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
