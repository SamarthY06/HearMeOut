package push

import "testing"

func TestBuildFCMMessage(t *testing.T) {
	p := CallPush{Type: "incoming_call", SessionID: "sess-1", CallerAlias: "Calm River 1", ExpiresInSec: 20}
	msg := buildFCMMessage("device-tok", p)

	m, ok := msg["message"].(map[string]any)
	if !ok {
		t.Fatalf("message not a map: %T", msg["message"])
	}
	if m["token"] != "device-tok" {
		t.Errorf("token = %v, want device-tok", m["token"])
	}
	android, ok := m["android"].(map[string]any)
	if !ok || android["priority"] != "high" {
		t.Errorf("android priority not high: %v", m["android"])
	}
	// A notification block must ride along so a backgrounded/killed Android app
	// still renders the incoming call in the system tray (not just the data payload).
	notif, ok := m["notification"].(map[string]string)
	if !ok {
		t.Fatalf("notification not map[string]string: %T", m["notification"])
	}
	if notif["title"] != "Incoming call" || notif["body"] != "Calm River 1 wants to talk" {
		t.Errorf("unexpected notification block: %v", notif)
	}
	data, ok := m["data"].(map[string]string)
	if !ok {
		t.Fatalf("data not map[string]string: %T", m["data"])
	}
	if data["type"] != "incoming_call" || data["sessionId"] != "sess-1" ||
		data["callerAlias"] != "Calm River 1" || data["expiresInSec"] != "20" {
		t.Errorf("unexpected data payload: %v", data)
	}
}

// A routing-data notification (e.g. a match offer to a backgrounded listener)
// must carry a notification block AND its data payload AND high priority so a
// killed/backgrounded Android app wakes, renders it, and can route on the tap.
func TestBuildFCMNotify_WithData(t *testing.T) {
	n := Notification{
		Title: "Someone wants to talk",
		Body:  "A seeker is looking for a listener right now.",
		Data:  map[string]string{"type": "session.offered", "requestId": "req-9", "mode": "chat"},
	}
	msg := buildFCMNotify("device-tok", n)

	m, ok := msg["message"].(map[string]any)
	if !ok {
		t.Fatalf("message not a map: %T", msg["message"])
	}
	if m["token"] != "device-tok" {
		t.Errorf("token = %v, want device-tok", m["token"])
	}
	android, ok := m["android"].(map[string]any)
	if !ok || android["priority"] != "high" {
		t.Errorf("data notification must be high priority, got: %v", m["android"])
	}
	notif, ok := m["notification"].(map[string]string)
	if !ok || notif["title"] != "Someone wants to talk" {
		t.Errorf("unexpected notification block: %v", m["notification"])
	}
	data, ok := m["data"].(map[string]string)
	if !ok {
		t.Fatalf("data not map[string]string: %T", m["data"])
	}
	if data["type"] != "session.offered" || data["requestId"] != "req-9" || data["mode"] != "chat" {
		t.Errorf("unexpected data payload: %v", data)
	}
}

// A bodiless notification (no routing data) stays normal priority and carries no
// data block — the existing re-engagement/tray behaviour is unchanged.
func TestBuildFCMNotify_NoData(t *testing.T) {
	msg := buildFCMNotify("device-tok", Notification{Title: "Hi", Body: "Come back"})
	m := msg["message"].(map[string]any)
	android, ok := m["android"].(map[string]any)
	if !ok || android["priority"] != "normal" {
		t.Errorf("dataless notification should be normal priority, got: %v", m["android"])
	}
	if _, present := m["data"]; present {
		t.Errorf("dataless notification must not carry a data block: %v", m["data"])
	}
}
