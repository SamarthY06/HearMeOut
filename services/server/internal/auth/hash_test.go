package auth

import "testing"

func TestValidPhone(t *testing.T) {
	cases := map[string]bool{
		"+919876543210": true,
		"+14155552671":  true,
		"9876543210":    false, // no +
		"+0123456789":   false, // leading 0 after +
		"+12":           false, // too short
		"":              false,
		"+abcdefgh10":   false,
	}
	for in, want := range cases {
		if got := ValidPhone(in); got != want {
			t.Errorf("ValidPhone(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestHashPhone_DeterministicAndKeyed(t *testing.T) {
	a := HashPhoneHex("secret1", "+919876543210")
	b := HashPhoneHex("secret1", "+919876543210")
	if a != b {
		t.Error("hash not deterministic for same secret+phone")
	}
	c := HashPhoneHex("secret2", "+919876543210")
	if a == c {
		t.Error("hash should differ when secret differs")
	}
	d := HashPhoneHex("secret1", "+919999999999")
	if a == d {
		t.Error("hash should differ when phone differs")
	}
	if len(HashPhone("s", "+911234567890")) != 32 {
		t.Error("expected 32-byte sha256 output")
	}
}
