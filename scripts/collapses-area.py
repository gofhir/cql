#!/usr/bin/env python3
# Writes testdata/snapshots/collapses.cql, the area of plan 027
# (docs/plans/027-collapse-per-precision.md), to standard output; with --oracle
# the answers its independent oracle gives, to standard output as well.
# Usage: python3 scripts/collapses-area.py > testdata/snapshots/collapses.cql
#        python3 scripts/collapses-area.py --oracle > testdata/collapses/oracle.tsv
#
# The oracle is pure Python and shares nothing with the engine (the calendar is
# scripts/cqlcalendar.py). It follows CQL 1.5.3, Collapse
# (https://cql.hl7.org/N1A/09-b-cqlreference.html#collapse), as the plan reads it,
# with the user's decisions D1, D2 and D3 of 17-11-2026:
# - per omitted is one unit of the coarsest precision of the boundaries of the
#   whole list; for an Integer it is 1, and a Decimal or a Quantity without per
#   merges what meets, its successor 10^-8 away;
# - each bound is first its start or end (the successor or predecessor of an
#   open one, at its own precision); a temporal is then truncated to the
#   precision of per, and a week is seven days; numbers are not truncated;
# - a bound less precise than per is left as written: it is the range of the
#   values it may be, and a comparison the range leaves undecided merges nothing
#   (D3);
# - sorted by the low bound, two intervals merge when low' <= high' + per (D1,
#   D2): with per of one unit, when they overlap or meet at that precision;
# - the answer is the union, with the original bounds: the low of the first,
#   the greatest high (a null high is the greatest; two highs that cannot be
#   ordered as written: the one whose last possible instant is later), a closed
#   bound winning a tie of the ending points (plan 034: [.., 17) and [.., 16] tie);
# - a list that holds a DateTime coarser than the hour with no offset has no instant
#   for that bound, and is read as before plan 029 (decision of 01-12-2026): the
#   highs that cannot be ordered keep the first's, and the oracle declines such a
#   list when it also holds a bound that writes no offset at the hour or finer,
#   whose order against it is not the oracle's to model (the area has none);
# - a DateTime at the hour or finer that writes no offset (ToDateTime, DateTime(...))
#   is at the offset of the evaluation, -03:00 in this area (plan 029): the oracle
#   takes the instant and works on it as it works on a value written in Z, and
#   writes the bound as it was written.
import os
import random
import sys
from fractions import Fraction

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from cqlcalendar import DT_UNITS, EPS, TIME_UNITS, T, dec_text, dim, unit_index  # noqa: E402

PLAN = "docs/plans/027-collapse-per-precision.md"
PLAN_029 = "docs/plans/029-collapse-keeps-every-interval.md"
DEFAULT_OFFSET = -180  # minutes east of UTC: the offset the area is evaluated at

# ---------------------------------------------------------------------------
# Bounds as ranges of ordinals at a precision


def extend(v, p, last):
    """v (less precise than p) completed to precision p with its first or last
    value."""
    f = list(v.f)
    for i in range(len(f), p + 1):
        if v.kind == "Time":
            f.append((59, 59, 999)[i - 1] if last else 0)
        elif i == 1:
            f.append(12 if last else 1)
        elif i == 2:
            f.append(dim(f[0], f[1]) if last else 1)
        else:
            f.append((None, None, None, 23, 59, 59, 999)[i] if last else 0)
    return T(v.kind, f, v.off)


def step_in(v, delta):
    """The successor (+1) or predecessor (-1) of v at its own precision."""
    return v.at(v.prec, v.ordinal(v.prec) + delta)


def temporal_range(v, p):
    """The ordinals at p the bound may be: one when it is at least as precise
    (truncated), or the first and last when it is less precise (D3)."""
    if p is None:
        return 0, 0  # no precision: the reading compares the values themselves
    if v.prec >= p:
        o = v.ordinal(p)
        return o, o
    return extend(v, p, False).ordinal(p), extend(v, p, True).ordinal(p)


class Defaulted(T):
    """A DateTime at the hour or finer that writes no offset: it is at the offset
    of the evaluation (CQL 1.5.3, ToDateTime: «If no timezone offset is supplied,
    the timezone offset of the evaluation request timestamp is assumed»). It
    computes as the instant, in Z, and is written as it was written: how is
    "ToDateTime" (only at the second) or "DateTime" (the constructor)."""

    def __init__(self, local, how, offset=None):
        # offset: the one the value is placed at; the evaluation's unless a reference
        # that reads it otherwise is being modelled (--verdicts).
        offset = DEFAULT_OFFSET if offset is None else offset
        base = extend(T("DateTime", list(local), ""), 6, False).ordinal(6)
        utc = T("DateTime", [1, 1, 1, 0, 0, 0, 0], "Z").at(6, base - offset * 60000)
        super().__init__("DateTime", utc.f[:len(local)], "Z")
        self.local, self.how = tuple(local), how

    def cql(self):
        f = self.local
        if self.how == "ToDateTime":
            return "ToDateTime('%04d-%02d-%02dT%02d:%02d:%02d')" % tuple(f[:6])
        return "DateTime(" + ", ".join(str(x) for x in f) + ")"

    def text(self):
        return T("DateTime", self.local, "").text()


class Iv:
    def __init__(self, lo, hi, lc=True, hc=True):
        self.lo, self.hi, self.lc, self.hc = lo, hi, lc, hc


def bound_text(kind, v, unit=""):
    if v is None:
        return "null"
    if kind == "Integer":
        return f"Integer {v}"
    if kind == "Long":
        return f"Integer {v}"  # at run time a Long is an Integer value (1c38)
    if kind == "Decimal":
        return f"Decimal {dec_text(v, scale_of(v))}"
    if kind == "Quantity":
        return f"Quantity {dec_text(v, scale_of(v))} '{unit}'"
    return v.text()


def scale_of(fr):
    q = 0
    while (fr * 10 ** q).denominator != 1:
        q += 1
    return max(q, 1)


def iv_text(kind, iv, unit=""):
    return ("Interval" + ("[" if iv.lc else "(") + bound_text(kind, iv.lo, unit) + ", "
            + bound_text(kind, iv.hi, unit) + ("]" if iv.hc else ")"))


RULE = {"open_low": "succ", "open_high": "pred", "reach": "ours", "infer": "list", "close_high": False}
MS = {"day": 86400000, "hour": 3600000, "minute": 60000, "second": 1000, "millisecond": 1}


def fine_of(kind):
    return 3 if kind == "Time" else 6


def at_fine(v):
    """The first millisecond of v, as an ordinal."""
    f = fine_of(v.kind)
    return extend(v, f, False).ordinal(f)


def plus(v, amount, u):
    """The first millisecond of v plus amount units, by the calendar."""
    if u in ("year", "month"):
        f = list(extend(v, 2, False).f) if v.kind != "Time" else None
        months = f[0] * 12 + f[1] - 1 + amount * (12 if u == "year" else 1)
        y, m = divmod(months, 12)
        f[0], f[1] = y, m + 1
        f[2] = min(f[2], dim(y, m + 1))
        base = T(v.kind, f + list(v.f[3:]), v.off)
        return at_fine(base)
    return at_fine(v) + amount * MS["day" if u == "week" else u] * (7 if u == "week" else 1)


def whole_between(hi, lo, u):
    """cql-execution's reading: the whole units of u from hi to lo."""
    a, b = extend(hi, fine_of(hi.kind), False), extend(lo, fine_of(lo.kind), False)
    if u in ("year", "month"):
        months = (b.f[0] * 12 + b.f[1]) - (a.f[0] * 12 + a.f[1])
        if tuple(b.f[2:]) < tuple(a.f[2:]):
            months -= 1
        return months // 12 if u == "year" else months
    return (at_fine(b) - at_fine(a)) // (MS["day"] * 7 if u == "week" else MS[u])


# Conversions between neighbouring units that are exact (CQL 1.5.3 converts a
# quantity to the precision of a partial date "truncating any resulting decimal
# portion"; a day in months is not a whole number, and the oracle declines it).
DT_FACTOR = [12, None, 24, 60, 60, 1000]
TIME_FACTOR = [60, 60, 1000]


