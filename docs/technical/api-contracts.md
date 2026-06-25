# API Contracts (Protobuf / Connect-Go) - exact

All services are defined in `proto/hearmeout/v1/*.proto` and exposed via Connect-Go (gRPC + HTTP/JSON). The mobile client is generated with `connect-es`. The app calls HTTP/JSON; internal service-to-service uses gRPC.

## auth.proto
```protobuf
syntax = "proto3";
package hearmeout.v1;

service AuthService {
  rpc RequestOtp(RequestOtpRequest) returns (RequestOtpResponse);
  rpc VerifyOtp(VerifyOtpRequest)   returns (VerifyOtpResponse);
  rpc Refresh(RefreshRequest)       returns (RefreshResponse);
}

message RequestOtpRequest { string phone = 1; }            // E.164, e.g. +9198...
message RequestOtpResponse { int32 retry_after_sec = 1; }  // rate-limit hint

message VerifyOtpRequest {
  string phone = 1;
  string code  = 2;        // 6 digits
  Role   role  = 3;        // chosen on first login
}
message VerifyOtpResponse {
  string access_token  = 1; // JWT, ~15m
  string refresh_token = 2; // rotating
  Identity identity    = 3;
}

message RefreshRequest  { string refresh_token = 1; }
message RefreshResponse { string access_token = 1; string refresh_token = 2; }

enum Role { ROLE_UNSPECIFIED = 0; ROLE_SEEKER = 1; ROLE_LISTENER = 2; }

message Identity { string user_id = 1; string alias = 2; Role role = 3; }
```

## listeners.proto
```protobuf
service ListenerService {
  rpc ListOnline(ListOnlineRequest)         returns (ListOnlineResponse);
  rpc SetAvailability(SetAvailabilityRequest) returns (SetAvailabilityResponse);
}

message ListOnlineRequest {
  repeated string topics    = 1;
  repeated string languages = 2;
  int32 limit = 3;
}
message ListOnlineResponse { repeated ListenerCard listeners = 1; }

// SAFE fields only - never any PII
message ListenerCard {
  string user_id        = 1;
  string alias          = 2;
  repeated string topics    = 3;
  repeated string languages = 4;
  double rating         = 5;
  int32  total_sessions = 6;
}

message SetAvailabilityRequest  { bool online = 1; }
message SetAvailabilityResponse { bool online = 1; }
```

## sessions.proto
```protobuf
service SessionService {
  rpc RequestSession(RequestSessionRequest) returns (RequestSessionResponse);
  rpc AcceptSession(AcceptSessionRequest)   returns (AcceptSessionResponse);
  rpc EndSession(EndSessionRequest)         returns (EndSessionResponse);
  rpc RateSession(RateSessionRequest)       returns (RateSessionResponse);
  rpc ReportSession(ReportSessionRequest)   returns (ReportSessionResponse);
}

message RequestSessionRequest {
  SessionMode mode = 1;
  // optional: target a specific listener (affinity) OR exclude one (switch)
  string preferred_listener_id = 2;
  string exclude_listener_id   = 3;
  repeated string topics    = 4;
  repeated string languages = 5;
}
message RequestSessionResponse {
  string session_id = 1;
  MatchOutcome outcome = 2;   // MATCHED or QUEUED
  int32 queue_eta_sec = 3;    // if QUEUED
}

enum SessionMode  { SESSION_MODE_UNSPECIFIED = 0; SESSION_MODE_CHAT = 1; SESSION_MODE_CALL = 2; }
enum MatchOutcome { MATCH_OUTCOME_UNSPECIFIED = 0; MATCHED = 1; QUEUED = 2; }

message AcceptSessionRequest  { string session_id = 1; }
message AcceptSessionResponse { string session_id = 1; }

message EndSessionRequest  { string session_id = 1; }
message EndSessionResponse { int32 duration_sec = 1; }

message RateSessionRequest  { string session_id = 1; int32 stars = 2; } // 1..5
message RateSessionResponse {}

message ReportSessionRequest  { string session_id = 1; string reason = 2; string details = 3; }
message ReportSessionResponse {}
```

## calls.proto
```protobuf
service CallService {
  rpc GetCallToken(GetCallTokenRequest) returns (GetCallTokenResponse);
}

message GetCallTokenRequest { string session_id = 1; }
message GetCallTokenResponse {
  string livekit_url   = 1;   // wss://media.hearmeout...
  string room          = 2;   // = session_id
  string token         = 3;   // LiveKit JWT, identity = user_id (UUID only)
  repeated IceServer ice_servers = 4; // TURN only (relay)
}

message IceServer {
  repeated string urls = 1;   // turn:...:3478?transport=udp, turns:...:443?transport=tcp
  string username   = 2;      // ephemeral
  string credential = 3;      // ephemeral HMAC
}
```

## JWT claims (access token)
```json
{
  "sub": "b1f2...uuid",
  "role": "seeker",
  "alias": "Quiet Fox 42",
  "iss": "hearmeout",
  "iat": 1733400000,
  "exp": 1733400900
}
```
- `sub` is the only identifier; no phone/PII in the token.
- Centrifugo connection token and LiveKit room token are minted separately, also UUID-only, short-lived.

## Example HTTP/JSON call (edge)
```http
POST /hearmeout.v1.SessionService/RequestSession
Authorization: Bearer <access_jwt>
Content-Type: application/json

{ "mode": "SESSION_MODE_CALL", "topics": ["stress"], "languages": ["hi","en"] }
```
Response:
```json
{ "sessionId": "9a3...uuid", "outcome": "MATCHED", "queueEtaSec": 0 }
```

## Error model
- Connect error codes mapped from `libs/apperr`: `invalid_argument`, `unauthenticated`, `permission_denied`, `resource_exhausted` (rate limit), `failed_precondition` (e.g. listener offline), `unavailable` (no listeners -> usually QUEUED instead).
