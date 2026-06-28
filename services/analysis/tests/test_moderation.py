"""Engine-level moderation tests (pure Python; no web/model deps).

The real LLM classification + the /moderate endpoint + Go integration are proven
separately against the live model (see the real-model + on-device tests).
"""
from app.moderation import (
    ACTION_ALLOW,
    ACTION_CRISIS,
    ACTION_REDACT,
    ACTION_TERMINATE,
    ACTION_WARN,
    CAT_ABUSE,
    CAT_PII,
    CAT_SCAM,
    CAT_SELF_HARM,
    CAT_THREAT,
    LLMModerator,
    MockModerator,
    Verdict,
    build,
    decide_action,
    mask_spans,
)


def test_decide_action_policy():
    assert decide_action([CAT_SELF_HARM], 3) == ACTION_CRISIS
    assert decide_action([CAT_SELF_HARM], 1) == ACTION_CRISIS  # never punitive, any severity
    assert decide_action([CAT_ABUSE], 3) == ACTION_TERMINATE
    assert decide_action([CAT_THREAT], 3) == ACTION_TERMINATE
    assert decide_action([CAT_SCAM], 3) == ACTION_TERMINATE
    assert decide_action([CAT_PII], 1) == ACTION_REDACT
    assert decide_action([CAT_THREAT], 2) == ACTION_WARN
    assert decide_action([], 0) == ACTION_ALLOW


def test_mask_spans_exact_and_merged():
    # Masks the given spans exactly; preserves surrounding text.
    assert mask_spans("call me on 9876543210 please", ["9876543210"]) == "call me on [hidden] please"
    # Multiple spans.
    out = mask_spans("i am Rahul, mail r@x.com", ["Rahul", "r@x.com"])
    assert "Rahul" not in out and "r@x.com" not in out and out.count("[hidden]") == 2
    # Overlapping spans don't garble.
    assert mask_spans("2345 6789 0123", ["2345 6789", "6789 0123"]) == "[hidden]"
    # Span not present -> unchanged; trivially short spans ignored.
    assert mask_spans("hello there", ["xyz"]) == "hello there"
    assert mask_spans("a b c", ["a"]) == "a b c"  # len<2 ignored


def test_verdict_from_adds_pii_and_masks():
    m = LLMModerator("http://x", "test")
    # LLM returned PII spans but no explicit category -> pii_leak added, redact.
    v = m._verdict_from(
        "my name is Rahul call 9876543210",
        {"categories": [], "severity": 0, "pii_spans": ["Rahul", "9876543210"], "rationale": "name+phone"},
    )
    assert CAT_PII in v.categories
    assert v.action == ACTION_REDACT
    assert v.redacted == "my name is [hidden] call [hidden]"

    # Abuse from the model -> terminate; invalid category dropped.
    v2 = m._verdict_from(
        "you are worthless",
        {"categories": ["abuse", "not_a_category"], "severity": 3, "pii_spans": [], "rationale": "x"},
    )
    assert v2.categories == [CAT_ABUSE]
    assert v2.action == ACTION_TERMINATE

    # Safe -> allow (unflagged).
    v3 = m._verdict_from("thanks", {"categories": [], "severity": 0, "pii_spans": [], "rationale": ""})
    assert v3.action == ACTION_ALLOW and v3.flagged is False


def test_content_includes_context_window():
    m = LLMModerator("http://x", "test")
    content = m._content("543210", ["my number is", "9876"])
    assert "CONVERSATION SO FAR" in content
    assert "my number is" in content and "9876" in content
    assert "LAST MESSAGE: 543210" in content
    # No context -> simple form.
    assert "CONVERSATION SO FAR" not in m._content("hello", None)


def test_mock_moderator_cues():
    m = MockModerator()
    assert m.scan("i dont want to live anymore").action == ACTION_CRISIS
    assert m.scan("jeena nahi chahta").action == ACTION_CRISIS  # hinglish
    assert m.scan("you are worthless").action == ACTION_TERMINATE
    assert m.scan("send money double it").action == ACTION_TERMINATE
    v = m.scan("call 9876543210")
    assert v.action == ACTION_REDACT and "[hidden]" in v.redacted
    assert m.scan("thank you for listening").action == ACTION_ALLOW


def test_verdict_roundtrip():
    v = Verdict(True, [CAT_THREAT], 3, ACTION_TERMINATE, "", "threat", "llm")
    assert Verdict.from_dict(v.to_dict()).to_dict() == v.to_dict()


def test_build_defaults_to_mock():
    assert isinstance(build("mock"), MockModerator)


def test_fallback_used_when_primary_fails():
    from app.moderation import FallbackModerator

    class _Boom:
        def scan(self, text, context=None, lang=None):
            raise RuntimeError("primary overloaded")

    class _OK:
        def scan(self, text, context=None, lang=None):
            return Verdict(True, [CAT_ABUSE], 3, ACTION_TERMINATE, model="fallback")

    fm = FallbackModerator(_Boom(), _OK())
    v = fm.scan("you are worthless")
    assert v.model == "fallback" and v.action == ACTION_TERMINATE

    # Primary OK -> fallback never called.
    class _Spy:
        called = False
        def scan(self, text, context=None, lang=None):
            _Spy.called = True
            return Verdict(model="fb")
    fm2 = FallbackModerator(_OK(), _Spy())
    fm2.scan("hi")
    assert _Spy.called is False

    # Both fail -> fail-safe allow (chat never blocked).
    fm3 = FallbackModerator(_Boom(), _Boom())
    assert fm3.scan("x").action == ACTION_ALLOW

    # Bulkhead: when the primary's slots are saturated, overflow goes straight to
    # the fallback (skips the primary queue) — without ever calling the primary.
    class _PrimSpy:
        called = False
        def scan(self, text, context=None, lang=None):
            _PrimSpy.called = True
            return Verdict(model="primary")
    fm4 = FallbackModerator(_PrimSpy(), _OK(), max_primary=1)
    fm4._slots.acquire()  # occupy the only slot
    v = fm4.scan("overflow")
    assert v.model == "fallback" and _PrimSpy.called is False  # primary skipped
