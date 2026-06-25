# Latency Budget & Call Reliability

"Zero latency" is physically impossible - the floor is network round-trip time. The honest target is to approach that floor and make calls connect reliably on Indian mobile networks. This is the single most important engineering surface in the product.

## One-way latency budget (target < 200 ms mouth-to-ear, in-region)
ITU G.114: < 150 ms one-way is great, < 400 ms is tolerable.
- Capture + Opus encode (frame + lookahead): ~20-40 ms
- Client -> TURN -> SFU -> TURN -> client (two relay hops, intra-region): ~15-50 ms total
- Adaptive jitter buffer: ~20-60 ms
- Decode + playout: ~20-40 ms
- Realistic in-region total: ~100-180 ms (good quality). This is the floor we engineer to.

Latency levers: in-region media nodes co-located with users, Cloudflare edge for signaling, audio-only, tuned jitter buffer, nearest-healthy-node selection.

## Will the call go through? Reliability engineering
The hard part of WebRTC is not the happy path - it is NAT, mobile networks, and backgrounded apps.

1. TURN is mandatory (we force relay for anonymity anyway). This defeats CGNAT and symmetric NAT, which are common on Jio/Airtel and are the #1 cause of failed calls.
2. Transport fallback: TURN/UDP (primary) -> TURN/TCP -> TURN/TLS:443. Survives restrictive firewalls and corporate/campus WiFi.
3. Wake-up path (most-missed bug): high-priority FCM data push (Android) + APNs VoIP push (iOS) -> native CallKit (iOS) / ConnectionService (Android) so a call rings even when the app is backgrounded or the phone is locked.
4. Mid-call resilience: ICE restart on network change (4G<->WiFi); a connection-state watchdog auto-rejoins on drop within a grace window.
5. Media robustness: Opus in-band FEC + DTX and an adaptive jitter buffer absorb mobile packet loss.
6. Signaling robustness: WebSocket auto-reconnect with backoff; server-authoritative, idempotent session state reconciles cleanly on reconnect.
7. Node selection + pre-flight: pick the nearest healthy LiveKit/coturn node; run a quick connectivity probe before/at call start.
8. Ring timeout + fallback: if a Listener does not answer in ~20s, auto-fall to the next available Listener.
9. Telemetry-driven healing: collect WebRTC getStats (setup time, ICE outcome, jitter, loss, MOS) -> backend -> alert and route around bad nodes.

## Call setup with push wake-up
```mermaid
sequenceDiagram
    participant Seeker
    participant Server
    participant Push as FCM/APNs
    participant Listener
    participant LK as LiveKit + coturn
    Seeker->>Server: requestSession(listenerId, mode=call)
    Server->>Push: high-priority wake (sessionId)
    Push->>Listener: VoIP push -> CallKit/ConnectionService rings
    Server->>Server: create room + ephemeral relay tokens (UUIDs only)
    Server-->>Seeker: token + relay-only ICE
    Server-->>Listener: token + relay-only ICE (on accept)
    Seeker->>LK: connect via TURN relay
    Listener->>LK: connect via TURN relay
    Note over Seeker,Listener: forced relay - no IP/number exposure
```

## Key SLOs to track (see M9)
- Call setup time (request-accepted to first audio).
- ICE/connection success rate (overall + per carrier + background vs foreground).
- Mean Opinion Score (MOS), jitter, packet loss.
- Dropped-call rate and successful auto-rejoin rate.
