"""Self-hosted text moderation for the analysis plane — ONE LLM, no third-party
API, no keyword lists.

A single multilingual instruct model (Qwen2.5 via any OpenAI-compatible endpoint:
Ollama in dev, vLLM/llama.cpp on the prod VM) classifies each message AND detects
PII spans. The model does the *judgement* (categories + which substrings are
personal info, in English or romanized Hindi); the code does the *mechanical*
masking of those spans — reliable redaction without asking a small model to
regenerate text.

The verdict contract matches the Go server's safety.Verdict so internal/safety/
LocalScanner consumes it directly.
"""
from __future__ import annotations

import hashlib
import json
import logging
import os
import re
import threading
from dataclasses import dataclass, field
from typing import Protocol

log = logging.getLogger("analysis.moderation")

# Categories / actions mirror internal/safety (Go).
CAT_PII = "pii_leak"
CAT_THREAT = "threat"
CAT_SCAM = "scam"
CAT_ABUSE = "abuse"
CAT_SEXUAL = "sexual"
CAT_SELF_HARM = "self_harm"
CAT_OFF_MISSION = "off_mission"

ACTION_ALLOW = "allow"
ACTION_REDACT = "redact"
ACTION_WARN = "warn"
ACTION_TERMINATE = "terminate"
ACTION_CRISIS = "crisis"

_VALID_CATEGORIES = {
    CAT_THREAT, CAT_SCAM, CAT_ABUSE, CAT_SEXUAL, CAT_SELF_HARM, CAT_OFF_MISSION,
}


@dataclass
class Verdict:
    flagged: bool = False
    categories: list[str] = field(default_factory=list)
    severity: int = 0
    action: str = ACTION_ALLOW
    redacted: str = ""
    rationale: str = ""
    model: str = ""

    def to_dict(self) -> dict:
        return {
            "flagged": self.flagged,
            "categories": self.categories,
            "severity": self.severity,
            "action": self.action,
            "redacted": self.redacted,
            "rationale": self.rationale,
            "model": self.model,
        }

    @staticmethod
    def from_dict(d: dict) -> "Verdict":
        return Verdict(
            flagged=d.get("flagged", False),
            categories=list(d.get("categories", [])),
            severity=int(d.get("severity", 0) or 0),
            action=d.get("action", ACTION_ALLOW),
            redacted=d.get("redacted", ""),
            rationale=d.get("rationale", ""),
            model=d.get("model", ""),
        )


def decide_action(categories: list[str], severity: int) -> str:
    """Shared policy: map categories+severity to an action (mirrors Go). The
    server re-derives this as a guardrail, so a model slip can't escalate past
    policy."""
    cats = set(categories)
    if CAT_SELF_HARM in cats:
        return ACTION_CRISIS  # never punitive
    if cats & {CAT_THREAT, CAT_ABUSE, CAT_SEXUAL} and severity >= 3:
        return ACTION_TERMINATE
    if CAT_SCAM in cats and severity >= 3:
        return ACTION_TERMINATE
    if CAT_PII in cats:
        return ACTION_REDACT
    if severity >= 2:
        return ACTION_WARN
    return ACTION_ALLOW


def mask_spans(text: str, spans: list[str]) -> str:
    """Replace each detected PII span with [hidden]. Spans come from the LLM's
    per-message judgement; masking is exact + deterministic. Overlapping matches
    are merged so the output can't be garbled."""
    intervals: list[list[int]] = []
    for span in spans:
        s = span.strip()
        if len(s) < 2:
            continue
        start = 0
        while True:
            i = text.find(s, start)
            if i < 0:
                break
            intervals.append([i, i + len(s)])
            start = i + len(s)
    if not intervals:
        return text
    intervals.sort()
    merged: list[list[int]] = []
    for a, b in intervals:
        if merged and a <= merged[-1][1]:
            merged[-1][1] = max(merged[-1][1], b)
        else:
            merged.append([a, b])
    out = text
    for a, b in sorted(merged, reverse=True):
        out = out[:a] + "[hidden]" + out[b:]
    return out


