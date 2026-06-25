# WebRTC: LiveKit + coturn + ICE + push - exact

This is the core technical surface. Audio-only, forced relay (anonymity), reliable on Indian mobile/CGNAT and from backgrounded/locked phones.

## coturn (turnserver.conf) - forced relay, ephemeral creds
```conf
listening-port=3478
tls-listening-port=443
listening-ip=0.0.0.0
relay-ip=<PUBLIC_IP>
external-ip=<PUBLIC_IP>

# ephemeral (time-limited HMAC) credentials - REST API style
use-auth-secret
static-auth-secret=${TURN_SHARED_SECRET}
realm=turn.hearmeout.app

# relay range (open these UDP ports in the firewall/security group)
min-port=49152
max-port=65535

# TLS for turns:443 fallback (restrictive networks)
cert=/etc/coturn/tls/fullchain.pem
pkey=/etc/coturn/tls/privkey.pem

# hardening
no-multicast-peers
no-cli
fingerprint
stale-nonce=600
```
- `use-auth-secret` + `static-auth-secret`: the server mints time-limited credentials; no static user/pass to leak.
- We do NOT rely on STUN/host candidates - the client ICE config is relay-only (below), so peers never exchange IPs.

### Minting ephemeral TURN credentials (Go, server side)
```go
// username = "<expiryUnix>:<sessionId>"; credential = base64(HMAC-SHA1(username, TURN_SHARED_SECRET))
exp := time.Now().Add(2 * time.Hour).Unix()
username := fmt.Sprintf("%d:%s", exp, sessionID)
mac := hmac.New(sha1.New, []byte(turnSecret))
mac.Write([]byte(username))
credential := base64.StdEncoding.EncodeToString(mac.Sum(nil))
```

## LiveKit (livekit.yaml) - audio-only SFU
```yaml
port: 7880
rtc:
  tcp_port: 7881
  port_range_start: 50000
  port_range_end: 60000
  use_external_ip: true
keys:
  ${LIVEKIT_API_KEY}: ${LIVEKIT_API_SECRET}
redis:
  address: redis:6379            # distributed mode -> multi-node scaling
room:
  auto_create: false             # rooms created by our server per session
  empty_timeout: 30
  max_participants: 2            # 1:1 only at MVP
  # force relay so SFU never exposes peer paths
turn:
  enabled: false                 # we use coturn (dedicated), not LiveKit's embedded TURN
logging:
  level: info
```
- `max_participants: 2` enforces 1:1.
- `auto_create: false`: our `CallService.GetCallToken` creates the room (named = sessionId) and returns a token.

### Minting a LiveKit room token (Go, server-sdk-go)
```go
at := auth.NewAccessToken(apiKey, apiSecret).
    SetIdentity(userID).                 // UUID only - no PII
    SetName(alias).
    AddGrant(&auth.VideoGrant{RoomJoin: true, Room: sessionID,
        CanPublish: ptr(true), CanSubscribe: ptr(true)}).
    SetValidFor(2 * time.Hour)
token, _ := at.ToJWT()
```

## Client ICE config (relay-only) returned by GetCallToken
```json
{
  "iceServers": [
    { "urls": ["turn:turn.hearmeout.app:3478?transport=udp"], "username": "1733400000:9a3", "credential": "b64hmac" },
    { "urls": ["turn:turn.hearmeout.app:3478?transport=tcp"], "username": "1733400000:9a3", "credential": "b64hmac" },
    { "urls": ["turns:turn.hearmeout.app:443?transport=tcp"], "username": "1733400000:9a3", "credential": "b64hmac" }
  ],
  "iceTransportPolicy": "relay"
}
```
- `iceTransportPolicy: "relay"` is the anonymity guarantee: the client will ONLY use TURN-relayed candidates, never host/srflx, so the peer never learns the real IP.
- Three transports = UDP (best), TCP (NAT/firewall), TLS:443 (restrictive/corporate/campus networks).

## Audio profile (Opus)
- Codec: Opus, mono, ~24-32 kbps target.
- Enable in-band FEC (forward error correction) and DTX (discontinuous transmission) for packet-loss resilience and bandwidth savings on silence.
- Jitter buffer: adaptive (handled by the WebRTC stack); we monitor it via getStats.

## Reliability: push-to-wake (the call must ring when app is closed)
### Android (FCM high-priority data message)
```json
{
  "message": {
    "token": "<fcm_token>",
    "android": { "priority": "HIGH" },
    "data": {
      "type": "incoming_call",
      "sessionId": "9a3...",
      "callerAlias": "Anon Heron 7",
      "expiresInSec": "20"
    }
  }
}
```
- Received even in Doze via high priority; app shows a full-screen incoming-call notification (`@notifee/react-native`) wired to ConnectionService (callkeep).

### iOS (APNs VoIP / PushKit)
```
apns-topic: app.hearmeout.app.voip
apns-push-type: voip
payload: { "sessionId": "9a3...", "callerAlias": "Anon Heron 7" }
```
- PushKit delivers even when killed/locked; the app MUST report a call to CallKit immediately (OS requirement), giving the native incoming-call screen.

## Connection resilience (client)
- ICE restart on `connectionstatechange` -> `disconnected`/`failed`, and on network change (4G<->WiFi).
- Watchdog: if media not restored within a grace window (~10-15s), rejoin the room (token still valid).
- Ring timeout (20s) integrates with matching fallback (M4) to try the next listener.

## Telemetry (getStats -> backend)
Periodically (e.g. every 5s) the client samples `RTCPeerConnection.getStats()` and posts a summary:
```json
{
  "sessionId": "9a3...",
  "setupMs": 1840,
  "iceState": "connected",
  "selectedCandidatePairType": "relay/relay",
  "jitterMs": 18,
  "packetsLostPct": 0.4,
  "rttMs": 62,
  "audioLevelInbound": 0.12
}
```
- Backend stores latest in `hmo:call:{id}:stats` and exports Prometheus metrics: call_setup_ms, ice_success_total, ice_fail_total, call_mos, jitter_ms, loss_pct (M9 SLOs).
- `selectedCandidatePairType: relay/relay` is asserted to confirm anonymity (no direct path).

## Why this exact setup
- `iceTransportPolicy: relay` + coturn = the only way to guarantee no IP leak while still connecting through CGNAT.
- TLS:443 relay fallback = calls connect on networks that block UDP/unusual ports.
- PushKit/CallKit + FCM high-priority = calls ring when the app is not open (the #1 real-world failure otherwise).
- Dedicated coturn (not LiveKit embedded TURN) = independent scaling/placement of the relay tier.
