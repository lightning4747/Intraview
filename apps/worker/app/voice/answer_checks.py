"""Fast transcript checks before asking the model whether to advance."""

import re

_FILLER = frozenset(
    {
        "ahem",
        "ah",
        "alright",
        "check",
        "hello",
        "hey",
        "hi",
        "hmm",
        "mhm",
        "mm",
        "okay",
        "ok",
        "right",
        "sure",
        "testing",
        "uh",
        "um",
        "well",
        "yeah",
        "yep",
        "yes",
    }
)
_MIC_CHECK = re.compile(r"(?:can|could|do) you hear me(?: clearly| now)?")
_WAIT = re.compile(
    r"(?:just )?(?:one|a) (?:second|sec|moment)"
    r"|(?:please )?(?:let me think|hold on|give me a (?:second|moment))"
    r"|(?:can|could) (?:i have|you give me) (?:a second|some time|a moment)(?: to think)?"
)
_ADVANCE = re.compile(r"(?:skip(?: this question)?|next question)(?: please)?")
_PASS = re.compile(r"i (?:don't|do not) know")
_REPEAT = re.compile(
    r"(?:(?:can|could|would) you )?(?:please )?repeat(?: the question| that| it)?(?: please)?"
    r"|(?:sorry )?(?:what was the question|say that again|the question again)"
)
_INCOMPLETE = re.compile(
    r"\b(?:and\s+then|and|then|because|but|or|so\s+that|which|for\s+example|such\s+as|"
    r"the reason is|what i did was|what we did was)$"
)


def transcript_action(text: str) -> str | None:
    """Classify obvious filler, control phrases, or incomplete fragments locally."""
    words = re.findall(r"[\w']+", text.lower().replace("’", "'"))
    normalized = " ".join(words)
    filler_only = any(word in _FILLER for word in words) and all(
        word in _FILLER or word.isdecimal() for word in words
    )
    if not words or filler_only or _MIC_CHECK.fullmatch(normalized) or _WAIT.fullmatch(normalized):
        return "ignore"
    if _ADVANCE.fullmatch(normalized):
        return "advance"
    if _PASS.fullmatch(normalized):
        return "complete"
    if _REPEAT.fullmatch(normalized):
        return "repeat"
    if _INCOMPLETE.search(re.sub(r"(?:\s+(?:um|uh|hmm|mhm))+$", "", normalized)):
        return "continue"
    return None


def answer_check_fallback(text: str) -> str:
    """Fallback decision when the answer-check LLM call fails or times out."""
    words = re.findall(r"[\w']+", text.lower())
    substantive = [word for word in words if word not in _FILLER]
    short_answer = bool(substantive) and all(
        len(word) >= 3 or word.isdecimal() for word in substantive
    )
    return "complete" if len(substantive) >= 3 or short_answer else "continue"
