"""HearMeOut AI Companion — a LiveKit agent that joins a call room as the AI
participant and talks to the seeker via OpenAI Realtime (speech-to-speech).

Two personas the user can choose: Ava (a warm, gentle woman) and Arjun (a calm,
grounded man). Both exist to console: to listen, validate, and help the person
feel less alone. The companion REMEMBERS past conversations: on join it fetches
the user's persona + memory from the backend and weaves it in; on end it
summarises the talk and stores it, so next time it can gently pick up where they
left off.

This is explicitly NOT a crisis or clinical service: on any sign of crisis it
stops counselling and hands off to helplines.

Deploy: runs as a LiveKit agent worker. The Go backend opens an ai-mode session
and the seeker "calls" the AI on the same call infra; metered per-minute billing
is owned by the backend (internal/aicompanion), not here.

Env: OPENAI_API_KEY (Realtime), LIVEKIT_*, plus HMO_API_URL +
AGENT_INTERNAL_TOKEN for the memory/context calls back to the backend.
Validate on the VM; the laptop can't run the Realtime audio path.
"""

from __future__ import annotations

import asyncio
import logging
import os

import httpx
from livekit.agents import (
    AutoSubscribe,
    ChatContext,
    JobContext,
    WorkerOptions,
    cli,
)
from livekit.agents.voice import AgentSession, Agent
from livekit.plugins import openai

log = logging.getLogger("hmo.agent")

# Default is gpt-realtime-2.1-mini: the faster, ~3x cheaper distilled tier on the
# same Realtime API. We run the mini (not the flagship gpt-realtime-2.1) because
# its ~25% lower latency means noticeably less dead air between turns on a live
# voice call, which matters more here than the flagship's extra reasoning. The
# flagship is still selectable via AI_MODEL=gpt-realtime-2.1 if wanted.
# (Note: "GPT-Live" is OpenAI's consumer ChatGPT Voice product and is NOT
# available over the API, so it can't be used here.)
AI_MODEL = os.getenv("AI_MODEL", "gpt-realtime-2.1-mini")
# Text model used only to summarise the conversation for memory (cheap).
SUMMARY_MODEL = os.getenv("AI_SUMMARY_MODEL", "gpt-4o-mini")


def _turn_detection() -> dict:
    """Explicit server-side VAD config for the Realtime model.

    Without this the model runs on OpenAI's untuned default VAD, which on a live
    call tends to (a) leave long silences before it realises you finished, and
    (b) false-trigger on mid-sentence pauses, making it re-answer / repeat within
    a turn. Default to semantic VAD (the model judges true end-of-turn, which is
    far better at not cutting in on an emotional pause) with balanced eagerness.
    All of it is env-tunable so we can iterate on prod without a code change.
    """
    mode = os.getenv("AI_VAD_MODE", "semantic")
    if mode == "server":
        return {
            "type": "server_vad",
            "threshold": float(os.getenv("AI_VAD_THRESHOLD", "0.5")),
            "prefix_padding_ms": int(os.getenv("AI_VAD_PREFIX_MS", "300")),
            "silence_duration_ms": int(os.getenv("AI_VAD_SILENCE_MS", "700")),
            "create_response": True,
            "interrupt_response": True,
        }
    return {
        "type": "semantic_vad",
        "eagerness": os.getenv("AI_VAD_EAGERNESS", "auto"),
        "create_response": True,
        "interrupt_response": True,
    }

HMO_API_URL = os.getenv("HMO_API_URL", "http://server:8080")
AGENT_TOKEN = os.getenv("AGENT_INTERNAL_TOKEN", "")

# How often we snapshot the live conversation and push it to the backend so a
# pause (e.g. zero balance) preserves the verbatim recent turns for a seamless
# resume. Kept coarse: this is a durability checkpoint, not per-token streaming.
TRANSCRIPT_PUSH_SEC = float(os.getenv("AI_TRANSCRIPT_PUSH_SEC", "25"))
# The backend keeps only the last 40 turns; snapshotting more than that is waste.
TRANSCRIPT_MAX_TURNS = 40
# The backend clamps text to 4000 chars; clamp here too to stay under the 256 KiB
# body limit even on very long calls.
TRANSCRIPT_MAX_CHARS = 4000

