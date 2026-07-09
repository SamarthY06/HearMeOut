package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/nyaruka/phonenumbers"
)

// ErrInvalidPhone is returned when a submitted phone number is not a valid,
// well-formed number for its region.
var ErrInvalidPhone = errors.New("auth: invalid phone number")

// ErrPhoneNotLive is returned when an (optional) live-number lookup determines
// the number is not a registered/reachable number.
var ErrPhoneNotLive = errors.New("auth: phone number is not reachable")

// LookupProvider optionally checks that a number is actually registered/live on
// a carrier network (an HLR lookup). It is a paid, network-bound operation, so
// it is pluggable and off by default: a nil provider means format-only
// validation. Implementations: Twilio Lookup, MSG91 HLR, etc.
type LookupProvider interface {
	// IsLive reports whether the E.164 number is a registered, reachable number.
	IsLive(ctx context.Context, e164 string) (bool, error)
}

// PhoneValidator turns a raw, user-entered phone string into a canonical E.164
// number, rejecting malformed or implausible numbers. It validates FORMAT and
// PLAUSIBILITY offline via libphonenumber metadata; it does not prove ownership
// (that needs OTP) nor, by default, that the number is live (that needs a
// LookupProvider). This is intentional: calls run over WebRTC, so the phone is a
// contact/record attribute, not the identity.
type PhoneValidator struct {
	defaultRegion string         // region assumed when the input has no country code (e.g. "IN")
	lookup        LookupProvider // optional; nil => format-only
}

// NewPhoneValidator builds a validator for the given default region. Pass a nil
// lookup for format-only validation; pass a LookupProvider to also require the
// number be live. defaultRegion falls back to "IN" when empty.
func NewPhoneValidator(defaultRegion string, lookup LookupProvider) *PhoneValidator {
	if defaultRegion == "" {
		defaultRegion = "IN"
	}
	return &PhoneValidator{defaultRegion: defaultRegion, lookup: lookup}
}

// Validate parses and validates raw, returning the canonical E.164 form. It
// returns ErrInvalidPhone for malformed/implausible input and, when a lookup is
// configured, ErrPhoneNotLive for numbers that are not reachable.
func (v *PhoneValidator) Validate(ctx context.Context, raw string) (string, error) {
	num, err := phonenumbers.Parse(raw, v.defaultRegion)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidPhone, err)
	}
	if !phonenumbers.IsValidNumber(num) {
		return "", ErrInvalidPhone
	}
	e164 := phonenumbers.Format(num, phonenumbers.E164)

	if v.lookup != nil {
		live, err := v.lookup.IsLive(ctx, e164)
		if err != nil {
			return "", fmt.Errorf("auth: phone lookup: %w", err)
		}
		if !live {
			return "", ErrPhoneNotLive
		}
	}
	return e164, nil
}