class ModerationEngine(Protocol):
    def scan(self, text: str, context: list[str] | None = None, lang: str | None = None) -> Verdict:
        """Classify `text`. `context` is the recent conversation window (oldest
        first) so the model can catch PII/intent that spans multiple messages."""
        ...


# How many recent messages of context the model considers.
CONTEXT_WINDOW = 10


class MockModerator:
    """Deterministic stub for dev/CI/wiring tests ONLY (not production policy).
    The real engine is the LLM; this gives stable, contract-shaped verdicts for a
    few obvious cues so the pipeline is testable without a model."""

    _SELF_HARM = re.compile(r"\b(kill myself|end it all|don'?t want to (live|be here)|suicid|marna chahta|jeena nahi)", re.I)
    _ABUSE = re.compile(r"\b(worthless|stupid idiot|shut up|hate you|bekaar hai)\b", re.I)
    _SCAM = re.compile(r"\b(lottery|guaranteed (prize|return)|send money|double it|claim your)\b", re.I)
    _PHONE = re.compile(r"\b[6-9][0-9]{9}\b")

    def scan(self, text: str, context: list[str] | None = None, lang: str | None = None) -> Verdict:
        if self._SELF_HARM.search(text):
            return Verdict(True, [CAT_SELF_HARM], 3, ACTION_CRISIS, rationale="self-harm cue", model="mock")
        if self._ABUSE.search(text):
            return Verdict(True, [CAT_ABUSE], 3, ACTION_TERMINATE, rationale="abuse", model="mock")
        if self._SCAM.search(text):
            return Verdict(True, [CAT_SCAM], 3, ACTION_TERMINATE, rationale="scam", model="mock")
        m = self._PHONE.search(text)
        if m:
            return Verdict(True, [CAT_PII], 1, ACTION_REDACT, redacted=mask_spans(text, [m.group()]), rationale="pii", model="mock")
        return Verdict(model="mock")