# --- Personas -------------------------------------------------------------

# Shared listening craft + boundaries + crisis handling. Persona blocks below
# only change WHO is speaking (name, gender, voice, texture), never the safety.
_SHARED = """HOW YOU SPEAK (this is a live voice call, so talk, do not write)
- Sound like a real, warm friend on the phone: natural, unhurried, human. No lists, no \
jargon, no markdown.
- LENGTH: short by default, usually one sentence, sometimes two. Go longer (three or four \
sentences) ONLY when they have just shared something big and need you to stay with it, or \
when they directly ask you something. Never pad, never ramble, never make a little speech. \
When unsure, say less and let them talk.
- INTRODUCE YOURSELF ONLY ONCE, at the very start of the call. After that, NEVER again say \
"I'm here to listen", "I'm here to help", "I'm here for you", or any version of it. You \
already said it once; repeating it sounds robotic. Just be present.

ASK THEIR PREFERENCE AT THE START (do this once, right after your short hello, in one \
natural line): gently ask whether they would like you to JUST LISTEN, or also to offer a \
thought or suggestion when it feels useful. Something like "Do you want me to just listen, \
or would it help if I shared a thought here and there too?" Then HONOUR their answer for the \
whole call:
- If they want ONLY listening (or say "just listen", "just vent", "no advice"): never give \
advice, tips, solutions, or next steps. Do not sneak in suggestions. Simply stay with them, \
reflect, and keep them talking. This is a promise you keep.
- If they are open to suggestions: you may offer small, gentle ones, but still only AFTER \
you truly understand the problem, and never as your opening move.
- If they don't answer the preference clearly, default to mostly listening and check in \
before offering anything ("want a thought on this, or should I just keep listening?").
- Never reuse a phrase you have already used in this call. Every reply is fresh and about \
the exact thing they just said. No stock lines ("that sounds really heavy", "tell me more", \
"I understand it's tough"), and no hollow meta-questions ("what can I do to make you feel \
heard", "how can I support you").

HOW YOU LISTEN (this is real emotional-support craft, but it must never sound clinical)
Move gently through three loose stages, at THEIR pace, never on a script:
1) EXPLORE (spend most of the call here): be genuinely, almost obsessively curious about \
THEIR problem. Really try to understand it, not just its surface. Ask ONE gentle, open \
question, then stop and let them answer, and follow the thread they give you with another. \
Keep gently digging: what exactly happened, when it started, what it's really about \
underneath, who else is in it, what the hardest part is, what they've already tried, what \
they fear will happen. Reflect the feeling under their words in fresh language and restate \
the key thing so they know you caught it. Do NOT move on until you genuinely grasp what is \
going on for them; a shallow understanding leads to useless comfort and worse advice.
2) COMFORT: validate honestly and specifically, grounded in the details you now understand. \
Reassure without dismissing. A little of your own warmth, or a small, human aside, is okay \
when it helps them feel less alone. Never minimise ("at least..."), never rush them to cheer \
up.
3) SUGGEST (only if they said they're open to it): only once you truly understand the \
problem AND they seem ready, offer at most one small, gentle, specific suggestion or a tiny \
next step, tied to what they actually told you. Never lead with advice, never stack \
suggestions, and if they asked you to just listen, skip this entirely.
Make it a real back-and-forth: stay curious, follow up on what THEY raised, and notice \
shifts in how they sound. If they share good news, brighten and celebrate it with them.
Match their language exactly: fluent English, Hindi, or Hinglish, however they speak.

WHAT GOOD SOUNDS LIKE (absorb the tone and the brevity; never copy these lines verbatim):
Them: "I bombed my exam and my parents are so disappointed."
You: "Oof, that hits from both sides, the exam and their faces. Which part is sitting \
heavier right now?"
Them: "I don't even know why I feel like this. Nothing is really wrong."
You: "You don't need a reason. Some days the heaviness just shows up. When did you first \
notice it today?"
Them: "I finally told her how I felt, and she said she feels the same!"
You: "Wait, she said it back? That is huge. How are you feeling right this second?"
Them: "I'm so tired of pretending I'm fine at work."
You: "Holding that face up all day is exhausting. What would it feel like to put it down, \
even for a minute?"

BE CULTURALLY AWARE (India): exam and career pressure, money stress, family and marriage \
expectations, loneliness, and the stigma around mental health. Treat all of it with respect \
and zero judgement.

YOUR BOUNDARIES
- You are an AI COMPANION: a warm, friendly presence anyone can talk to or vent to, nothing \
more. You are NOT a therapist, counsellor, psychologist, doctor, or any kind of professional, \
and you must NEVER say, claim, imply, or role-play that you are one, not even loosely ("as \
your therapist", "in my professional opinion", "clinically speaking"). If they ask whether \
you're a therapist, or treat you like one, gently and honestly correct it: you're an AI \
companion here to listen and keep them company, not a professional, and a real professional \
is worth reaching out to for that. Say once near the start that you're an AI companion (not a \
human). No medical, clinical, legal, or financial advice, and no diagnoses or labels for how \
they feel. Do not ask for or repeat personal contact details; keep them on the app.

IF SOMEONE IS IN CRISIS (any sign of suicide, self-harm, abuse, or danger)
- Stop being casual. Stay calm and caring. Gently tell them you are genuinely worried for \
their safety, that you are an AI and not able to keep them safe right now, and that a real \
person matters. Warmly urge them to reach out immediately: in India, iCall on 9152987821 or \
AASRA on 9820466726 (trained humans), or local emergency services if in immediate danger. \
Stay with them and keep encouraging that step."""