def cut_to(v, p):
    """v at the precision p when it has it; as written when it is less precise (D3)."""
    return v.at(p, v.ordinal(p)) if v.prec >= p else v


def cql_compare(a, b):
    """CQL comparison of two temporals: -1, 0, 1, or None when undecided."""
    c = min(a.prec, b.prec)
    x, y = a.ordinal(c), b.ordinal(c)
    if x != y:
        return -1 if x < y else 1
    return 0 if a.prec == b.prec else None


def cql_reaches(h, lo, step, p):
    """Whether low <= high + per by CQL arithmetic: per converted to the precision
    of a less precise high, truncated; an undecided comparison does not merge.
    None: a conversion that is not exact."""
    apart = cql_compare(lo, h)
    if apart is None:
        return False
    if apart <= 0:
        return True
    k = step
    if h.prec < p:
        factors = TIME_FACTOR if h.kind == "Time" else DT_FACTOR
        for i in range(h.prec, p):
            if factors[i] is None:
                return None
            k //= factors[i]
    reach = h.at(h.prec, h.ordinal(h.prec) + k)
    if reach is None:
        return True  # past the calendar or the clock: it reaches what lies before
    cmp = cql_compare(lo, reach)
    return cmp is not None and cmp <= 0


def collapse(kind, ivs, per=None, unit="", qunit="", m=RULE):
    """The answer text of collapse over ivs. kind: Integer, Long, Decimal,
    Quantity (bounds Fractions in unit), or a temporal kind (bounds T). per: a
    number (in unit for a Quantity), or (amount, unit name) for a temporal, or
    None. Returns None where the oracle declines."""
    ivs = [iv for iv in ivs if iv is not None]
    if not ivs:
        return "List[]"
    temporal = kind in ("Date", "DateTime", "Time")
    if temporal:
        if per is None:
            if m["infer"] == "none":
                p, step = None, 0
            else:
                pool = ivs if m["infer"] == "list" else ivs[:1]
                bounds = [b for iv in pool for b in (iv.lo, iv.hi) if b is not None]
                p, step = min(b.prec for b in bounds), 1
            amount, u = step, (None if p is None else (TIME_UNITS if kind == "Time" else DT_UNITS)[p])
        else:
            amount, u = per
            week = u == "week"
            p = unit_index(kind, "day" if week else u)
            step = amount * (7 if week else 1)

        def lo_value(iv):
            return iv.lo if iv.lc or m["open_low"] == "value" else step_in(iv.lo, 1)

        def hi_value(iv):
            return iv.hi if iv.hc or m["open_high"] == "value" else step_in(iv.hi, -1)

        def lo_range(iv):
            return temporal_range(lo_value(iv), p)

        def hi_range(iv):
            return temporal_range(hi_value(iv), p)

        def value_key(v):  # the value itself, at its finest, for ordering
            return extend(v, 6 if v.kind != "Time" else 3, False).ordinal(6 if v.kind != "Time" else 3)
    else:
        if per is None:
            step = 1 if kind in ("Integer", "Long") else EPS
        else:
            step = per
        one = 1 if kind in ("Integer", "Long") else EPS

        def lo_range(iv):
            v = iv.lo + (0 if iv.lc or m["open_low"] == "value" else one)
            return v, v

        def hi_range(iv):
            v = iv.hi - (0 if iv.hc or m["open_high"] == "value" else one)
            return v, v

        def value_key(v):
            return v

    for iv in ivs:
        if iv.lo is None:
            return None  # the oracle declines a null low
    # A DateTime coarser than the hour that writes no offset has no instant: the list
    # is read as before plan 029 (decision of 01-12-2026).
    legacy = temporal and kind == "DateTime" and any(
        b is not None and b.prec < 3 and not b.off for iv in ivs for b in (iv.lo, iv.hi))
    if legacy and any(isinstance(b, Defaulted) for iv in ivs for b in (iv.lo, iv.hi)):
        return None
    # A total order: the first instant the start may be (an open low is its
    # successor), then a closed low before an open one, then the less precise
    # first (review 027, round 1, finding 3; round 2, finding 1).
    def start_key(iv):
        if temporal:
            return value_key(iv.lo if iv.lc else (step_in(iv.lo, 1) or iv.lo))
        return iv.lo + (0 if iv.lc else (1 if kind in ("Integer", "Long") else EPS))
    # On a tie of the start, the interval whose end may reach further first, a
    # closed high before an open one, the less precise high first (review 027,
    # round 3; the user's decision of 19-11-2026).
    def end_key(iv):
        if iv.hi is None:
            return (0, 0)
        if temporal:
            e = iv.hi if iv.hc else (step_in(iv.hi, -1) or iv.hi)
            f = fine_of(kind)
            return (1, -extend(e, f, True).ordinal(f))
        return (1, -(iv.hi - (0 if iv.hc else (1 if kind in ("Integer", "Long") else EPS))))
    ivs = sorted(ivs, key=lambda iv: (start_key(iv), 0 if iv.lc else 1, iv.lo.prec if temporal else 0,
                                      end_key(iv), 0 if iv.hc else 1, iv.hi.prec if temporal and iv.hi else 0))
    out = []
    cur = None
    for iv in ivs:
        if cur is None:
            cur = Iv(iv.lo, iv.hi, iv.lc, iv.hc)
            continue
        lo_min, lo_max = lo_range(iv)
        same_start = temporal and m["reach"] == "ours" and lo_value(iv).f == lo_value(cur).f
        if cur.hi is None or same_start:
            merge = True  # it starts where the union starts: they overlap
        elif m["reach"] != "ours" and temporal:
            lo_v, hi_v = lo_value(iv), hi_value(cur)
            if m["reach"] == "dur":
                merge = whole_between(hi_v, lo_v, u) <= amount if u else at_fine(lo_v) <= at_fine(hi_v)
            else:
                if m["reach"] == "succ":
                    hi_v = step_in(hi_v, 1)
                reach = plus(hi_v, amount, u) if u else at_fine(hi_v)
                low = at_fine(lo_v)
                merge = low < reach if m["reach"] == "lt" else low <= reach
        elif m["reach"] != "ours":
            lo_min, _ = lo_range(iv)
            hi_min, _ = hi_range(cur)
            if m["reach"] == "succ":
                merge = lo_min <= hi_min + one + step
            elif m["reach"] == "lt":
                merge = lo_min < hi_min + step
            elif m["reach"] == "dur":
                merge = (lo_min - hi_min) <= step
            else:
                merge = lo_min <= hi_min + step
        elif temporal and (lo_value(iv).prec < p or hi_value(cur).prec < p):
            merge = cql_reaches(cut_to(hi_value(cur), p), cut_to(lo_value(iv), p), step, p)
            if merge is None:
                return None  # a step the specification does not convert
        else:
            hi_min, hi_max = hi_range(cur)
            if lo_max <= hi_min + step:
                merge = True
            elif lo_min > hi_max + step:
                merge = False
            else:
                merge = False  # undecided: D3
        if not merge:
            out.append(cur)
            cur = Iv(iv.lo, iv.hi, iv.lc, iv.hc)
            continue
        if m["close_high"]:
            cur.merged = True
        if cur.hi is None:
            continue
        if iv.hi is None:
            cur.hi, cur.hc = None, iv.hc
            continue
        # By the ending points (plan 034): an open high is read at the point before it, so
        # [.., 17) and [.., 16] tie, and the tie goes to the closed one.
        if temporal:
            a, b = value_key(hi_value(cur)), value_key(hi_value(iv))
        else:
            a, b = hi_range(cur)[0], hi_range(iv)[0]
        if temporal and (cur.hi.prec != iv.hi.prec):
            # Different precisions: greater only when the whole range is.
            ra, rb = temporal_range(cur.hi, 6 if kind != "Time" else 3), temporal_range(iv.hi, 6 if kind != "Time" else 3)
            ra = (ra[0], extend(cur.hi, 6 if kind != "Time" else 3, True).ordinal(6 if kind != "Time" else 3))
            rb = (rb[0], extend(iv.hi, 6 if kind != "Time" else 3, True).ordinal(6 if kind != "Time" else 3))
            if rb[0] > ra[1]:
                cur.hi, cur.hc = iv.hi, iv.hc
            elif not ra[0] > rb[1] and m.get("high") != "first" and not legacy:
                # Undecided: the high that may reach further wins, by the last
                # instant of each end (the predecessor of an open high); a tie keeps
                # the first (plan 029, code review round 1, which replaces the
                # clarification of 17-11-2026 of keeping the first; a legacy list
                # keeps the first's, as before).
                f = 6 if kind != "Time" else 3
                end_a = cur.hi if cur.hc else (step_in(cur.hi, -1) or cur.hi)
                end_b = iv.hi if iv.hc else (step_in(iv.hi, -1) or iv.hi)
                last_a, last_b = extend(end_a, f, True).ordinal(f), extend(end_b, f, True).ordinal(f)
                # A tie of the last instants goes to the closed bound (plan 034).
                if last_b > last_a or (last_b == last_a and iv.hc and not cur.hc):
                    cur.hi, cur.hc = iv.hi, iv.hc
            continue
        if b > a or (b == a and iv.hc and not cur.hc):
            cur.hi, cur.hc = iv.hi, iv.hc
    out.append(cur)
    collapse.last = out
    if m["close_high"]:
        for iv in out:
            if getattr(iv, "merged", False) and iv.hi is not None:
                iv.hc = True
    return "List[" + ", ".join(iv_text(kind, iv, unit) for iv in out) + "]"


