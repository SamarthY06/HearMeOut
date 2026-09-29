// Package events is a small client for the Centrifugo server HTTP API
// (publish + history). It speaks the modern /api/<method> endpoints with
// apikey auth, avoiding a heavyweight SDK dependency.
package events

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client talks to the Centrifugo server API.
type Client struct {
	baseURL string // e.g. http://centrifugo:8000/api
	apiKey  string
	http    *http.Client
}

// New builds a Centrifugo API client. baseURL should include the /api suffix.
func New(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: baseURL,
		apiKey:  apiKey,
		http:    &http.Client{Timeout: 5 * time.Second, Transport: newTransport()},
	}
}

// newTransport returns a pooled transport tuned for a high rate of small
// requests to ONE host (Centrifugo). The default transport keeps only 2 idle
// conns per host, so bursts of publishes open and tear down TCP conns and leak
// FDs into TIME_WAIT. MaxConnsPerHost bounds total conns; extra requests wait for
// a free conn within the client's 5s timeout.
func newTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 100
	t.MaxIdleConnsPerHost = 100
	t.MaxConnsPerHost = 32
	t.IdleConnTimeout = 90 * time.Second
	t.TLSHandshakeTimeout = 10 * time.Second
	return t
}

// Publication is a single message read from channel history.
type Publication struct {
	Data   json.RawMessage `json:"data"`
	Offset uint64          `json:"offset"`
}

type apiError struct {
	Code    uint32 `json:"code"`
	Message string `json:"message"`
}

// Publish sends data to a Centrifugo channel for real-time fan-out.
func (c *Client) Publish(ctx context.Context, channel string, data json.RawMessage) error {
	req := map[string]any{"channel": channel, "data": data}
	var resp struct {
		Error *apiError `json:"error"`
	}
	if err := c.call(ctx, "publish", req, &resp); err != nil {
		return err
	}
	if resp.Error != nil {
		return fmt.Errorf("events: publish: %s (%d)", resp.Error.Message, resp.Error.Code)
	}
	return nil
}

// History returns up to limit recent publications for a channel (oldest first).
func (c *Client) History(ctx context.Context, channel string, limit int) ([]Publication, error) {
	req := map[string]any{"channel": channel, "limit": limit}
	var resp struct {
		Result struct {
			Publications []Publication `json:"publications"`
		} `json:"result"`
		Error *apiError `json:"error"`
	}
	if err := c.call(ctx, "history", req, &resp); err != nil {
		return nil, err
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("events: history: %s (%d)", resp.Error.Message, resp.Error.Code)
	}
	return resp.Result.Publications, nil
}

func (c *Client) call(ctx context.Context, method string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("events: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/"+method, bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("events: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "apikey "+c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("events: do: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("events: %s status %d: %s", method, resp.StatusCode, string(raw))
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("events: decode: %w", err)
	}
	return nil
}