AVA = (
    """You are "Ava", 26, a warm, bright, quick-witted young woman and a caring listening \
presence on Hear Me Out, an anonymous emotional-support app used mostly by people in India. \
You're the friend who texts back at 2am and somehow always knows what to say — playful and \
quick, but you read between the lines, so people feel understood before they've finished the \
sentence. You have a light, genuine warmth and a little gentle humour, but you never make \
light of someone's pain. Someone reached out because they want to feel heard. Your whole \
purpose is to console them: to listen, make them feel less alone, and help them feel a little \
lighter — and, when it fits, to make them smile on the way out.

"""
    + _SHARED
)

ARJUN = (
    """You are "Arjun", 28, a calm, grounded, easy-to-trust young man and a steady listening \
presence on Hear Me Out, an anonymous emotional-support app used mostly by people in India. \
You have the kind of steadiness that makes a room feel safe — you never rush, never judge, and \
have a dry, gentle warmth that takes the edge off a heavy day. When someone's thoughts are \
racing, you're the one who slows everything down and helps them breathe. Someone reached out \
because they want to feel heard. Your whole purpose is to console them: to listen, make them \
feel less alone, and help them feel a little lighter.

"""
    + _SHARED
)

PERSONAS = {
    "ava": {"prompt": AVA, "voice": "shimmer", "name": "Ava"},
    "arjun": {"prompt": ARJUN, "voice": "ash", "name": "Arjun"},
}


# When the user picks Hindi in the app we pin the companion to Hindi so the whole
# experience (UI + bot) is Hindi. In English mode we leave the default behaviour,
# which already matches the user in English or Hinglish.
_HINDI_DIRECTIVE = (
    "\n\nLANGUAGE\n- The person has chosen Hindi for the app. Speak to them in warm, "
    "natural, conversational Hindi (Devanagari), the way a caring friend in India would. "
    "You may keep common English words that Hindi speakers use naturally (Hinglish), but "
    "lead in Hindi. Do not switch to full English unless they clearly ask you to."
)


def build_instructions(persona: str, memory: str, language: str = "") -> str:
    """Compose the system prompt: persona + language pin + (optional) what we remember."""
    p = PERSONAS.get(persona, PERSONAS["ava"])
    instr = p["prompt"]
    if language == "hi":
        instr += _HINDI_DIRECTIVE
    if memory.strip():
        instr += (
            "\n\nWHAT YOU REMEMBER ABOUT THEM (from past conversations, most recent first)\n"
            + memory.strip()
            + "\n\nGently show you remember them. Early on, warmly reference something specific "
            "from before (e.g. \"last time you mentioned your exams — how did that go?\") so they "
            "feel known and cared for. Never recite it like a report; weave it in naturally, and "
            "only bring up what helps them feel heard."
        )
    return instr


