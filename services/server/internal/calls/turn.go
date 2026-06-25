// Package calls implements WebRTC call setup: ephemeral TURN credentials,
// LiveKit room tokens, and the membership-gated call-token endpoint.
package calls

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"time"
)

// IceServer is a WebRTC ICE server entry (TURN only - relay).
type IceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username"`
	Credential string   `json:"credential"`
}

// turnCredentials generates a coturn REST-API ephemeral credential.
// username = "<expiryUnix>:<sessionId>"; credential = base64(HMAC-SHA1(username, secret)).
func turnCredentials(secret, sessionID string, expiry time.Time) (username, credential string) {
	username = fmt.Sprintf("%d:%s", expiry.Unix(), sessionID)
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write([]byte(username))
	credential = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return username, credential
}

// buildICEServers returns a relay-only ICE server (UDP, TCP, TLS:443) with
// time-limited credentials for the given session.
func buildICEServers(host, secret, sessionID string, expiry time.Time) IceServer {
	username, credential := turnCredentials(secret, sessionID, expiry)
	return IceServer{
		URLs: []string{
			fmt.Sprintf("turn:%s:3478?transport=udp", host),
			fmt.Sprintf("turn:%s:3478?transport=tcp", host),
			fmt.Sprintf("turns:%s:443?transport=tcp", host),
		},
		Username:   username,
		Credential: credential,
	}
}
