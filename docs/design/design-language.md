# Design Language

> **Implemented system (canonical, updated 2026-07):** The app ships a **dark-only
> "quietly premium" palette** — deep navy surfaces (`#0A0F24`), calming teal
> primary (`#5BC0BE`), warm coral accent (`#FF8A5B`) — with **Plus Jakarta Sans**
> for headings and **Inter** for body (loaded via `useFonts`). Icons come from a
> single `Icon` primitive (Ionicons). The exact tokens live in
> `apps/mobile/src/theme/index.ts`, which is the source of truth. Any older
> palette/typography spec described further down this doc predates the
> implementation and is retained only for history — follow the theme file.

## Design philosophy
The user often opens this app at their lowest moment, late at night, possibly in tears. Every design decision serves one goal: make them feel safe, unjudged, and able to reach a human in seconds. Calm over flashy. Warm over clinical. Effortless over feature-rich.

Five principles:
1. Safety first - nothing feels like surveillance; anonymity and "Quick Exit" are always visible/one tap away.
2. Zero friction to talk - from open to "someone is here" in under 60 seconds; the primary action is huge and obvious.
3. Warm, human, not clinical - no hospital blue, no charts, no "patient" language. It feels like a kind friend, not a medical app.
4. Calm by default - soft colors, generous whitespace, gentle motion, dark mode for night.
5. Honest & transparent - we say plainly what is private, what is encrypted, and that this is peer support, not therapy.

## Role naming (user-facing names DEFERRED)
Final user-facing names are intentionally on hold - to be decided later. Until then we use the placeholders below. Internal code/data ALWAYS uses `seeker` / `listener` regardless of the final marketing names, so naming can change with zero code impact (only UI strings).

Placeholders (canonical for now):
- Listener - the verified person who hears you out (role A).
- Seeker - the person who needs to talk (role B). Internal/system term.

Gen-Z user-facing options being considered (pick later): Anchor / Real One / Homie / Day One / Bestie for the Listener; the Seeker likely stays unlabeled ("you") with the action verb "Vent". Keep all role labels as a single source of strings (i18n file) so the final choice is a one-place change.

In-app framing softens the Seeker label so the vulnerable user is rarely labeled at all:
- Onboarding asks an action, not an identity: "I want to talk" vs "I want to listen" (not "Are you depressed?").
- On the Listener's side, the Seeker appears as their alias ("Quiet Fox 42 would like to talk"), never as a role label.
- The Seeker sees themselves as "you", never as a category.

Alternatives considered (can swap the user-facing word without code changes): Sharer, Speaker, Voice, Friend, Guest (for Seeker); Ally, Companion, Confidant, Buddy (for Listener).

## Anonymous identity as a friendly persona
- Alias = adjective + animal + number (e.g. "Quiet Fox 42", "Anon Heron 7"). Warm, memorable, never identifying.
- Avatar = deterministic generated art from the userId (soft geometric / animal-glyph in a calming gradient). Same person -> same avatar every time (so a Seeker recognizes a Listener they liked), but reveals nothing real.
- This gives anonymity a face - approachable, not faceless.

## Visual system
### Color (calming "twilight" palette)
Light:
- Background: #FAF7F2 (warm off-white, not sterile)
- Surface/card: #FFFFFF
- Primary (trust): #5468FF (dusk indigo) - CTAs, active states
- Primary-soft: #E7EAFF (tints, selected chips)
- Accent (human warmth): #FF9E7D (apricot) - highlights, "reconnect", warmth moments
- Calm (success/online): #5FBFA0 (sage)
- Text: #1C1B22 primary, #6B6A75 secondary
- Danger (sparingly): #E5645B

Dark (default at night):
- Background: #121119
- Surface: #1D1B26
- Primary: #8A97FF (lifted for contrast)
- Accent: #FFB088
- Calm: #74D6B4
- Text: #F4F2F8 primary, #A09EAC secondary

Usage: indigo = trust/primary action; apricot = human/warm moments (reconnect, "someone is here"); sage = safe/online/connected. Red used only for genuine danger, never decoratively.

### Typography
- Display/headings: "Plus Jakarta Sans" (modern, friendly, slightly rounded).
- Body/UI: "Inter" (highly legible at small sizes).
- Scale: 32/28 (screen titles), 22/20 (section), 17 (body), 15 (secondary), 13 (caption).
- Generous line-height (1.4-1.6); never cramped. Full Dynamic Type / font-scaling support.

### Shape, depth, motion
- Corner radius: 20 (cards), 28 (primary buttons / sheets), pills for chips/status.
- Soft, low shadows; no harsh borders. Lots of whitespace.
- Motion: gentle (200-300ms ease-out); a slow "breathing" pulse on the main "Talk now" button and on the connecting state to feel alive and calming. Respect reduce-motion.
- Haptics: a soft tap on connect/accept; never alarming.

### Iconography & illustration
- Rounded, light-weight line icons.
- Warm, abstract illustrations (soft shapes, gradients) for empty/onboarding states - hopeful, never sad/cliched.

## Tone & microcopy
Warm, short, human, never clinical. Examples:
- Home CTA: "Talk to someone now"
- Connecting: "Finding someone who gets it..." then "Someone's here for you."
- No listeners free: "Everyone's busy right now - want us to hold your spot? (~3 min)"
- Anonymity reassurance: "You're completely anonymous. No name, no number - ever."
- Crisis: "If you're in danger or thinking of harming yourself, please reach out now:" + helplines (calm, not scary).
- Quick Exit tooltip: "Tap to leave instantly."
- Disclaimer (gentle, persistent but unobtrusive): "Hear Me Out is caring peer support - not therapy or emergency help."

## Accessibility
- WCAG 2.1 AA contrast in both themes.
- Min 44x44pt tap targets; large primary actions.
- Full screen-reader labels; logical focus order.
- Dynamic Type; no text in images.
- Dark mode and reduce-motion honored.
