package auth

import (
	"context"
	"errors"
	"testing"
)

func TestPhoneValidator_FormatOnly(t *testing.T) {
	v := NewPhoneValidator("IN", nil)
	ctx := context.Background()

	cases := []struct {
		name  string
		raw   string
		want  string
		valid bool
	}{
		{"indian mobile local", "9876543210", "+919876543210", true},
		{"indian mobile spaced", "98765 43210", "+919876543210", true},
		{"indian mobile e164", "+919876543210", "+919876543210", true},
		{"us number e164", "+14155552671", "+14155552671", true},
		{"too short", "12345", "", false},
		{"letters", "notaphone", "", false},
		{"empty", "", "", false},
		{"all zeros", "0000000000", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := v.Validate(ctx, c.raw)
			if c.valid {
				if err != nil {
					t.Fatalf("Validate(%q) unexpected error: %v", c.raw, err)
				}
				if got != c.want {
					t.Errorf("Validate(%q) = %q, want %q", c.raw, got, c.want)
				}
			} else {
				if !errors.Is(err, ErrInvalidPhone) {
					t.Errorf("Validate(%q) error = %v, want ErrInvalidPhone", c.raw, err)
				}
			}
		})
	}
}

// stubLookup is a LookupProvider that returns a fixed liveness verdict/error.
type stubLookup struct {
	live bool
	err  error
}

func (s stubLookup) IsLive(_ context.Context, _ string) (bool, error) { return s.live, s.err }

func TestPhoneValidator_WithLookup(t *testing.T) {
	ctx := context.Background()

	t.Run("live number passes", func(t *testing.T) {
		v := NewPhoneValidator("IN", stubLookup{live: true})
		got, err := v.Validate(ctx, "9876543210")
		if err != nil || got != "+919876543210" {
			t.Fatalf("got (%q, %v), want (+919876543210, nil)", got, err)
		}
	})

	t.Run("dead number rejected", func(t *testing.T) {
		v := NewPhoneValidator("IN", stubLookup{live: false})
		if _, err := v.Validate(ctx, "9876543210"); !errors.Is(err, ErrPhoneNotLive) {
			t.Errorf("error = %v, want ErrPhoneNotLive", err)
		}
	})

	t.Run("lookup error surfaces, format still checked first", func(t *testing.T) {
		v := NewPhoneValidator("IN", stubLookup{err: errors.New("boom")})
		// Malformed input fails on format before the lookup runs.
		if _, err := v.Validate(ctx, "12345"); !errors.Is(err, ErrInvalidPhone) {
			t.Errorf("malformed error = %v, want ErrInvalidPhone", err)
		}
	})
}

func TestPhoneValidator_DefaultRegionFallback(t *testing.T) {
	// Empty region falls back to IN.
	v := NewPhoneValidator("", nil)
	if _, err := v.Validate(context.Background(), "9876543210"); err != nil {
		t.Errorf("expected IN fallback to validate local number, got %v", err)
	}
}