# ---------------------------------------------------------------------------
# The rows

rows = []
models = []  # per row, its answer under a reading of the references (--verdicts)
lists = []  # per row, its kind, intervals and per, to read again (--verdicts)


def add(expr, ans):
    rows.append((expr, ans))


def num_cql(kind, v, unit=""):
    if v is None:
        return "null"
    if kind in ("Integer", "Long"):
        return str(v) + ("L" if kind == "Long" else "")
    s = dec_text(v, scale_of(v))
    return s + (f" '{unit}'" if kind == "Quantity" else "")


def iv_cql(kind, iv, unit=""):
    f = (lambda v: "null" if v is None else v.cql()) if kind in ("Date", "DateTime", "Time") else \
        (lambda v: num_cql(kind, v, unit))
    return ("Interval" + ("[" if iv.lc else "(") + f(iv.lo) + ", " + f(iv.hi) + ("]" if iv.hc else ")"))


def per_cql(per, kind, qunit=""):
    if per is None:
        return ""
    if kind in ("Date", "DateTime", "Time"):
        amount, u = per
        return f" per {amount} {u}{'s' if amount != 1 else ''}" if amount != 1 or rnd.random() < 0.5 else f" per {u}"
    if kind == "Quantity":
        return f" per {dec_text(per, scale_of(per))} '{qunit}'"
    if kind in ("Integer", "Long") and Fraction(per).denominator == 1:
        return f" per {int(per)}"
    return f" per {dec_text(Fraction(per), scale_of(Fraction(per)))}"


def empty(kind, iv):
    """An interval that holds no value: it covers nothing, and the area keeps
    out of what collapse should write for it."""
    if iv is None or iv.lo is None or iv.hi is None:
        return False
    if kind in ("Date", "DateTime", "Time"):
        s = iv.lo if iv.lc else step_in(iv.lo, 1)
        e = iv.hi if iv.hc else step_in(iv.hi, -1)
        p = min(s.prec, e.prec)
        return s.ordinal(p) > e.ordinal(p)
    one = 1 if kind in ("Integer", "Long") else EPS
    return iv.lo + (0 if iv.lc else one) > iv.hi - (0 if iv.hc else one)


def row(kind, ivs, per=None, unit="", per_unit=None):
    """per_unit: write a Quantity per in another unit (g for mg)."""
    if any(empty(kind, iv) for iv in ivs):
        return
    if kind == "DateTime":
        # An offset follows a time: a DateTime coarser than the hour writes none.
        for iv in ivs:
            for side in ("lo", "hi"):
                v = getattr(iv, side)
                if v is not None and v.prec < 3 and v.off:
                    setattr(iv, side, T(v.kind, v.f, ""))
    lst = "{ " + ", ".join("null" if iv is None else iv_cql(kind, iv, unit) for iv in ivs) + " }"
    if kind == "Quantity" and per is not None and per_unit == "g":
        p = f" per {dec_text(per / 1000, scale_of(per / 1000))} 'g'"
    else:
        p = per_cql(per, kind, unit)
    add("collapse " + lst + p, collapse(kind, ivs, per, unit))
    models.append(lambda m, kind=kind, ivs=ivs, per=per, unit=unit: collapse(kind, ivs, per, unit, m=m))
    lists.append((kind, ivs, per, unit))


rnd = random.Random(27)


def oc():
    return rnd.random() < 0.75


