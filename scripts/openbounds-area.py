#!/usr/bin/env python3
# Writes testdata/snapshots/openbounds.cql, the area of plan 031
# (docs/plans/031-open-bounds-by-start-and-end.md), to standard output; with
# --oracle the answers its independent oracle gives; with --area openboundsoffset
# the block evaluated at +05:30; with --verdicts FILE the classification of the
# divergences with the references.
# Usage: python3 scripts/openbounds-area.py > testdata/snapshots/openbounds.cql
#        python3 scripts/openbounds-area.py --oracle > testdata/openbounds/oracle.tsv
#        python3 scripts/openbounds-area.py --area openboundsoffset > testdata/snapshots/openboundsoffset.cql
#        python3 scripts/openbounds-area.py --area openboundsoffset --oracle > testdata/openbounds/oracle-offset.tsv
#        python3 scripts/openbounds-area.py [--area ...] --verdicts testdata/snapshots/openbounds.divergences.tsv
#
# The oracle is pure Python and shares nothing with the engine: CQL 1.5.3
# (https://cql.hl7.org/N1A/09-b-cqlreference.html), Includes, Starts, Ends and
# Except "use the semantics described in the Start and End operators": the
# starting point of an interval is its low bound, or the successor of it where
# the bound is open; the ending point, the high bound or its predecessor. Every
# point is a span on a line (a number is a point; a Date, a DateTime or a Time is
# the span it names, at the precision it is written to, with the offset it writes
# or the evaluation's); two points are ordered where their spans are apart, equal
# where the spans are the same, and unknown where one lies within the other or
# they overlap (a DateTime hour cut by a half-hour offset is a span, plan 025).
# The two comparisons of an operator are the two arguments of And.
import random
import sys
from fractions import Fraction

AREA = sys.argv[sys.argv.index("--area") + 1] if "--area" in sys.argv else "openbounds"
EVAL_OFFSET = {"openbounds": -3 * 60, "openboundsoffset": 5 * 60 + 30}[AREA]  # minutes
PLAN = "docs/plans/031-open-bounds-by-start-and-end.md"
def dim(y, m):
    if m == 2:
        return 29 if (y % 4 == 0 and y % 100 != 0) or y % 400 == 0 else 28
    return 30 if m in (4, 6, 9, 11) else 31


class V:
    def __init__(self, kind, fields, off=""):
        self.kind, self.f, self.off = kind, list(fields), off

    @property
    def prec(self):
        return len(self.f)

    def bounds(self, f, i):
        if self.kind == "Time":
            return 0, (23, 59, 59, 999)[i]
        if i == 0:
            return 1, 9999
        if i == 1:
            return 1, 12
        if i == 2:
            return 1, dim(f[0], f[1])
        return 0, (23, 59, 59, 999)[i - 3]

    def step(self, f, i, d):
        f = list(f)
        f[i] += d
        if i == 0:
            lo, hi = self.bounds(f, 0)
            return f if lo <= f[0] <= hi else None
        lo, hi = self.bounds(f, i)
        if f[i] > hi:
            f[i] = lo
            return self.step(f, i - 1, 1)
        if f[i] < lo:
            g = self.step(f, i - 1, -1)
            if g is None:
                return None
            g[i] = self.bounds(g, i)[1]
            return g
        return f

    def moved(self, d):
        f = self.step(self.f, len(self.f) - 1, d)
        return None if f is None else V(self.kind, f, self.off)

    def text(self):
        f = self.f
        if self.kind == "Time":
            return ":".join("%02d" % x for x in f[:3]) + (".%03d" % f[3] if len(f) == 4 else "")
        s = "%04d" % f[0]
        if len(f) > 1:
            s += "-%02d" % f[1]
        if len(f) > 2:
            s += "-%02d" % f[2]
        if self.kind == "Date":
            return s
        if len(f) > 3:
            s += "T%02d" % f[3]
        if len(f) > 4:
            s += ":%02d" % f[4]
        if len(f) > 5:
            s += ":%02d" % f[5]
        if len(f) > 6:
            s += ".%03d" % f[6]
        return s + self.off

    def literal(self):
        if self.kind == "Date":
            return "@" + self.text()
        if self.kind == "Time":
            return "@T" + self.text()
        return "@" + self.text() + ("T" if len(self.f) <= 3 else "")

    def answer(self):
        return f"{self.kind} {self.text()}"

    def instant(self):
        """Milliseconds from 1970-01-01T00:00:00Z (from midnight for a Time)."""
        f = self.f
        if self.kind == "Time":
            g = f + [0] * (4 - len(f))
            return ((g[0] * 60 + g[1]) * 60 + g[2]) * 1000 + g[3]
        g = self.padded()
        ms = (julian(g[0], g[1], g[2]) - 2440588) * 86400000
        ms += ((g[3] * 60 + g[4]) * 60 + g[5]) * 1000 + g[6]
        if self.kind == "Date":
            return ms
        if self.off == "Z":
            return ms
        if self.off:
            sign = -1 if self.off[0] == "-" else 1
            return ms - sign * (int(self.off[1:3]) * 60 + int(self.off[4:6])) * 60000
        return ms - EVAL_OFFSET * 60000

    def padded(self):
        """The seven fields of a Date or DateTime, a missing month or day as 1 and the rest as 0."""
        return self.f + [1] * max(0, 3 - len(self.f)) + [0] * max(0, 7 - max(3, len(self.f)))

    def wall(self):
        """The clock of the evaluation's offset, as the boundaries of a unit read it."""
        return self.instant() if self.kind in ("Time", "Date") else self.instant() + EVAL_OFFSET * 60000


def julian(y, m, d):
    a = (14 - m) // 12
    yy = y + 4800 - a
    mm = m + 12 * a - 3
    return d + (153 * mm + 2) // 5 + 365 * yy + yy // 4 - yy // 100 + yy // 400 - 32045




def D(*f):
    return V("Date", f)


def DT(*f, off=""):
    return V("DateTime", f, off)


def T(*f):
    return V("Time", f)


