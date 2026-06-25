# Screens & Flows

Text wireframes (layout described top-to-bottom) for every screen, plus the core journeys. These map directly to `apps/mobile/app` routes.

## Primary journey (Seeker)
```mermaid
flowchart LR
    Open[Open app] --> Auth{Logged in?}
    Auth -->|no| OTP[Phone OTP + choose action]
    Auth -->|yes| Home[Home: Talk now]
    OTP --> Home
    Home --> Pick[Pick: instant match OR a Listener you know]
    Pick --> Connecting[Connecting...]
    Connecting --> Mode{Chat or Call}
    Mode --> Chat[Chat room]
    Mode --> Call[Call screen]
    Chat --> End[End -> rate + reconnect option]
    Call --> End
    End --> Home
```

## Onboarding & auth
- Splash: logo + breathing gradient; tagline "Someone's always here to listen."
- Value + privacy (1 swipeable screen, skippable): "100% anonymous", "Verified listeners", "Talk in 60 seconds". A reassuring lock line: "No name. No number. Ever."
- Choose action (NOT identity): two large cards - "I want to talk" (Seeker) / "I want to listen" (Listener).
- Phone entry: number field + "We only use this to keep you safe and signed in. It's never shown to anyone." Button: "Send code".
- OTP: 6 auto-advancing boxes; resend timer; on success a gentle success haptic.
- (Listener path branches to verification - see M8 / verification flow.)

## Seeker - Home (the heart of the app)
- Top bar: small avatar + alias on left ("You're Quiet Fox 42"); Quick Exit icon top-right (always present).
- Center: ONE big primary button "Talk to someone now" with a slow breathing pulse. Below it two quiet toggles: chat / call (default = their last choice).
- Secondary: "Talk to someone you know" -> opens Connections (only if they have past listeners).
- Mood chip row (optional, skippable): "What's on your mind?" stress / lonely / breakup / family / work / just need to vent. Used to improve matching, never required.
- Footer: persistent, unobtrusive line: "Caring peer support, not therapy. In crisis? Tap here."

## Connecting state
- Full-screen calm animation (breathing orb), copy "Finding someone who gets it..."
- Reassurance ticker: "You're anonymous • Encrypted • You can leave anytime."
- If matched: "Someone's here for you" -> avatar+alias fades in -> auto-enter chat/call.
- If none free: soft sheet "Everyone's busy right now. Hold my spot (~3 min)?" with Wait / Cancel. Shows live ETA.

## Listener - Home
- Big availability toggle: "You're Online / Offline" (sage when online), with today's count ("2 people heard today").
- Incoming request: full-screen ring (CallKit/ConnectionService for calls; in-app sheet for chat) - shows Seeker alias + chosen topics + mode; Accept / Decline; 20s ring countdown ring.
- Gentle guardrails: "Take a break" reminder after long sessions; their own Quick Exit/availability is one tap.

## Chat room
- Header: peer avatar + alias + a small lock glyph ("Encrypted • Disappears when you leave"); Quick Exit; overflow = Report / Block / End.
- Messages: rounded bubbles (yours = indigo, theirs = surface); timestamps subtle; typing indicator; "messages auto-delete" note pinned at top on first open.
- Composer: text field + send; calm, no read-receipt pressure (optional, off by default).
- System line on join: "You're talking with Quiet Fox 42. Be kind. You're safe here."
- On crisis keywords (on-device): a gentle inline card slides in with helplines - never blocks the chat.

## Call screen
- Calm full-screen gradient; large peer avatar (breathing) + alias; call timer.
- Status pill reflects real connection state: "Connecting..." / "Connected" / "Reconnecting..." (honest, from M5 states).
- Controls: Mute, Speaker, End (big red, centered). Small "Switch to chat" option.
- Lock + "Anonymous • Encrypted relay" reassurance line.
- Poor-network banner if quality drops: "Connection's a bit weak - hang tight."

## Post-session
- Soft full-screen: "How are you feeling now?" optional 1-tap mood.
- Rate the Listener (1-5 hearts), optional.
- Two clear actions: "Add [alias] to your people" (so they can reconnect) and "Done".
- Discreet "Something felt off? Report" link.
- Never guilt-trips; easy to skip everything.

## Connections - "Your People" (the connection map)
This is the "map of who was connected" + reconnect feature, made human and private.

- Default view: a warm grid/list of past Listeners the Seeker chose to keep - each card = generated avatar + alias + "last talked 2d ago" + online status dot (sage if available now) + a prominent apricot "Reconnect" button.
- Tapping Reconnect calls `RequestSession{ preferred_listener_id }` (affinity). If they're offline: "Quiet Fox 42 is offline. Notify me when they're back?" or "Talk to someone else now".
- "Switch" is the inverse, available from Home/Connecting: "Talk to someone new" -> `exclude_listener_id`.
- Constellation view (delightful optional toggle): the people you've talked to shown as soft glowing nodes orbiting a center "you"; brighter = talked more recently; tap a node to reconnect. Makes the support network feel warm and real, while staying fully anonymous.
- Privacy: this list is private to the Seeker, stored against opaque listener IDs; it never exposes anything real, and the Seeker can remove anyone anytime ("Forget this person").

## Safety surfaces (always reachable)
- Quick Exit: persistent icon on every screen -> instantly leaves to a neutral screen (e.g. a weather/blank screen) and clears the view. Documented in onboarding.
- Crisis help: footer link + automatic gentle surfacing on detected keywords -> India helplines (Tele-MANAS 14416, KIRAN 1800-599-0019) + a clear "this is peer support, not emergency help" note.
- Report / Block: from chat/call overflow and post-session.

## Listener verification flow (M8)
- After choosing "I want to listen": short intro -> ID upload (camera/file) -> "We'll review within X hours" status screen -> on approval, a welcoming "You're verified" + brief listening guidelines acknowledgement -> can go Online.

## Empty / edge states (designed, not afterthoughts)
- No connections yet: warm illustration + "The people you talk to will appear here, so you can find them again."
- No listeners online (rare): hold-my-spot flow; never a dead end.
- Offline/network lost: calm banner + auto-retry; chat queues messages.