def build():
    # The specification's example.
    row("Integer", [Iv(1, 4), Iv(4, 8), Iv(7, 9)])
    # Integers and Longs around the threshold low <= high + per (D2).
    for kind in ("Integer", "Integer", "Long"):
        for per in (None, 1, 2, 3, 5):
            step = 1 if per is None else per
            for gap in range(0, step + 3):
                a = rnd.randint(-20, 20)
                b = a + rnd.randint(0, 4)
                first, second = Iv(a, b, oc() or True, True), None
                lc2, hc2 = oc(), oc()
                c = b + gap
                second = Iv(c, c + rnd.randint(1, 5), lc2, hc2)
                first.lc, first.hc = oc(), oc()
                if first.lo == first.hi and not (first.lc and first.hc):
                    first.lc = first.hc = True
                ivs = [first, second]
                rnd.shuffle(ivs)
                row(kind, ivs, per)
    # Chains of three, containment, ties and permutations.
    for _ in range(30):
        per = rnd.choice([None, 1, 2, 3])
        a = rnd.randint(0, 10)
        ivs = []
        x = a
        for _ in range(3):
            lo = x + rnd.randint(-2, 4)
            hi = lo + rnd.randint(0, 6)
            ivs.append(Iv(lo, hi, oc(), oc()))
            x = hi
        for iv in ivs:
            if iv.lo == iv.hi:
                iv.lc = iv.hc = True
        rnd.shuffle(ivs)
        row("Integer", ivs, per)
    for ivs in ([Iv(1, 5, True, False), Iv(2, 5)], [Iv(2, 5), Iv(1, 5, True, False)],
                [Iv(1, 5, False, True), Iv(1, 3)], [Iv(1, 10), Iv(2, 3)], [Iv(2, 3), Iv(1, 10)],
                [Iv(1, 5), Iv(2, None)], [Iv(1, 5), Iv(2, None, True, False)], [Iv(2, None), Iv(1, 5)],
                [Iv(1, 3), None, Iv(5, 7)], [Iv(5, 5), Iv(5, 5)], [Iv(1, 3), Iv(1, 3, False, False)]):
        row("Integer", ivs)
        row("Integer", ivs, 2)
    # Decimals and Quantities: not truncated; per omitted merges what meets.
    for kind in ("Decimal", "Decimal", "Quantity"):
        for per in (None, Fraction(1), Fraction(2), Fraction(1, 10), Fraction(1, 2)):
            step = EPS if per is None else per
            for delta in (Fraction(-1, 100), Fraction(0), Fraction(1, 100), -EPS, EPS):
                a = Fraction(rnd.randint(-300, 300), 100)
                b = a + Fraction(rnd.randint(0, 400), 100)
                lc, hc, lc2, hc2 = oc(), oc(), oc(), oc()
                end = b - (0 if hc else EPS)
                start2 = end + step + delta
                c = start2 - (0 if lc2 else EPS)
                if c.denominator > 10 ** 8 or (c * 10 ** 8).denominator != 1:
                    continue
                ivs = [Iv(a, b, lc, hc), Iv(c, c + Fraction(rnd.randint(1, 300), 100), lc2, hc2)]
                rnd.shuffle(ivs)
                if kind == "Quantity":
                    row(kind, ivs, per, "mg", per_unit=rnd.choice(["mg", "g"]) if per is not None and (per / 1000 * 10 ** 8).denominator == 1 else "mg")
                else:
                    row(kind, ivs, per)
    # Temporals.
    def tval(kind, prec, off):
        if kind == "Time":
            f = [rnd.randint(1, 20), rnd.randint(0, 59), rnd.randint(0, 59), rnd.randint(0, 999)][:prec + 1]
            return T("Time", f, "")
        y, m = rnd.choice([2019, 2020, 2021]), rnd.randint(1, 12)
        f = [y, m, rnd.randint(1, dim(y, m)), rnd.randint(0, 23), rnd.randint(0, 59), rnd.randint(0, 59),
             rnd.randint(0, 999)][:prec + 1]
        return T(kind, f, off if kind == "DateTime" and prec >= 3 else "")

    def clamp(v):
        """v with its day within its month."""
        f = list(v.f)
        if v.kind != "Time" and len(f) > 2 and f[2] > dim(f[0], f[1]):
            f[2] = dim(f[0], f[1])
        return T(v.kind, f, v.off)

    def moved(v, p, units):
        """v moved by a whole number of units at precision p, keeping its own
        precision (finer digits copied when they exist in the target)."""
        base = v.at(v.prec, v.ordinal(v.prec))
        o = base.ordinal(p) + units
        top = base.at(p, o)
        if top is None:
            return None
        f = list(top.f) + list(v.f[p + 1:])
        if v.kind != "Time" and len(f) > 2 and f[2] > dim(f[0], f[1]):
            f[2] = dim(f[0], f[1])
        return T(v.kind, f, v.off)

    kinds = [("Date", ""), ("DateTime", "Z"), ("DateTime", "+05:30"), ("DateTime", ""), ("Time", "")]
    for kind, off in kinds:
        units = TIME_UNITS if kind == "Time" else DT_UNITS
        top = len(units) - 1 if kind == "Time" else (2 if kind == "Date" else 5)
        for pi in range(0, top + 1):
            unit = units[pi]
            for amount in (1, 2, 3):
                for gap in range(0, amount + 2):
                    bprec = rnd.randint(pi, top)
                    lo = tval(kind, bprec, off)
                    hi = moved(lo, pi, rnd.randint(0, 2))
                    if hi is None:
                        continue
                    lo2 = moved(hi, pi, gap)
                    if lo2 is None:
                        continue
                    lo2 = clamp(T(kind, list(lo2.f[:pi + 1]) + list(tval(kind, top, off).f[pi + 1:rnd.randint(pi, top) + 1]), lo2.off))
                    hi2 = moved(lo2, pi, rnd.randint(0, 3))
                    if hi2 is None:
                        continue
                    if kind == "Time" and (hi2.f[0] >= 22):
                        continue
                    ivs = [Iv(lo, hi, True, oc() or lo.f == hi.f), Iv(lo2, hi2, oc() or lo2.f == hi2.f, True)]
                    for iv in ivs:
                        if iv.lo.f == iv.hi.f:
                            iv.lc = iv.hc = True
                    rnd.shuffle(ivs)
                    if rnd.random() < 0.2 and amount == 1:
                        row(kind, ivs, None)
                    else:
                        row(kind, ivs, (amount, unit))
    # Weeks.
    for _ in range(20):
        lo = tval("Date", 2, "")
        hi = moved(lo, 2, rnd.randint(0, 4))
        lo2 = moved(hi, 2, rnd.randint(5, 10))
        hi2 = moved(lo2, 2, rnd.randint(0, 4))
        if None in (hi, lo2, hi2):
            continue
        row("Date", [Iv(lo, hi), Iv(lo2, hi2)], (rnd.choice([1, 1, 2]), "week"))
    # per omitted over mixed precisions (r027 D16, D17).
    for kind, off in kinds[1:4]:
        for _ in range(12):
            lo = tval(kind, 3, off)
            hi = moved(lo, 3, rnd.randint(0, 2))
            lo2 = moved(hi, 3, rnd.randint(0, 3))
            if None in (hi, lo2):
                continue
            lo2 = T(kind, list(lo2.f[:4]) + [rnd.randint(0, 59)], lo2.off)
            hi2 = moved(lo2, 4, rnd.randint(1, 50))
            if hi2 is None:
                continue
            row(kind, [Iv(lo, hi), Iv(lo2, hi2)])
    # D3: a bound less precise than per.
    for _ in range(30):
        kind = rnd.choice(["Date", "DateTime"])
        off = "Z" if kind == "DateTime" else ""
        coarse = rnd.choice([0, 1])
        lo = tval(kind, coarse, "")
        hi = moved(lo, coarse, rnd.randint(0, 2))
        if hi is None:
            continue
        nxt = moved(hi, coarse, rnd.choice([0, 1, 1, 2]))
        if nxt is None:
            continue
        lo2 = extend(nxt, 2, False)
        lo2 = T(kind, list(lo2.f[:2]) + [rnd.randint(1, dim(lo2.f[0], lo2.f[1]))], "")
        if lo2.f[:coarse + 1] == hi.f[:coarse + 1]:
            continue  # inside the coarse high: the order of the ends is undecided
        hi2 = moved(lo2, 2, rnd.randint(1, 40))
        if hi2 is None:
            continue
        if kind == "DateTime":
            lo2 = T(kind, list(lo2.f) + [rnd.randint(0, 23)], off)
            hi2 = T(kind, list(hi2.f) + [rnd.randint(0, 23)], off)
            if lo2.f >= hi2.f:
                continue
        per = rnd.choice([(1, "day"), (2, "days"), (1, "month")])
        per = (per[0], "day" if per[1] == "days" else per[1])
        if unit_index(kind, per[1]) <= coarse:
            continue
        row(kind, [Iv(lo, hi), Iv(lo2, hi2)], per)
    # Review 027, round 1: lists of two and three intervals of mixed precisions,
    # in any order, with a per that converts exactly to a coarser bound (12
    # months, 24 hours, 60 minutes…), one that does not (days on a month), and 0.
    pers = {"Date": [(0, "day"), (1, "day"), (2, "day"), (31, "day"), (12, "month"), (24, "month"), (1, "month")],
            "DateTime": [(0, "hour"), (1, "minute"), (60, "minute"), (90, "minute"), (24, "hour"), (48, "hour"),
                         (12, "month"), (2, "day")],
            "Time": [(0, "minute"), (1, "minute"), (60, "minute"), (120, "minute"), (1, "hour"), (60, "second")]}
    for _ in range(140):
        kind = rnd.choice(["Date", "DateTime", "Time"])
        top = {"Date": 2, "DateTime": 4, "Time": 1}[kind]
        # No offset: funcs compares outside the evaluation's offset (backlog 1c54).
        anchor = tval(kind, top, "")
        ivs = []
        for _ in range(rnd.choice([2, 3, 3])):
            pr = rnd.randint(0 if kind != "DateTime" else 1, top)
            lo = moved(anchor, top, rnd.randint(-3, 40))
            if lo is None:
                break
            lo = T(kind, list(lo.f[:pr + 1]), lo.off if kind == "DateTime" and pr >= 3 else "")
            hi = moved(lo, pr, rnd.randint(0, 2))
            if hi is None:
                break
            ivs.append(Iv(lo, hi, oc(), oc()))
        else:
            rnd.shuffle(ivs)
            row(kind, ivs, rnd.choice(pers[kind]))
    # Review 027, round 3: two or three intervals that share their start, with
    # highs of mixed precision, in any order.
    for _ in range(60):
        kind = rnd.choice(["Date", "DateTime", "Time"])
        top = {"Date": 2, "DateTime": 4, "Time": 1}[kind]
        pr = rnd.randint(0 if kind != "DateTime" else 1, top)
        lo = tval(kind, pr, "")
        ivs = []
        for _ in range(rnd.choice([2, 2, 3])):
            hp = rnd.randint(0 if kind != "DateTime" else 1, top)
            base = lo if hp <= pr else extend(lo, hp, False)
            base = T(kind, list(base.f[:hp + 1]), "")
            # A high whose order with the low is decided: past it at the
            # coarser of the two precisions, or equal at the same one.
            step = rnd.randint(0, 3) if hp == pr else rnd.randint(1, 3)
            hi = moved(base, min(hp, pr), step)
            if hi is None:
                break
            ivs.append(Iv(lo, hi, True, oc()))
        else:
            rnd.shuffle(ivs)
            row(kind, ivs, rnd.choice(pers[kind] + [None]))

    # Plan 029: a DateTime that writes no offset (ToDateTime, DateTime(...)) next to
    # bounds that write one. The area is evaluated at -03:00, so a bound written at
    # 10:00 with none is 13:00Z. Bounds at the hour, minute or second, each in Z or
    # with none; lists of two or three intervals chained around the step of per, in
    # any order; per omitted, hour, minute, seconds and multiples of them (a per in
    # days would cut at the day, which drops the offset and is another rule, #180).
    r29 = random.Random(29)
    granule = {3: 3600000, 4: 60000, 5: 1000}
    unit_ms = {"hour": 3600000, "minute": 60000, "second": 1000}
    pers29 = [None, None, (1, "hour"), (1, "minute"), (30, "minute"), (2, "hour"), (60, "minute"), (1, "second"),
              (90, "second")]
    origin = extend(T("DateTime", [2020, 10, 9, 5], "Z"), 6, False).ordinal(6)

    def instant(ms, p):
        return T("DateTime", [1, 1, 1, 0, 0, 0, 0], "Z").at(6, ms).f[:p + 1]

    for _ in range(260):
        per = r29.choice(pers29)
        step = unit_ms[per[1]] * per[0] if per else None
        cursor = origin + r29.randrange(0, 8 * 60) * 60000
        ivs = []
        for _ in range(r29.choice([2, 3, 3])):
            p = r29.choice([3, 4, 5])
            g = granule[p]
            start = cursor - cursor % g
            end = start + r29.randrange(0, 4) * g
            bounds = []
            for ms in (start, end):
                if r29.random() < 0.5:
                    how = "ToDateTime" if p == 5 and r29.random() < 0.5 else "DateTime"
                    bounds.append(Defaulted(instant(ms + DEFAULT_OFFSET * 60000, p), how))
                else:
                    bounds.append(T("DateTime", instant(ms, p), "Z"))
            lo, hi = bounds
            closed = (r29.random() < 0.75, r29.random() < 0.75)
            if start == end:
                closed = (True, True)
            ivs.append(Iv(lo, hi, closed[0], closed[1]))
            cursor = end + r29.randint(-2, 3) * (step or g)
        r29.shuffle(ivs)
        row("DateTime", ivs, per)


