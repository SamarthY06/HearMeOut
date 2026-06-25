package calls

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type fakePub struct {
	channels []string
	datas    [][]byte
}

func (f *fakePub) Publish(_ context.Context, channel string, data json.RawMessage) error {
	f.channels = append(f.channels, channel)
	f.datas = append(f.datas, data)
	return nil
}

func lookupOf(info SessionInfo, err error) SessionLookupFunc {
	return func(context.Context, uuid.UUID) (SessionInfo, error) { return info, err }
}

func newSvc(lookup SessionLookup, pub Publisher) *Service {
	return NewService(
		NewLiveKitMinter("devkey", "devsecret0000000000000000000000000000"),
		"ws://livekit:7880", "turn.localhost", "turnsecret",
		lookup, pub, nil,
	)
}

type fakeWaker struct {
	calls   int
	callees []uuid.UUID
}

func (f *fakeWaker) Wake(_ context.Context, callee, _ uuid.UUID, _ string) {
	f.calls++
	f.callees = append(f.callees, callee)
}

func TestGetCallToken_SeekerWakesListenerPush(t *testing.T) {
	seeker, listener := uuid.New(), uuid.New()
	waker := &fakeWaker{}
	svc := NewService(
		NewLiveKitMinter("devkey", "devsecret0000000000000000000000000000"),
		"ws://livekit:7880", "turn.localhost", "turnsecret",
		lookupOf(SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}, nil),
		&fakePub{}, waker,
	)

	// seeker calling -> wake the listener
	if _, err := svc.GetCallToken(context.Background(), uuid.New(), seeker, "Calm River 1"); err != nil {
		t.Fatalf("seeker GetCallToken: %v", err)
	}
	if waker.calls != 1 || waker.callees[0] != listener {
		t.Fatalf("wake calls=%d callees=%v, want 1 wake to listener", waker.calls, waker.callees)
	}

	// listener fetching token -> no wake
	if _, err := svc.GetCallToken(context.Background(), uuid.New(), listener, "x"); err != nil {
		t.Fatalf("listener GetCallToken: %v", err)
	}
	if waker.calls != 1 {
		t.Errorf("wake calls=%d, want still 1 (listener must not wake)", waker.calls)
	}
}

func TestGetCallToken_SeekerRingsListener(t *testing.T) {
	seeker, listener := uuid.New(), uuid.New()
	sid := uuid.New()
	pub := &fakePub{}
	svc := newSvc(lookupOf(SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}, nil), pub)

	tok, err := svc.GetCallToken(context.Background(), sid, seeker, "Calm River 1")
	if err != nil {
		t.Fatalf("GetCallToken: %v", err)
	}
	if tok.Token == "" {
		t.Error("empty livekit token")
	}
	if tok.Room != sid.String() {
		t.Errorf("room = %s, want %s", tok.Room, sid)
	}
	if tok.IceTransportPolicy != "relay" {
		t.Errorf("ice policy = %s, want relay", tok.IceTransportPolicy)
	}
	if len(tok.IceServers) != 1 || len(tok.IceServers[0].URLs) != 3 {
		t.Errorf("unexpected ICE servers: %+v", tok.IceServers)
	}
	// ring published to the listener's user channel
	if len(pub.channels) != 1 || pub.channels[0] != "user:"+listener.String() {
		t.Fatalf("ring channels = %v, want [user:%s]", pub.channels, listener)
	}
	var ring map[string]any
	_ = json.Unmarshal(pub.datas[0], &ring)
	if ring["type"] != "ring" || ring["seekerAlias"] != "Calm River 1" {
		t.Errorf("unexpected ring payload: %v", ring)
	}
}

func TestGetCallToken_ListenerNoRing(t *testing.T) {
	seeker, listener := uuid.New(), uuid.New()
	pub := &fakePub{}
	svc := newSvc(lookupOf(SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}, nil), pub)

	if _, err := svc.GetCallToken(context.Background(), uuid.New(), listener, "Gentle Cloud 2"); err != nil {
		t.Fatalf("GetCallToken: %v", err)
	}
	if len(pub.channels) != 0 {
		t.Errorf("listener fetching token should not ring; got %v", pub.channels)
	}
}

func TestGetCallToken_Errors(t *testing.T) {
	seeker, listener := uuid.New(), uuid.New()
	stranger := uuid.New()
	base := SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}

	cases := []struct {
		name    string
		info    SessionInfo
		lookErr error
		user    uuid.UUID
		wantErr error
	}{
		{"non-member", base, nil, stranger, ErrNotMember},
		{"not a call", SessionInfo{Seeker: seeker, Listener: listener, Mode: "chat", Status: "active"}, nil, seeker, ErrNotCall},
		{"not active", SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "ended"}, nil, seeker, ErrNotActive},
		{"not found", SessionInfo{}, ErrSessionNotFound, seeker, ErrSessionNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newSvc(lookupOf(tc.info, tc.lookErr), &fakePub{})
			_, err := svc.GetCallToken(context.Background(), uuid.New(), tc.user, "x")
			if err != tc.wantErr {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestGetCallToken_URLAndIdentity(t *testing.T) {
	seeker, listener := uuid.New(), uuid.New()
	svc := newSvc(lookupOf(SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}, nil), &fakePub{})
	tok, err := svc.GetCallToken(context.Background(), uuid.New(), seeker, "alias")
	if err != nil {
		t.Fatal(err)
	}
	if tok.LiveKitURL != "ws://livekit:7880" {
		t.Errorf("livekit url = %s", tok.LiveKitURL)
	}
	// ICE username is "<exp>:<sessionId>"
	if !strings.Contains(tok.IceServers[0].Username, ":") {
		t.Errorf("ICE username malformed: %s", tok.IceServers[0].Username)
	}
}
