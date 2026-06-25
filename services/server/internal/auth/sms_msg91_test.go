package auth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMSG91Sender_SendOTP(t *testing.T) {
	var gotAuthKey, gotContentType string
	var gotBody msg91Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthKey = r.Header.Get("authkey")
		gotContentType = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"type":"success"}`))
	}))
	defer srv.Close()

	s := NewMSG91Sender("auth-123", "tmpl-1", "HMEOUT")
	s.url = srv.URL

	if err := s.SendOTP(context.Background(), "+919812345678", "456123"); err != nil {
		t.Fatalf("SendOTP: %v", err)
	}
	if gotAuthKey != "auth-123" {
		t.Errorf("authkey = %q, want auth-123", gotAuthKey)
	}
	if gotContentType != "application/json" {
		t.Errorf("content-type = %q", gotContentType)
	}
	if gotBody.TemplateID != "tmpl-1" || gotBody.SenderID != "HMEOUT" {
		t.Errorf("template/sender mismatch: %+v", gotBody)
	}
	if len(gotBody.Recipients) != 1 {
		t.Fatalf("recipients = %d, want 1", len(gotBody.Recipients))
	}
	// '+' stripped, otp forwarded
	if gotBody.Recipients[0].Mobiles != "919812345678" || gotBody.Recipients[0].OTP != "456123" {
		t.Errorf("recipient mismatch: %+v", gotBody.Recipients[0])
	}
}

func TestMSG91Sender_ErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"bad template"}`))
	}))
	defer srv.Close()

	s := NewMSG91Sender("k", "t", "S")
	s.url = srv.URL
	if err := s.SendOTP(context.Background(), "+910000000000", "111111"); err == nil {
		t.Error("expected error on non-2xx status, got nil")
	}
}
