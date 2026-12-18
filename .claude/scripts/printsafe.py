"""Text safe to print, and a time read from text: the two helpers of the
scripts that print what others wrote (such as maintain.py and
guide_dupes.py).
Standard library only.

PR titles, branch names, ledger rows and review files are data: whatever
of them reaches a terminal goes through clean() first (CLAUDE.md, Security
rules).
"""

import re
from datetime import datetime

# C0 and C1 controls (tab and newline included: one field, one line), DEL,
# and the bidi controls (CLAUDE.md Security rules), the Arabic letter mark too.
_UNSAFE = re.compile("[\x00-\x1f\x7f-\x9f\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]")


def clean(s, limit=None):
    """Text safe to print: controls and bidi overrides replaced, cut to limit."""
    s = _UNSAFE.sub("?", str(s))
    if limit is not None and len(s) > limit:
        s = s[: limit - 1] + "…"
    return s


def parse_time(s):
    """The time an ISO 8601 text names (GitHub's trailing Z too), or None."""
    try:
        return datetime.fromisoformat(s.replace("Z", "+00:00"))
    except (AttributeError, ValueError):
        return None
