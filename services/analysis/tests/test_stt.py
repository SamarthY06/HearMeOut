from app.stt import MockSTT, Transcript, build


def test_mock_stt_is_deterministic_and_cycles():
    s = MockSTT(script=["a", "b"], lang="hi")
    assert s.transcribe(None, 16000)[0].text == "a"
    assert s.transcribe(None, 16000)[0].text == "b"
    assert s.transcribe(None, 16000)[0].text == "a"  # wraps around


def test_mock_stt_sets_lang_and_final():
    s = MockSTT(script=["hello"], lang="en")
    out = s.transcribe(None, 16000)
    assert isinstance(out[0], Transcript)
    assert out[0].lang == "en"
    assert out[0].is_final is True


def test_build_defaults_to_mock():
    assert isinstance(build("mock"), MockSTT)
    assert isinstance(build("anything-else"), MockSTT)