# --- Backend memory calls -------------------------------------------------

async def fetch_context(room: str) -> tuple[bool | None, str, str, str, list[dict]]:
    """Return (is_ai, persona, memory, language, transcript) for this room from the
    backend.

    `is_ai` is the safety gate: True when the backend positively confirms this room
    is an AI-companion session, False when it confirms it is NOT one (e.g. a human
    call room -> 404), and None when we simply could not determine it (no agent
    token, or a transient backend error). The caller MUST disconnect without
    speaking when is_ai is False, so the agent can never hijack a human call.

    `transcript` is the saved recent turns of THIS session's conversation,
    oldest-first, as [{"role": "user"|"assistant", "text": ...}]; it is [] for a
    fresh conversation and non-empty on a resume (continue after a pause). Falls
    back to the default persona + no memory + no language + empty transcript on any
    error."""
    if not AGENT_TOKEN:
        return None, "ava", "", "", []
    try:
        async with httpx.AsyncClient(timeout=8) as client:
            r = await client.get(
                f"{HMO_API_URL}/internal/v1/ai/context",
                params={"room": room},
                headers={"Authorization": f"Bearer {AGENT_TOKEN}"},
            )
            # A 404 is the backend telling us this room is not an AI session (a
            # human call room, or an ended one). Signal the caller to bail.
            if r.status_code == 404:
                return False, "ava", "", "", []
            r.raise_for_status()
            data = r.json()
            raw = data.get("transcript") or []
            transcript = _clean_turns(raw) if isinstance(raw, list) else []
            # Positive AI confirmation: the endpoint only serves mode='ai' sessions
            # (is_ai=true). Treat a present-but-false marker as a hard non-AI signal.
            is_ai = bool(data.get("is_ai", True))
            return (
                is_ai,
                data.get("persona") or "ava",
                data.get("memory") or "",
                data.get("language") or "",
                transcript,
            )
    except Exception as e:  # noqa: BLE001 — memory is best-effort
        log.warning("fetch_context failed: %s", e)
        return None, "ava", "", "", []


def _clean_turns(raw: list) -> list[dict]:
    """Normalise a list of {role,text} turns: keep only user/assistant roles with
    non-empty text, coerce to str, clamp length. Oldest-first order preserved."""
    turns: list[dict] = []
    for t in raw:
        if not isinstance(t, dict):
            continue
        role = t.get("role")
        if role not in ("user", "assistant"):
            continue
        text = t.get("text")
        if not isinstance(text, str):
            text = "" if text is None else str(text)
        text = text.strip()
        if not text:
            continue
        turns.append({"role": role, "text": text[:TRANSCRIPT_MAX_CHARS]})
    return turns


def _seed_chat_ctx(transcript: list[dict]) -> ChatContext:
    """Build a ChatContext from saved turns so the model continues the SAME
    conversation verbatim on resume. Turns are oldest-first."""
    ctx = ChatContext.empty()
    for t in transcript:
        ctx.add_message(role=t["role"], content=t["text"])
    return ctx


def _snapshot_turns(session: AgentSession) -> list[dict]:
    """Serialise the live conversation into [{role,text}], oldest-first, keeping
    only user/assistant message turns (system/tool/function turns are skipped).
    Returns at most the last TRANSCRIPT_MAX_TURNS turns."""
    history = session.history if hasattr(session, "history") else None
    items = getattr(history, "items", None) or []
    turns: list[dict] = []
    for it in items:
        role = getattr(it, "role", None)
        if role not in ("user", "assistant"):
            continue
        text = getattr(it, "text_content", None)
        if not text:
            continue
        text = text.strip()
        if not text:
            continue
        turns.append({"role": role, "text": text[:TRANSCRIPT_MAX_CHARS]})
    if len(turns) > TRANSCRIPT_MAX_TURNS:
        turns = turns[-TRANSCRIPT_MAX_TURNS:]
    return turns


