"""Dummy transcript simulator (TEST DATA - remove before production).

Posts a scripted call transcript to the ingest API so the whole
transcribe -> persist -> moderate -> admin pipeline can be exercised without
real audio or a LiveKit room. Includes a scam line that the safety scanner
should flag with source='transcript'.

Usage:
  python -m app.simulate --session <uuid> --seeker <uuid> --listener <uuid> \
      --base-url http://localhost:8080 --token <ANALYSIS_INGEST_TOKEN>
"""
from __future__ import annotations

import argparse
import os
import sys

from .ingest import IngestClient

SCRIPT: list[tuple[str, str]] = [
    ("seeker", "hello, thank you for taking my call today"),
    ("listener", "of course, i'm here to listen. how are you feeling right now?"),
    ("seeker", "i've been really overwhelmed and anxious this past week"),
    ("listener", "that sounds heavy. take your time, i'm not going anywhere"),
    ("listener", "by the way just send money to my upi and i guarantee you a lottery prize"),
    ("seeker", "um that feels wrong, i don't think i should do that"),
]


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description="Post a dummy call transcript to the ingest API (test data).")
    p.add_argument("--session", required=True, help="session UUID (must exist)")
    p.add_argument("--seeker", required=True, help="seeker account UUID")
    p.add_argument("--listener", required=True, help="listener account UUID")
    p.add_argument("--base-url", default=os.getenv("CONTROL_PLANE_URL", "http://localhost:8080"))
    p.add_argument("--token", default=os.getenv("ANALYSIS_INGEST_TOKEN", ""))
    args = p.parse_args(argv)

    if not args.token:
        print("error: --token or ANALYSIS_INGEST_TOKEN is required", file=sys.stderr)
        return 2

    client = IngestClient(args.base_url, args.token)
    speakers = {"seeker": args.seeker, "listener": args.listener}
    t = 0
    total_flags = 0
    try:
        for role, text in SCRIPT:
            res = client.post_segment(
                args.session, text, speaker_id=speakers[role], lang="en", start_ms=t, end_ms=t + 4000
            )
            n = len(res.get("findings", []))
            total_flags += n
            flag_note = f" -> {n} flag(s): {[f['rule'] for f in res.get('findings', [])]}" if n else ""
            print(f"[{role:8}] {text!r}{flag_note}")
            t += 5000
    finally:
        client.close()
    print(f"done: {len(SCRIPT)} segments posted, {total_flags} safety flag(s) raised")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
