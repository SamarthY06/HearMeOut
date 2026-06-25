package calls

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

func TestHTTP_CallToken(t *testing.T) {
	seeker, listener := uuid.New(), uuid.New()
	sid := uuid.New()

	issuer := auth.NewTokenIssuer("test-key")
	authSvc := auth.NewService(auth.NewRepo(nil), nil, issuer, "hmac")
	svc := newSvc(lookupOf(SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}, nil), &fakePub{})
	h := NewHandler(svc, authSvc.Middleware())
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	mint := func(id uuid.UUID) string {
		p, err := issuer.Issue(id, "seeker", "Calm River 1")
		if err != nil {
			t.Fatalf("mint: %v", err)
		}
		return p.AccessToken
	}

	url := ts.URL + "/v1/sessions/" + sid.String() + "/call-token"

	// member -> 200 with token + ICE
	code, body := post(t, url, mint(seeker))
	if code != http.StatusOK {
		t.Fatalf("member call-token = %d, want 200", code)
	}
	if body["token"] == "" || body["livekit_url"] == "" {
		t.Errorf("missing token/url in response: %v", body)
	}
	if body["ice_transport_policy"] != "relay" {
		t.Errorf("ice policy = %v, want relay", body["ice_transport_policy"])
	}

	// non-member -> 403
	if code, _ := post(t, url, mint(uuid.New())); code != http.StatusForbidden {
		t.Errorf("non-member = %d, want 403", code)
	}

	// unauthenticated -> 401
	if code, _ := post(t, url, ""); code != http.StatusUnauthorized {
		t.Errorf("unauth = %d, want 401", code)
	}
}

func post(t *testing.T, url, token string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}
