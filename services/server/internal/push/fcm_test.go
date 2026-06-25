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
	data, ok := m["data"].(map[string]string)
	if !ok {
		t.Fatalf("data not map[string]string: %T", m["data"])
	}
	if data["type"] != "incoming_call" || data["sessionId"] != "sess-1" ||
		data["callerAlias"] != "Calm River 1" || data["expiresInSec"] != "20" {
		t.Errorf("unexpected data payload: %v", data)
	}
}
