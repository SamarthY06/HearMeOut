package safety

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestLocalScanner_ParsesVerdict drives the scanner against a mock analysis
// service shaped like the real /moderate contract.
func TestLocalScanner_ParsesVerdict(t *testing.T) {
	var gotAuth, gotPath string
	var gotText string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		var req moderateRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotText = req.Text
		_ = json.NewEncoder(w).Encode(moderateResponse{
			Flagged: true, Categories: []string{CatAbuse}, Severity: 3,
			Action: ActionTerminate, Rationale: "abusive", Model: "qwen2.5-1.5b",
		})
	}))
	defer srv.Close()

	s := NewLocalScanner(srv.URL, "sekret", nil, nil, 0)
	v, err := s.Scan(context.Background(), "you are worthless", nil)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if gotPath != "/moderate" {
		t.Errorf("path = %q, want /moderate", gotPath)
	}
	if gotAuth != "Bearer sekret" {
		t.Errorf("auth = %q, want Bearer sekret", gotAuth)
	}
	if gotText != "you are worthless" {
		t.Errorf("text = %q", gotText)
	}
	if !v.Flagged || v.Action != ActionTerminate || v.Model != "qwen2.5-1.5b" {
		t.Errorf("verdict = %+v", v)
	}
}

// When the analysis service returns no explicit action, the server re-derives it
// from categories+severity (policy stays server-authoritative).
func TestLocalScanner_DerivesActionWhenAbsent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(moderateResponse{
			Flagged: true, Categories: []string{CatSelfHarm}, Severity: 3, // no Action
		})
	}))
	defer srv.Close()
	v, err := NewLocalScanner(srv.URL, "", nil, nil, 0).Scan(context.Background(), "i want to end it", nil)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if v.Action != ActionCrisis {
		t.Errorf("self_harm must map to crisis, got %q", v.Action)
	}
}

// On an analysis-plane outage the scanner degrades to its fallback rather than
// silently allowing everything.
func TestLocalScanner_FallsBackOnOutage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	s := NewLocalScanner(srv.URL, "", NewRuleScanner(), nil, 0)
	// The rule scanner flags this scam text — proving the fallback ran.
	v, _ := s.Scan(context.Background(), "send money to claim your guaranteed lottery prize now", nil)
	if !v.Flagged {
		t.Errorf("expected fallback rule scanner to flag; got %+v", v)
	}
	if v.Model != "rules" {
		t.Errorf("expected fallback model 'rules', got %q", v.Model)
	}
}

// With no fallback configured, an outage fails safe (allow) but returns the
// error so the async worker retries.
func TestLocalScanner_NoFallbackFailsSafeWithError(t *testing.T) {
	s := NewLocalScanner("http://127.0.0.1:1", "", nil, nil, 1*time.Second) // unreachable
	v, err := s.Scan(context.Background(), "hello", nil)
	if err == nil {
		t.Error("expected an error on unreachable service (so the queue retries)")
	}
	if v.Action != ActionAllow {
		t.Errorf("fail-safe verdict should allow, got %q", v.Action)
	}
}
