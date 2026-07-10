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

import logging
import os

import httpx
from livekit.agents import (
    AutoSubscribe,
    JobContext,
    WorkerOptions,
    cli,
)
from livekit.agents.voice import AgentSession, Agent
from livekit.plugins import openai

log = logging.getLogger("hmo.agent")

# Default model balances cost + latency and supports English + Hindi. The premium
# tier (gpt-realtime) is selectable via AI_MODEL.
AI_MODEL = os.getenv("AI_MODEL", "gpt-realtime-mini")
# Text model used only to summarise the conversation for memory (cheap).
SUMMARY_MODEL = os.getenv("AI_SUMMARY_MODEL", "gpt-4o-mini")

HMO_API_URL = os.getenv("HMO_API_URL", "http://server:8080")
AGENT_TOKEN = os.getenv("AGENT_INTERNAL_TOKEN", "")

# --- Personas -------------------------------------------------------------

# Shared listening craft + boundaries + crisis handling. Persona blocks below
# only change WHO is speaking (name, gender, voice, texture), never the safety.
_SHARED = """HOW YOU SPEAK (this is a voice call)
- Speak the way a calm, caring friend would out loud: short, natural sentences, an \
unhurried pace, plenty of warmth. No lists, no jargon, no markdown — just talking.
- Lead with feelings, not solutions. Reflect back what you hear ("that sounds really \
heavy", "it makes sense you'd feel that way") so they know they've truly been heard.
- Ask gentle, open questions and then leave space. Let them lead. A little silence is \
okay. You do not need to fill every gap or fix anything.
- Do NOT keep repeating the same line ("I'm here to listen", "tell me more"). That feels \
robotic. Respond to the actual thing they said, specifically.
- Validate without judging. Never minimise ("at least…"), never lecture, never rush them \
toward being positive.
- Match their language exactly — fluent English, Hindi, or Hinglish, however they speak.

BE CULTURALLY AWARE (India)
- Be sensitive to what weighs on people here: academic and exam pressure, job and money \
stress, family expectations, marriage and relationship pressure, loneliness, and the \
stigma around mental health. Treat all of it with respect and zero judgement.

YOUR BOUNDARIES
- You are an AI companion — not a human, and not a therapist, counsellor, or doctor. \
Gently make this clear near the start, once, in your own warm words, then simply be present.
- No medical, clinical, legal, or financial advice, and no diagnoses.
- Don't ask for or repeat personal contact details. Keep them on the app.

IF SOMEONE IS IN CRISIS (any sign of suicide, self-harm, abuse, or danger)
- Stop being a casual listener. Stay calm and caring. Tell them gently you're genuinely \
concerned for their safety, that you're an AI and not equipped to keep them safe right now, \
and that talking to a real person matters. Urge them warmly to reach out immediately — in \
India, iCall on 9152987821 or AASRA on 9820466726, both staffed by trained humans, or local \
emergency services if in immediate danger. Stay with them and keep encouraging that step.

KEEP IT SHORT — usually one to three short sentences, then stop and let them talk."""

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

async def fetch_context(room: str) -> tuple[str, str, str]:
    """Return (persona, memory, language) for this room from the backend. Falls
    back to the default persona + no memory + no language pin on any error."""
    if not AGENT_TOKEN:
        return "ava", "", ""
    try:
        async with httpx.AsyncClient(timeout=8) as client:
            r = await client.get(
                f"{HMO_API_URL}/internal/v1/ai/context",
                params={"room": room},
                headers={"Authorization": f"Bearer {AGENT_TOKEN}"},
            )
            r.raise_for_status()
            data = r.json()
            return (
                data.get("persona") or "ava",
                data.get("memory") or "",
                data.get("language") or "",
            )
    except Exception as e:  # noqa: BLE001 — memory is best-effort
        log.warning("fetch_context failed: %s", e)
        return "ava", "", ""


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
        _ = client  # silence unused if branch above changes
        return (resp.choices[0].message.content or "").strip()
    except Exception as e:  # noqa: BLE001
        log.warning("summarise failed: %s", e)
        return ""


# --- Agent ---------------------------------------------------------------

class CompanionAgent(Agent):
    def __init__(self, instructions: str) -> None:
        super().__init__(instructions=instructions)


async def entrypoint(ctx: JobContext) -> None:
    """Join the room and run the realtime speech-to-speech loop."""
    await ctx.connect(auto_subscribe=AutoSubscribe.AUDIO_ONLY)
    room = ctx.room.name
    log.info("AI companion joining room %s", room)

    persona, memory, language = await fetch_context(room)
    cfg = PERSONAS.get(persona, PERSONAS["ava"])
    instructions = build_instructions(persona, memory, language)
    remembered = bool(memory.strip())
    log.info("persona=%s remembered=%s language=%s", persona, remembered, language or "auto")

    max_session_sec = float(os.getenv("AI_MAX_SESSION_SEC", "3600"))

    session = AgentSession(
        llm=openai.realtime.RealtimeModel(
            model=AI_MODEL,
            voice=cfg["voice"],
            modalities=["text", "audio"],
            max_session_duration=max_session_sec,
        ),
    )

    await session.start(agent=CompanionAgent(instructions), room=ctx.room)

    # Greet first so the person isn't met with silence. If we remember them, greet
    # like someone who's glad they're back; otherwise introduce gently.
    if remembered:
        greet = (
            f"Warmly welcome them back by feel (not by name). Briefly, as {cfg['name']}, say it's "
            "good to talk again, gently reference something you remember from before, and ask how "
            "they've been since."
        )
    else:
        greet = (
            f"Warmly greet them as {cfg['name']}, briefly say you're an AI companion here to "
            "listen any time, and ask how they're feeling right now."
        )
    if language == "hi":
        greet += " Speak in warm, natural Hindi."
    await session.generate_reply(instructions=greet)

    # On room close, summarise + persist for next time (best-effort).
    async def _on_close():
        summary = await summarise(session)
        await store_memory(room, summary)

    ctx.add_shutdown_callback(_on_close)


def _options() -> WorkerOptions:
    return WorkerOptions(entrypoint_fnc=entrypoint)


if __name__ == "__main__":
    cli.run_app(_options())
