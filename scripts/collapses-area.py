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
#   the greatest high (a null high is the greatest), a closed bound winning a
#   tie of values.
import os
import random
import sys
from fractions import Fraction

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from cqlcalendar import DT_UNITS, EPS, TIME_UNITS, T, dec_text, dim, unit_index  # noqa: E402

PLAN = "docs/plans/027-collapse-per-precision.md"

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
        a, b = value_key(cur.hi), value_key(iv.hi)
        if temporal and (cur.hi.prec != iv.hi.prec):
            # Different precisions: greater only when the whole range is.
            ra, rb = temporal_range(cur.hi, 6 if kind != "Time" else 3), temporal_range(iv.hi, 6 if kind != "Time" else 3)
            ra = (ra[0], extend(cur.hi, 6 if kind != "Time" else 3, True).ordinal(6 if kind != "Time" else 3))
            rb = (rb[0], extend(iv.hi, 6 if kind != "Time" else 3, True).ordinal(6 if kind != "Time" else 3))
            if rb[0] > ra[1]:
                cur.hi, cur.hc = iv.hi, iv.hc
            # Otherwise the first stays: greater, or undecided (clarification of
            # 17-11-2026).
            continue
        if b > a or (b == a and iv.hc and not cur.hc):
            cur.hi, cur.hc = iv.hi, iv.hc
    out.append(cur)
    if m["close_high"]:
        for iv in out:
            if getattr(iv, "merged", False) and iv.hi is not None:
                iv.hc = True
    return "List[" + ", ".join(iv_text(kind, iv, unit) for iv in out) + "]"


# ---------------------------------------------------------------------------
# The rows

rows = []
models = []  # per row, its answer under a reading of the references (--verdicts)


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


def verdict(name, ref, refans, eng):
    i = int(name[1:]) - 1
    expr, oracle = rows[i]
    model = models[i]
    who = "the Java engine" if ref == "java" else "cql-execution"
    integer = None if "@" in expr else not re.search(r"\.|'", expr)  # None: temporal bounds
    if not refans.startswith("{"):
        return ("reference defect", f"reference defect: {who} answers {refans[:60].strip()} where {SPEC} gives a list: "
                f"{COVERS}")
    want = coverage(refans, integer)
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


def verdicts(path):
    out, counts, unexplained = [], {}, []
    for line in open(path, encoding="utf-8").read().split("\n"):
        f = line.split("\t")
        if not line or line.startswith("#") or len(f) < 7:
            out.append(line)
            continue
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
