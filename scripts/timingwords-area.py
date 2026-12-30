#!/usr/bin/env python3
# Writes testdata/snapshots/timingwords.cql, the area of plan 037
# (docs/plans/037-timing-boundary-words.md), to standard output.
#
# Usage: python3 scripts/timingwords-area.py > testdata/snapshots/timingwords.cql
#        python3 scripts/timingwords-area.py --check testdata/snapshots/timingwords.answers.tsv
#            the answers of this engine held to the oracle
#        python3 scripts/timingwords-area.py --verdicts testdata/snapshots/timingwords.divergences.tsv
#            the classification of the divergences with the references
#
# The oracle is pure Python and shares nothing with the engine but the text of CQL
# 1.5.3 and the reading the plan records. A row is built from its parts, so nothing
# here reads CQL: a phrase is the comparison it is equivalent to (Language
# Semantics, Timing Phrases), over the Start and the End of the intervals.
import datetime as dt
import sys
from decimal import Decimal as Dc, getcontext

getcontext().prec = 60
PLAN = "docs/plans/037-timing-boundary-words.md"
SPEC = "https://cql.hl7.org/N1A/09-b-cqlreference.html"
SEMANTICS = "https://cql.hl7.org/N1A/05-languagesemantics.html#timing-phrases"
STEP = Dc("0.00000001")
MAXDEC = Dc("99999999999999999999.99999999")
RANGES = {"Integer": (-2**31, 2**31 - 1), "Long": (-2**63, 2**63 - 1),
          "Decimal": (-MAXDEC, MAXDEC), "Quantity": (-MAXDEC, MAXDEC)}
NUMERIC = tuple(RANGES)
TEMPORAL = ("Date", "DateTime", "Time")
UNITS = ["year", "month", "day", "hour", "minute", "second"]

# ------------------------------------------------------------------------- values
# A number is a Python number. A temporal value is the tuple of the components it
# states, year to second, the second holding the milliseconds; a Time is the same
# tuple with no date (None, None, None).


def temporal(text):
    """(type, components) of a CQL literal, all at UTC."""
    body = text[1:].removesuffix("Z")
    date, sep, time = body.partition("T")
    parts = [int(x) for x in date.split("-")] if date else [None, None, None]
    if time:
        h = time.split(":")
        parts += [int(x) for x in h[:2]]
        if len(h) == 3:
            parts.append(Dc(h[2]))
    return ("Time" if not date else "DateTime" if sep else "Date"), tuple(parts)