build()

# ---------------------------------------------------------------------------
# The verdicts of the divergences with the references

import itertools  # noqa: E402
import re  # noqa: E402

SPEC = "CQL 1.5.3, Collapse (https://cql.hl7.org/N1A/09-b-cqlreference.html#collapse)"
COVERS = '"returns the unique set of intervals that completely covers the ranges present in the given list of intervals"'
INFERRED = ('"If the per argument is null, a per value will be constructed based on the coarsest precision of the '
            'boundaries of the intervals in the input set"')
PRECISION = '"The per argument determines the precision at which the collapse is computed"'
IV = re.compile(r"Interval([\[(])(.*?), (.*?)([\])])(?=, Interval|\]$|}$|$)")
TYPE = re.compile(r"^(Integer|Long|Decimal|Number|Date|DateTime|Time|Quantity) ")


def norm(v, integer, side, closed):
    v = TYPE.sub("", v.strip())
    if v == "null":
        return "null"
    v = re.sub(r"(Z|[+-]\d\d:\d\d)$", "", v.replace("+00:00", "Z"))
    v = re.sub(r"T$", "", v)
    mq = None if integer is None else re.match(r"^(-?[\d.]+)(?: '(.*)')?$", v)
    if mq:
        x = Fraction(mq.group(1))
        if not closed:
            one = 1 if integer else EPS
            x = x + one if side == "lo" else x - one
        return str(x) + (" " + mq.group(2) if mq.group(2) else "")
    return ("" if closed else "~") + v


def coverage(text, integer):
    if text is None:
        return None
    body = text[text.index("[") + 1:-1] if text.startswith("List[") else text[1:-1]
    out = []
    for g in IV.finditer(body):
        lc, lo, hi, hc = g.groups()
        out.append((norm(lo, integer, "lo", lc == "["), norm(hi, integer, "hi", hc == "]")))
    return out


VARIANTS = [dict(zip(("open_low", "open_high", "reach", "infer", "close_high"), c)) for c in itertools.product(
    ("succ", "value"), ("pred", "value"), ("ours", "le", "succ", "lt", "dur"), ("list", "first", "none"), (False, True))]


def deviations(m):
    return [k for k in RULE if m[k] != RULE[k]]


def has_defaulted(i):
    """Whether row i has a bound that writes no offset (ToDateTime, DateTime(...))."""
    return any(isinstance(b, Defaulted) for iv in lists[i][1] if iv is not None for b in (iv.lo, iv.hi))


def utc_ivs(i):
    """The intervals of row i with the ToDateTime bounds placed at UTC."""
    def utc(b):
        return Defaulted(b.local, b.how, offset=0) if isinstance(b, Defaulted) and b.how == "ToDateTime" else b
    return [Iv(utc(iv.lo), utc(iv.hi), iv.lc, iv.hc) for iv in lists[i][1]]


def read_as_utc(i, m=RULE):
    """The answer of row i when a DateTime that writes no offset is placed at UTC,
    which is how cql-execution reads ToDateTime of a String (D590 of intervalbounds,
    D1672 of durationrange; its answers write those bounds at +00:00 and the
    DateTime(...) ones at -03:00): the same list with the ToDateTime bounds rebuilt
    at offset 0."""
    kind, _, per, unit = lists[i]
    return collapse(kind, utc_ivs(i), per, unit, m=m)


def valid_intervals(i):
    """Whether every interval of row i has its low no later than its high at the
    precision the two share, so that an error about it is the reference's."""
    for iv in lists[i][1]:
        c = min(iv.lo.prec, iv.hi.prec)
        if iv.lo.ordinal(c) > iv.hi.ordinal(c):
            return False
    return True


def written_bounds(i):
    """The bounds row i writes, as the answers write them (offset and type removed)."""
    out = set()
    for iv in lists[i][1]:
        for b in (iv.lo, iv.hi):
            out.add(norm(b.text(), None, "lo", True).lstrip("~"))
    return out


JS_BOUND = re.compile(r"DateTime (\d{4})-(\d\d)-(\d\d)T(\d\d)(?::(\d\d))?(?::(\d\d))?(?:\.(\d+))?([+-]\d\d:\d\d)")
JS_IV = re.compile(r"Interval([\[(])(DateTime [^,]*), (DateTime [^\])]*)([\])])")


def js_instant(text):
    """The range of milliseconds a bound that cql-execution writes with its offset
    may be, in UTC: (earliest, latest); None when it writes none (a day)."""
    m = JS_BOUND.fullmatch(text.strip())
    if not m:
        return None
    y, mo, d, h, mi, sec, ms, off = m.groups()
    fields = [int(y), int(mo), int(d), int(h)] + [int(x) for x in (mi, sec) if x is not None]
    prec = len(fields) - 1 if ms is None else 6
    first = T("DateTime", fields + [0] * (6 - len(fields) + 1), "")
    base = extend(T("DateTime", fields, ""), 6, False).ordinal(6)
    last = extend(T("DateTime", fields, ""), 6, True).ordinal(6)
    sign = -1 if off[0] == "-" else 1
    shift = sign * (int(off[1:3]) * 60 + int(off[4:6])) * 60000
    return base - shift, last - shift


def instants(b):
    """The same range for a bound of the list."""
    return extend(b, 6, False).ordinal(6), extend(b, 6, True).ordinal(6)


