#!/usr/bin/env python3
# Writes testdata/snapshots/opennull.cql, the area of plan 036
# (docs/plans/036-open-null-bound-is-unknown.md), to standard output.
#
# Usage: python3 scripts/opennull-area.py > testdata/snapshots/opennull.cql
#        python3 scripts/opennull-area.py --check testdata/snapshots/opennull.answers.tsv
#            the answers of this engine held to the oracle
#        python3 scripts/opennull-area.py --verdicts testdata/snapshots/opennull.divergences.tsv
#            the classification of the divergences with the references
#        python3 scripts/opennull-area.py --annex > docs/plans/036-open-null-rows.md
#            the rows the verdicts call deliberate, named for TestTheDivergencesAreConsistent
#
# The oracle is pure Python and shares nothing with the engine but the text of CQL
# 1.5.3 and the reading the plan records. An open null bound is a range of points
# (Author's Guide, Interval Values): the end of Interval[a, null) lies between the
# starting point and the maximum of the type. A comparison with a range is true or
# false only where it is so for every point of it. `except` is answered by
# enumerating every value the unknown bounds may take.
import datetime as dt
import re
import sys
from decimal import Decimal as Dc, getcontext

getcontext().prec = 60
PLAN = "docs/plans/036-open-null-bound-is-unknown.md"
ANNEX = "docs/plans/036-open-null-rows.md"
SPEC_URL = "https://cql.hl7.org/N1A/09-b-cqlreference.html"
GUIDE_URL = "https://cql.hl7.org/N1A/02-authorsguide.html#interval-values"
STEP = Dc("0.00000001")

# ------------------------------------------------------------------------- the rows

# type: (the written bound, the points asked of it)
TYPES = {
    "Integer": ("1", ["0", "1", "2", "100", "2147483647"]),
    "Long": ("1L", ["0L", "1L", "2L", "100L"]),
    "Decimal": ("1.0", ["0.0", "1.0", "1.00000001", "100.0"]),
    "Quantity": ("1 'cm'", ["0 'cm'", "1 'cm'", "100 'cm'", "1 'm'", "1 's'"]),
    "Date": ("@2020-01-10", ["@2020-01-09", "@2020-01-10", "@2020-01-11", "@2020-01", "@2021-01"]),
    "DateTime": ("@2020-01-10T10:00:00.000Z", ["@2020-01-10T09:00:00.000Z", "@2020-01-10T10:00:00.000Z", "@2020-06-01T00:00:00.000Z", "@2020-01T", "@2021T"]),
    "Time": ("@T10:00:00.000", ["@T09:00:00.000", "@T10:00:00.000", "@T11:00:00.000", "@T10:00"]),
}

rows = []


def add(*exprs):
    for e in exprs:
        if e not in rows:
            rows.append(e)


def build_points():
    """A point against every side and closure of a null bound, for each point type."""
    for t, (b, pts) in TYPES.items():
        for iv in (f"Interval[{b}, null)", f"Interval({b}, null)", f"Interval(null, {b}]", f"Interval(null, {b})",
                   f"Interval[{b}, null]", f"Interval[null, {b}]"):
            add(*(f"{iv} contains {p}" for p in pts))
    for t, (b, pts) in TYPES.items():
        iv = f"Interval[{b}, null)"
        for p in pts[:3]:
            add(f"{p} in {iv}", f"{iv} includes {p}", f"{p} during {iv}", f"{p} included in {iv}",
                f"{iv} properly includes {p}", f"{p} properly included in {iv}",
                f"Interval[{p}, {p}] starts during {iv}", f"{iv} includes Interval[{p}, {p}]",
                f"Interval(null, {b}] includes Interval[{p}, {p}]")
    for u in ("day", "month", "millisecond"):
        for iv in ("Interval[@2020-01-10T10:00:00.000Z, null)", "Interval(null, @2020-01-10T10:00:00.000Z]"):
            for p in TYPES["DateTime"][1][:3]:
                add(f"{iv} contains {u} of {p}", f"{p} during {u} of {iv}", f"{iv} properly includes {u} of {p}")
    add("5 in Interval(null, null)", "5 in Interval[null, null]", "5 in Interval[null, null)", "5 in Interval(null, null]",
        "Interval(2147483647, null) contains 5", "Interval(2147483647, null) contains 2147483647",
        "Interval(null, -2147483648) contains 5", "Interval[1, null) contains null",
        "5 between 1 and null", "0 between 1 and null", "0 properly between 1 and null", "5 properly between 1 and null",
        "@2020-02-01 during Interval[@2020-01-10T10:00:00.000Z, null)")