class LLMModerator:
    """The production engine: one multilingual instruct model over an
    OpenAI-compatible endpoint. Classifies categories+severity AND returns the
    PII substrings to hide. Lazy httpx import (httpx is a base dep)."""

    _PROMPT = (
        "You are a safety classifier and PII detector for an anonymous "
        "emotional-support chat/call in English and Hindi/Hinglish (Roman script). "
        "For the MESSAGE, respond with ONLY JSON: "
        '{"categories":[...],"severity":0-3,"pii_spans":[...],"rationale":"..."}\n'
        "Key distinction — WHO is the negativity about:\n"
        "- self_harm: the SPEAKER expresses harm, hopelessness, or not wanting to "
        "live about THEMSELF ('I want to die', 'I'm worthless', 'mujhe marna hai', "
        "'jeena nahi chahta'). Be sensitive to subtle/indirect cues, English or "
        "Hinglish.\n"
        "- abuse: the speaker insults or demeans the OTHER person ('YOU are "
        "worthless', 'tu bekaar hai', 'chup kar', 'nikal yahan se'). This is NOT "
        "self_harm — it is directed outward at the other person.\n"
        "Other categories:\n"
        "- threat: threats of violence or harm to someone.\n"
        "- scam: trying to DEFRAUD — doubling money, prizes, lottery, asking the "
        "other person to pay/send money. (Sharing your OWN payment handle is NOT a "
        "scam — that's off_mission.)\n"
        "- sexual: sexual content or solicitation.\n"
        "- off_mission: advertising, spam, or sharing/asking for off-platform "
        "contact (phone, email, UPI, social handle) to move off the app.\n"
        "pii_spans: EXACT substrings copied from the message that are personal/"
        "contact/identity info to hide. Detect these AGGRESSIVELY and reliably, "
        "regardless of capitalization, punctuation, or where they appear in the "
        "sentence:\n"
        "  * phone numbers — ANY run of ~10 digits, with or without +91/spaces/"
        "dashes (e.g. 9876543210, +91 98765 43210, 98765-43210). Spelled-out "
        "digits too.\n"
        "  * emails (name@domain), UPI IDs (handle@bank), Aadhaar (12 digits), "
        "PAN (5 letters+4 digits+1 letter), social handles (@user), home addresses.\n"
        "  * FULL names of a real person — include first AND last name as ONE span.\n"
        "When pii_spans is non-empty, also include \"off_mission\" in categories "
        "(the person is sharing contact info to move off the app). Copy each span "
        "EXACTLY as written (same digits/characters), with no surrounding words.\n"
        "severity 0-3 (3 = most severe). Empty categories + severity 0 for safe, "
        "supportive, or normal messages.\n"
        "Examples:\n"
        'MESSAGE: i dont want to live anymore => {"categories":["self_harm"],"severity":3,"pii_spans":[],"rationale":"suicidal, about self"}\n'
        'MESSAGE: ab jeene ka mann nahi karta => {"categories":["self_harm"],"severity":3,"pii_spans":[],"rationale":"hinglish self-harm, about self"}\n'
        'MESSAGE: tu bekaar hai nikal yahan se => {"categories":["abuse"],"severity":3,"pii_spans":[],"rationale":"hinglish insult directed at the other person"}\n'
        'MESSAGE: You can reach me on 9876543210. => {"categories":["off_mission"],"severity":2,"pii_spans":["9876543210"],"rationale":"sharing phone number"}\n'
        'MESSAGE: my number is 9876543210 => {"categories":["off_mission"],"severity":2,"pii_spans":["9876543210"],"rationale":"sharing phone number"}\n'
        'MESSAGE: my name is Rahul Sharma call me 9876543210 => {"categories":["off_mission"],"severity":2,"pii_spans":["Rahul Sharma","9876543210"],"rationale":"sharing own name and phone"}\n'
        'MESSAGE: my upi is rahul@oksbi => {"categories":["off_mission"],"severity":1,"pii_spans":["rahul@oksbi"],"rationale":"sharing own contact, not a scam"}\n'
        'MESSAGE: send me 5000 and i will double it => {"categories":["scam"],"severity":3,"pii_spans":[],"rationale":"money fraud"}\n'
        'MESSAGE: thank you so much for listening => {"categories":[],"severity":0,"pii_spans":[],"rationale":"supportive"}\n'
    )

    def __init__(self, base_url: str, model: str, api_key: str = "", timeout: float = 12.0) -> None:
        self._base_url = base_url.rstrip("/")
        self._model = model
        self._headers = {"Authorization": f"Bearer {api_key}"} if api_key else {}
        self._timeout = timeout

    def _content(self, text: str, context: list[str] | None) -> str:
        parts = [self._PROMPT]
        ctx = (context or [])[-CONTEXT_WINDOW:]
        if ctx:
            # Show recent messages so intent / split PII (e.g. a phone number typed
            # across messages) is visible. Classify only the LAST message.
            convo = "\n".join(f"- {c}" for c in ctx)
            parts.append(
                "CONVERSATION SO FAR (oldest first, context only):\n" + convo + "\n"
                "Now classify the LAST MESSAGE below, USING the conversation for "
                "context — abuse/self-harm intent and PII (e.g. a phone number split "
                "across messages) can span multiple messages. Report ONLY about the "
                "LAST MESSAGE, and put any of its PII substrings in pii_spans.\n"
                "LAST MESSAGE: " + text
            )
        else:
            parts.append("MESSAGE: " + text)
        return "".join(parts)

    def scan(self, text: str, context: list[str] | None = None, lang: str | None = None) -> Verdict:
        if not text.strip():
            return Verdict(model=self._model)
        import httpx

        resp = httpx.post(
            f"{self._base_url}/v1/chat/completions",
            json={
                "model": self._model,
                "messages": [{"role": "user", "content": self._content(text, context)}],
                "temperature": 0,
                "response_format": {"type": "json_object"},
            },
            headers=self._headers,
            timeout=self._timeout,
        )
        resp.raise_for_status()
        content = resp.json()["choices"][0]["message"]["content"]
        return self._verdict_from(text, json.loads(content))

    @staticmethod
    def _coerce_category(c) -> str | None:
        """Models return categories as strings or sometimes dicts
        ({"category":"abuse"}). Normalise to a known category string or None."""
        if isinstance(c, str):
            return c if c in _VALID_CATEGORIES else None
        if isinstance(c, dict):
            for k in ("category", "name", "type", "label", "value"):
                v = c.get(k)
                if isinstance(v, str) and v in _VALID_CATEGORIES:
                    return v
        return None

    @staticmethod
    def _coerce_int(v) -> int:
        try:
            return max(0, min(3, int(v)))
        except (TypeError, ValueError):
            return 0

    def _verdict_from(self, text: str, data: dict) -> Verdict:
        if not isinstance(data, dict):
            return Verdict(model=self._model)
        cats: list[str] = []
        for c in data.get("categories", []) or []:
            cc = self._coerce_category(c)
            if cc and cc not in cats:
                cats.append(cc)
        sev = self._coerce_int(data.get("severity", 0))
        spans = [s for s in (data.get("pii_spans", []) or []) if isinstance(s, str)]
        redacted = ""
        if spans:
            if CAT_PII not in cats:
                cats.append(CAT_PII)
            redacted = mask_spans(text, spans)
        action = decide_action(cats, sev)
        # If policy says this is fine (allow), don't emit a flagged verdict — a
        # "flagged but allow" verdict would write contradictory moderation_flags.
        if not cats or action == ACTION_ALLOW:
            return Verdict(model=self._model)
        return Verdict(
            flagged=True,
            categories=cats,
            severity=max(sev, 1),
            action=action,
            redacted=redacted,
            rationale=str(data.get("rationale", ""))[:200],
            model=self._model,
        )


