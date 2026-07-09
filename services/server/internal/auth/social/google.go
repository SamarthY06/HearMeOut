package social

// Google's OIDC discovery constants.
const (
	googleJWKSURL = "https://www.googleapis.com/oauth2/v3/certs"
)

// googleIssuers are the two `iss` values Google may use for ID tokens.
var googleIssuers = map[string]bool{
	"accounts.google.com":         true,
	"https://accounts.google.com": true,
}

// NewGoogleVerifier verifies Google Sign-In ID tokens. audience is the OAuth
// 2.0 Web client ID that the tokens are issued for (the `aud` claim). Native
// mobile sign-in is configured to request an ID token for this Web client so a
// single server-side audience validates all platforms.
func NewGoogleVerifier(audience string, opts ...Option) Verifier {
	return newOIDCVerifier("google", googleIssuers, audience, googleJWKSURL, opts...)
}