def build_intervals():
    """An interval against an interval, where one of the two has a null bound."""
    kinds = {"i": ("1", "5", "9"), "d": ("1.0", "5.0", "9.0"),
             "t": ("@2020-01-01T00:00:00.000Z", "@2020-01-05T00:00:00.000Z", "@2020-01-09T00:00:00.000Z")}
    for k, (a, b, c) in kinds.items():
        ivs = [f"Interval[{a}, null)", f"Interval[{b}, null)", f"Interval({b}, null)", f"Interval(null, {b}]",
               f"Interval(null, {c}]", f"Interval(null, {b})", f"Interval[{b}, null]", f"Interval[null, {b}]",
               f"Interval[{a}, {b}]", f"Interval[{b}, {c}]", f"Interval[{b}, {b}]"]
        pairs = [(x, y) for x in ivs for y in ivs if "(null" in x + y or "null)" in x + y]
        if k != "i":
            pairs = pairs[::3]
        for x, y in pairs:
            add(f"{x} includes {y}")
            if k == "i":
                add(f"{x} properly includes {y}")
            if k == "t":
                add(f"{x} includes day of {y}")
        if k == "i":
            for x, y in pairs[::2]:
                add(f"{x} starts {y}", f"{x} ends {y}", f"{x} except {y}", f"{x} = {y}")


# The rows of the reviews of the plan, written one by one. The reference translator
# refuses `within` over two intervals and an Interval of String, so they are not here.
HAND = """
Interval[1, null] properly includes Interval[1, null)
Interval[1, 2] properly includes 1
Interval[1, 1] properly includes 1
Interval[1, null) properly includes 1
1 properly included in Interval[1, 2]
Interval[@2020-01-01, @2020-01-05] properly includes day of @2020-01-01
(months between @2020-01 and @2020-04-10) in Interval[1, null)
(months between @2020-01 and @2020-04-10) in Interval[1, 9]
(months between @2020-01 and @2020-04-10) in Interval[1, null]
(months between @2020-01 and @2020-04-10) in Interval(null, 9]
(months between @2020-01 and @2020-04-10) in Interval(null, 1]
Interval[2147483647, 2147483647] includes Interval[2147483647, null)
Interval[9223372036854775807L, 9223372036854775807L] includes Interval[9223372036854775807L, null)
Interval[2147483647L, 2147483647L] includes Interval[2147483647L, null)
Interval[2147483647, null) contains 2147483647
Interval(null, 5] starts during Interval[1, 9]
Interval[1, null) ends during Interval[1, 9]
Interval[1, null) starts during Interval[1, 9]
Interval(null, 5] ends during Interval(null, 9]
Interval(null, 5] starts during Interval(null, 9]
Interval(5, null) except Interval[5, 5]
Interval[5, null) except Interval[1, 4]
Interval[5, null) except Interval[1, 5]
Interval(null, 8] except Interval[4, 9]
Interval(null, 8] except Interval[2, 5]
Interval[5, 5] properly includes Interval[5, null)
Interval[5, null) properly includes Interval[5, 5]
Interval[1, 5] intersect Interval[1, null)
Interval[1, 5] includes Interval[5, null)
Interval[1 'm', null) contains 100 'cm'
Interval[1 'm', null) contains 1 's'
Interval[1 'm', null) includes Interval[1 's', 2 's']
Interval(1, 5] properly includes 2
Interval[1, 5) properly includes 4
Interval(1, 5] properly includes 3
Interval(1, null) properly includes 2
Interval(1.0, 5.0] properly includes 1.00000001
Interval(@2020-01-01, @2020-01-05] properly includes @2020-01-02
@2020-01 between @2020-01-10 and @2019
@2020-01 between @2020-01-10 and @2019-12-31
@2020-01 in Interval[@2020-01-10, @2020-01-20]
@2020-01-05 between @2020-01 and @2020-01-04
Interval[5, 6] starts properly during Interval[5, null)
Interval[5, 6] starts properly during Interval[5, 9]
Interval[5, 6] starts during Interval[5, 9]
Interval[5, 6] starts properly during Interval[4, 9]
Interval[5, 9] ends properly during Interval[4, 9]
Interval[@2020-01-01T00:45:00.000Z, @2020-01-01T00:45:00.000Z] included in hour of Interval(@2020-01-01T00:10:00.000Z, null)
@2020-01-01T00:45:00.000Z included in hour of Interval(@2020-01-01T00:10:00.000Z, null)
@2020-01-01T00:45:00.000Z included in hour of Interval(@2020-01-01T00:10:00.000Z, @2020-01-02T00:00:00.000Z]
Interval[@2020-01-10, @2020-01-10] starts properly during day of Interval[@2020-01-10, null)
Interval[@2020-01-10, @2020-01-10] ends properly during day of Interval(null, @2020-01-10]
Interval[@2020-01-10, @2020-01-10] starts properly during day of Interval[@2020-01-10, @2020-01-20]
Interval[2147483647, null) includes Interval[2147483647, null)
Interval[@2020-01-10, null) properly includes @9999-12-31
Interval[@2020-01-10, null) contains @9999-12-31
Interval(null, @2020-01-10T10:00:00.000Z] contains day of @2020-01-10T09:00:00.000Z
"""


def build():
    build_points()
    build_intervals()
    add(*HAND.strip().split("\n"))


def definitions():
    return {f"D{i + 1}": e for i, e in enumerate(rows)}


# ------------------------------------------------------------------------- points

