package social

// Apple's Sign in with Apple OIDC constants.
const (
	appleIssuer  = "https://appleid.apple.com"
	appleJWKSURL = "https://appleid.apple.com/auth/keys"
)

// NewAppleVerifier verifies Sign in with Apple identity tokens. audience is the
// app's bundle identifier (e.g. me.hearmeout.app), which Apple sets as the token
// `aud` for native app sign-in.
//
// Note: Apple only includes the user's email on the FIRST authorization; later
// tokens carry just the stable `sub`. Callers must therefore key accounts on
// (provider, subject) and persist the email when first seen.
func NewAppleVerifier(audience string, opts ...Option) Verifier {
	issuers := map[string]bool{appleIssuer: true}
	return newOIDCVerifier("apple", issuers, audience, appleJWKSURL, opts...)
}