def step(kind, v, d):
    """The successor (d=1) or predecessor (d=-1), None where the type has none."""
    if kind in NUMERIC:
        r = v + d * (STEP if kind in ("Decimal", "Quantity") else 1)
        lo, hi = RANGES[kind]
        return r if lo <= r <= hi else None
    n = len(v)
    y, mo, day, h, mi, s = list(v) + [None] * (6 - n)
    try:
        if n == 1:
            return (dt.date(y + d, 1, 1).year,)
        if n == 2:
            m = y * 12 + mo - 1 + d
            return (dt.date(m // 12, m % 12 + 1, 1).year, m % 12 + 1)
        base = dt.datetime(y or 2000, mo or 1, day or 2, h or 0, mi or 0, int(s or 0),
                           int((s or 0) % 1 * 1000) * 1000)
        ms = s is not None and s.as_tuple().exponent < 0
        unit = {3: dt.timedelta(days=1), 4: dt.timedelta(hours=1), 5: dt.timedelta(minutes=1),
                6: dt.timedelta(milliseconds=1) if ms else dt.timedelta(seconds=1)}[n]
        r = base + d * unit
    except (ValueError, OverflowError):
        return None
    if kind == "Time" and r.date() != base.date():
        return None
    out = [r.year, r.month, r.day, r.hour, r.minute,
           Dc(r.second) + (Dc(r.microsecond // 1000) / 1000).quantize(Dc("0.001")) if ms else Dc(r.second)]
    if kind == "Time":
        out[:3] = [None, None, None]
    return tuple(out[:n])


def extreme(kind, high):
    if kind in NUMERIC:
        return RANGES[kind][1 if high else 0]
    return temporal({"Date": ("@0001-01-01", "@9999-12-31"),
                     "DateTime": ("@0001-01-01T00:00:00.000Z", "@9999-12-31T23:59:59.999Z"),
                     "Time": ("@T00:00:00.000", "@T23:59:59.999")}[kind][high])[1]


ALL = frozenset((-1, 0, 1))


def cmp(kind, a, b, precision=None):
    """The orders the pair can be in: one where it is decided."""
    if kind in NUMERIC:
        return frozenset(((a > b) - (a < b),))
    n = UNITS.index(precision) + 1 if precision else max(len(a), len(b))
    for i in range(3 if kind == "Time" else 0, n):
        if i >= len(a) or i >= len(b):
            return ALL
        if a[i] != b[i]:
            return frozenset((1 if a[i] > b[i] else -1,))
    return frozenset((0,))


def truth(orders, holds):
    got = {holds(c) for c in orders}
    return got.pop() if len(got) == 1 else None


def both(a, b):
    return False if False in (a, b) else None if None in (a, b) else True


# ---------------------------------------------------------------------- intervals
# (kind, low, high, low closed, high closed); a bound of None is null.


def start(iv, high=False):
    """Start, or End with high: a point, or None where it is unknown. The extreme
    of a Quantity has the default unit 1 (CQL 1.5.3, Appendix B, Maximum), which
    does not compare with the cm of these rows, so a closed null Quantity gives no
    point to compare (plan 039, D2)."""
    kind, lo, hi, lc, hc = iv
    bound, closed = (hi, hc) if high else (lo, lc)
    if bound is None:
        return extreme(kind, high) if closed and kind != "Quantity" else None
    return bound if closed else step(kind, bound, -1 if high else 1)


def known_range(iv, high):
    """What is known of a bound for membership (plan 036): the point, or between
    the other bound and the extreme of the type where it is an open null."""
    kind, lo, hi, lc, hc = iv
    bound, closed = (hi, hc) if high else (lo, lc)
    if bound is None and not closed:
        other = start(iv, not high)
        if high:
            return (other if other is not None else extreme(kind, False)), extreme(kind, True)
        return extreme(kind, False), (other if other is not None else extreme(kind, True))
    # With a closed null "the result of the boundary comparison is considered
    # true" (CQL 1.5.3, ELM, Contains), a Quantity of any unit too.
    p = extreme(kind, high) if bound is None else start(iv, high)
    return None if p is None else (p, p)


def side(kind, p, rng, holds, precision):
    if p is None or rng is None:
        return None
    lo, hi = (truth(cmp(kind, p, b, precision), holds) for b in rng)
    return lo if lo == hi else None


def same_point(kind, p, rng, precision):
    """Whether p is the Start or End known as rng: True, False or None."""
    if rng is None:
        return None
    low, high = (cmp(kind, p, bound, precision) for bound in rng)
    if low == high == {0}:
        return True
    return False if low == {-1} or high == {1} else None


def contains(iv, p, precision=None, properly=False, strict=False):
    """In and Contains of a point. ProperIn holds where the interval contains the
    point and is not the unit interval of it (Appendix B, Properly Includes;
    plan 038). With strict, the reading of the Java engine, which the verdicts
    report: strictly after the starting point and before the ending one."""
    kind = iv[0]
    low, high = known_range(iv, False), known_range(iv, True)
    after = (lambda c: c > 0) if properly and strict else (lambda c: c >= 0)
    before = (lambda c: c < 0) if properly and strict else (lambda c: c <= 0)
    held = both(side(kind, p, low, after, precision), side(kind, p, high, before, precision))
    if not properly or strict or p is None:
        return held
    unit = both(same_point(kind, p, low, precision), same_point(kind, p, high, precision))
    return both(held, None if unit is None else not unit)


# ------------------------------------------------------------------------ phrases

ORDER = {"before": ("before", lambda c: c < 0), "after": ("after", lambda c: c > 0),
         "on or before": ("before", lambda c: c <= 0), "on or after": ("after", lambda c: c >= 0),
         "same or before": ("before", lambda c: c <= 0), "same or after": ("after", lambda c: c >= 0)}


class Op:
    """An operand: its CQL text and what it is."""

    def __init__(self, text, kind, value, what):
        self.text, self.kind, self.value, self.what = text, kind, value, what  # what: interval, point, list


def point_of(op, word):
    """The operand behind a word: its Start or End, as a point."""
    if word in ("starts", "start"):
        return Op(op.text, op.kind, start(op.value, False), "point")
    if word in ("ends", "end"):
        return Op(op.text, op.kind, start(op.value, True), "point")
    return op


def facing(op, high):
    return op.value if op.what == "point" else start(op.value, high)


def shift(p, days):
    """A Date moved by days, held to the calendar."""
    d = dt.date(*p[:3]).toordinal() + days
    d = dt.date.fromordinal(min(max(d, 1), dt.date.max.toordinal()))
    return (d.year, d.month, d.day)


def oracle(row, strict=False):
    """The answer of the text: True, False or None. With strict, the one of the
    Java engine."""
    lead, rel, trail, a, b, precision, properly, n = row
    a, b = point_of(a, lead), point_of(b, trail)
    kind = a.kind
    if rel in ORDER:
        way, holds = ORDER[rel]
        x, y = facing(a, way == "before"), facing(b, way == "after")
        if x is None or y is None:
            return None
        if isinstance(y, frozenset):  # an uncertainty: every value it can be
            return truth({c for v in y for c in cmp(kind, x, v)}, holds)
        return truth(cmp(kind, x, y, precision), holds)
    if rel == "same":
        if a.value is None or b.value is None:
            return None
        return truth(cmp(kind, a.value, b.value, precision), lambda c: c == 0)
    if rel == "during":
        if b.what == "list":
            return a.value in b.value and (not properly or len(b.value) > 1)
        return contains(b.value, a.value, precision, properly, strict)
    if rel == "includes":
        if a.what == "list":
            return b.value in a.value and (not properly or len(a.value) > 1)
        return contains(a.value, b.value, precision, properly, strict)
    way, bound = rel.split(" ", 1) if rel != "within" else ("within", "")
    if way == "within":
        if b.what == "point":
            if b.value is None:
                return False  # "and B is not null"
            low, high = (b.value, b.value), (b.value, b.value)
        else:
            low, high = known_range(b.value, False), known_range(b.value, True)
        if low is None or high is None:
            return None

        def inside(p):
            # p is at most n days before the start and after the end, whichever
            # points those are.
            at_least = (lambda c: c > 0) if properly else (lambda c: c >= 0)
            at_most = (lambda c: c < 0) if properly else (lambda c: c <= 0)
            return both(side("Date", p, tuple(shift(x, -n) for x in low), at_least, None),
                        side("Date", p, tuple(shift(x, n) for x in high), at_most, None))
        if a.what == "point":
            return None if a.value is None else inside(a.value)
        s, e = start(a.value), start(a.value, True)
        return None if s is None or e is None else both(inside(s), inside(e))
    before = bound.endswith("before")
    # `or less` and `less than` build an interval at B, which the text closes
    # with "and B is not null"; `or more` and `more than` compare with B.
    if way == "less" and b.what == "point" and b.value is None:
        return False
    x, y = facing(a, before), facing(b, not before)
    if x is None or y is None:
        return None
    on = bound.startswith("on or")
    near = truth(cmp(kind, x, y), lambda c: (c < 0 if before else c > 0) or on and c == 0)
    far = truth(cmp(kind, x, shift(y, -n if before else n)),
                lambda c: (c >= 0 if before else c <= 0) if way == "less" else (c <= 0 if before else c >= 0))
    return both(near, far)


# --------------------------------------------------------------------------- rows

rows = []  # (expr, parts)
seen = set()


def add(expr, parts):
    if expr not in seen:
        seen.add(expr)
        rows.append((expr, parts))


def phrase(lead, rel, trail, a, b, precision=None, properly=False, n=0):
    """The CQL of a row, and its parts."""
    head = (lead + " ") if lead else ""
    of = f"{precision} of " if precision else ""
    strict = "properly " if properly else ""
    tail = (" " + trail) if trail else ""
    if rel in ("before", "after", "on or before", "on or after"):
        middle = f"{rel} {of}".strip()
        text = f"{a.text} {head}{middle}{tail} {b.text}"
    elif rel in ("same or before", "same or after"):
        text = f"{a.text} {head}same {precision + ' ' if precision else ''}{rel[5:]}{tail} {b.text}"
    elif rel == "same":
        text = f"{a.text} {head}same {precision + ' ' if precision else ''}as{tail} {b.text}"
    elif rel == "during":
        text = f"{a.text} {head}{strict}{'during' if len(rows) % 2 else 'included in'} {of}{b.text}"
    elif rel == "includes":
        text = f"{a.text} {strict}includes {of}{trail + ' ' if trail else ''}{b.text}"
    elif rel == "within":
        text = f"{a.text} {head}{strict}within {n} days of{tail} {b.text}"
    else:  # "less before", "more after", "less on or before"
        way, bound = rel.split(" ", 1)
        text = f"{a.text} {head}{n} day{'s' if n > 1 else ''} or {way} {bound}{tail} {b.text}"
    add(text, (lead, rel, trail, a, b, precision, properly, n))


def lit(kind, text):
    if kind in NUMERIC:
        return Dc(text.split(" ")[0].rstrip("L")) if kind in ("Decimal", "Quantity") else int(text.rstrip("L"))
    return temporal(text)[1]


def interval(kind, lo, hi, lc=True, hc=True):
    def bound(t):
        return "null" if t is None else t
    text = f"Interval{'[' if lc else '('}{bound(lo)}, {bound(hi)}{']' if hc else ')'}"
    return Op(text, kind, (kind, None if lo is None else lit(kind, lo), None if hi is None else lit(kind, hi), lc, hc),
              "interval")


def point(kind, text):
    return Op(text, kind, lit(kind, text), "point")


# type: four ascending values, and its last one
TYPES = {
    "Integer": (["1", "4", "5", "9"], "2147483647"),
    "Long": (["1L", "4L", "5L", "9L"], "9223372036854775807L"),
    "Decimal": (["1.0", "4.99999999", "5.0", "9.0"], "99999999999999999999.99999999"),
    "Quantity": (["1 'cm'", "4.99999999 'cm'", "5 'cm'", "9 'cm'"], "99999999999999999999.99999999 'cm'"),
    "Date": (["@2020-01-01", "@2020-01-04", "@2020-01-05", "@2020-01-09"], "@9999-12-31"),
    "DateTime": (["@2020-01-01T10:00:00.000Z", "@2020-01-05T09:59:59.999Z", "@2020-01-05T10:00:00.000Z",
                  "@2020-01-09T10:00:00.000Z"], "@9999-12-31T23:59:59.999Z"),
    "Time": (["@T01:00:00.000", "@T09:59:59.999", "@T10:00:00.000", "@T20:00:00.000"], "@T23:59:59.999"),
}

# The point after the first value of each type, and the one before its last.
AFTER_LOW = {"Integer": "2", "Long": "2L", "Decimal": "1.00000001", "Quantity": "1.00000001 'cm'",
             "Date": "@2020-01-02", "DateTime": "@2020-01-01T10:00:00.001Z", "Time": "@T01:00:00.001"}
BEFORE_HIGH = {"Integer": "8", "Long": "8L", "Decimal": "8.99999999", "Quantity": "8.99999999 'cm'",
               "Date": "@2020-01-08", "DateTime": "@2020-01-09T09:59:59.999Z", "Time": "@T19:59:59.999"}

PHRASES = [(lead, trail) for lead in ("", "starts", "ends") for trail in ("", "start", "end")]
RELATIONS = list(ORDER)


def shapes(kind):
    a, b, c, d = TYPES[kind][0]
    return [interval(kind, a, c), interval(kind, c, d), interval(kind, a, c, False, False),
            interval(kind, c, d, False, True), interval(kind, None, c, False), interval(kind, c, None, True, False),
            interval(kind, None, c), interval(kind, c, None)]


def build_order():
    """before, after and their `on or` and `same or` forms, over every shape."""
    for kind in TYPES:
        ivs = shapes(kind)
        pts = [point(kind, t) for t in TYPES[kind][0][1:3]]
        k = 0
        for lead, trail in PHRASES:
            for rel in RELATIONS:
                if rel.startswith("same or") and kind in NUMERIC:
                    continue
                for i in range(2 if kind in ("Integer", "Date") else 1):
                    k += 1
                    x, y = ivs[k % len(ivs)], ivs[(k // 3 + i + 1) % len(ivs)]
                    phrase(lead, rel, trail, x, y)
        # A point against an interval, both ways, with and without a word.
        for i, iv in enumerate(ivs):
            for rel in RELATIONS[:4]:
                p = pts[i % 2]
                phrase("", rel, "", p, iv)
                phrase("", rel, "", iv, p)
                phrase("starts" if i % 2 else "ends", rel, "", iv, p)
                phrase("", rel, "start" if i % 2 else "end", p, iv)
        # The last value of the type has no successor.
        last = TYPES[kind][1]
        above = interval(kind, last, None, False, True)
        edge = interval(kind, last, last)
        for rel in RELATIONS[:4]:
            phrase("", rel, "", edge, above)
            phrase("", rel, "", point(kind, last), above)
            phrase("", rel, "start", edge, above)
            phrase("starts", rel, "", above, edge)


def build_same():
    """same as, with a point on both sides, by a word or by writing one."""
    for kind in TEMPORAL:
        a, b, c, d = TYPES[kind][0]
        ivs = shapes(kind)
        precision = "hour" if kind == "Time" else "day"
        for i, x in enumerate(ivs):
            for j, y in enumerate(ivs):
                lead, trail = [("starts", "start"), ("starts", "end"), ("ends", "start"), ("ends", "end")][(i + j) % 4]
                if (i * 3 + j) % 5 == 0:
                    phrase(lead, "same", trail, x, y, precision if j % 2 else None)
            phrase("starts" if i % 2 else "ends", "same", "", x, point(kind, c), precision)
            phrase("", "same", "start" if i % 2 else "end", point(kind, b), x, precision)


def build_membership():
    """during, included in and includes with a word, which are In and Contains."""
    for kind in TYPES:
        ivs = shapes(kind)
        for i, x in enumerate(ivs):
            for j, y in enumerate(ivs):
                k = (i * 3 + j) % 4
                if (i + j) % 2 and kind not in ("Integer", "Date"):
                    continue
                phrase("starts" if k < 2 else "ends", "during", "", x, y, properly=(i + 2 * j) % 7 == 0)
                phrase("", "includes", "start" if k < 2 else "end", x, y, properly=(2 * i + j) % 7 == 0)


def build_precision():
    """At a precision, with operands written to different ones."""
    dates = [("@2020-01", "@2020-03"), ("@2020-01-05", "@2020-02-10"), ("@2020", "@2021-02-01"),
             ("@2020-02-01T", "@2020-02-03T12:00:00.000Z"), ("@2020-01-31T23:00Z", "@2020-02-10T00Z")]
    ivs = [dated(lo, hi) for lo, hi in dates]
    k = 0
    for x in ivs:
        for y in ivs:
            for precision in ("year", "month", "day"):
                k += 1
                lead, trail = PHRASES[1 + k % 8]
                rel = ["before", "after", "on or before", "on or after", "same or before", "same or after"][k % 6]
                phrase(lead, rel, trail, x, y, precision)
                if k % 3 == 0:
                    phrase("starts" if k % 2 else "ends", "during", "", x, y, precision)
                    phrase("", "includes", "start" if k % 2 else "end", x, y, precision)
            k += 1
            phrase("starts", "before", "end", x, y)
            phrase("ends", "same", "start", x, y)


def dated(lo, hi):
    """A closed interval of DateTime literals of any precision."""
    def value(t):
        return temporal(t[:-1] if t.endswith("T") else t)
    kinds = [value(t)[0] for t in (lo, hi)]
    kind = "DateTime" if "T" in lo + hi else kinds[0]
    return Op(f"Interval[{lo}, {hi}]", kind, (kind, value(lo)[1], value(hi)[1], True, True), "interval")


def build_quantity():
    """The phrases with a quantity, over Dates written to the day."""
    ivs = [interval("Date", "@2020-01-01", "@2020-01-05"), interval("Date", "@2020-01-05", "@2020-01-20"),
           interval("Date", "@2020-01-03", "@2020-01-08", False, False), interval("Date", "@2020-01-08", None, True, False),
           interval("Date", None, "@2020-01-04", False)]
    pts = [point("Date", t) for t in ("@2020-01-01", "@2020-01-04", "@2020-01-08")]
    k = 0
    for x in ivs:
        for y in ivs:
            for lead, trail in (("starts", "start"), ("starts", "end"), ("ends", "start"), ("ends", "end")):
                k += 1
                n = (1, 3, 7)[k % 3]
                rel = ["less before", "less after", "more before", "more after", "less on or before", "less on or after"][k % 6]
                phrase(lead, rel, trail, x, y, n=n)
                phrase(lead, "within", trail, x, y, properly=k % 5 == 0, n=n)
            phrase("starts" if k % 2 else "ends", "within", "", x, y, n=3)
    for i, x in enumerate(ivs):
        for j, p in enumerate(pts):
            n = (1, 3, 7)[(i + j) % 3]
            phrase("starts" if j % 2 else "ends", "less before", "", x, p, n=n)
            phrase("", "less after", "start" if j % 2 else "end", p, x, n=n)
            phrase("", "within", "start" if j % 2 else "end", p, x, n=n)


def build_lists():
    """`starts during` a list is membership, and so is a list that includes a start."""
    def lst(*texts):
        return Op("{" + ", ".join(texts) + "}", "Integer",
                  [None if t.startswith("null") else int(t) for t in texts], "list")
    ivs = [interval("Integer", "1", "5"), interval("Integer", "1", "5", False, False),
           interval("Integer", None, "5", False), interval("Integer", "5", None, True, False)]
    lists = [lst("1", "5"), lst("2", "4"), lst("null as Integer"), lst("9")]
    for x in ivs:
        for y in lists:
            for lead in ("starts", "ends"):
                phrase(lead, "during", "", x, y)
            for trail in ("start", "end"):
                phrase("", "includes", trail, y, x)


def build_uncertainty():
    """A word on one side and an uncertainty on the other."""
    months = Op("(months between @2020-01 and @2020-04-10)", "Integer", frozenset((2, 3)), "point")
    for lo, hi in (("1", "9"), ("2", "9"), ("3", "4"), ("4", "9")):
        iv = interval("Integer", lo, hi)
        for rel in ("on or before", "on or after"):
            for lead in ("starts", "ends"):
                phrase(lead, rel, "", iv, months)


def build_points():
    """Two numeric points with no word, which are ordered as [x, x] (plan 037,
    decision D3)."""
    for kind in NUMERIC:
        x, y = TYPES[kind][0][1:3]
        for rel in RELATIONS[:4]:
            for a, b in ((x, y), (y, x), (x, x)):
                phrase("", rel, "", point(kind, a), point(kind, b))


def build_properly():
    """`properly` against a list, which wants another element in it; a point on
    the Start or the End of an open bound; and a bound past the type."""
    def lst(*texts):
        return Op("{" + ", ".join(texts) + "}", "Integer", [int(t) for t in texts], "list")
    five = interval("Integer", "5", "9")
    for y in (lst("5"), lst("5", "7")):
        for lead in ("starts", "ends"):
            phrase(lead, "during", "", five, y, properly=True)
        for trail in ("start", "end"):
            phrase("", "includes", trail, y, five, properly=True)
    for kind, (values, _) in TYPES.items():
        low, _, _, high = values
        open_low = interval(kind, low, high, False, True)
        open_high = interval(kind, low, high, True, False)
        for iv, text in ((open_low, AFTER_LOW[kind]), (open_high, BEFORE_HIGH[kind])):
            p = point(kind, text)
            phrase("", "includes", "", iv, p, properly=True)
            phrase("", "during", "", p, iv, properly=True)
    for kind in TEMPORAL:
        last = TYPES[kind][1]
        above = interval(kind, last, None, False, True)
        edge = interval(kind, last, last)
        precision = "hour" if kind == "Time" else "day"
        for rel in ("same or after", "same or before", "after", "before", "on or after", "on or before"):
            phrase("", rel, "", edge, above, precision)
        phrase("", "includes", "", above, point(kind, last), precision, properly=True)


def build():
    build_order()
    build_same()
    build_membership()
    build_precision()
    build_quantity()
    build_lists()
    build_uncertainty()
    build_points()
    build_properly()


def definitions():
    return {f"D{i + 1}": row for i, row in enumerate(rows)}


# ------------------------------------------------------------------------ checking

# The rows where the engine does not give the oracle's answer are explained by a
# backlog entry, each by what the row is: any other one is a disagreement.
REASONS = {
    "1c87": "a phrase with a quantity does not add `and B is not null`, and answers null where B is null",
    "not in the backlog": "`within` of an interval with an open null bound answers null without asking whether the known bound already decides, as it did before plan 037",
}


UNPLACED = "not in the backlog"
NO_START = "1c99"
REASONS[NO_START] = ("`contains` at a precision compares a point with an open bound as written (plan 025), and answers "
                     "false where the bound has no successor and the interval no starting point; `properly includes` "
                     "answers what `contains` does (plan 038)")


def known_defect(parts, want, got):
    """The backlog entry that explains an answer of the engine the oracle does not
    give. Each names the one answer the defect gives, so another wrong answer on
    the same row is a disagreement."""
    lead, rel, trail, a, b, precision, properly, n = parts
    iv = b if rel == "during" else a  # the container of a point
    if properly and precision and want is None and got is False and iv.what == "interval":
        _, lo, _, lc, _ = iv.value
        if lo is not None and not lc and start(iv.value) is None:
            return NO_START
    if got is not None:
        return None
    bounded = rel == "within" or rel.startswith("less ")
    if want is False and bounded and point_of(b, trail).value is None:
        return "1c87"
    if rel == "within" and not trail and b.what == "interval" and None in b.value[1:3]:
        return UNPLACED
    return None


def show(v):
    return "null" if v is None else "Boolean true" if v else "Boolean false"


def engine_answers(path):
    out = {}
    for line in open(path, encoding="utf-8"):
        n, _, a = line.rstrip("\n").partition("\t")
        out[n] = a
    return out


def answered(text):
    return {"null": None, "Boolean true": True, "Boolean false": False,
            "true": True, "false": False}.get(text, text)


def check(path):
    answers = engine_answers(path)
    agreed, bad, known = 0, 0, {}
    for name, (expr, parts) in definitions().items():
        want, got = oracle(parts), answered(answers[name])
        if got is want:
            agreed += 1
            continue
        d = known_defect(parts, want, got)
        if d:
            known[d] = known.get(d, 0) + 1
        else:
            bad += 1
            print(f"{name}: {expr}: engine {answers[name]}, oracle {show(want)}")
    print(f"checked {len(rows)} rows: {agreed} agree, known defects {dict(sorted(known.items()))}, {bad} disagreements")
    return bad


# -------------------------------------------------------------------- verdicts

REFNAME = {"java": "the Java engine", "js": "cql-execution"}
RULE = (f"a timing phrase is the comparison it is equivalent to, over start of and end of the operand a word is "
        f"next to (CQL 1.5.3, Timing Phrases, {SEMANTICS}; Appendix B, Start, End, Before, After, In, {SPEC}; plan 037)")


def within_an_unknown_bound(parts):
    """Whether a row is `within` of an interval, not of one of its points, one of
    whose bounds is an open null."""
    lead, rel, trail, a, b, precision, properly, n = parts
    if rel != "within" or trail or b.what != "interval":
        return False
    _, lo, hi, lc, hc = b.value
    return lo is None and not lc or hi is None and not hc


def a_closed_null_quantity(parts):
    """Whether a row reads a closed null bound of a Quantity interval."""
    return any(op.what == "interval" and op.kind == "Quantity" and
               any(op.value[i] is None and op.value[i + 2] for i in (1, 2)) for op in parts[3:5])


def verdicts(path):
    defs = definitions()
    typed = engine_answers(path.replace("divergences", "answers"))
    lines, counts, left = [], {}, []
    for line in open(path, encoding="utf-8").read().split("\n"):
        if not line or line.startswith("#"):
            lines.append(line)
            continue
        f = line.split("\t")
        name, ref, refans, engans = f[0], f[1], f[5], f[6]
        expr, parts = defs[name]
        want, got = oracle(parts), answered(typed[name])
        who = REFNAME[ref]
        said = refans.replace("\\n", " ").replace("\\t", " ")[:80]
        if got is want and parts[6] and answered(refans) is oracle(parts, strict=True) is not want:
            cls, expected = "reference defect", engans
            evidence = (f"reference defect: {who} answers {said} to `{expr}`, asking the point to differ from a bound, "
                        f"where Appendix B, Properly Includes ({SPEC}), leaves out only the unit interval of that point; "
                        f"the official suite reads it so (cqframework/cql-tests issue 152, PR 159) and the reading of the "
                        f"Java engine is reported (cqframework/clinical_quality_language 1854); the answer is {engans}")
        elif got is want and refans == "true" and within_an_unknown_bound(parts):
            cls, expected = "reference defect", engans
            evidence = (f"reference defect: {who} answers true to `{expr}` by closing the window [start of B - {parts[7]} days, "
                        f"end of B + {parts[7]} days] on an unknown bound of B, whose null is then read as the end of time, where "
                        f"an open null bound is an uncertainty and the text warns of this very reading for a null B "
                        f"(CQL 1.5.3, Timing Phrases, Within, and Interval Operators, {SEMANTICS}); the text writes "
                        f"`within` only for a point B, so it does not spell out this form")
        elif got is want and a_closed_null_quantity(parts):
            cls, expected = "reference defect", engans
            evidence = (f"reference defect: {who} answers {said} to `{expr}`, where the answer is {engans}: a closed null "
                        f"Quantity bound is the maximum or the minimum Quantity, whose unit is the default one (CQL 1.5.3, "
                        f"Appendix B, Maximum, Minimum, {SPEC}; plan 039, D2), so it is not read in the unit of the other bound; {RULE}")
        elif got is want:
            cls, expected = "reference defect", engans
            evidence = f"reference defect: {who} answers {said} to `{expr}`, where the answer is {engans}: {RULE}"
        else:
            d = known_defect(parts, want, got)
            if not d:
                left.append((name, ref, expr, refans[:60], engans[:60]))
                lines.append(line)
                continue
            cls, expected = "own defect", show(want).removeprefix("Boolean ")
            label = f"pre-existing, {d}" if d == UNPLACED else f"{d} (backlog, docs/plans/README.md)"
            evidence = (f"own defect {label}: {REASONS[d]}; {RULE}; the expected answer to "
                        f"`{expr}` is {expected} and {who} answers {said}")
        key = (ref, cls, evidence.split(" (")[0] if cls == "own defect" else "")
        counts[key] = counts.get(key, 0) + 1
        lines.append("\t".join([name, ref, cls, expected, evidence, refans, engans]))
    open(path, "w", encoding="utf-8").write("\n".join(lines))
    for k in sorted(counts):
        print(*k, counts[k], file=sys.stderr)
    print("left:", len(left), file=sys.stderr)
    for row in left:
        print("  ", *row, sep=" | ", file=sys.stderr)


build()

if "--verdicts" in sys.argv:
    verdicts(sys.argv[sys.argv.index("--verdicts") + 1])
elif "--check" in sys.argv:
    sys.exit(1 if check(sys.argv[sys.argv.index("--check") + 1]) else 0)
else:
    print("library Differential version '1.0'")
    print("using FHIR version '4.0.1'")
    print("include FHIRHelpers version '4.0.1'")
    print(f"""// Generated by scripts/timingwords-area.py: the cases of {PLAN},
// where the words starts, ends, start and end of a timing phrase are start of and
// end of, and before and after read the starting and ending points.""")
    for name, (expr, _) in definitions().items():
        print(f"define {name}: {expr}")
