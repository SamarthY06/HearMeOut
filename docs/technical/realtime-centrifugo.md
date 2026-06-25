# Realtime (Centrifugo) - exact config & protocol

Centrifugo v5 is the WebSocket layer for chat, presence, and signaling (ring/accept). The Go server publishes to it via the server API (`gocent`); clients connect with `centrifuge` (JS).

## Connection & channel auth
- Client connects to `wss://rt.hearmeout.app/connection/websocket` with a Centrifugo JWT (separate from the API access token), minted by our server, `sub = userId`, short TTL.
- Subscriptions use server-issued subscription tokens so a user can only join channels they are entitled to.

## Channels
- `user:<userId>` (private) - personal events: incoming ring, session-active, system messages.
- `session:<sessionId>` - per-session chat + typing + presence (only the two participants get tokens).
- `presence:listeners` - server-published availability snapshots (clients never see the raw online set).

## centrifugo config.json
```json
{
  "token_hmac_secret_key": "${CENTRIFUGO_TOKEN_HMAC}",
  "admin": false,
  "api_key": "${CENTRIFUGO_API_KEY}",
  "allowed_origins": ["https://app.hearmeout.app"],
  "engine": "redis",
  "redis_address": "redis://redis:6379",
  "presence": true,
  "join_leave": true,
  "history_size": 50,
  "history_ttl": "600s",
  "namespaces": [
    { "name": "user",     "presence": false, "history_size": 0,  "history_ttl": "0s" },
    { "name": "session",  "presence": true,  "history_size": 50, "history_ttl": "600s", "join_leave": true },
    { "name": "presence", "presence": false, "history_size": 0,  "history_ttl": "0s" }
  ]
}
```
- `engine: redis` -> horizontal scaling: add Centrifugo nodes sharing the Redis broker.
- `session` namespace keeps last 50 messages for 10 min (history-on-join), matching the Redis chat TTL.

## Chat message payload (published to `session:<id>`)
```json
{
  "type": "message",
  "sessionId": "9a3...",
  "senderAlias": "Quiet Fox 42",
  "senderId": "b1f2...",
  "body": "hey, thanks for taking the call",
  "ts": 1733400123456,
  "clientMsgId": "c_01H..."
}
```
- Server validates membership before publishing, runs the moderation hook (M7), then `Publish` via gocent AND `RPUSH` to `hmo:chat:{sessionId}` (Redis TTL store).
- `clientMsgId` dedupes on reconnect.

## Ring payload (published to `user:<listenerId>`)
```json
{
  "type": "ring",
  "sessionId": "9a3...",
  "mode": "call",
  "seekerAlias": "Anon Heron 7",
  "topics": ["stress"],
  "expiresInSec": 20
}
```

## Session-active payload (to both `user:<id>` channels)
```json
{ "type": "session_active", "sessionId": "9a3...", "mode": "call" }
```

## Server publish (Go, gocent)
```go
// internal/platform/events
client := gocent.New(gocent.Config{Addr: cfg.CentrifugoAPIURL, Key: cfg.CentrifugoAPIKey})
payload, _ := json.Marshal(ringEvent)
_ = client.Publish(ctx, "user:"+listenerID, payload)
```

## Reconnect semantics
- Client uses `centrifuge` auto-reconnect with backoff.
- On reconnect to a `session:` channel, it pulls history (last 50) to fill the gap; `clientMsgId` prevents duplicates.
- Session state is server-authoritative (Postgres + `hmo:sess`), so the client reconciles by calling the API if needed.

## Why Centrifugo (not a hand-rolled WS server)
- Built-in JWT channel auth, presence, join/leave, history, and a Redis-backed scale-out engine - all the hard parts of a production WS layer, maintained and battle-tested. We only write business publishes.
