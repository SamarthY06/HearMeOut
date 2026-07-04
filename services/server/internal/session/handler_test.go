package session

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/hearmeout/hearmeout/services/server/internal/profile"
	"github.com/jackc/pgx/v5/pgxpool"
)

// httpFixture wires the session handler behind real auth middleware against the
// live test deps, returning a server, the pool, and a token-minting helper.
func httpFixture(t *testing.T) (*httptest.Server, *pgxpool.Pool, func(id uuid.UUID, role string) string) {
	pool, rdb := testDeps(t)
	issuer := auth.NewTokenIssuer("test-key")
	authSvc := auth.NewService(
		auth.NewRepo(pool),
		auth.NewOTPService(rdb, auth.NewMockSMSSender(nil), ""),
		issuer, "test-hmac",
	)
	svc := NewService(NewRepo(pool), NewMatcher(rdb), profile.NewRepo(pool), nil)
	h := NewHandler(svc, authSvc.Middleware(), nil, nil, profile.NewRepo(pool))
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	mint := func(id uuid.UUID, role string) string {
		pair, err := issuer.Issue(id, role, "alias")
		if err != nil {
			t.Fatalf("mint token: %v", err)
		}
		return pair.AccessToken
	}
	return ts, pool, mint
}

func do(t *testing.T, method, url, token string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, url, rdr)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	return resp, out
}

func TestHTTP_SessionLifecycleAndRoles(t *testing.T) {
	ts, pool, mint := httpFixture(t)

	listener := makeAccount(t, pool, "listener", "Gentle Cloud 7")
	seeker := makeAccount(t, pool, "seeker", "Calm River 8")
	listenerTok := mint(listener, "listener")
	seekerTok := mint(seeker, "seeker")

	// capability enforcement: a non-listener account cannot set availability
	if resp, _ := do(t, http.MethodPost, ts.URL+"/v1/listener/availability", seekerTok, map[string]bool{"available": true}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("non-listener availability = %d, want 403", resp.StatusCode)
	}
	// dual-mode: a listener-capable account may also seek; with an empty pool
	// it just finds nobody (503), not forbidden.
	if resp, _ := do(t, http.MethodPost, ts.URL+"/v1/sessions", listenerTok, map[string]string{"mode": "chat"}); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("listener-as-seeker request with empty pool = %d, want 503", resp.StatusCode)
	}

	// no listeners yet -> 503
	if resp, _ := do(t, http.MethodPost, ts.URL+"/v1/sessions", seekerTok, map[string]string{"mode": "chat"}); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("request with empty pool = %d, want 503", resp.StatusCode)
	}

	// listener goes available
	if resp, _ := do(t, http.MethodPost, ts.URL+"/v1/listener/availability", listenerTok, map[string]bool{"available": true}); resp.StatusCode != http.StatusOK {
		t.Fatalf("availability = %d, want 200", resp.StatusCode)
	}

	// seeker starts a search -> 202 with a request id (no session yet)
	resp, out := do(t, http.MethodPost, ts.URL+"/v1/sessions", seekerTok, map[string]string{"mode": "chat"})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("request = %d, want 202", resp.StatusCode)
	}
	requestID, _ := out["request_id"].(string)
	if requestID == "" {
		t.Fatalf("missing request_id in %v", out)
	}

	// listener accepts the offer -> 201 with the live session
	resp, out = do(t, http.MethodPost, ts.URL+"/v1/requests/"+requestID+"/accept", listenerTok, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("accept = %d, want 201", resp.StatusCode)
	}
	// The accepting listener's counterpart alias is the seeker.
	if out["listener_alias"] != "Calm River 8" {
		t.Errorf("counterpart alias = %v, want Calm River 8", out["listener_alias"])
	}
	sess := out["session"].(map[string]any)
	sessionID := sess["id"].(string)

	// end the session
	if resp, _ := do(t, http.MethodPost, ts.URL+"/v1/sessions/"+sessionID+"/end", seekerTok, nil); resp.StatusCode != http.StatusOK {
		t.Errorf("end = %d, want 200", resp.StatusCode)
	}

	// connections lists the listener
	resp, out = do(t, http.MethodGet, ts.URL+"/v1/connections", seekerTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("connections = %d, want 200", resp.StatusCode)
	}
	conns := out["connections"].([]any)
	if len(conns) != 1 {
		t.Errorf("connections len = %d, want 1", len(conns))
	}

	// unauthenticated request -> 401
	if resp, _ := do(t, http.MethodGet, ts.URL+"/v1/connections", "", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("no-token connections = %d, want 401", resp.StatusCode)
	}
}