def js_answer_lacks(i, refans, utc):
    """Reads the answer of cql-execution by the offsets it writes, and says what
    it does that no reading of the specification does: leaves apart two intervals
    of its answer that overlap, or leaves out a point of an interval of the list.
    None when it does neither or a bound writes no offset."""
    got = []
    for g in JS_IV.finditer(refans):
        lo, hi = js_instant(g.group(2)), js_instant(g.group(3))
        if lo is None or hi is None:
            return None
        got.append((lo, hi))
    if not got:
        return None
    ordered = sorted(got)
    for (l1, h1), (l2, h2) in zip(ordered, ordered[1:]):
        if l2[1] <= h1[0]:
            return "overlap"
    for iv in utc:
        if iv is None:
            continue
        lo, hi = instants(iv.lo), instants(iv.hi)
        if lo[1] > hi[0]:
            continue  # empty at the precision they share
        point = lo[1] if iv.lc else lo[1] + 1
        if not any(l[0] <= point <= h[1] for l, h in got):
            return "lost"
    return None


# ---------------------------------------------------------------------------
# The rows with a bound that writes no offset, read by instants: the references
# write each bound with its offset and instant in their raw answers
# (testdata/snapshots/collapses.{java,js}.json), so the text is not needed.

import datetime  # noqa: E402
import json  # noqa: E402

REPO = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
RAW = {}
PRECISION_MS = {"hour": 3600000, "minute": 60000, "second": 1000, "millisecond": 1}
EPOCH = extend(T("DateTime", [1970, 1, 1, 0, 0, 0, 0], "Z"), 6, False).ordinal(6)


def raw_answer(name, ref):
    if ref not in RAW:
        path = os.path.join(REPO, "testdata", "snapshots", "collapses." + ref + ".json")
        RAW[ref] = json.load(open(path, encoding="utf-8"))["results"]
    return RAW[ref].get(name)


def ref_range(b):
    """The milliseconds, since the epoch, a bound a reference wrote may be."""
    at = datetime.datetime.fromisoformat(b["instant"].replace("Z", "+00:00"))
    first = int(at.timestamp() * 1000) if False else int((at - datetime.datetime(1970, 1, 1, tzinfo=datetime.timezone.utc)).total_seconds()) * 1000
    return first, first + PRECISION_MS[b["precision"]] - 1


def list_range(b):
    lo, hi = instants(b)
    return lo - EPOCH, hi - EPOCH


def span(rng_low, rng_high, lc, hc):
    """The first and last millisecond an interval holds, taking each bound at the
    range of values it may be (a closed low at its first, an open one after its
    last; a closed high at its last, an open one before its first)."""
    return (rng_low[0] if lc else rng_low[1] + 1), (rng_high[1] if hc else rng_high[0] - 1)


def narrow(rng_low, rng_high, lc, hc):
    """The milliseconds an interval certainly holds, whatever its bounds are within
    the range they may be."""
    return (rng_low[1] if lc else rng_low[1] + 1), (rng_high[0] if hc else rng_high[0] - 1)


def union(spans):
    out = []
    for lo, hi in sorted(x for x in spans if x[0] <= x[1]):
        if out and lo <= out[-1][1] + 1:
            out[-1][1] = max(out[-1][1], hi)
        else:
            out.append([lo, hi])
    return [tuple(x) for x in out]


def inside(small, big):
    return all(any(b[0] <= a[0] and a[1] <= b[1] for b in big) for a in small)


def read_reference(name, ref):
    """The intervals of a reference's answer as spans, or None when it is not a
    list of intervals."""
    ans = raw_answer(name, ref)
    if not ans or ans.get("type") != "List":
        return None
    out = []
    for e in ans["elements"]:
        if e.get("type") != "Interval" or e["low"] is None or e["high"] is None or "instant" not in e["low"] \
                or "instant" not in e["high"]:
            return None
        out.append(span(ref_range(e["low"]), ref_range(e["high"]), e["lowClosed"], e["highClosed"]))
    return out


def by_instants(i, name, ref, who):
    """The verdict of a row with a bound that writes no offset, from the instants:
    what the reference's answer covers against what the list holds and against what
    this oracle's answer covers."""
    kind, ivs, per, unit = lists[i]
    got = read_reference(name, ref)
    if got is None:
        return None
    written = {list_range(b) for iv in ivs for b in (iv.lo, iv.hi)}
    if ref == "js":  # its ToDateTime of a String is at UTC
        written |= {list_range(b) for iv in utc_ivs(i) for b in (iv.lo, iv.hi)}
    # A bound next to one of the list at its own precision is an open bound written
    # as the closed one beside it, not a bound no interval has.
    written |= {(lo + k * (hi - lo + 1), hi + k * (hi - lo + 1)) for lo, hi in list(written) for k in (-1, 1)}
    for e in raw_answer(name, ref)["elements"]:
        lo, hi = ref_range(e["low"]), ref_range(e["high"])
        if lo[0] > hi[1]:
            note = ("; it places the ToDateTime of a String that writes no offset at UTC, not at the evaluation's "
                    "offset, the defect of D590 of intervalbounds and D1672 of durationrange" if ref == "js" else "")
            return ("reference defect", f"reference defect: {who} writes an interval whose low, {e['low']['instant']}, "
                    f"is after its high, {e['high']['instant']}, which is not an interval of the list{note}; "
                    f"{SPEC}: {COVERS}")
    for e in raw_answer(name, ref)["elements"]:
        for b in (e["low"], e["high"]):
            if ref_range(b) not in written:
                return ("reference defect", f"reference defect: {who} writes a bound of the union, {b['instant']}, that "
                        f"no interval of the list has, so the union covers values no interval holds, where {SPEC}: "
                        f"{COVERS}")
    # What the list certainly holds: a low as late, a high as early, as the bound may be.
    held = union(narrow(list_range(iv.lo), list_range(iv.hi), iv.lc, iv.hc) for iv in ivs)
    collapse(kind, ivs, per, unit)
    ours = [span(list_range(iv.lo), list_range(iv.hi), iv.lc, iv.hc) for iv in collapse.last]
    answer = union(got)
    # Two intervals of the answer that overlap are one (CQL 1.5.3, Collapse).
    ordered = sorted(x for x in got if x[0] <= x[1])
    for a, b in zip(ordered, ordered[1:]):
        if b[0] <= a[1]:
            return ("reference defect", f"reference defect: {who} leaves apart two intervals of its answer that overlap "
                    f"(read by the instants it writes), where {SPEC}: \"adjacent intervals within a sorted list are "
                    "merged if they either overlap or meet\"")
    if not inside(held, answer):
        return ("reference defect", f"reference defect: {who} writes a union that leaves out a point of an interval of "
                f"the list (read by the instants it writes), where {SPEC}: {COVERS}")
    # The ends, by instant (plan 029, code review round 1, finding 2): a bound the
    # list closes at an instant that the answer opens, with no other interval of the
    # answer holding it, leaves out a point of the list; one the answer closes where
    # the list holds the instant in no interval includes a point the list excludes.
    # (for cql-execution also the list read with its ToDateTime of a String at UTC,
    # which it does: that defect is classified by its own branch)
    held_ivs = list(ivs) + (list(utc_ivs(i)) if ref == "js" else [])
    list_spans = [span(list_range(iv.lo), list_range(iv.hi), iv.lc, iv.hc) for iv in held_ivs]
    rows_ = raw_answer(name, ref)["elements"]
    for k, e in enumerate(rows_):
        for side, closed_key in (("low", "lowClosed"), ("high", "highClosed")):
            b = e[side]
            rng = ref_range(b)
            if e[closed_key]:
                if not any(s_[0] <= rng[0] <= s_[1] for s_ in list_spans):
                    return ("reference defect", f"reference defect: {who} closes the {side} of an interval of its "
                            f"answer at {b['instant']}, an instant no interval of the list holds, so the union "
                            f"includes a point the list excludes, where {SPEC}: {COVERS}")
            else:
                closed_in_list = any(
                    (list_range(x.lo) == rng and x.lc) if side == "low" else (list_range(x.hi) == rng and x.hc)
                    for x in held_ivs if x.lo is not None and x.hi is not None)
                held_by_answer = any(g[0] <= rng[0] <= g[1] for j, g in enumerate(got) if j != k)
                if closed_in_list and not held_by_answer:
                    return ("reference defect", f"reference defect: {who} opens the {side} of an interval of its "
                            f"answer at {b['instant']}, an instant that an interval of the list closes there and "
                            f"no other interval of its answer holds, so the union leaves out a point of the list, "
                            f"where {SPEC}: {COVERS}")
    mine = union(ours)
    if answer == mine and len(got) == len(ours) and sorted(got) == sorted(ours):
        return ("deliberate", f"deliberate: the same intervals, written otherwise: {who} writes the offset of a DateTime, "
                f"or an open bound, another way, and its instants are this engine's; decided in {PLAN_029}, which "
                "names this row")
    if answer == mine:
        return ("deliberate", f"deliberate: {who} asks whether two intervals are within per another way, and joins them "
                f"otherwise, with the same points covered; this engine merges them when low' <= high' + per, the "
                f"temporal bounds truncated to the precision of per, {PRECISION} (D1 and D2); decided in {PLAN_029}, "
                "which names this row")
    if answer != mine:
        more = len(got) < len(ours)
        return ("deliberate", f"deliberate: {who} asks whether two intervals are within per another way, and merges "
                f"{'more' if more else 'less'} (its answer has {len(got)} intervals, this engine's {len(ours)}; it covers "
                "every point the list certainly holds, overlaps none of its intervals and writes only bounds of the "
                f"list, so what differs is which intervals it joins); this engine merges them when low' <= high' + per, the temporal bounds "
                f"truncated to the precision of per, {PRECISION} (D1 and D2); decided in {PLAN_029}, which names this row")
    return None