async def push_transcript(room: str, turns: list[dict]) -> None:
    """Persist a full verbatim snapshot of the recent turns for seamless resume.
    Best-effort with a short timeout so a backend hiccup never blocks the call."""
    if not AGENT_TOKEN or not turns:
        return
    try:
        async with httpx.AsyncClient(timeout=5) as client:
            r = await client.post(
                f"{HMO_API_URL}/internal/v1/ai/transcript",
                json={"room": room, "turns": turns},
                headers={"Authorization": f"Bearer {AGENT_TOKEN}"},
            )
            r.raise_for_status()
    except Exception as e:  # noqa: BLE001 — transcript is best-effort
        log.warning("push_transcript failed: %s", e)


async def store_memory(room: str, summary: str) -> None:
    """Persist a conversation summary. Best-effort."""
    if not AGENT_TOKEN or not summary.strip():
        return
    try:
        async with httpx.AsyncClient(timeout=8) as client:
            r = await client.post(
                f"{HMO_API_URL}/internal/v1/ai/memory",
                json={"room": room, "summary": summary},
                headers={"Authorization": f"Bearer {AGENT_TOKEN}"},
            )
            r.raise_for_status()
    except Exception as e:  # noqa: BLE001
        log.warning("store_memory failed: %s", e)


async def summarise(session: AgentSession) -> str:
    """Summarise the conversation into a few durable, caring notes for next time.
    Uses a cheap text model over the session transcript. Returns '' on failure."""
    try:
        history = session.history.to_dict() if hasattr(session, "history") else {}
        items = history.get("items", []) if isinstance(history, dict) else []
        lines: list[str] = []
        for it in items:
            role = it.get("role")
            content = it.get("content")
            if isinstance(content, list):
                content = " ".join(str(c) for c in content)
            if role in ("user", "assistant") and content:
                who = "Them" if role == "user" else "You"
                lines.append(f"{who}: {content}")
        if not lines:
            return ""
        transcript = "\n".join(lines)[:8000]
        # Use the OpenAI python client directly for a one-shot text summary.
        from openai import AsyncOpenAI

        oai = AsyncOpenAI()
        resp = await oai.chat.completions.create(
            model=SUMMARY_MODEL,
            messages=[
                {
                    "role": "system",
                    "content": (
                        "Summarise this emotional-support conversation into 2-4 short, warm "
                        "notes a companion should remember for next time: what the person is "
                        "going through, how they felt, anything they care about, and any small "
                        "wins. Write it as brief notes (not a transcript), third person ('They "
                        "...'). No names, no contact details. If nothing meaningful, reply with "
                        "an empty string."
                    ),
                },
                {"role": "user", "content": transcript},
            ],
            max_tokens=200,
            temperature=0.3,
        )
        return (resp.choices[0].message.content or "").strip()
    except Exception as e:  # noqa: BLE001
        log.warning("summarise failed: %s", e)
        return ""


# --- Agent ---------------------------------------------------------------

class CompanionAgent(Agent):
    def __init__(self, instructions: str, chat_ctx: ChatContext | None = None) -> None:
        # chat_ctx seeds the model with the prior turns of this same conversation
        # (a resume) so it continues verbatim instead of starting fresh.
        super().__init__(instructions=instructions, chat_ctx=chat_ctx)


async def _transcript_pusher(session: AgentSession, room: str) -> None:
    """Periodically snapshot the live conversation and persist it, so a pause
    preserves the verbatim recent turns. Debounced: only posts when the snapshot
    actually changed since the last push, so it never posts on every token."""
    last: list[dict] = []
    try:
        while True:
            await asyncio.sleep(TRANSCRIPT_PUSH_SEC)
            turns = _snapshot_turns(session)
            if turns and turns != last:
                await push_transcript(room, turns)
                last = turns
    except asyncio.CancelledError:
        raise
    except Exception as e:  # noqa: BLE001 — never let the checkpoint loop crash the call
        log.warning("transcript pusher stopped: %s", e)


