// Package payments integrates Razorpay for wallet top-ups: order creation,
// Checkout signature verification, and webhook handling. All money lands in the
// wallet only after a signature-verified webhook (server-authoritative).
package payments

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const defaultBaseURL = "https://api.razorpay.com"

// VerifyWebhookSignature reports whether sig is a valid Razorpay webhook
// signature for rawBody: HMAC-SHA256(rawBody, webhookSecret), hex-encoded,
// compared in constant time. rawBody MUST be the exact bytes received — any
// re-marshaling changes the hash.
func VerifyWebhookSignature(rawBody []byte, sig, webhookSecret string) bool {
	mac := hmac.New(sha256.New, []byte(webhookSecret))
	mac.Write(rawBody)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(sig))
}

// VerifyPaymentSignature verifies the signature returned by Razorpay Checkout to
// the client: HMAC-SHA256("order_id|payment_id", keySecret), hex-encoded.
func VerifyPaymentSignature(orderID, paymentID, sig, keySecret string) bool {
	mac := hmac.New(sha256.New, []byte(keySecret))
	mac.Write([]byte(orderID + "|" + paymentID))
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(sig))
}

// WebhookEvent mirrors the Razorpay webhook envelope. Only the fields we act on
// are modeled; the rest of the snapshot is ignored.
type WebhookEvent struct {
	Entity  string `json:"entity"` // always "event"
	Event   string `json:"event"`  // e.g. "payment.captured"
	Payload struct {
		Payment struct {
			Entity PaymentEntity `json:"entity"`
		} `json:"payment"`
	} `json:"payload"`
	CreatedAt int64 `json:"created_at"`
}

// PaymentEntity is the Razorpay payment object from the webhook snapshot.
type PaymentEntity struct {
	ID       string `json:"id"`       // pay_...
	OrderID  string `json:"order_id"` // order_...
	Amount   int64  `json:"amount"`   // paise
	Currency string `json:"currency"`
	Status   string `json:"status"` // "captured"
	Method   string `json:"method"`
	Captured bool   `json:"captured"`
}

// Order is the subset of a Razorpay order we return to the client for Checkout.
type Order struct {
	ID       string `json:"id"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Status   string `json:"status"`
	Receipt  string `json:"receipt"`
}

// Client calls the Razorpay REST API.
type Client struct {
	keyID, keySecret string
	baseURL          string
	http             *http.Client
}

// NewClient builds a Razorpay API client. baseURL is overridable for tests.
func NewClient(keyID, keySecret, baseURL string) *Client {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Client{
		keyID:     keyID,
		keySecret: keySecret,
		baseURL:   baseURL,
		http:      &http.Client{Timeout: 15 * time.Second},
	}
}

// KeyID returns the public key id (safe to expose to the client for Checkout).
func (c *Client) KeyID() string { return c.keyID }

// CreateOrder creates a Razorpay order for amountPaise (INR). notes are attached
// for reconciliation (e.g. account id).
func (c *Client) CreateOrder(ctx context.Context, amountPaise int64, receipt string, notes map[string]string) (Order, error) {
	reqBody, _ := json.Marshal(map[string]any{
		"amount":   amountPaise,
		"currency": "INR",
		"receipt":  receipt,
		"notes":    notes,
		// Auto-capture on authorization so a successful payment immediately fires
		// payment.captured (which credits the wallet). Without this the payment
		// sits authorized/uncaptured and the wallet is never credited.
		"payment_capture": 1,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/orders", bytes.NewReader(reqBody))
	if err != nil {
		return Order{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(c.keyID, c.keySecret)

	resp, err := c.http.Do(req)
	if err != nil {
		return Order{}, fmt.Errorf("razorpay: create order: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Description string `json:"description"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return Order{}, fmt.Errorf("razorpay: create order: status %d: %s", resp.StatusCode, e.Error.Description)
	}
	var o Order
	if err := json.NewDecoder(resp.Body).Decode(&o); err != nil {
		return Order{}, fmt.Errorf("razorpay: decode order: %w", err)
	}
	return o, nil
}