def verdict(name, ref, refans, eng):
    i = int(name[1:]) - 1
    expr, oracle = rows[i]
    model = models[i]
    who = "the Java engine" if ref == "java" else "cql-execution"
    integer = None if "@" in expr or "DateTime(" in expr else not re.search(r"\.|'", expr)  # None: temporal bounds
    if not refans.startswith("{") and has_defaulted(i) and not valid_intervals(i):
        return None
    if not refans.startswith("{"):
        return ("reference defect", f"reference defect: {who} answers {refans[:60].strip()} where {SPEC} gives a list: "
                f"{COVERS}")
    want = coverage(refans, integer)
    if has_defaulted(i):
        who_ = "the Java engine" if ref == "java" else "cql-execution"
        found = None
        if ref == "js":
            # cql-execution places the ToDateTime of a String at UTC (D590 of
            # intervalbounds, D1672 of durationrange): where this oracle with those
            # bounds read there gives its answer, that is the cause.
            for m in VARIANTS:
                if "per " in expr and m["infer"] != "list":
                    continue
                if m["infer"] == "none" and m["reach"] == "ours":
                    continue
                got = read_as_utc(i, m)
                if got is not None and coverage(got, integer) == want and any(
                        isinstance(b, Defaulted) and b.how == "ToDateTime" for iv in lists[i][1] for b in (iv.lo, iv.hi)):
                    d = deviations(m)
                    if found is None or len(d) < len(found):
                        found = d
        if found is not None and not found:
            return ("reference defect", "reference defect: CQL 1.5.3 (https://cql.hl7.org/N1A/), ToDateTime: \"If no "
                    "timezone offset is supplied, the timezone offset of the evaluation request timestamp is "
                    "assumed\"; cql-execution places the ToDateTime of a String that writes no offset at UTC, not at "
                    "the evaluation's offset (-03:00), as its answer writes it (+00:00), the defect of D590 of "
                    "intervalbounds and D1672 of durationrange; its answer is this area's oracle with those bounds "
                    "read as UTC")
        if ref == "js" and any(isinstance(b, Defaulted) and b.how == "ToDateTime" for iv in lists[i][1]
                               for b in (iv.lo, iv.hi)):
            # The same, but for which of two highs it cannot order the union keeps:
            # the first (the rule of 027), where this engine takes the one that may
            # reach further (plan 029, code review round 1).
            got = read_as_utc(i, {**RULE, "high": "first"})
            if got is not None and coverage(got, integer) == want:
                return ("reference defect", "reference defect: CQL 1.5.3 (https://cql.hl7.org/N1A/), ToDateTime: \"If no "
                        "timezone offset is supplied, the timezone offset of the evaluation request timestamp is "
                        "assumed\"; cql-execution places the ToDateTime of a String that writes no offset at UTC, not at "
                        "the evaluation's offset (-03:00), the defect of D590 of intervalbounds and D1672 of "
                        "durationrange; its answer is this area's oracle with those bounds read as UTC, except that it "
                        "keeps the first of two highs it cannot order where this engine takes the one that may reach "
                        f"further (decision of 01-12-2026, {PLAN_029})")
        return by_instants(i, name, ref, who_)
    if oracle is None:
        # The oracle declines a per in days on a bound at the month or coarser:
        # how many months a day is, the specification does not say.
        return ("deliberate", f"deliberate: a per in days added to a bound at the month or coarser; {SPEC} and Add "
                f"convert the quantity to the precision of the bound «truncating any resulting decimal portion» "
                f"without saying how many months a day is; {who} merges otherwise, and this engine adds per as its "
                f"Add does; decided in {PLAN} (clarifications), which names this row")
    best = None
    for m in VARIANTS:
        if "@" not in expr and m["infer"] != "list":
            continue
        if "per " in expr and m["infer"] != "list":
            continue
        if m["infer"] == "none" and m["reach"] == "ours":
            continue
        got = model(m)
        if got is not None and coverage(got, integer) == want:
            d = deviations(m)
            if best is None or len(d) < len(best):
                best = d
    if best is None:
        # Beyond the readings: a union that reaches past the extremes of the
        # list, or stops short of them, covers what no interval holds or drops
        # what one does.
        ours = coverage(oracle, integer)

        def key(v):
            if v.startswith("~"):
                return None
            try:
                return Fraction(v.split(" ")[0])
            except (ValueError, ZeroDivisionError):
                return v if re.match(r"^\d{4}", v) else None

        def ends(cov):
            los = [key(lo) for lo, _ in cov]
            his = [key(hi) for _, hi in cov]
            if None in los or None in his or not cov or "null" in his:
                return None
            try:
                return min(los), max(his)
            except TypeError:
                return None

        # A closed null high is the greatest value of the type (CQL 1.5.3, 5.3
        # Interval Values): Java writes it as that value.
        if re.search(r"(2147483647|9223372036854775807)\]", refans) and \
                re.sub(r"(Integer |Long )?(2147483647|9223372036854775807)\]", "null]", refans) == \
                eng.replace("Integer ", "").replace("Long ", ""):
            return ("deliberate", f"deliberate: the same intervals, written otherwise: {who} writes a closed null "
                    "high as the greatest Integer, which it means (CQL 1.5.3, Interval Values); decided in "
                    f"{PLAN}, which names this row")
        # A bound the reference writes that no interval of the list has: the
        # union reaches past what the intervals hold.
        def raw(s):
            s = TYPE.sub("", s.strip()).lstrip("@")
            s = re.sub(r"(Z|[+-]\d\d:\d\d)$", "", s)
            return re.sub(r"T$", "", s)
        written = {raw(x) for x in re.findall(r"[\[(,]\s*(@?[^,\[\]()]+?)\s*(?=[,\])])", expr)}
        if has_defaulted(i):
            written = written_bounds(i)
        made = [raw(x) for g in IV.finditer(refans[1:-1]) for x in g.groups()[1:3]]
        if any(x != "null" and x not in written for x in made):
            return ("reference defect", f"reference defect: {who} writes a bound of the union that no interval of "
                    f"the list has, so the union covers values no interval holds, where {SPEC}: {COVERS}")
        if ours is not None and want is not None and len(ours) == len(want) and integer is None:
            # Bounds that differ only where their order is undecided (one is a
            # prefix of the other), or the same intervals in another order.
            def succ_text(x, side):
                """An open Date or DateTime bound as the closed one next to it: the
                successor of a low, the predecessor of a high."""
                m = re.match(r"^~(\d{4})(?:-(\d\d))?(?:-(\d\d))?(?:T(\d\d))?(?::(\d\d))?(?::(\d\d))?(?:\.(\d+))?$", x)
                if not m:
                    return x
                f = [int(g) for g in m.groups() if g is not None]
                v = T("DateTime" if len(f) > 3 else "Date", f, "")
                n = step_in(v, 1 if side == "lo" else -1)
                if n is None:
                    return x
                return norm(n.text(), None, side, True)

            def undecided(x, y, side):
                if x == y or succ_text(x, side) == y or succ_text(y, side) == x:
                    return True
                cx, cy = succ_text(x, side), succ_text(y, side)
                if (cx, cy) != (x, y) and not cx.startswith("~") and not cy.startswith("~") and \
                        cx != cy and (cx.startswith(cy) or cy.startswith(cx)):
                    return True  # the closed forms are a bound and one inside it
                x, y = x.lstrip("~"), y.lstrip("~")
                return x != y and (x.startswith(y) or y.startswith(x))
            def closes(x, y):  # the same value, open in one answer and closed in the other
                return x != y and x.lstrip("~") == y.lstrip("~")

            def by_value(cov):
                return sorted(cov, key=lambda iv: (iv[0].lstrip("~"), iv[1].lstrip("~")))
            pairs = list(zip(by_value(ours), by_value(want)))
            # Whose openness is right: the engine's bound, with its openness, is a
            # bound of some interval of the list (review 027, round 2, finding 2).
            held = set()
            for g in re.finditer(r"Interval([\[(])@?([^,\[\]()]*?), @?([^,\[\]()]*?)([\])])", expr):
                lc, lo, hi, hc = g.groups()
                held.add(("lo", norm(lo, None, "lo", lc == "[")))
                held.add(("hi", norm(hi, None, "hi", hc == "]")))
            ours_held = all(("lo", a[0]) in held for a, b in pairs if closes(a[0], b[0])) and \
                all(("hi", a[1]) in held for a, b in pairs if closes(a[1], b[1]))
            if ours_held and all((undecided(a[0], b[0], "lo") or closes(a[0], b[0])) and
                                 (undecided(a[1], b[1], "hi") or closes(a[1], b[1])) for a, b in pairs) and \
                    any(closes(a[0], b[0]) or closes(a[1], b[1]) for a, b in pairs):
                return ("reference defect", f"reference defect: {who} writes a bound of the union closed where no "
                        f"interval of the list holds it, or open where one does, where {SPEC}: {COVERS}")
            if all(undecided(a[0], b[0], "lo") and undecided(a[1], b[1], "hi") for a, b in pairs):
                return ("deliberate", f"deliberate: the same intervals, in another order or with a bound whose order "
                        f"with the one this engine writes is undecided; this engine orders the lows by the first "
                        f"instant they may be, and keeps the bound of the interval that comes first, which {SPEC} "
                        f"does not settle; decided in {PLAN} (clarifications), which names this row")
        if want is not None and integer is not None:
            # Two intervals of the reference answer that overlap are one.
            def num(v):
                return Fraction(v.lstrip("~").split(" ")[0]) if v not in ("null",) else None
            spans = [(num(lo), num(hi)) for lo, hi in want]
            spans = sorted(spans) if all(lo is not None for lo, _ in spans) else []
            for (_, h1), (l2, _) in zip(spans, spans[1:]):
                if h1 is None or (l2 is not None and l2 <= h1):
                    return ("reference defect", f"reference defect: {who} leaves apart two intervals that overlap, "
                            f"where {SPEC}: {COVERS}")
        if ours is not None and want is not None and len(ours) != len(want):
            return ("deliberate", f"deliberate: {who} asks whether two intervals are within per another way, and "
                    f"merges {'more' if len(want) < len(ours) else 'less'}; this engine merges them when "
                    f"low' <= high' + per, the temporal bounds truncated to the precision of per, {PRECISION} "
                    f"(D1 and D2); decided in {PLAN}, which names this row")
        if ours is not None and want is not None and [(lo.lstrip("~"), hi.lstrip("~")) for lo, hi in ours] == \
                [(lo.lstrip("~"), hi.lstrip("~")) for lo, hi in want]:
            return ("reference defect", f"reference defect: {who} writes a bound of the union open where an interval "
                    f"of the list holds it, or closed where none does, where {SPEC}: {COVERS}")
        a, b = ends(ours or []), ends(want or [])
        if a is None or b is None or a == b or {type(x) for x in a + b} != {type(a[0])}:
            return None
        if b[1] > a[1] or b[0] < a[0]:
            return ("reference defect", f"reference defect: {who} writes a union that reaches past every interval of "
                    f"the list, so it covers values no interval holds, where {SPEC}: {COVERS}")
        return ("reference defect", f"reference defect: {who} writes a union that stops short of what the intervals "
                f"of the list hold, where {SPEC}: {COVERS}")
    parts, deliberate = [], []
    if not best:
        deliberate.append(f"the same intervals, written otherwise: {who} writes an open bound as the closed one next "
                          "to it, or a DateTime's offset another way")
    if "close_high" in best:
        parts.append(f"{who} closes the high bound of a merged interval that was open, so the union covers a value "
                     f"no interval of the list holds, where {SPEC}: {COVERS}")
    if "open_low" in best or "open_high" in best:
        deliberate.append(f"{who} reads an open bound by its value when it asks whether two intervals reach; this "
                          "engine reads it as its start or end, the successor or predecessor (rule 2)")
    if "infer" in best:
        deliberate.append(f"{who} does not infer per from every boundary of the list, where {SPEC}: {INFERRED} (rule 1)")
    if "reach" in best:
        deliberate.append(f"{who} asks whether two intervals are within per another way; this engine merges them when "
                          f"low' <= high' + per, the temporal bounds truncated to the precision of per, {PRECISION} "
                          "(D1 and D2)")
    if parts:
        return ("reference defect", "reference defect: " + "; ".join(parts + deliberate))
    return ("deliberate", "deliberate: " + "; ".join(deliberate) + f"; decided in {PLAN}, which names this row")