def from_ms(ms, prec, off_min, off_text):
    """The DateTime of the instant ms (UTC) written at prec fields in an offset."""
    local = ms + off_min * 60000
    days, rem = divmod(local, 86400000)
    jd = days + 2440588
    f = jd + 32044
    g = f // 146097
    dg = f % 146097
    c = (dg // 36524 + 1) * 3 // 4
    dc = dg - c * 36524
    b = dc // 1461
    db = dc % 1461
    a = (db // 365 + 1) * 3 // 4
    da = db - a * 365
    y = g * 400 + c * 100 + b * 4 + a
    m = (da * 5 + 308) // 153 - 2
    d = da - (m + 4) * 153 // 5 + 122
    year = y - 4800 + (m + 2) // 12
    month = (m + 2) % 12 + 1
    day = d + 1
    h, rem = divmod(rem, 3600000)
    mi, rem = divmod(rem, 60000)
    s, msec = divmod(rem, 1000)
    return DT(*[year, month, day, h, mi, s, msec][:prec], off=off_text)


# ---------------------------------------------------------------------------
# Points: a span (start, end) on a line, a number being the span of one value.

class Pt:
    def __init__(self, kind, lit, s, e, v=None, unit=None):
        self.kind, self.lit, self.s, self.e, self.v, self.unit = kind, lit, s, e, v, unit

    def unplaced(self):
        return self.kind == "DateTime" and self.v is not None and not self.v.off


NUM_STEP = {"Integer": Fraction(1), "Long": Fraction(1), "Decimal": Fraction(1, 10 ** 8)}
QUANTITY_STEP = [Fraction(1)]  # the step of a Quantity, in units of its own unit, being tried
FACTOR = {"mg": Fraction(1), "g": Fraction(1000)}


class Skip(Exception):
    """A value that does not fit the eight decimals of a Decimal literal."""


def decimal_text(x):
    scaled = x * 10 ** 8
    if scaled.denominator != 1:
        raise Skip(x)
    n = int(scaled)
    sign = "-" if n < 0 else ""
    whole, frac = divmod(abs(n), 10 ** 8)
    text = f"{sign}{whole}.{frac:08d}".rstrip("0")
    return text + "0" if text.endswith(".") else text


def number(kind, x, unit=None):
    if kind == "Integer":
        return Pt(kind, str(int(x)), x, x)
    if kind == "Long":
        return Pt(kind, f"{int(x)}L", x, x)
    if kind == "Decimal":
        return Pt(kind, decimal_text(x), x, x)
    text = (str(int(x)) if x.denominator == 1 else decimal_text(x)) + f" '{unit}'"
    return Pt(kind, text, x * FACTOR[unit], x * FACTOR[unit], v=x, unit=unit)


def temporal(v):
    if v.kind == "Time":
        s = v.instant()
        n = v.moved(1)
        return Pt("Time", v.literal(), s, n.instant() if n else None, v=v)
    if v.kind == "Date":
        s = julian(*v.padded()[:3])
        n = v.moved(1)
        return Pt("Date", v.literal(), s, julian(*n.padded()[:3]), v=v)
    s = v.instant()
    n = v.moved(1)
    return Pt("DateTime", v.literal(), s, n.instant() if n else None, v=v)


def step(p, d):
    """The successor (d = 1) or predecessor (d = -1) of a point at its own precision, or None."""
    if p.v is not None and p.kind in ("Date", "DateTime", "Time"):
        n = p.v.moved(d)
        if n is None:
            return None
        if p.kind == "DateTime" and not p.v.off:
            return temporal(n)
        return temporal(n)
    if p.kind == "Quantity":
        return number("Quantity", p.v + d * QUANTITY_STEP[0], p.unit)
    x = p.s + d * NUM_STEP[p.kind]
    return number(p.kind, x)


def cmp(x, y):
    """-1, 0 or 1, or None where the two cannot be ordered."""
    if x.s == y.s and x.e == y.e:
        return 0
    if x.e is not None and x.e <= y.s:
        return -1
    if y.e is not None and y.e <= x.s:
        return 1
    return None


def le(x, y):
    c = cmp(x, y)
    return None if c is None else c <= 0


def ge(x, y):
    c = cmp(x, y)
    return None if c is None else c >= 0


def eq(x, y):
    c = cmp(x, y)
    return None if c is None else c == 0


def and3(a, b):
    if a is False or b is False:
        return False
    if a is None or b is None:
        return None
    return True


class Iv:
    def __init__(self, lo, lc, hi, hc):
        self.lo, self.lc, self.hi, self.hc = lo, lc, hi, hc

    def cql(self):
        return ("Interval[" if self.lc else "Interval(") + self.lo.lit + ", " + self.hi.lit + ("]" if self.hc else ")")

    def start(self):
        return self.lo if self.lc else step(self.lo, 1)

    def end(self):
        return self.hi if self.hc else step(self.hi, -1)


def valid(iv):
    a, b = iv.start(), iv.end()
    return a is not None and b is not None and cmp(a, b) in (-1, 0) and iv.lo.s is not None


def includes(outer, inner):
    return and3(le(outer.start(), inner.start()), le(inner.end(), outer.end()))


def same(a, b):
    return and3(eq(a.start(), b.start()), eq(a.end(), b.end()))


def properly_includes(outer, inner):
    r = includes(outer, inner)
    if r is not True:
        return r
    return same(outer, inner) is not True


def starts(a, b):
    return and3(eq(a.start(), b.start()), le(a.end(), b.end()))


def ends(a, b):
    return and3(ge(a.start(), b.start()), eq(a.end(), b.end()))


def closed(lo, hi):
    return ("Interval[" + lo.lit + ", " + hi.lit + "]")


def except_iv(a, b):
    """The oracle of `a except b`: an Iv, "null", or None where a step does not exist (the limit of a type).

    CQL 1.5.3, Except: "if the second argument is properly contained within the
    first and does not start or end it, this operator returns null"; a comparison
    that cannot be decided (a year against a day of it) leaves the answer unknown,
    which is null, unless the other comparison of Overlaps or Includes is false."""
    sa, ea, sb, eb = a.start(), a.end(), b.start(), b.end()
    overlaps = and3(le(sb, ea), le(sa, eb))
    if overlaps is False:
        return a
    if overlaps is None:
        return "null"
    if and3(le(sb, sa), le(ea, eb)) is not False:
        return "null"
    low = le(sb, sa)
    if low is None:
        return "null"
    if low:
        nxt = step(eb, 1)
        return Iv(nxt, True, ea, True) if nxt is not None else None
    high = ge(eb, ea)
    if high is None:
        return "null"
    if high:
        prev = step(sb, -1)
        return Iv(sa, True, prev, True) if prev is not None else None
    return "null"


def except_(a, b):
    r = except_iv(a, b)
    if r is None or r == "null":
        return r
    return "cql:" + (r.cql() if r is a else closed(r.lo, r.hi))


def text(r):
    return "null" if r is None else "Boolean " + ("true" if r else "false")


OPS = ["included in", "includes", "during", "properly included in", "properly includes", "starts", "ends", "except"]


def answer(op, a, b):
    """`a op b`: the oracle's answer, a text. For includes, a is the outer one."""
    if op in ("included in", "during"):
        return text(includes(b, a))
    if op == "includes":
        return text(includes(a, b))
    if op == "properly included in":
        return text(properly_includes(b, a))
    if op == "properly includes":
        return text(properly_includes(a, b))
    if op == "starts":
        return text(starts(a, b))
    if op == "ends":
        return text(ends(a, b))
    return except_(a, b)


def phrase(op, a, b, name=lambda x: x):
    return f"{name(a)} {op} {name(b)}"


rows = []  # (expression, oracle answer)
meta = []  # (operator, first interval, second interval) of each row
seen = set()
params = {}  # literal of a DateTime that writes no offset -> parameter name


def param(p):
    """A bound that writes no offset is sometimes a parameter, for the first ones."""
    if not p.unplaced() or len(params) >= 24 and p.lit not in params:
        return p.lit
    if p.lit not in params:
        params[p.lit] = "P%d" % len(params)
    return params[p.lit]


def add(op, a, b, use_params=False):
    """Rows for `a op b`; for a Quantity, only where both steps give one answer."""
    ans = set()
    for st in ([Fraction(1), Fraction(1, 10 ** 8)] if a.lo.kind == "Quantity" else [Fraction(1)]):
        QUANTITY_STEP[0] = st
        ans.add(answer(op, a, b))
    QUANTITY_STEP[0] = Fraction(1)
    if len(ans) != 1:
        return
    r = ans.pop()
    if r is None:
        return

    def show(iv):
        if not use_params or not (iv.lo.unplaced() or iv.hi.unplaced()):
            return iv.cql()
        return ("Interval[" if iv.lc else "Interval(") + param(iv.lo) + ", " + param(iv.hi) + ("]" if iv.hc else ")")
    expr = f"{show(a)} {op} {show(b)}"
    if expr in seen:
        return
    seen.add(expr)
    rows.append((expr, r))
    meta.append((op, a, b))


# ---------------------------------------------------------------------------
# The rows

rng = random.Random(31)
SHORT = ["included in", "included in", "includes", "properly included in", "properly includes", "starts", "ends", "except", "during"]


def pairs_numeric(kind, count, unit_choices=(None,), deltas=None, base=(10, 20)):
    """Pairs of an outer interval and an inner one whose bounds lie a few steps
    from the outer's, with every closure; a Quantity in two units."""
    deltas = deltas or [-2, -1, 0, 1, 2]
    produced = attempts = 0
    while produced < count and attempts < count * 40:
        attempts += 1
        unit = rng.choice(unit_choices)
        scale = Fraction(1)
        if kind in ("Decimal", "Quantity"):
            scale = rng.choice([Fraction(1), Fraction(1, 10), Fraction(1, 10 ** 8)])
        lo0, hi0 = Fraction(base[0]), Fraction(base[1])
        if unit == "g":
            lo0, hi0 = lo0 / 10, hi0 / 10
        ulo = lo0 + rng.choice(deltas) * scale
        uhi = hi0 + rng.choice(deltas) * scale
        iunit = unit
        if kind == "Quantity":
            iunit = rng.choice(["mg", "g"])
            ulo, uhi = ulo * FACTOR[unit] / FACTOR[iunit], uhi * FACTOR[unit] / FACTOR[iunit]
        try:
            outer = Iv(number(kind, lo0, unit), rng.random() < 0.5, number(kind, hi0, unit), rng.random() < 0.5)
            inner = Iv(number(kind, ulo, iunit), rng.random() < 0.5, number(kind, uhi, iunit), rng.random() < 0.5)
        except Skip:
            continue
        if not (valid(outer) and valid(inner)):
            continue
        n0 = len(rows)
        for op in rng.sample(SHORT, 3) + ["included in"]:
            add(op, inner, outer)
        if len(rows) > n0:
            produced += 1


def temporal_bound(kind, anchor, precs, offsets, rng_, deltas):
    """A point written at a random precision and offset, a few units from the anchor."""
    prec = rng_.choice(precs)
    d = rng_.choice(deltas)
    if kind == "DateTime":
        off_text = rng_.choice(offsets)
        off_min = {"": EVAL_OFFSET, "Z": 0}.get(off_text)
        if off_min is None:
            sign = -1 if off_text[0] == "-" else 1
            off_min = sign * (int(off_text[1:3]) * 60 + int(off_text[4:6]))
        if prec < 4:
            # a year, a month or a day: the calendar moves it, not a count of milliseconds
            # (a DateTime written to the day or less has no offset to write)
            v = from_ms(anchor, prec, off_min, "")
            for _ in range(abs(d)):
                v = v.moved(1 if d > 0 else -1)
                if v is None:
                    return None
            return temporal(v)
        unit_ms = [None, None, None, 3600000, 60000, 1000, 1][prec - 1]
        ms = anchor + d * unit_ms
        v = from_ms(ms, prec, off_min, off_text)
        return temporal(v)
    if kind == "Time":
        fields = list(anchor)[:prec]
        unit = [3600000, 60000, 1000, 1][prec - 1]
        base = ((anchor[0] * 60 + anchor[1]) * 60 + anchor[2]) * 1000 + anchor[3]
        ms = base + d * unit
        if ms < 0 or ms + unit > 86400000 - 1:
            return None
        h, rem = divmod(ms, 3600000)
        mi, rem = divmod(rem, 60000)
        s, msec = divmod(rem, 1000)
        return temporal(T(*[h, mi, s, msec][:prec]))
    # Date: precision 1 year, 2 month, 3 day
    y, m, dd = anchor
    f = [y, m, dd][:prec]
    v = D(*f)
    for _ in range(abs(d)):
        v = v.moved(1 if d > 0 else -1)
        if v is None:
            return None
    return temporal(v)


def temporal_rows(kind, count, anchors, precs, offsets, deltas, weights=None, mixed_offsets=True, except_share=6, except_only=False):
    produced, attempts = 0, 0
    while produced < count and attempts < count * 60:
        attempts += 1
        pick_offsets = offsets
        if not mixed_offsets:
            pick_offsets = [rng.choice(offsets)]
        # One precision for the four bounds a third of the time, so that `except`
        # and the rows of one precision have their share.
        if rng.random() < 0.5:
            one = rng.choice(precs)
            ps = [one] * 4
        else:
            ps = [rng.choice(precs) for _ in range(4)]
        # Seconds next to milliseconds are one precision for CQL 1.5.3, DateTime
        # ("combined and represented as a Decimal"), which the comparator of the
        # engine and of Java do not read (backlog 1c59): the area has none.
        if kind in ("DateTime", "Time") and {"DateTime": {6, 7}, "Time": {3, 4}}[kind] <= set(ps):
            continue
        bounds = []
        for i, anchor in enumerate((anchors[0], anchors[1], anchors[0], anchors[1])):
            bounds.append(temporal_bound(kind, anchor, [ps[i]], pick_offsets if i < 2 or rng.random() < 0.7 else offsets, rng, deltas))
        if None in bounds:
            continue
        olo, ohi, ilo, ihi = bounds
        outer = Iv(olo, rng.random() < 0.5, ohi, rng.random() < 0.5)
        inner = Iv(ilo, rng.random() < 0.5, ihi, rng.random() < 0.5)
        if not (valid(outer) and valid(inner)):
            continue
        n0 = len(rows)
        uniform = len(set(ps)) == 1 and len({b.v.off for b in bounds if b.kind == "DateTime"}) <= 1
        use_params = kind == "DateTime" and rng.random() < 0.4
        ops = rng.sample([o for o in SHORT if o != "except"], 3) + ["included in"]
        if uniform:
            ops.append("except")
        if except_only:
            # The precisions mixed, the offsets alike: the starting point of an open
            # bound against a bound written finer or coarser is not decided.
            if len({b.v.off for b in bounds if b.kind == "DateTime"}) > 1:
                continue
            add("except", inner, outer, use_params)
            add("except", outer, inner, use_params)
            if len(rows) > n0:
                produced += 1
            continue
        for op in ops:
            add(op, inner, outer, use_params)
        if len(rows) > n0:
            produced += 1


def build():
    N = 1.0
    if AREA == "openbounds":
        pairs_numeric("Integer", 45, deltas=[-1, 0, 0, 1, 2])
        pairs_numeric("Integer", 8, deltas=[-1, 0, 1], base=(2147483640, 2147483646))
        pairs_numeric("Integer", 8, deltas=[-1, 0, 1], base=(-2147483640, -2147483630))
        pairs_numeric("Long", 20)
        pairs_numeric("Long", 6, deltas=[-1, 0, 1], base=(9223372036854775790, 9223372036854775800))
        pairs_numeric("Long", 6, deltas=[-1, 0, 1], base=(-9223372036854775800, -9223372036854775790))
        pairs_numeric("Decimal", 40)
        pairs_numeric("Quantity", 36, unit_choices=("mg", "g"))
        # Date at the year, the month and the day, then the clock.
        temporal_rows("Date", 55, ((2020, 3, 10), (2020, 3, 20)), [1, 2, 3], [""], [-2, -1, 0, 0, 0, 1, 2])
        temporal_rows("Time", 40, ((5, 0, 0, 0), (9, 0, 0, 0)), [1, 2, 3, 4], [""], [-2, -1, 0, 0, 0, 1, 2])
        # 2020-10-10T05:00:00 and 09:00:00 at -03:00 are 08:00Z and 12:00Z; the anchors are instants.
        a0, a1 = 1602320400000, 1602334800000  # 2020-10-10T09:00:00Z, 13:00:00Z
        temporal_rows("DateTime", 120, (a0, a1), [4, 5, 6, 7], ["Z", "-03:00", "+14:00", ""], [-2, -1, 0, 0, 0, 1, 2])
        temporal_rows("DateTime", 28, (a0, a1), [4, 5, 6, 7], ["Z", "-03:00", "+05:30", ""], [-2, -1, 0, 0, 0, 1, 2])
        temporal_rows("DateTime", 28, (a0, a1), [4], ["Z", "-03:00", "+05:30", "+14:00", ""], [-1, 0, 0, 1], mixed_offsets=True)
        temporal_rows("DateTime", 20, (a0, a1), [4, 5, 6, 7], ["Z", "-03:00", "+14:00", ""], [-1, 0, 0, 1], mixed_offsets=False)
    else:
        a0, a1 = 1602320400000, 1602334800000
        temporal_rows("DateTime", 60, (a0, a1), [4, 5, 6, 7], ["Z", "-03:00", "+05:30", "+14:00", ""], [-2, -1, 0, 0, 0, 1, 2])
        temporal_rows("DateTime", 36, (a0, a1), [4], ["Z", "+05:30", "+05:45", ""], [-1, 0, 0, 1])
        temporal_rows("DateTime", 18, (a0, a1), [4, 5, 6], ["+05:30", ""], [-1, 0, 0, 1], mixed_offsets=False)
        temporal_rows("DateTime", 36, (a0, a1), [4, 5, 6, 7], ["Z", "+05:30", "+14:00", ""], [-1, 0, 0, 1], mixed_offsets=False)
        # a pair that crosses midnight when brought to the evaluation offset
        temporal_rows("DateTime", 18, (1602374400000 - 3600000 * 3, 1602374400000 + 3600000 * 3), [4, 5, 6], ["Z", ""], [-2, -1, 0, 0, 0, 1, 2])


def february_rows(kind, per_year):
    """Open bounds that cross the end of February, the successor of the 28th and
    the predecessor of March 1st, in leap (2020, 2000) and non-leap (2019, 1900) years."""
    for year in (2020, 2000, 2019, 1900):
        leap = dim(year, 2) == 29
        if kind == "Date":
            days = [(year, 2, 27), (year, 2, 28)] + ([(year, 2, 29)] if leap else []) + [(year, 3, 1), (year, 3, 2)]
            points = [temporal(D(*d)) for d in days]
        else:
            days = [(year, 2, 28, 23)] + ([(year, 2, 29, 23)] if leap else []) + [(year, 3, 1, 0), (year, 3, 1, 23)]
            points = [temporal(DT(*d, off="Z")) for d in days]
        ivs = [Iv(points[i], lc, points[j], hc) for i in range(len(points)) for j in range(i + 1, len(points))
               for lc in (True, False) for hc in (True, False)]
        ivs = [iv for iv in ivs if valid(iv)]
        pairs = [(x, y) for x in ivs for y in ivs if x is not y]
        for x, y in rng.sample(pairs, min(per_year, len(pairs))):
            for op in rng.sample(SHORT, 3) + ["except"]:
                add(op, x, y)


def build_more():
    """The rows the review of round 1 asked for. A generator of its own, so that
    the rows before these keep their numbers: `except` with the precisions mixed
    (the year against the day of it is not decided), and the end of February."""
    global rng
    rng = random.Random(3101)
    if AREA == "openbounds":
        temporal_rows("Date", 40, ((2020, 12, 30), (2021, 1, 3)), [1, 2, 3], [""], [-2, -1, 0, 0, 1, 2], except_only=True)
        temporal_rows("Date", 40, ((2020, 3, 10), (2020, 3, 20)), [1, 2, 3], [""], [-2, -1, 0, 0, 1, 2], except_only=True)
        a0, a1 = 1609372800000, 1609632000000  # 2020-12-31T00:00:00Z, 2021-01-03T00:00:00Z
        temporal_rows("DateTime", 40, (a0, a1), [1, 2, 3, 4, 5], ["Z", "-03:00", ""], [-1, 0, 0, 1], except_only=True)
        february_rows("Date", 14)
        february_rows("DateTime", 14)
    else:
        a0, a1 = 1609372800000, 1609632000000
        temporal_rows("DateTime", 40, (a0, a1), [1, 2, 3, 4, 5], ["Z", "+05:30", ""], [-1, 0, 0, 1], except_only=True)
        february_rows("DateTime", 14)


build()
build_more()


# ---------------------------------------------------------------------------
# The verdicts of the divergences with the references

import itertools
import re

SPEC = "CQL 1.5.3 (https://cql.hl7.org/N1A/09-b-cqlreference.html)"
PLAN_DOC = "docs/plans/031-open-bounds-by-start-and-end.md"
INTERVAL = re.compile(r"^Interval([\[(])(.+?), (.+?)([\])])$")
DATETIME = re.compile(r"^(\d{4})(?:-(\d\d))?(?:-(\d\d))?(?:T(\d\d)(?::(\d\d))?(?::(\d\d))?(?:\.(\d+))?)?(Z|[+-]\d\d:\d\d)?$")


def parse_pt(tok, hint=None):
    """A point as the answers write it, "Decimal 4.0", "DateTime 2020-10-10T05Z", or None."""
    if hint and " " not in tok.split("'")[0].strip():
        tok = hint + " " + tok
    kind, _, val = tok.partition(" ")
    try:
        if kind in ("Integer", "Long", "Decimal"):
            return number(kind, Fraction(val))
        if kind == "Quantity":
            v, u = val.split(" ")
            return number("Quantity", Fraction(v), u.strip("'"))
        if kind == "Date":
            return temporal(D(*[int(x) for x in val.split("-")]))
        if kind == "Time":
            head, _, ms = val.partition(".")
            f = [int(x) for x in head.split(":")] + ([int(ms)] if ms else [])
            return temporal(T(*f))
        if kind == "DateTime":
            m = DATETIME.match(val)
            f = [int(g) for g in m.groups()[:7] if g is not None]
            off = m.group(8) or ""
            return temporal(DT(*f, off="Z" if off == "+00:00" else off))
    except (AttributeError, ValueError, Skip):
        return None
    return None


def with_offsets(text_, like):
    """The points of text_ that write no offset take the one the same point of like writes."""
    a, b = INTERVAL.match(text_), INTERVAL.match(like)
    if not a or not b:
        return text_
    out = []
    for x, y in ((a.group(2), b.group(2)), (a.group(3), b.group(3))):
        tz = re.search(r"(Z|[+-]\d\d:\d\d)$", y)
        if x.startswith("DateTime ") and tz and not re.search(r"T\d\d.*(Z|[+-]\d\d:\d\d)$", x):
            x += tz.group(1)
        out.append(x)
    return "Interval" + a.group(1) + out[0] + ", " + out[1] + a.group(4)


def parse_iv(text_, hint=None):
    m = INTERVAL.match(text_)
    if not m:
        return None
    lo, hi = parse_pt(m.group(2), hint), parse_pt(m.group(3), hint)
    if lo is None or hi is None:
        return None
    return Iv(lo, m.group(1) == "[", hi, m.group(4) == "]")


def same_points(a, b):
    """Two intervals are the same where their starting and their ending points are."""
    sa, sb, ea, eb = a.start(), b.start(), a.end(), b.end()
    if None in (sa, sb, ea, eb):
        return False
    return cmp(sa, sb) == 0 and cmp(ea, eb) == 0


# The quirks of the references the models below give the engine's algorithm, one
# at a time: the verdict is the smallest set of them that reproduces the answer.
def and3_cut(a, b):
    return None if a is None or b is None else a and b


def cmp_instants(original):
    def compare(x, y):
        if x.kind == y.kind == "DateTime":
            return (x.s > y.s) - (x.s < y.s)
        return original(x, y)
    return compare


def step_js_integer(original):
    def stepper(p, d):
        if p.kind in ("Decimal", "Quantity"):
            val = p.v if p.kind == "Quantity" else p.s
            unit = Fraction(1) if val.denominator == 1 else Fraction(1, 10 ** 8)
            return number(p.kind, val + d * unit, p.unit)
        return original(p, d)
    return stepper


def step_long_none(original):
    def stepper(p, d):
        return p if p.kind == "Long" else original(p, d)
    return stepper


UNIT_MS = {4: 3600000, 5: 60000, 6: 1000, 7: 1}


def cmp_left_offset(original):
    """Two DateTimes at different offsets, the second read in the offset of the first: its
    fields in that offset, cut at its own precision, are the span it is compared as."""
    def compare(x, y):
        if x.kind == y.kind == "DateTime" and x.v is not None and y.v is not None \
                and y.v.prec in UNIT_MS and offset_minutes(x) != offset_minutes(y):
            shift, unit = offset_minutes(x) * 60000, UNIT_MS[y.v.prec]
            start = (y.s + shift) // unit * unit - shift
            y = Pt(y.kind, y.lit, start, None if y.e is None else start + (y.e - y.s), v=y.v)
        return original(x, y)
    return compare


def cmp_right_offset(original):
    """The first of two DateTimes at different offsets read in the offset of the second."""
    def compare(x, y):
        if x.kind == y.kind == "DateTime" and x.v is not None and y.v is not None \
                and x.v.prec in UNIT_MS and offset_minutes(x) != offset_minutes(y):
            shift, unit = offset_minutes(y) * 60000, UNIT_MS[x.v.prec]
            start = (x.s + shift) // unit * unit - shift
            x = Pt(x.kind, x.lit, start, None if x.e is None else start + (x.e - x.s), v=x.v)
        return original(x, y)
    return compare


def cmp_whole_hours(original):
    """A DateTime that writes no offset read at the offset of the evaluation with its minutes dropped:
    +05:30 as +05:00, as cql-execution answers (D615 of openboundsoffset writes it)."""
    dropped = (EVAL_OFFSET - (1 if EVAL_OFFSET >= 0 else -1) * (abs(EVAL_OFFSET) // 60 * 60)) * 60000

    def moved(p):
        if p.kind == "DateTime" and p.v is not None and not p.v.off:
            return Pt(p.kind, p.lit, p.s + dropped, None if p.e is None else p.e + dropped, v=p.v)
        return p

    def compare(x, y):
        return original(moved(x), moved(y))
    return compare


def cmp_offset_minus_an_hour(original):
    """A model, not a reading of cql-execution: shifting a DateTime that writes no offset an hour behind the
    offset of the evaluation reproduces D201, D322 and D324 of openboundsoffset. What is measured is that
    cql-execution drops the minutes of the offset (D36 of fractionaloffset); the shift is how that shows at the
    precision of the hour in those rows, where the Java engine answers as this engine does."""
    def moved(p):
        if p.kind == "DateTime" and p.v is not None and not p.v.off:
            return Pt(p.kind, p.lit, p.s + 3600000, None if p.e is None else p.e + 3600000, v=p.v)
        return p

    def compare(x, y):
        return original(moved(x), moved(y))
    return compare


def same_plain(original, plain_cmp):
    """`properly` told from the same interval by the points as they are, where the inclusion itself is read at the offsets."""
    def same_by_points(a, b):
        g = globals()
        held = g["cmp"]
        g["cmp"] = plain_cmp
        try:
            return original(a, b)
        finally:
            g["cmp"] = held
    return same_by_points


def cmp_long_text(original):
    """A Long ordered by its text, "10" before "9", as cql-execution's includes, included in and except do."""
    def compare(x, y):
        if x.kind == y.kind == "Long":
            kx, ky = str(int(x.s)), str(int(y.s))
            return (kx > ky) - (kx < ky)
        return original(x, y)
    return compare


def starts_written(a, b):
    return and3(eq(a.lo, b.lo), le(a.hi, b.hi))


def includes_written(outer, inner):
    return and3(le(outer.lo, inner.lo), le(inner.hi, outer.hi))


def ends_written(a, b):
    return and3(ge(a.lo, b.lo), eq(a.hi, b.hi))


HINT = [None]
FEATURES = ["instants", "jsint", "long", "written", "cut", "longlex", "double", "leftoffset", "rightoffset", "jsoffset", "jsoffset2", "inclonly"]


class Quirks:
    def __init__(self, feats):
        self.feats = feats

    def __enter__(self):
        g = globals()
        self.saved = {k: g[k] for k in ("cmp", "step", "and3", "starts", "ends", "includes", "same")}
        if "inclonly" in self.feats:
            g["same"] = same_plain(g["same"], g["cmp"])
        if "leftoffset" in self.feats:
            g["cmp"] = cmp_left_offset(g["cmp"])
        if "rightoffset" in self.feats:
            g["cmp"] = cmp_right_offset(g["cmp"])
        if "jsoffset" in self.feats:
            g["cmp"] = cmp_whole_hours(g["cmp"])
        if "jsoffset2" in self.feats:
            g["cmp"] = cmp_offset_minus_an_hour(g["cmp"])
        if "longlex" in self.feats:
            g["cmp"] = cmp_long_text(g["cmp"])
        if "instants" in self.feats:
            g["cmp"] = cmp_instants(self.saved["cmp"])
        if "jsint" in self.feats:
            g["step"] = step_js_integer(g["step"])
        if "long" in self.feats:
            g["step"] = step_long_none(g["step"])
        if "cut" in self.feats:
            g["and3"] = and3_cut
        if "written" in self.feats:
            g["starts"], g["ends"], g["includes"] = starts_written, ends_written, includes_written

    def __exit__(self, *exc):
        globals().update(self.saved)


def model(op, a, b, feats):
    return model_of(op, a, b, feats)


def model_of(op, a, b, feats):
    """The answer of the engine's algorithm with the quirks, as the answers write it, or an Iv."""
    if "double" in feats:
        a, b = doubled(a), doubled(b)
    with Quirks(feats):
        if op == "except":
            r = except_iv(a, b)
            return r
        r = answer(op, a, b)
    return {"Boolean true": "true", "Boolean false": "false", "null": "null"}.get(r, r)


def overlapping(a, b):
    """Some pair of the points the operators compare cannot be ordered: spans that overlap."""
    pts = [a.start(), a.end(), b.start(), b.end()]
    if None in pts:
        return False
    return any(cmp(x, y) is None for x in pts[:2] for y in pts[2:]) or cmp(pts[0], pts[1]) is None or cmp(pts[2], pts[3]) is None


def offset_minutes(p):
    """The offset of a DateTime point in minutes: the one it writes, or the evaluation's."""
    off = p.v.off
    if off == "Z":
        return 0
    if not off:
        return EVAL_OFFSET
    return (-1 if off[0] == "-" else 1) * (int(off[1:3]) * 60 + int(off[4:6]))


def datetime_points(a, b):
    return [p for iv in (a, b) for p in (iv.lo, iv.hi) if p is not None and p.kind == "DateTime" and p.v is not None]


def cut_by_offset(a, b):
    """An offset that is not a whole number of hours cuts the hour of a point written to the hour:
    some DateTime point written to the hour lies at an offset whose minutes differ from another point's."""
    pts = datetime_points(a, b)
    return any(p.v.prec == 4 and offset_minutes(p) % 60 != offset_minutes(q) % 60 for p in pts for q in pts if q is not p)


def coarser_orders(a, b):
    """Two DateTime points written to different precisions that the coarser precision orders: a decided comparison."""
    pts = datetime_points(a, b)
    return any(p.v.prec != q.v.prec and cmp(p, q) is not None for p in pts for q in pts if q is not p)


def mixed_precision(a, b):
    """Some two points of the four are written to different precisions."""
    pts = [p for iv in (a, b) for p in (iv.lo, iv.hi) if p is not None and p.v is not None]
    return len({p.v.prec for p in pts}) > 1


def doubled(iv):
    """The interval with every Long as a JavaScript number, a double."""
    def hold(p):
        if p is None or p.kind != "Long":
            return p
        return number("Long", Fraction(int(float(p.s))))
    return Iv(hold(iv.lo), iv.lc, hold(iv.hi), iv.hc)


def agrees(got, refans):
    if refans.startswith("error:"):
        # A model of the values never explains an error: only a rule that says why it is one does.
        return False
    if isinstance(got, Iv):
        other = parse_iv(refans, HINT[0])
        return other is not None and same_points(got, other)
    if got == "null" or isinstance(got, str):
        return got == refans
    return False


def model_agrees(op, a, b, feats, refans):
    """Whether the engine's algorithm with the quirks gives the reference's answer, read with the same quirks."""
    m = model_of(op, a, b, set(feats))
    with Quirks(set(feats)):
        return agrees(m, refans)


WHO = {"java": "the Java engine", "js": "cql-execution"}
# The quirks measured on cql-execution and on no other reference.
JS_ONLY = {"longlex", "double", "jsoffset", "jsoffset2", "jsint", "long", "cut", "written"}
EVIDENCE = {
    "instants": ("an hour cut by a half-hour offset is the span it is and two spans that overlap are not ordered, "
                 "where {who} compares the hour as an instant (plan 025)"),
    "instants_precision": ("a point written to the hour or the minute is the whole span it names, and one that lies within another "
                           "is not ordered from it, where {who} reads it as the instant it begins; " + SPEC +
                           ", Less Or Equal: when the values are specified to different precisions and agree as far as the coarser "
                           "goes, \"the comparison stops and the result is null\""),
    "longlex": ("{who} orders a Long by its text, so that 10 comes before 9, in includes, included in and except, "
                "where " + SPEC + ", Long: a 64-bit signed integer, ordered as a number"),
    "double": ("{who} holds a Long as a JavaScript number, a double, where " + SPEC + ", Long: a 64-bit signed integer; "
               "a value beyond 2^53 is not told from its neighbours"),
    "leftoffset": ("a pair whose offsets differ is read in the offset of the evaluation request, where {who} reads it in the "
                   "offset of the left operand, cutting the second at its own precision there; " + SPEC + ", Same As: \"When comparing "
                   "DateTime values with different timezone offsets, implementations should normalize to the timezone "
                   "offset of the evaluation request timestamp\"; decided in plan 024"),
    "rightoffset": ("a pair whose offsets differ is read in the offset of the evaluation request, where {who} reads it in the "
                    "offset of the right operand, cutting the first at its own precision there; " + SPEC + ", Same As: \"When comparing "
                    "DateTime values with different timezone offsets, implementations should normalize to the timezone "
                    "offset of the evaluation request timestamp\"; decided in plan 024"),
    "jsoffset": ("{who} reads the offset of the evaluation request with its minutes dropped, +05:30 as +05:00, for a DateTime "
                 "that writes none, where " + SPEC + ", Same As: \"implementations should normalize to the timezone offset of the "
                 "evaluation request timestamp\""),
    "jsoffset2": ("{who} drops the minutes of the offset of the evaluation request for a DateTime that writes none "
                  "(timezoneoffset of it is 5 at +05:30, D36 of fractionaloffset), and at the precision of the hour its answer "
                  "is the one an hour's shift gives, a model fitted to these rows and not a reading of its code; the Java engine "
                  "answers as this engine does, and " + SPEC + ", Same As: \"implementations should normalize to the timezone "
                  "offset of the evaluation request timestamp\""),
    "inclonly": ("it tells a proper inclusion from the same interval by the instants, where it reads the inclusion itself at the "
                 "offset of one operand"),
    "jsint": ("{who} steps a whole Decimal or Quantity by 1 (4.0 to 5, 4 'mg' to 5 'mg') and any other by 10^-8, where "
              + SPEC + ", Successor: \"the minimum precision value for the Decimal type if the quantity is a decimal\" "
              "(10^-8) for every one"),
    "long": ("{who} does not step the open bound of a Long, so the starting point of (3L is 3L, where " + SPEC +
             ", Start: \"If the low boundary of the interval is open, this operator returns the successor of the low value\""),
    "written": ("{who} compares the bounds as written for includes, included in, during, starts and ends, where " + SPEC + ", Starts, Includes: \"uses the semantics described in the Start and End operators to determine interval boundaries\""),
    "cut": ("{who} answers null as soon as one comparison cannot be decided, where " + SPEC +
            ", And: false and null is false"),
}


TABLE = {}


def closed_only(a, b):
    return a.lc and a.hc and b.lc and b.hc


def witness(name, ref, op, kind):
    """A row of the same reference, operator and kind whose four bounds are closed, that the reference answers wrongly."""
    for other, (r, refans, eng) in sorted(TABLE.items(), key=lambda kv: int(kv[0][1:])):
        i = int(other[1:]) - 1
        o_op, oa, ob = meta[i]
        if r == ref and o_op == op and oa.lo is not None and oa.lo.kind == kind and closed_only(oa, ob) \
                and rows[i][1] != "null" and refans != eng and (eng == rows[i][1].replace("Boolean ", "")):
            return other
    return None


def verdict(name, ref, refans, eng):
    i = int(name[1:]) - 1
    expr, oracle = rows[i]
    op, a, b = meta[i]
    who = WHO[ref]
    HINT[0] = a.lo.kind if a.lo is not None else None
    # the engine is the oracle, held by TestTheOpenBoundsAreTheirOracle; the same answer here
    ei = parse_iv(eng, HINT[0])
    ri = parse_iv(with_offsets(refans, eng), HINT[0])
    if ei is not None and ri is not None and same_points(ei, ri):
        return ("deliberate", f"deliberate: the same interval, written otherwise: its starting and ending points are "
                f"the same as the engine's, and {SPEC}, Equal, decides interval equality \"as determined by the Start "
                f"and End operators\"; decided in {PLAN_DOC}, which names this row")
    # An hour cut by a half-hour offset: the reference answer has to be the one a comparison of the
    # hours as instants gives, and an offset that is not a whole number of hours has to be the cut.
    if eng == "null" and oracle == "null" and overlapping(a, b) and cut_by_offset(a, b) \
            and model_agrees(op, a, b, {"instants"}, refans):
        return ("deliberate", "deliberate: " + EVIDENCE["instants"].format(who=who) + f"; decided in {PLAN_DOC}, which names this row")
    if ref == "js" and a.lo is not None and a.lo.kind == "Long" and refans.startswith("error: Encountered unexpected error during execution") \
            and any(p is not None and p.s < -2 ** 62 for iv in (a, b) for p in (iv.lo, iv.hi)):
        return ("reference defect", "reference defect: cql-execution throws an error on a Long this near the minimum, "
                "where " + SPEC + ", Long: the 64-bit range is a value like any other; the answer is the error shown")
    if ref == "java" and op == "except" and mixed_precision(a, b):
        UNDEFINED = "error: The following interval values led to an undefined Except result"
        if refans.startswith(UNDEFINED) and eng == "null" and oracle == "null":
            return ("reference defect", "reference defect: the Java engine throws UndefinedResult for an except whose bounds are "
                    "written to different precisions and whose comparison is not decided, where " + SPEC + ", Less Or Equal: when "
                    "the values agree as far as the coarser goes, \"the comparison stops and the result is null\", and "
                    + SPEC + ", Except: a result that is not known is null")
        if eng == "null" and oracle == "null" and (refans.startswith("error: Invalid Interval") or parse_iv(refans, HINT[0]) is not None):
            return ("reference defect", "reference defect: the Java engine answers an except whose comparison is not decided "
                    "(a bound written to a coarser precision lies on both sides of the other) with an interval, or refuses it as an "
                    "invalid one, where " + SPEC + ", Less Or Equal: \"the comparison stops and the result is null\"")
        if refans.startswith("error: Invalid Interval") and ei is not None and ei.lo.v is not None and ei.hi.v is not None \
                and ei.lo.v.prec != ei.hi.v.prec:
            return ("reference defect", "reference defect: the Java engine refuses as an invalid interval the result of an except "
                    "whose bounds are written to different precisions (the bounds of the answer, " + eng + ", differ in precision), "
                    "where " + SPEC + ", Except: the result is the part of the first interval the second leaves, "
                    "and both bounds are values of one type")
        if refans == "null" and ei is not None and oracle != "null":
            return ("reference defect", "reference defect: the Java engine answers null for an except whose bounds are written to "
                    "different precisions even where every comparison is decided (" + eng + "), where " + SPEC +
                    ", Except: null is for the second argument properly contained within the first")
    for n in range(1, len(FEATURES) + 1):
        for feats in itertools.combinations(FEATURES, n):
            # A quirk measured on cql-execution explains only cql-execution's answers.
            if ref != "js" and JS_ONLY.intersection(feats):
                continue
            if not model_agrees(op, a, b, feats, refans):
                continue
            cut = cut_by_offset(a, b)
            parts = [EVIDENCE[f if cut or f != "instants" else "instants_precision"].format(who=who) for f in feats]
            if set(feats) <= {"instants", "leftoffset", "rightoffset", "inclonly"} and (cut or "instants" not in feats):
                return ("deliberate", "deliberate: " + "; ".join(parts) + f"; decided in {PLAN_DOC}, which names this row")
            return ("reference defect", "reference defect: " + "; ".join(parts))
    if ref == "js" and refans == "null" and eng in ("true", "false") and coarser_orders(a, b):
        return ("reference defect", "reference defect: cql-execution answers null for DateTime points of different "
                "precisions that the coarser precision orders (a minute against a millisecond), where " + SPEC +
                ", Includes: \"If precision is specified and the point values are not comparable at that precision, "
                "the result is null\", and these are")
    return None


def selftest_equality():
    """The classifier's interval equality tells intervals by their starting and ending points: it says
    no where one point differs, and yes for the same points written otherwise."""
    def iv(lo, lc, hi, hc):
        return Iv(number("Integer", Fraction(lo)), lc, number("Integer", Fraction(hi)), hc)
    cases = [
        (iv(1, True, 5, True), iv(1, True, 5, True), True),
        (iv(0, False, 5, True), iv(1, True, 5, True), True),
        (iv(1, True, 6, False), iv(1, True, 5, True), True),
        (iv(1, True, 5, True), iv(1, True, 6, True), False),
        (iv(1, True, 5, True), iv(2, True, 5, True), False),
        (iv(1, False, 5, True), iv(1, True, 5, True), False),
        (iv(1, True, 5, False), iv(1, True, 5, True), False),
    ]
    bad = [f"{a.cql()} and {b.cql()}: {same_points(a, b)}, want {want}" for a, b, want in cases if same_points(a, b) != want]
    if bad:
        print("selftest: the equality of the classifier is wrong:", "; ".join(bad), file=sys.stderr)
        sys.exit(1)


def selftest_errors(lines):
    """No explanation of a divergence holds where the reference's answer is an error that has nothing to do with it:
    two rows of each kind of explanation (the first words of its evidence) are asked again with such an answer."""
    seen = {}
    for line in lines:
        f = line.split("\t")
        if not line or line.startswith("#") or len(f) < 7:
            continue
        kind = (f[2], f[4][:90])
        seen[kind] = seen.get(kind, 0) + 1
        if seen[kind] > 2:
            continue
        if verdict(f[0], f[1], "error: injected unrelated failure", f[6]) is not None:
            print(f"selftest: {f[0]} {f[1]} is explained with an answer that is an unrelated error", file=sys.stderr)
            sys.exit(1)


def verdicts(path):
    selftest_equality()
    selftest_errors(open(path, encoding="utf-8").read().split("\n"))
    out, counts, unexplained = [], {}, []
    for line in open(path, encoding="utf-8").read().split("\n"):
        f = line.split("\t")
        if line and not line.startswith("#") and len(f) > 6:
            TABLE[f[0] + "/" + f[1]] = None
    TABLE.clear()
    for line in open(path, encoding="utf-8").read().split("\n"):
        f = line.split("\t")
        if line and not line.startswith("#") and len(f) > 6 and f[1] == "js":
            TABLE[f[0]] = (f[1], f[5], f[6])
    for line in open(path, encoding="utf-8").read().split("\n"):
        if not line or line.startswith("#"):
            out.append(line)
            continue
        f = line.split("\t")
        name, ref, refans, eng = f[0], f[1], f[5], f[6]
        v = verdict(name, ref, refans, eng)
        if v is None:
            unexplained.append(name + " " + ref)
            out.append(line)
            continue
        cls, ev = v
        counts[(ref, cls)] = counts.get((ref, cls), 0) + 1
        out.append("\t".join([name, ref, cls, eng, ev, refans, eng]))
    open(path, "w", encoding="utf-8").write("\n".join(out))
    for k in sorted(counts):
        print(k, counts[k], file=sys.stderr)
    print("unexplained:", len(unexplained), " ".join(unexplained), file=sys.stderr)
    if unexplained:
        sys.exit(1)


if "--verdicts" in sys.argv:
    verdicts(sys.argv[sys.argv.index("--verdicts") + 1])
    sys.exit(0)

if "--oracle" in sys.argv:
    for i, (_, ans) in enumerate(rows, 1):
        print(f"D{i}\t{ans}")
    sys.exit(0)

print("library Differential version '1.0'")
print("using FHIR version '4.0.1'")
print("include FHIRHelpers version '4.0.1'")
print(f"""// Generated by scripts/openbounds-area.py: the cases of {PLAN},
// where includes, included in, during, properly, starts, ends and except compare
// the starting and the ending points of the intervals (CQL 1.5.3, Appendix B), the
// successor of an open low bound and the predecessor of an open high one, and
// not the bounds as written; over Integer, Long, Decimal, Quantity, Date, DateTime
// (with and without an offset, at mixed precisions, some as parameters) and Time.""")
for lit, name in params.items():
    print(f"parameter {name} DateTime default {lit}")
for i, (expr, _) in enumerate(rows, 1):
    print(f"define D{i}: {expr}")