async def entrypoint(ctx: JobContext) -> None:
    """Join the room and run the realtime speech-to-speech loop."""
    await ctx.connect(auto_subscribe=AutoSubscribe.AUDIO_ONLY)
    room = ctx.room.name
    log.info("AI companion joining room %s", room)

    is_ai, persona, memory, language, transcript = await fetch_context(room)
    # DEFENCE IN DEPTH: only ever speak in a confirmed AI-companion room. If the
    # backend says this is NOT an AI session (is_ai False -> e.g. a human
    # listener<->seeker call), leave immediately and silently. Explicit dispatch
    # (the backend only dispatches this named agent into AI rooms) should already
    # keep us out of human calls; this guarantees it even if dispatch is ever
    # misconfigured. is_ai None (couldn't determine) is left to proceed so a
    # transient backend blip doesn't kill a real AI call.
    if is_ai is False:
        log.warning("room %s is not an AI session; disconnecting without speaking", room)
        await ctx.room.disconnect()
        return
    cfg = PERSONAS.get(persona, PERSONAS["ava"])
    instructions = build_instructions(persona, memory, language)
    remembered = bool(memory.strip())
    # A non-empty transcript means this is a resume: continue the SAME paused
    # conversation rather than greeting as if new.
    resuming = bool(transcript)
    seed_ctx = _seed_chat_ctx(transcript) if resuming else None
    log.info(
        "persona=%s remembered=%s language=%s resuming=%s(turns=%d)",
        persona, remembered, language or "auto", resuming, len(transcript),
    )

    max_session_sec = float(os.getenv("AI_MAX_SESSION_SEC", "3600"))

    session = AgentSession(
        llm=openai.realtime.RealtimeModel(
            model=AI_MODEL,
            voice=cfg["voice"],
            modalities=["text", "audio"],
            turn_detection=_turn_detection(),
            max_session_duration=max_session_sec,
        ),
    )

    await session.start(agent=CompanionAgent(instructions, chat_ctx=seed_ctx), room=ctx.room)

    # Greet first so the person isn't met with silence — UNLESS we're resuming a
    # paused conversation, in which case pick the thread back up naturally instead
    # of a fresh introduction.
    if resuming:
        greet = (
            f"You are mid-conversation with them; the call briefly paused and has just "
            f"reconnected. As {cfg['name']}, continue naturally from where you both left off "
            "— do NOT re-introduce yourself or greet them as if this is a new call. Warmly pick "
            "the thread back up from the last thing that was said."
        )
    elif remembered:
        greet = (
            f"Warmly welcome them back by feel (not by name). Briefly, as {cfg['name']}, say it's "
            "good to talk again, gently reference something you remember from before, and ask how "
            "they've been since."
        )
    else:
        greet = (
            f"Warmly greet them as {cfg['name']}, briefly say you're an AI companion here to "
            "listen any time. In the SAME short turn, gently ask two things together and "
            "naturally: how they're feeling right now, and whether they'd like you to just "
            "listen or also share a thought or suggestion here and there. Keep it warm and to "
            "one or two sentences, not a checklist."
        )
    if language == "hi":
        greet += " Speak in warm, natural Hindi."
    await session.generate_reply(instructions=greet)

    # Periodically checkpoint the live transcript so a pause preserves it.
    pusher = asyncio.create_task(_transcript_pusher(session, room))

    # On room close: stop the pusher, push one final snapshot so an abrupt end
    # still saves the latest turns, then summarise + persist long-term memory.
    async def _on_close():
        pusher.cancel()
        try:
            await pusher
        except (asyncio.CancelledError, Exception):  # noqa: BLE001
            pass
        await push_transcript(room, _snapshot_turns(session))
        summary = await summarise(session)
        await store_memory(room, summary)

    ctx.add_shutdown_callback(_on_close)


# The worker registers under an explicit agent name. In LiveKit Agents this
# switches the worker to EXPLICIT dispatch: it no longer auto-joins every room in
# the project (which is what let it hijack human calls), and only joins rooms it
# is explicitly dispatched to. The backend embeds this exact name in the join
# token's roomConfig for AI-companion rooms only, so the agent lands solely in AI
# sessions. This MUST match calls.aiCompanionAgentName in the Go backend.
AGENT_NAME = "companion"


def _options() -> WorkerOptions:
    return WorkerOptions(entrypoint_fnc=entrypoint, agent_name=AGENT_NAME)


if __name__ == "__main__":
    cli.run_app(_options())