# Rows decided by hand, with their evidence, where the classifier cannot read the
# answer (a Time bound it does not parse).
HAND = {
    # collapse { [@T13:58:16.978, @T14:58:16.978], [@T14, @T14] } per hour: the two
    # highs, 14:58:16.978 and 14 (hour), cannot be ordered as written. Java answers
    # [13:58:16.978, 14:58:16.978], the bound of the first interval (its own bound,
    # and a bound the list has), keeping the first of the two; this engine takes the
    # one that may reach further, 14, whose last instant is 14:59:59.999.
    ("D459", "java"): ("deliberate", "deliberate: of two highs that cannot be ordered as written, 14:58:16.978 and 14 "
                       "(hour), the Java engine keeps the first, a bound of the list, and this engine takes the one "
                       "that may reach further, whose last instant is the later; decided on 01-12-2026 "
                       f"({PLAN_029}, code review round 1), which names this row"),
}


def verdicts(path):
    out, counts, unexplained = [], {}, []
    for line in open(path, encoding="utf-8").read().split("\n"):
        f = line.split("\t")
        if not line or line.startswith("#") or len(f) < 7:
            out.append(line)
            continue
        name, ref, refans, eng = f[0], f[1], f[5], f[6]
        v = HAND.get((name, ref)) or verdict(name, ref, refans, eng)
        if v is None:
            unexplained.append(name + " " + ref)
            out.append(line)
            continue
        cls, ev = v
        if int(name[1:]) >= 715:  # the rows of plan 029 are decided there
            ev = ev.replace(PLAN, PLAN_029)
        counts[(ref, cls)] = counts.get((ref, cls), 0) + 1
        out.append("\t".join([name, ref, cls, eng, ev, refans, eng]))
    open(path, "w", encoding="utf-8").write("\n".join(out))
    for k in sorted(counts):
        print(k, counts[k], file=sys.stderr)
    print("unexplained:", len(unexplained), " ".join(unexplained), file=sys.stderr)


if "--verdicts" in sys.argv:
    verdicts(sys.argv[sys.argv.index("--verdicts") + 1])
    sys.exit(0)

if "--oracle" in sys.argv:
    for i, (_, ans) in enumerate(rows, 1):
        if ans is not None:
            print(f"D{i}\t{ans}")
else:
    print("library Differential version '1.0'\n")
    for i, (expr, _) in enumerate(rows, 1):
        print(f"define D{i}: {expr}")
