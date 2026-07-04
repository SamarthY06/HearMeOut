package realtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

func TestHTTP_RealtimeFlow(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()

	issuer := auth.NewTokenIssuer("test-key")
	authSvc := auth.NewService(
		auth.NewRepo(nil), // repo unused by the auth middleware (Parse-only path)
		auth.NewOTPService(rdb, auth.NewMockSMSSender(nil), ""),
		issuer, "hmac",
	)
	svc := NewService(NewTokenMinter("centsecret"), NewChatStore(rdb), &fakePublisher{}, memberOf(seeker, listener))
	h := NewHandler(svc, authSvc.Middleware())
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	mint := func(id uuid.UUID, role string) string {
		p, err := issuer.Issue(id, role, "Calm River 1")
		if err != nil {
			t.Fatalf("mint: %v", err)
		}
		return p.AccessToken
	}
	seekerTok := mint(seeker, "seeker")
	sid := uuid.New()

	// connection token
	if code, _ := call(t, http.MethodPost, ts.URL+"/v1/rt/token", seekerTok, nil); code != http.StatusOK {
		t.Errorf("rt/token = %d, want 200", code)
	}
	// subscribe to own session channel -> 200
	if code, _ := call(t, http.MethodPost, ts.URL+"/v1/rt/subscribe", seekerTok, map[string]string{"channel": "session:" + sid.String()}); code != http.StatusOK {
		t.Errorf("subscribe session = %d, want 200", code)
	}
	// subscribe to another user's channel -> 403
	if code, _ := call(t, http.MethodPost, ts.URL+"/v1/rt/subscribe", seekerTok, map[string]string{"channel": "user:" + listener.String()}); code != http.StatusForbidden {
		t.Errorf("subscribe other user = %d, want 403", code)
	}
	// send a message -> 201
	code, body := call(t, http.MethodPost, ts.URL+"/v1/sessions/"+sid.String()+"/messages", seekerTok, map[string]string{"body": "hello", "client_msg_id": "c1"})
	if code != http.StatusCreated {
		t.Fatalf("send = %d, want 201", code)
	}
	if body["body"] != "hello" {
		t.Errorf("echoed body = %v, want hello", body["body"])
	}
	// non-member send -> 403
	strangerTok := mint(uuid.New(), "seeker")
	if code, _ := call(t, http.MethodPost, ts.URL+"/v1/sessions/"+sid.String()+"/messages", strangerTok, map[string]string{"body": "x"}); code != http.StatusForbidden {
		t.Errorf("stranger send = %d, want 403", code)
	}
	// history -> 200 with one message
	code, body = call(t, http.MethodGet, ts.URL+"/v1/sessions/"+sid.String()+"/messages", seekerTok, nil)
	if code != http.StatusOK {
		t.Fatalf("history = %d, want 200", code)
	}
	if msgs, ok := body["messages"].([]any); !ok || len(msgs) != 1 {
		t.Errorf("history messages = %v, want 1", body["messages"])
	}
	// unauthenticated -> 401
	if code, _ := call(t, http.MethodPost, ts.URL+"/v1/rt/token", "", nil); code != http.StatusUnauthorized {
		t.Errorf("no-token rt/token = %d, want 401", code)
	}
}

func call(t *testing.T, method, url, token string, payload any) (int, map[string]any) {
	t.Helper()
	var r *bytes.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		r = bytes.NewReader(b)
	} else {
		r = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, url, r)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}
