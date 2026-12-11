"""Unit tests for fast local transcript classification and fallback checks."""

from app.voice.answer_checks import answer_check_fallback, transcript_action


def test_transcript_action_ignores_fillers_mic_checks_and_waits() -> None:
    assert transcript_action("") == "ignore"
    assert transcript_action("um uh okay") == "ignore"
    assert transcript_action("Can you hear me clearly?") == "ignore"
    assert transcript_action("Just a second") == "ignore"
    assert transcript_action("Let me think") == "ignore"
    assert transcript_action("hold on") == "ignore"


def test_transcript_action_handles_control_phrases() -> None:
    assert transcript_action("next question please") == "advance"
    assert transcript_action("skip this question") == "advance"
    assert transcript_action("I don't know") == "complete"
    assert transcript_action("Could you please repeat the question?") == "repeat"


def test_transcript_action_detects_incomplete_fragments() -> None:
    assert transcript_action("I built a cache because") == "continue"
    assert transcript_action("We migrated Postgres and then um") == "continue"


def test_transcript_action_returns_none_for_substantive_answer() -> None:
    assert transcript_action("I reduced p99 latency by adding a Redis read-through cache.") is None


def test_answer_check_fallback_distinguishes_substantive_vs_fragment() -> None:
    assert answer_check_fallback("um uh") == "continue"
    assert answer_check_fallback("I") == "continue"
    assert answer_check_fallback("PostgreSQL") == "complete"
    assert answer_check_fallback("We sharded the database by tenant") == "complete"