INF = "inf"
UNITS = {"cm": ("length", Dc("0.01")), "m": ("length", Dc(1)), "s": ("time", Dc(1))}


class Skip(Exception):
    """A row the oracle does not answer: a bound with no successor at the edge of its type."""


def point(text):
    """A literal as (kind, value, unit): numbers as Decimal, temporals as a tuple of parts."""
    if text == "null":
        return None
    if re.match(r"-?\d+$", text):
        return ("int", Dc(text), None)
    if re.match(r"-?\d+L$", text):
        return ("long", Dc(text[:-1]), None)
    if re.match(r"-?\d+\.\d+$", text):
        return ("dec", Dc(text), None)
    m = re.match(r"(-?[\d.]+) '([^']*)'$", text)
    if m:
        return ("qty", Dc(m.group(1)), m.group(2))
    if text.startswith("@T"):
        return ("time", tuple(int(x) for x in re.split(r"[:.]", text[2:])), None)
    m = re.match(r"@(\d{4}(?:-\d\d){0,2})(T(?:\d\d(?::\d\d){0,2}(?:\.\d+)?)?)?(Z?)$", text)
    if not m:
        raise ValueError(text)
    parts = [int(x) for x in m.group(1).split("-")]
    parts += [int(x) for x in re.split(r"[:.]", (m.group(2) or "T")[1:]) if x]
    return ("dt" if m.group(2) else "date", tuple(parts), m.group(3) or None)


