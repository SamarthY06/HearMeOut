package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// XClient calls the RazorpayX Payouts API (money-out). Auth reuses the Razorpay
// account's API key id/secret (RazorpayX shares the account's keys). The money
// leaves accountNumber, the source RazorpayX current account.
//
// A payout is created in three steps that we cache across payouts:
//  1. a Contact for the listener,
//  2. a Fund Account (their UPI VPA) under that contact,
//  3. the Payout itself from accountNumber to the fund account.
type XClient struct {
	keyID, keySecret string
	accountNumber    string
	baseURL          string
	http             *http.Client
}

// NewXClient builds a RazorpayX client. baseURL is overridable for tests
// (defaults to the shared Razorpay API host).
func NewXClient(keyID, keySecret, accountNumber, baseURL string) *XClient {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &XClient{
		keyID:         keyID,
		keySecret:     keySecret,
		accountNumber: accountNumber,
		baseURL:       baseURL,
		http:          &http.Client{Timeout: 20 * time.Second},
	}
}

// post issues an authenticated JSON POST and decodes the response into out.
// extraHeaders is applied after the defaults (used for the payout idempotency
// key). A non-2xx response is returned as an error carrying Razorpay's
// description so failures are actionable in logs.
func (c *XClient) post(ctx context.Context, path string, body any, out any, extraHeaders map[string]string) error {
	buf, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	req.SetBasicAuth(c.keyID, c.keySecret)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("razorpayx: POST %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Description string `json:"description"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("razorpayx: POST %s: status %d: %s", path, resp.StatusCode, e.Error.Description)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("razorpayx: decode %s: %w", path, err)
		}
	}
	return nil
}

// EnsureFundAccount returns a RazorpayX fund_account_id for the listener's UPI
// VPA, creating the Contact and Fund Account only when we don't already have
// them cached. contactID / fundAccountID are the caller's previously stored ids
// ("" if none); the returned pair is what the caller should persist.
//
// contactRef uniquely identifies the listener (their account id) so a re-created
// contact maps back to the same person.
func (c *XClient) EnsureFundAccount(ctx context.Context, contactRef, name, upi, contactID, fundAccountID string) (string, string, error) {
	// Already have both — nothing to do.
	if contactID != "" && fundAccountID != "" {
		return contactID, fundAccountID, nil
	}
	if contactID == "" {
		var contact struct {
			ID string `json:"id"`
		}
		if err := c.post(ctx, "/v1/contacts", map[string]any{
			"name":         contactDisplayName(name),
			"type":         "vendor",
			"reference_id": contactRef,
		}, &contact, nil); err != nil {
			return "", "", err
		}
		contactID = contact.ID
	}
	var fa struct {
		ID string `json:"id"`
	}
	if err := c.post(ctx, "/v1/fund_accounts", map[string]any{
		"contact_id":   contactID,
		"account_type": "vpa",
		"vpa":          map[string]string{"address": upi},
	}, &fa, nil); err != nil {
		// Return the contact we created so it is cached even though the fund
		// account failed (avoids a duplicate contact on the next attempt).
		return contactID, "", err
	}
	return contactID, fa.ID, nil
}

// CreatePayout initiates a UPI payout from the source account to fundAccountID.
// idemKey dedupes retries via RazorpayX's X-Payout-Idempotency header, so a
// re-run after a timeout never double-pays. Returns the payout id (pout_...) and
// its current status (queued|pending|processing|processed|reversed|failed|...).
func (c *XClient) CreatePayout(ctx context.Context, idemKey, fundAccountID string, amountPaise int64, refID, narration string) (string, string, error) {
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	err := c.post(ctx, "/v1/payouts", map[string]any{
		"account_number":       c.accountNumber,
		"fund_account_id":      fundAccountID,
		"amount":               amountPaise,
		"currency":             "INR",
		"mode":                 "UPI",
		"purpose":              "payout",
		"queue_if_low_balance": true,
		"reference_id":         refID,
		"narration":            narration,
	}, &out, map[string]string{"X-Payout-Idempotency": idemKey})
	if err != nil {
		return "", "", err
	}
	return out.ID, out.Status, nil
}

// contactDisplayName keeps the contact name within RazorpayX's constraints
// (non-empty, trimmed). Falls back to a generic label for blank aliases.
func contactDisplayName(name string) string {
	if len(name) == 0 {
		return "HearMeOut Listener"
	}
	if len(name) > 50 {
		return name[:50]
	}
	return name
}

// PayoutWebhookEvent mirrors the RazorpayX payout webhook envelope. Only the
// fields we act on are modeled.
type PayoutWebhookEvent struct {
	Event   string `json:"event"` // payout.processed | payout.reversed | payout.failed | ...
	Payload struct {
		Payout struct {
			Entity PayoutEntity `json:"entity"`
		} `json:"payout"`
	} `json:"payload"`
}

// PayoutEntity is the RazorpayX payout object from a webhook snapshot.
type PayoutEntity struct {
	ID          string `json:"id"`     // pout_...
	Status      string `json:"status"` // processed | reversed | failed | ...
	Amount      int64  `json:"amount"`
	ReferenceID string `json:"reference_id"`
}
