package wallet

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestLoginSeeder_Enabled(t *testing.T) {
	cases := []struct {
		name   string
		emails []string
		paise  int64
		want   bool
	}{
		{"configured", []string{"a@x.com"}, 500000, true},
		{"no emails", nil, 500000, false},
		{"zero amount", []string{"a@x.com"}, 0, false},
		{"blank emails", []string{"", "  "}, 500000, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := NewLoginSeeder(nil, c.emails, c.paise)
			if got := s.Enabled(); got != c.want {
				t.Errorf("Enabled() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestLoginSeeder_Matches(t *testing.T) {
	s := NewLoginSeeder(nil, []string{"Tester@Example.com", " qa@hearmeout.me "}, 500000)
	cases := map[string]bool{
		"tester@example.com": true,  // case-insensitive
		"Tester@Example.com": true,  // as-entered
		"qa@hearmeout.me":    true,  // trimmed on both sides
		"  qa@hearmeout.me ": true,  // trimmed on lookup too
		"other@example.com":  false, // not listed
		"":                   false,
	}
	for email, want := range cases {
		if got := s.matches(email); got != want {
			t.Errorf("matches(%q) = %v, want %v", email, got, want)
		}
	}
}

func TestLoginSeeder_SeedOnLogin_NoOpPaths(t *testing.T) {
	ctx := context.Background()
	id := uuid.New()

	// Disabled seeder never touches the (nil) repo.
	if err := NewLoginSeeder(nil, nil, 0).SeedOnLogin(ctx, id, "a@x.com"); err != nil {
		t.Errorf("disabled seeder returned error: %v", err)
	}
	// Enabled but non-matching email is a no-op (nil repo must not be called).
	s := NewLoginSeeder(nil, []string{"allow@x.com"}, 500000)
	if err := s.SeedOnLogin(ctx, id, "deny@x.com"); err != nil {
		t.Errorf("non-matching seed returned error: %v", err)
	}
}