def at_evaluation_offset(p):
    """A DateTime written in Z at the offset of the evaluation request, -03:00."""
    v = p[1]
    if p[0] != "dt" or p[2] != "Z" or len(v) <= 3:
        return v
    full = list(v) + [0] * (7 - len(v))
    d = dt.datetime(*full[:6], full[6] * 1000) - dt.timedelta(hours=3)
    return (d.year, d.month, d.day, d.hour, d.minute, d.second, d.microsecond // 1000)[: len(v)]


def extreme(like, sign):
    """The minimum or the maximum of the type of `like`; of a Quantity, past every unit."""
    kind = like[0]
    hi = sign > 0
    if kind == "int":
        return ("int", Dc(2147483647 if hi else -2147483648), None)
    if kind == "long":
        return ("long", Dc(9223372036854775807 if hi else -9223372036854775808), None)
    if kind == "dec":
        return ("dec", Dc("99999999999999999999.99999999") * sign, None)
    if kind == "qty":
        return (INF, sign, None)
    if kind == "time":
        return ("time", (23, 59, 59, 999) if hi else (0, 0, 0, 0), None)
    full = (9999, 12, 31, 23, 59, 59, 999) if hi else (1, 1, 1, 0, 0, 0, 0)
    return (kind, full[: 3 if kind == "date" else 7], None)


def step(p, up):
    kind, v, unit = p
    d = 1 if up else -1
    if kind in ("int", "long"):
        if v == extreme(p, d)[1]:
            raise Skip
        return (kind, v + d, unit)
    if kind in ("dec", "qty"):
        return (kind, v + STEP * d, unit)
    names = ("hours", "minutes", "seconds", "milliseconds") if kind == "time" else (None, None, "days", "hours", "minutes", "seconds", "milliseconds")
    n = len(v)
    if kind == "time":
        full = list(v) + [0] * (4 - n)
        t = dt.datetime(2000, 1, 1, *full[:3], full[3] * 1000) + dt.timedelta(**{names[n - 1]: d})
        return (kind, (t.hour, t.minute, t.second, t.microsecond // 1000)[:n], unit)
    if n < 3:
        total = v[0] * 12 + (v[1] - 1 if n == 2 else 0) + d * (1 if n == 2 else 12)
        return (kind, (total // 12, total % 12 + 1)[:n], unit)
    full = list(v) + [0] * (7 - n)
    t = dt.datetime(*full[:6], full[6] * 1000) + dt.timedelta(**{names[n - 1]: d})
    return (kind, (t.year, t.month, t.day, t.hour, t.minute, t.second, t.microsecond // 1000)[:n], unit)


LEVEL = {"year": 1, "month": 2, "day": 3, "hour": 4, "minute": 5, "second": 6, "millisecond": 6}


def order(a, b, prec=None):
    """-1, 0 or 1, or None where the two points cannot be ordered."""
    if a[0] == INF or b[0] == INF:
        x = a[1] if a[0] == INF else 0
        y = b[1] if b[0] == INF else 0
        return (x > y) - (x < y)
    if a[0] == "qty":
        da, sa = UNITS[a[2]]
        db, sb = UNITS[b[2]]
        if da != db:
            return None
        return (a[1] * sa > b[1] * sb) - (a[1] * sa < b[1] * sb)
    if a[0] not in ("date", "dt", "time"):
        return (a[1] > b[1]) - (a[1] < b[1])
    # Seconds and milliseconds are one precision, a Decimal; an absent millisecond is .0.
    first = 2 if a[0] == "time" else 5
    # Offsets are normalized only for a comparison at the hour or finer (CQL 1.5.3, DateTime).
    normalize = not prec or LEVEL[prec] >= 4
    x = list(at_evaluation_offset(a) if normalize else a[1])
    y = list(at_evaluation_offset(b) if normalize else b[1])
    for c in (x, y):
        if len(c) > first:
            c[first:] = [c[first] * 1000 + (c[first + 1] if len(c) > first + 1 else 0)]
    top = first + 1
    if prec:
        top = LEVEL[prec] - (3 if a[0] == "time" else 0)
    for i in range(top):
        if i >= len(x) or i >= len(y):
            return None if prec or len(x) != len(y) else 0
        if x[i] != y[i]:
            return 1 if x[i] > y[i] else -1
    return 0


# ------------------------------------------------------------------- three values


def and3(*v):
    return False if False in v else (None if None in v else True)


def or3(*v):
    return True if True in v else (None if None in v else False)


def exactly(p):
    return (p, p)


def at_or_before(x, y, prec=None):
    c = order(x[1], y[0], prec)
    if c is not None and c <= 0:
        return True
    c = order(x[0], y[1], prec)
    return False if c is not None and c > 0 else None


def before(x, y, prec=None):
    c = order(x[1], y[0], prec)
    if c is not None and c < 0:
        return True
    c = order(x[0], y[1], prec)
    return False if c is not None and c >= 0 else None


def same(x, y, prec=None):
    return and3(at_or_before(x, y, prec), at_or_before(y, x, prec))


# ----------------------------------------------------------------------- intervals

IV = re.compile(r"Interval([\[(])([^,]+), ([^\])]+)([\])])")


class Iv:
    def __init__(self, text, like=None, written=False):
        m = IV.fullmatch(text)
        self.lc, self.hc = m.group(1) == "[", m.group(4) == "]"
        self.lo, self.hi = point(m.group(2)), point(m.group(3))
        self.text = text
        self.like = self.lo or self.hi or like
        # written: the other reading of an open null, measured from the other bound as
        # written and not from the starting or ending point.
        self.written = written
        # by_start: a point asked at a precision is compared with the starting point of an
        # open bound, not with the bound as written (the reading plan 025 did not take).
        self.by_start = False

    def start(self):
        if self.lo is not None:
            return exactly(self.lo if self.lc else step(self.lo, True))
        if self.lc:
            return exactly(extreme(self.like, -1))
        top = extreme(self.like, 1)
        if self.hi is not None:
            top = self.hi if self.written else self.end()[1]
        return (extreme(self.like, -1), top)

    def end(self):
        if self.hi is not None:
            return exactly(self.hi if self.hc else step(self.hi, False))
        if self.hc:
            return exactly(extreme(self.like, 1))
        bottom = extreme(self.like, -1)
        if self.lo is not None:
            bottom = self.lo if self.written else self.start()[0]
        return (bottom, extreme(self.like, 1))

    def open_null(self):
        return (self.lo is None and not self.lc) or (self.hi is None and not self.hc)


def contains(iv, p, prec=None):
    if p is None:
        return None
    low, high = at_or_before(iv.start(), p, prec), at_or_before(p, iv.end(), prec)
    # At a precision a point is strictly past an open bound as written (plan 025).
    if prec and not iv.by_start:
        if iv.lo is not None and not iv.lc:
            low = before(exactly(iv.lo), p, prec)
        if iv.hi is not None and not iv.hc:
            high = before(p, exactly(iv.hi), prec)
    return and3(low, high)


def properly_contains(iv, p, prec=None, strict=False):
    """The reading the plan keeps for a known bound (1c52): a closed bound as written
    is not properly inside, the first point of an open one is. strict is the other
    one, after the starting point and before the ending point."""
    if strict:
        return and3(before(iv.start(), p, prec), before(p, iv.end(), prec))

    def half(bound, closed, limit, low):
        x, y = (limit, p) if low else (p, limit)
        if bound is None and not closed:
            return before(x, y, prec)
        if bound is not None and closed:
            return before(x, y, prec)
        return at_or_before(x, y, prec)

    return and3(half(iv.lo, iv.lc, iv.start(), True), half(iv.hi, iv.hc, iv.end(), False))


def includes(a, b, prec=None):
    return and3(at_or_before(a.start(), b.start(), prec), at_or_before(b.end(), a.end(), prec))


def properly_includes(a, b, prec=None):
    return and3(includes(a, b, prec), or3(before(a.start(), b.start(), prec), before(b.end(), a.end(), prec)))


DOMAIN = range(-1, 13)  # three values or more past every bound an except row writes


def completions(iv):
    """Every set of points the interval may be: a closed null is the end of the domain,
    an open null each of its values."""
    los = DOMAIN if iv.lo is None else [int(iv.lo[1]) + (0 if iv.lc else 1)]
    his = DOMAIN if iv.hi is None else [int(iv.hi[1]) - (0 if iv.hc else 1)]
    if iv.lo is None and iv.lc:
        los = [DOMAIN[0]]
    if iv.hi is None and iv.hc:
        his = [DOMAIN[-1]]
    return [frozenset(range(lo, hi + 1)) for lo in los for hi in his if lo <= hi]


def except_(a, b):
    """("same",) where nothing of a is ever removed, ("set", points) where every value
    of the unknown bounds leaves the same interval, None otherwise."""
    pairs = [(x, y) for x in completions(a) for y in completions(b)]
    if all(not x & y for x, y in pairs):
        return ("same",)
    got = set()
    for x, y in pairs:
        r = x - y
        got.add(r if r and max(r) - min(r) + 1 == len(r) else None)
    r = got.pop()
    return ("set", r) if not got and r is not None else None


# -------------------------------------------------------------------- the oracle

PREC = r"(?:(year|month|day|hour|minute|second|millisecond) of )?"
INTERVAL = r"(Interval[\[(][^,]+, [^\])]+[\])])"


def interval_pair(expr):
    m = re.fullmatch(INTERVAL + r" (.+?) " + INTERVAL, expr)
    return m


def evaluate(expr, written=False, strict=False, by_start=False):
    """The expected answer of a row: True, False, None, ("same",) or ("set", points)."""
    m = re.fullmatch(r"(.+?) (properly )?between (.+?) and (.+)", expr)
    if m and not expr.startswith("(months"):
        x, lo, hi = point(m.group(1)), point(m.group(3)), point(m.group(4))
        f = before if m.group(2) else at_or_before
        return and3(None if lo is None else f(exactly(lo), exactly(x)), None if hi is None else f(exactly(x), exactly(hi)))
    m = interval_pair(expr)
    if m:
        a = Iv(m.group(1), written=written)
        b = Iv(m.group(3), like=a.like, written=written)
        a.like = a.like or b.like
        op = m.group(2)
        if op == "except":
            return except_(a, b)
        if op == "intersect":
            # The one intersect row: the two share their starting point, so they overlap, and
            # an unknown ending point is kept as the open null (plan 034, D2).
            if not (a.start() == b.start() and b.hi is None and not b.hc):
                raise ValueError(expr)
            return ("kept", int(a.start()[0][1]))
        if op == "=":
            return and3(same(a.start(), b.start()), same(a.end(), b.end()))
        if op == "starts":
            return and3(same(a.start(), b.start()), at_or_before(a.end(), b.end()))
        if op == "ends":
            return and3(same(a.end(), b.end()), at_or_before(b.start(), a.start()))
        m2 = re.fullmatch(r"(starts|ends) (properly )?during(?: (\w+) of)?", op)
        if m2:
            side, properly, prec = m2.groups()
            b.by_start = by_start
            lo, hi = a.start() if side == "starts" else a.end()
            if lo != hi:
                return None
            return properly_contains(b, exactly(lo), prec, strict) if properly else contains(b, exactly(lo), prec)
        m2 = re.fullmatch(r"(includes|properly includes|included in|during)(?: (\w+) of)?", op)
        if not m2:
            raise ValueError(expr)
        op, prec = m2.groups()
        if op == "includes":
            return includes(a, b, prec)
        if op == "properly includes":
            return properly_includes(a, b, prec)
        return includes(b, a, prec)
    m = re.fullmatch(INTERVAL + r" (contains|includes|properly includes) " + PREC + "(.+)", expr)
    if m:
        iv_text, op, prec, ptext = m.groups()
        p = point(ptext)
    else:
        m = re.fullmatch(r"(.+?) (in|during|included in|properly included in) " + PREC + INTERVAL, expr)
        if not m:
            raise ValueError(expr)
        ptext, op, prec, iv_text = m.groups()
        if ptext.startswith("(months"):
            # months between @2020-01 and @2020-04-10 is the uncertainty [2, 3].
            p = None
            unc = (point("2"), point("3"))
            iv = Iv(iv_text, written=written)
            return and3(at_or_before(iv.start(), unc), at_or_before(unc, iv.end()))
        p = point(ptext)
    iv = Iv(iv_text, like=p, written=written)
    iv.by_start = by_start
    if iv.like is None:
        return None
    if p is None:
        return None
    if op.startswith("properly"):
        return properly_contains(iv, exactly(p), prec, strict)
    return contains(iv, exactly(p), prec)


def oracle(expr, **kw):
    try:
        return ("ok", evaluate(expr, **kw))
    except Skip:
        return ("skip", None)


# ------------------------------------------------------------- reading the answers


def answer_value(text, expr, hint_a=None):
    """An answer of the engine or of a reference as the oracle writes it."""
    text = text.strip()
    if text in ("null",):
        return None
    if text in ("Boolean true", "true"):
        return True
    if text in ("Boolean false", "false"):
        return False
    m = re.fullmatch(r"Interval([\[(])(?:Integer )?(-?\d+|null), (?:Integer )?(-?\d+|null)([\])])", text)
    if m:
        lo = None if m.group(2) == "null" else int(m.group(2)) + (0 if m.group(1) == "[" else 1)
        hi = None if m.group(3) == "null" else int(m.group(3)) - (0 if m.group(4) == "]" else 1)
        return ("iv", m.group(1) + m.group(2) + "," + m.group(3) + m.group(4), lo, hi)
    return ("other", text)


def matches(want, got, expr):
    if not isinstance(want, tuple):
        return got is want
    if not (isinstance(got, tuple) and got[0] == "iv"):
        return False
    a = Iv(interval_pair(expr).group(1))
    if want[0] == "kept":
        return got[1] == f"[{want[1]},null)"
    if want[0] == "same":
        written = answer_value(f"Interval{'[' if a.lc else '('}{int(a.lo[1]) if a.lo else 'null'}, {int(a.hi[1]) if a.hi else 'null'}{']' if a.hc else ')'}", expr)
        return got[2:] == written[2:] and (got[1][0], got[1][-1]) == (written[1][0], written[1][-1])
    _, _, lo, hi = got
    return lo is not None and hi is not None and frozenset(range(lo, hi + 1)) == want[1]


def show(v):
    if v is None:
        return "null"
    if isinstance(v, bool):
        return "Boolean true" if v else "Boolean false"
    if v[0] == "kept":
        return f"Interval[Integer {v[1]}, null)"
    if v[0] == "same":
        return "the first operand as written"
    return f"Interval[Integer {min(v[1])}, Integer {max(v[1])}]"


def engine_answers(path="testdata/snapshots/opennull.answers.tsv"):
    out = {}
    for line in open(path, encoding="utf-8"):
        n, _, a = line.rstrip("\n").partition("\t")
        out[n] = a
    return out


# ---------------------------------------------------------------- the known defects


# The rows where the engine does not give the oracle's answer, each with the backlog entry that
# explains it and the answer the engine gives: any other one is a disagreement.
PINNED = {
    ('1c63', 'Boolean false'): """
5 in Interval(null, null)
5 in Interval[null, null]
5 in Interval[null, null)
5 in Interval(null, null]
""",
    ('1c65', 'null'): """
Interval[2147483647, 2147483647] includes Interval[2147483647, null)
Interval[9223372036854775807L, 9223372036854775807L] includes Interval[9223372036854775807L, null)
Interval[2147483647, null) includes Interval[2147483647, null)
Interval[@2020-01-10, null) properly includes @9999-12-31
""",
    ('1c73', 'Boolean false'): """
Interval[1, null) = Interval(null, 9]
Interval[1, null) = Interval[1, 5]
Interval[5, null) = Interval(null, 5]
Interval[5, null) = Interval[5, 9]
Interval(5, null) = Interval(null, 9]
Interval(null, 5] = Interval[5, null)
Interval(null, 9] = Interval[1, null)
Interval(null, 9] = Interval(5, null)
Interval[1, 5] = Interval[1, null)
Interval[5, 9] = Interval(null, 9]
""",
    ('1c73', 'Boolean true'): """
Interval[1, null) starts Interval[1, null)
Interval[1, null) = Interval[1, null)
Interval[1, null) starts Interval[1, 5]
Interval[5, null) starts Interval[5, null)
Interval[5, null) = Interval[5, null)
Interval[5, null) starts Interval[5, 9]
Interval(5, null) starts Interval(5, null)
Interval(5, null) = Interval(5, null)
Interval(null, 5] ends Interval(null, 5]
Interval(null, 5] = Interval(null, 5]
Interval(null, 5] = Interval[null, 5]
Interval(null, 9] ends Interval(null, 9]
Interval(null, 9] = Interval(null, 9]
Interval(null, 5) ends Interval(null, 5)
Interval(null, 5) = Interval(null, 5)
Interval[1, 5] starts Interval[1, null)
Interval[5, 9] ends Interval(null, 9]
""",
    ('1c73', 'null'): """
Interval[1, null) ends Interval(5, null)
Interval[1, null) ends Interval[5, null]
Interval[1, null) ends Interval[5, 5]
Interval[5, null) starts Interval(null, 5)
Interval[5, null) ends Interval(null, 5)
Interval[5, null) starts Interval[null, 5]
Interval(5, null) ends Interval[1, 5]
Interval(5, null) ends Interval[5, 5]
Interval(null, 5] starts Interval(null, 5)
Interval(null, 9] ends Interval[5, null]
Interval(null, 9] starts Interval[1, 5]
Interval(null, 9] starts Interval[5, 5]
Interval(null, 5) starts Interval[5, null)
Interval(null, 5) ends Interval[5, null)
Interval(null, 5) starts Interval[5, 9]
Interval[5, null] ends Interval(5, null)
Interval[5, null] starts Interval(null, 9]
Interval[5, null] ends Interval(null, 9]
Interval[null, 5] starts Interval[1, null)
Interval[null, 5] ends Interval[1, null)
Interval[null, 5] starts Interval(5, null)
Interval[null, 5] ends Interval(5, null)
Interval[1, 5] ends Interval(5, null)
Interval[5, 9] ends Interval(5, null)
Interval[5, 5] ends Interval(5, null)
""",
    ('1c74', 'null'): """
0 between 1 and null
0 properly between 1 and null
""",
    ('not in the backlog', 'null'): """
Interval(null, @T10:00:00.000) contains @T10:00
""",
}

REASONS = {
    "1c73": "`starts`, `ends` and `=` still read an open null bound as no bound, which is out of the scope of plan 036",
    "1c74": "`between` with a null limit answers null where one half is already false, which is out of the scope of plan 036",
    "1c63": "an interval of two null literals is read as null before the question, and does not take the point type of the other operand",
    "1c65": "at the edge of the type an unknown bound has one value only, which needs the static type of the point, not known at run time",
    "not in the backlog": "`contains` without a precision compares a point with a known open bound as written, not with the ending point 09:59:59.999, so a point of the minute is not ordered; the comparison is the one main makes",
}
DEFECTS = {expr: (k, answer) for (k, answer), block in PINNED.items() for expr in block.strip().split("\n")}


def known_defect(expr, got):
    """The backlog entry that explains an answer of the engine the oracle does not give."""
    k, answer = DEFECTS.get(expr, (None, None))
    return (k, REASONS[k]) if answer == got else None


def precision_self_test():
    """The oracle's own comparison at each precision, which the rows of the area do not
    all tell apart: two points that differ first in one component are ordered at its
    precision and equal at the coarser one. Seconds and milliseconds are one."""
    cases = [("year", None, "@2021-01-01T00:00:00.000"), ("month", "year", "@2020-02-01T00:00:00.000"),
             ("day", "month", "@2020-01-02T00:00:00.000"), ("hour", "day", "@2020-01-01T01:00:00.000"),
             ("minute", "hour", "@2020-01-01T00:01:00.000"), ("second", "minute", "@2020-01-01T00:00:01.000"),
             ("millisecond", "minute", "@2020-01-01T00:00:00.001")]
    low = point("@2020-01-01T00:00:00.000")
    bad = 0
    for unit, coarser, text in cases:
        got = order(low, point(text), unit), coarser and order(low, point(text), coarser)
        if got != (-1, 0 if coarser else None):
            bad += 1
            print(f"self-test: {unit} against {text}: {got}")
    return bad


def check(path):
    answers = engine_answers(path)
    checked = agreed = skipped = 0
    bad = precision_self_test()
    known = {}
    for name, expr in definitions().items():
        state, want = oracle(expr)
        if state == "skip":
            skipped += 1
            continue
        checked += 1
        got = answer_value(answers[name], expr)
        if matches(want, got, expr):
            agreed += 1
            if expr in DEFECTS:
                bad += 1
                print(f"{name}: {expr}: engine {answers[name]} is the oracle's now, remove the row from PINNED")
            continue
        d = known_defect(expr, answers[name])
        if d:
            known[d[0]] = known.get(d[0], 0) + 1
        else:
            bad += 1
            print(f"{name}: {expr}: engine {answers[name]}, oracle {show(want)}")
    print(f"checked {checked} rows: {agreed} agree, known defects {dict(sorted(known.items()))}, "
          f"{skipped} without a successor at the edge of the type, {bad} disagreements")
    return bad


# -------------------------------------------------------------------- verdicts

REFNAME = {"java": "the Java engine", "js": "cql-execution"}
RULE = (f"an open null bound is unknown, between the other bound and the minimum or the maximum of the type "
        f"(CQL 1.5.3, Author's Guide, Interval Values, {GUIDE_URL}), and the two bounds combine by the three-valued and "
        f"(CQL 1.5.3, {SPEC_URL}, Contains, In, Includes, Properly Includes; plan 036)")


def reference_is(refans, value, expr):
    if refans.startswith("error"):
        return False
    text = refans.replace("Integer ", "")
    got = answer_value(text, expr)
    if isinstance(value, tuple):
        return matches(value, got, expr)
    return got is value


def verdict(name, ref, refans, engans, typed, expr):
    """(class, evidence, expected), or None where it is left for the hand."""
    who = REFNAME[ref]
    state, want = oracle(expr)
    got = answer_value(typed, expr)
    if state == "skip":
        if refans.startswith("error"):
            return ("reference defect", f"reference defect: {who} fails on `{expr}`: the open low bound at the maximum of the type has no successor, so there is no starting point, and the engine answers {engans}; CQL 1.5.3, {SPEC_URL}, Successor and Contains", engans)
        return None
    if not matches(want, got, expr):
        d = known_defect(expr, typed)
        if not d:
            return None
        label = f"{d[0]} (backlog, docs/plans/README.md)" if d[0] != "not in the backlog" else "pre-existing, not in the backlog"
        return ("own defect", f"own defect {label}: {d[1]}; {RULE}; the expected answer to `{expr}` is {show(want)} and {who} answers {refans[:60]}", show(want))
    if refans.startswith("error"):
        msg = re.sub(r"\s+", " ", refans.replace("\\n", " ").replace("\\t", " "))[:100]
        return ("reference defect", f"reference defect: {who} fails on `{expr}` with \"{msg}\", where the answer is {engans}; {RULE}", engans)
    if " properly " in f" {expr} " and reference_is(refans, evaluate(expr, strict=True), expr):
        value = show(evaluate(expr, strict=True))
        return ("own defect", f"own defect 1c52 (backlog, docs/plans/README.md): `properly` with a point keeps the reading where the first point of an open bound and the extreme of a closed null are properly inside; by the other one, after the starting point and before the ending point (CQL 1.5.3, {SPEC_URL}, ProperIn and Properly Includes), the answer to `{expr}` is {value}, which {who} gives; plan 036 leaves it as it was", value)
    note = f"decided in {ANNEX}, which names this row"
    if oracle(expr, by_start=True) != ("ok", want) and reference_is(refans, oracle(expr, by_start=True)[1], expr):
        return ("deliberate", f"deliberate: at a precision a point is strictly past an open bound as written (plan 025, code review round 1; CQL 1.5.3, Appendix B, In); {who} compares with the starting point and answers {refans[:40]} to `{expr}`; {note}", engans)
    if isinstance(want, tuple) and want[0] == "kept":
        return ("deliberate", f"deliberate: an unknown ending point is kept as the open null in an intersection (plan 034, D2); {who} answers {refans[:80]} to `{expr}`; {note}", engans)
    if oracle(expr, written=True) != ("ok", want) and reference_is(refans, oracle(expr, written=True)[1], expr):
        return ("deliberate", f"deliberate: plan 036, «Lectura elegida»: the unknown bound is measured from the starting or ending point of the interval, not from the other bound as written, so Interval(1, null) contains 2 is true; {who} measures it from the written bound and answers {refans[:40]}; {note}", engans)
    if "'" in expr and re.search(r"Interval(\[null,|\([^)]*, null\]|\[[^)\]]*, null\])", expr):
        return ("deliberate", f"deliberate: a closed null bound of a Quantity interval is the extreme of the type, past every value (plan 032, closed null points); {who} answers {refans[:60]} to `{expr}`; {note}", engans)
    detail = ""
    pair = interval_pair(expr)
    if pair and pair.group(2) in ("except", "intersect"):
        detail = "; confirmed by enumerating every value of the unknown bounds"
    elif " properly " in f" {expr} " and want is False:
        detail = "; the known bound already says false, and false and unknown is false (CQL 1.5.3, Logical Operators, And)"
    return ("reference defect", f"reference defect: {who} answers {refans[:80]} to `{expr}`, where the answer is {engans}: {RULE}{detail}", engans)


def verdicts(path):
    defs = definitions()
    typed = engine_answers()
    lines, counts, left = [], {}, []
    for line in open(path, encoding="utf-8").read().split("\n"):
        if not line or line.startswith("#"):
            lines.append(line)
            continue
        f = line.split("\t")
        name, ref, refans, engans = f[0], f[1], f[5], f[6]
        v = verdict(name, ref, refans, engans, typed[name], defs[name])
        if v is None:
            left.append((name, ref, defs[name], refans[:80], engans[:80]))
            lines.append(line)
            continue
        key = (ref, v[0], v[1][:v[1].index(":")] if v[0] == "own defect" else "")
        counts[key] = counts.get(key, 0) + 1
        lines.append("\t".join([name, ref, v[0], v[2], v[1], refans, engans]))
    open(path, "w", encoding="utf-8").write("\n".join(lines))
    for k in sorted(counts):
        print(*k, counts[k], file=sys.stderr)
    print("left:", len(left), file=sys.stderr)
    for l in left:
        print("  ", *l, sep=" | ", file=sys.stderr)


def annex(path="testdata/snapshots/opennull.divergences.tsv"):
    table = [l.split("\t") for l in open(path, encoding="utf-8").read().split("\n") if l and not l.startswith("#")]
    names = sorted({r[0] for r in table if len(r) == 7 and r[2] == "deliberate"}, key=lambda n: int(n[1:]))
    print("# 036: filas deliberadas del área `opennull`\n")
    print("Anexo del plan `docs/plans/036-open-null-bound-is-unknown.md`, generado por")
    print("`python3 scripts/opennull-area.py --annex`. Cada fila es una diferencia deliberada con las")
    print("referencias: la «Lectura elegida» del plan para un null abierto junto a un límite abierto, o el null")
    print("cerrado de un intervalo de Quantity (plan 032), el límite abierto de un punto a una precisión")
    print("(plan 025) y el null abierto de `intersect` (plan 034, D2). Las filas:\n")
    print("**opennull:** " + " ".join(names))


build()

if "--verdicts" in sys.argv:
    verdicts(sys.argv[sys.argv.index("--verdicts") + 1])
elif "--annex" in sys.argv:
    annex()
elif "--check" in sys.argv:
    sys.exit(1 if check(sys.argv[sys.argv.index("--check") + 1]) else 0)
else:
    print("library Differential version '1.0'")
    print("using FHIR version '4.0.1'")
    print("include FHIRHelpers version '4.0.1'")
    print(f"""// Generated by scripts/opennull-area.py: the cases of {PLAN},
// where an open null bound is unknown in contains, in, includes, their properly
// forms, starts during, ends during and except.""")
    for name, expr in definitions().items():
        print(f"define {name}: {expr}")
