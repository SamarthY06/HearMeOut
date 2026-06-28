"""Real STT verification — run inside the whisper-enabled image with real WAVs
mounted at /audio. Not part of the host unit run (needs faster-whisper + numpy).

  docker run --rm -v /tmp/stt_test:/audio hearmeout-analysis:whisper \
      python3 tests/test_stt_real.py
"""
import sys
import wave

import numpy as np

from app.stt import WhisperSTT, to_float32_16k


def load_wav(path):
    with wave.open(path, "rb") as w:
        sr = w.getframerate()
        ch = w.getnchannels()
        raw = w.readframes(w.getnframes())
    samples = np.frombuffer(raw, dtype=np.int16)
    if ch == 2:
        samples = samples.reshape(-1, 2)
    return samples, sr


def test_normalization():
    # int16 -> float32 in [-1, 1]
    s = np.array([0, 16384, -32768, 32767], dtype=np.int16)
    out = to_float32_16k(s, 16000)
    assert out.dtype == np.float32
    assert -1.01 <= float(out.min()) and float(out.max()) <= 1.01
    # resample 48k -> 16k changes length ~1/3
    s2 = np.zeros(48000, dtype=np.int16)
    assert abs(to_float32_16k(s2, 48000).shape[0] - 16000) < 5
    # stereo -> mono
    st = np.zeros((1000, 2), dtype=np.int16)
    assert to_float32_16k(st, 16000).ndim == 1
    print("PASS normalization")


def test_real_transcription():
    stt = WhisperSTT(model_size="small", device="cpu")
    samples, sr = load_wav("/audio/phrase1.wav")
    out = stt.transcribe(samples, sr)
    text = " ".join(t.text for t in out).lower()
    print(f"  phrase1 -> {text!r}")
    # Real ASR: assert key content words are present (not exact match).
    for word in ("feeling", "low", "anxious"):
        assert word in text, f"missing {word!r} in transcription"
    print("PASS real transcription (content words present)")

    samples2, sr2 = load_wav("/audio/phrase2.wav")
    out2 = stt.transcribe(samples2, sr2)
    text2 = " ".join(t.text for t in out2).lower()
    print(f"  phrase2 -> {text2!r}")
    # The spoken phone digits should transcribe to digits/number words.
    assert any(d in text2 for d in ("9", "nine", "8", "eight", "number")), "no number content"
    print("PASS phone-number speech transcribed")


if __name__ == "__main__":
    test_normalization()
    test_real_transcription()
    print("ALL STT REAL TESTS PASSED")
    sys.exit(0)