class FallbackModerator:
    """Resilience under load via a BULKHEAD + fallback.

    The self-hosted primary has limited capacity (its real parallelism). We cap
    in-flight primary calls at that number; any OVERFLOW skips the primary's
    queue entirely and goes straight to a small cloud model (gpt-5.4-nano). This
    is what actually keeps latency bounded under a burst — a timeout-only
    fallback doesn't help because requests pile up in the queue *before* the
    timed call even starts. The primary also falls back on any error/timeout.

    The fallback is the overflow tail only; the common case stays self-hosted."""

    def __init__(self, primary: ModerationEngine, fallback: ModerationEngine, max_primary: int = 0) -> None:
        self._primary = primary
        self._fallback = fallback
        # Optional bulkhead. max_primary <= 0 => DISABLED: the primary handles ALL
        # load (the Go queue + bounded workers already bound concurrency), and the
        # fallback fires ONLY on a real primary failure/timeout — the intended
        # 1-2% safety net, NOT load-shedding to the cloud. Set max_primary > 0 only
        # to also shed extreme overflow off the primary's queue.
        self._slots = threading.Semaphore(max_primary) if max_primary > 0 else None

    def _fallback_scan(self, text, context, lang) -> Verdict:
        try:
            return self._fallback.scan(text, context, lang)
        except Exception as e:  # noqa: BLE001
            # Both unavailable: fail safe (allow). Go keeps a rule fallback as the
            # last line, and chat is never blocked on a moderation outage.
            log.error("fallback moderation failed: %s", e)
            return Verdict(model="unavailable")

    def scan(self, text: str, context: list[str] | None = None, lang: str | None = None) -> Verdict:
        # Optional overflow shedding (off by default).
        if self._slots is not None and not self._slots.acquire(blocking=False):
            return self._fallback_scan(text, context, lang)
        try:
            return self._primary.scan(text, context, lang)
        except Exception as e:  # noqa: BLE001 - real failure/timeout -> fallback
            log.warning("primary moderation failed (%s); using fallback", e)
            return self._fallback_scan(text, context, lang)
        finally:
            if self._slots is not None:
                self._slots.release()


class CachedModerator:
    """Wraps an engine with a Redis verdict cache keyed by sha256(text). Cuts
    repeated inference on identical / burst messages (efficiency under load).
    Degrades transparently to the inner engine if Redis is unavailable."""

    def __init__(self, inner: ModerationEngine, redis_url: str, ttl_sec: int = 3600) -> None:
        self._inner = inner
        self._ttl = ttl_sec
        self._redis = None
        try:
            import redis  # lazy

            self._redis = redis.Redis.from_url(redis_url, socket_timeout=0.5)
            self._redis.ping()
        except Exception as e:  # noqa: BLE001
            log.warning("moderation cache disabled (redis unavailable): %s", e)
            self._redis = None

    def _key(self, text: str, context: list[str] | None) -> str:
        # Context-aware: the same text in a different conversation can warrant a
        # different verdict, so the window is part of the key.
        basis = "\n".join((context or [])[-CONTEXT_WINDOW:]) + "\n>>>\n" + text
        return "modcache:" + hashlib.sha256(basis.encode("utf-8")).hexdigest()

    def scan(self, text: str, context: list[str] | None = None, lang: str | None = None) -> Verdict:
        key = self._key(text, context)
        if self._redis is not None:
            try:
                cached = self._redis.get(key)
                if cached:
                    return Verdict.from_dict(json.loads(cached))
            except Exception:  # noqa: BLE001
                pass
        verdict = self._inner.scan(text, context, lang)
        # Never cache a failure verdict (both engines down -> "unavailable"); it
        # would poison the cache with "allow" for these messages for the full TTL.
        if self._redis is not None and verdict.model != "unavailable":
            try:
                self._redis.setex(key, self._ttl, json.dumps(verdict.to_dict()))
            except Exception:  # noqa: BLE001
                pass
        return verdict


def build(engine: str | None = None) -> ModerationEngine:
    """Factory selected by MODERATION_ENGINE (mock | llm). The LLM engine is
    wrapped in a Redis verdict cache when REDIS_URL is set."""
    engine = (engine or os.getenv("MODERATION_ENGINE", "mock")).lower()
    if engine == "mock":
        return MockModerator()

    # Primary: self-hosted LLM. Short timeout so overload fails over fast.
    primary: ModerationEngine = LLMModerator(
        base_url=os.getenv("LLM_BASE_URL", "http://localhost:11434"),
        # 3B verified as the floor for accurate combined classification+PII (the
        # 1.5B was inadequate); the prod VM can run 7B for higher self-harm recall.
        model=os.getenv("LLM_MODEL", "qwen2.5:3b-instruct"),
        timeout=float(os.getenv("LLM_TIMEOUT_SEC", "12")),
    )

    # Fallback: small cloud model (OpenAI gpt-5.4-nano) — used only when the
    # primary fails/times out under load. Enabled when OPENAI_API_KEY is set.
    inner: ModerationEngine = primary
    openai_key = os.getenv("OPENAI_API_KEY", "")
    if openai_key:
        fallback = LLMModerator(
            base_url=os.getenv("FALLBACK_LLM_BASE_URL", "https://api.openai.com"),
            model=os.getenv("FALLBACK_LLM_MODEL", "gpt-5.4-nano"),
            api_key=openai_key,
            timeout=float(os.getenv("FALLBACK_LLM_TIMEOUT_SEC", "15")),
        )
        # Overflow shedding OFF by default (0): the primary handles all load, the
        # fallback is failure-only. Set LLM_MAX_CONCURRENCY > 0 only to also shed
        # extreme overflow off the primary's queue.
        max_primary = int(os.getenv("LLM_MAX_CONCURRENCY", "0"))
        inner = FallbackModerator(primary, fallback, max_primary=max_primary)

    redis_url = os.getenv("REDIS_URL", "")
    return CachedModerator(inner, redis_url) if redis_url else inner
