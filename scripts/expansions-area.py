#!/usr/bin/env python3
# Writes testdata/snapshots/expansions.cql, the area of plan 026
# (docs/plans/026-expand-truncates-to-per.md), to standard output; with --oracle
# the answers its independent oracle gives, to standard output as well.
# Usage: python3 scripts/expansions-area.py > testdata/snapshots/expansions.cql
#        python3 scripts/expansions-area.py --oracle > testdata/expansions/oracle.tsv
#
# The oracle is pure Python and shares nothing with the engine. It follows CQL
# 1.5.3, Expand (https://cql.hl7.org/N1A/09-b-cqlreference.html#expand), as the
# plan reads it, with the user's decisions D1 and D2 of 16-11-2026:
# - per omitted is one unit of the coarsest precision of the boundaries of the
#   whole list; a week is seven days;
# - each bound is first its start or end (the successor or predecessor of an
#   open one, at its own precision), then truncated to the precision of per:
#   a temporal in its own digits, keeping its offset; a number toward zero (D1);
# - the list drops its nulls, is ordered, and the truncated intervals that
#   overlap or meet at the precision of per are merged, as both references do;
# - a temporal bound less precise than per contributes nothing;
# - the pieces of size per are counted from the truncated start of the first
#   interval (D2), and an interval contributes the whole pieces inside its
#   truncated bounds;
# - the point overload is the starts of the pieces.
# A temporal is an ordinal at a precision (Julian day numbers for days), so the
# calendar is never walked by adding; a number is an integer at per's scale.
import random
import sys
from fractions import Fraction

PLAN = "docs/plans/026-expand-truncates-to-per.md"

sys.path.insert(0, __import__("os").path.dirname(__import__("os").path.abspath(__file__)))
from cqlcalendar import (  # noqa: E402  the calendar the areas' oracles share
    DT_UNITS, EPS, SCALE, TIME_UNITS, T, dec_text, dim, from_jdn, jdn, trunc_to, unit_index)


# ---------------------------------------------------------------------------
# One expansion


class Iv:
    def __init__(self, lo, hi, lc=True, hc=True):
        self.lo, self.hi, self.lc, self.hc = lo, hi, lc, hc


def temporal_bounds(iv, p):
    """The truncated start and end of iv at precision p, as ordinals, or None if
    a bound is less precise than p."""
    lo, hi = iv.lo, iv.hi
    if lo.prec < p or hi.prec < p:
        return None
    s = lo.ordinal(lo.prec) + (0 if iv.lc else 1)
    e = hi.ordinal(hi.prec) - (0 if iv.hc else 1)
    s_val, e_val = lo.at(lo.prec, s), hi.at(hi.prec, e)
    assert s_val is not None and e_val is not None
    return s_val.ordinal(p), e_val.ordinal(p), s_val, e_val


RULE = {"low": "trunc", "high": "trunc", "anchor": "first", "end8": False}


def ceil_ordinal(v, p):
    """The ordinal at p of the first unit of p that starts at v or after it."""
    o = v.ordinal(p)
    t = v.at(p, o)
    floor = list(t.f) + [(1 if (v.kind != "Time" and i in (1, 2)) else 0) for i in range(p + 1, v.prec + 1)]
    return o if tuple(floor) == v.f else o + 1


def merge(spans, reach):
    """The truncated spans in order, those that overlap or meet at the precision
    of per merged (reach 1); cql-execution merges those within a whole per
    (reach = step)."""
    out = []
    for lo, hi in sorted(spans):
        if lo > hi:
            continue
        if out and lo <= out[-1][1] + reach:
            out[-1][1] = max(out[-1][1], hi)
        else:
            out.append([lo, hi])
    return out


def first_k(anchor, lo, step, how):
    if how == "grid":
        return (lo - anchor) // step  # the piece of the grid the low is in
    return -((anchor - lo) // step)  # the first piece that starts at the low or after


def expand_temporal(ivs, unit, amount, points, m=RULE):
    """The answer text of expand over a list of temporal intervals. m is the
    reading: RULE, the plan's; the others are the references' (--verdicts)."""
    kind = ivs[0].lo.kind
    week = unit == "week"
    p = unit_index(kind, "day" if week else unit)
    step = amount * (7 if week else 1)
    spans = []
    proto = None
    for iv in ivs:
        if iv.lo.prec < p or iv.hi.prec < p:
            continue  # contributes nothing
        # The start and the end at each bound's own precision, then truncated.
        s = iv.lo.at(iv.lo.prec, iv.lo.ordinal(iv.lo.prec) + (0 if iv.lc else 1))
        e = iv.hi.at(iv.hi.prec, iv.hi.ordinal(iv.hi.prec) - (0 if iv.hc else 1))
        proto = proto or s
        spans.append((ceil_ordinal(s, p) if m["low"] == "ceil" else s.ordinal(p), e.ordinal(p)))
    out = []
    cut = merge(spans, step if m["anchor"] == "collapse" else 1)
    if cut:
        anchor = cut[0][0]
        for lo, hi in cut:
            if m["anchor"] in ("each", "collapse"):
                anchor = lo
            k = first_k(anchor, lo, step, m["anchor"])
            while True:
                start = anchor + k * step
                end = start + step - 1
                if end > hi:
                    break
                a, b = proto.at(p, start), proto.at(p, end)
                assert a is not None and b is not None
                out.append(a.text() if points else f"Interval[{a.text()}, {b.text()}]")
                k += 1
    return "List[" + ", ".join(out) + "]"


def floor_to(fr, scale):
    n = fr * 10 ** scale
    return n.numerator // n.denominator


def expand_numbers(kind, ivs, per, points, unit="", m=RULE):
    """kind is Integer, Decimal or Quantity; bounds are Fractions; per a Fraction
    that is a whole number of units of its own scale."""
    q = 0
    while (per * 10 ** q).denominator != 1:
        q += 1
    step = int(per * 10 ** q)
    spans = []
    for iv in ivs:
        if kind == "Integer":
            s = iv.lo + (0 if iv.lc else 1)
            e = iv.hi - (0 if iv.hc else 1)
            # An Integer gains precision: its high is the last value of its unit.
            lo, hi = int(s) * 10 ** q, int(e) * 10 ** q + 10 ** q - 1
        else:
            s = iv.lo + (0 if iv.lc else EPS)
            e = iv.hi - (0 if iv.hc else EPS)
            lo = -floor_to(-s, q) if m["low"] == "ceil" else trunc_to(s, q)
            hi = floor_to(e, q) if m["high"] == "floor" else trunc_to(e, q)
        spans.append((lo, hi))
    merged = merge(spans, step if m["anchor"] == "collapse" else 1)
    out = []
    typ = "Integer" if kind == "Integer" and q == 0 else ("Quantity" if kind == "Quantity" else "Decimal")
    def word(n):
        v = dec_text(Fraction(n, 10 ** q), q)
        if typ == "Quantity":
            return f"Quantity {v} '{unit}'"
        return f"{typ} {v}"
    if merged:
        anchor = merged[0][0]
        for lo, hi in merged:
            if m["anchor"] in ("each", "collapse"):
                anchor = lo
            k = first_k(anchor, lo, step, m["anchor"])
            while True:
                start = anchor + k * step
                end = start + step - 1
                # cql-execution's piece ends 10^-8 before the next, and is whole
                # when that is not past the high bound.
                if (start + step if m["end8"] and typ != "Integer" else end) > hi:
                    break
                if m["end8"] and typ != "Integer":
                    # A piece that ends 10^-8 before the next starts.
                    last = dec_text(Fraction(start + step, 10 ** q) - EPS, 8)
                    out.append(word(start) if points else f"Interval[{word(start)}, {last}]")
                else:
                    out.append(word(start) if points else f"Interval[{word(start)}, {word(end)}]")
                k += 1
    return "List[" + ", ".join(out) + "]"


# ---------------------------------------------------------------------------
# The rows


def iv_cql(iv, num=None):
    lo = iv.lo.cql() if num is None else num(iv.lo)
    hi = iv.hi.cql() if num is None else num(iv.hi)
    return f"Interval{'[' if iv.lc else '('}{lo}, {hi}{']' if iv.hc else ')'}"


def per_cql(unit, amount):
    if unit is None:
        return ""
    if unit == "week":
        return " per week" if amount == 1 else f" per {amount} weeks"
    return f" per {unit}" if amount == 1 else f" per {amount} {unit}s"


rows = []  # (expression, oracle text or None)


def add(expr, ans, model=None):
    # A long expansion says nothing a short one does not, and costs the three
    # engines and the files: the area keeps answers of a few dozen pieces.
    if ans is not None and len(ans) > 4000:
        return
    rows.append((expr, ans))
    models.append(model)


models = []  # per row, the answer under a reading: model(m, points) -> text


def coarsest(ivs):
    return min(min(iv.lo.prec, iv.hi.prec) for iv in ivs)


def temporal_row(ivs, unit, amount, points=False):
    kind = ivs[0].lo.kind
    if points:
        expr = f"expand {iv_cql(ivs[0])}{per_cql(unit, amount)}"
    else:
        expr = "expand { " + ", ".join(iv_cql(iv) for iv in ivs) + " }" + per_cql(unit, amount)
    u = unit if unit is not None else (TIME_UNITS if kind == "Time" else DT_UNITS)[coarsest(ivs)]
    step = amount if unit is not None else 1
    if kind == "Time":
        # The Java engine 5.4.0 walks a Time past the end of the day, where it
        # wraps to the morning and never passes the high bound, and runs out of
        # memory (D535 and D678 of an earlier draft of this area). A row whose walk
        # would cross midnight leaves the area; engine_expand_per_test.go holds
        # those cases (TestTheCalendarIsWalkedFromTheStart).
        p = unit_index(kind, u)
        day = (24, 24 * 60, 24 * 3600, 24 * 3600 * 1000)[p]
        highs = [iv.hi.ordinal(p) for iv in ivs if iv.hi.prec >= p]
        if highs and max(highs) + 2 * step >= day:
            return
    add(expr, expand_temporal(ivs, u, step, points),
        lambda m, pts=points: expand_temporal(ivs, u, step, pts, m))


def number_row(kind, ivs, per, per_text, points=False, unit=""):
    def num(v):
        if kind == "Integer":
            return str(v)
        scale = 1  # a Decimal literal needs its point, or it is an Integer
        while (v * 10 ** scale).denominator != 1:
            scale += 1
        return dec_text(v, scale) + (f" '{unit}'" if unit else "")
    if points:
        expr = f"expand {iv_cql(ivs[0], num)}{per_text}"
    else:
        expr = "expand { " + ", ".join(iv_cql(iv, num) for iv in ivs) + " }" + per_text
    add(expr, expand_numbers(kind, ivs, per, points, unit),
        lambda m, pts=points: expand_numbers(kind, ivs, per, pts, unit, m))


rnd = random.Random(26)


def rand_dt(kind, prec, off, base_year=2020):
    if kind == "Time":
        f = [rnd.randint(0, 22), rnd.randint(0, 59), rnd.randint(0, 59), rnd.randint(0, 999)]
        return T("Time", f[: prec + 1])
    y = base_year
    m = rnd.randint(1, 12)
    d = rnd.randint(1, dim(y, m))
    f = [y, m, d, rnd.randint(0, 23), rnd.randint(0, 59), rnd.randint(0, 59), rnd.randint(0, 999)]
    return T(kind, f[: prec + 1], off if kind == "DateTime" and prec >= 3 else "")


def later(v, p, units):
    """v moved later by `units` of precision p (p <= its precision), keeping its
    finer fields where the calendar allows."""
    o = v.ordinal(p) + units
    w = v.at(p, o)
    if w is None:
        return None
    fields = list(w.f) + list(v.f[p + 1:])
    if v.kind != "Time" and len(fields) > 2:
        fields[2] = min(fields[2], dim(fields[0], fields[1]))
    return T(v.kind, fields, v.off)


def le(a, b):
    return a.f <= b.f  # one kind, precision and offset: the fields order them


def build():
    # 1. The examples of the specification.
    add("expand { Interval[@2018-01-01, @2018-01-04] } per day",
        expand_temporal([Iv(T("Date", [2018, 1, 1]), T("Date", [2018, 1, 4]))], "day", 1, False))
    add("expand { Interval[@2018-01-01, @2018-01-04] } per 2 days",
        expand_temporal([Iv(T("Date", [2018, 1, 1]), T("Date", [2018, 1, 4]))], "day", 2, False))
    add("expand { Interval[@T10:00, @T12:30] } per hour",
        expand_temporal([Iv(T("Time", [10, 0]), T("Time", [12, 30]))], "hour", 1, False))
    add("expand { Interval[@T10, @T10] } per minute",
        expand_temporal([Iv(T("Time", [10]), T("Time", [10]))], "minute", 1, False))
    number_row("Decimal", [Iv(Fraction(10), Fraction(25, 2))], Fraction(1), " per 1")
    number_row("Integer", [Iv(10, 10)], Fraction(1, 10), " per 0.1")
    number_row("Integer", [Iv(1, 10)], Fraction(1), "", points=True)
    number_row("Integer", [Iv(1, 10)], Fraction(2), " per 2", points=True)

    # 2. A grid of single temporal intervals: every kind, offsets, the precision
    #    of the bounds against per, closures, both overloads.
    kinds = [("Date", ""), ("DateTime", "Z"), ("DateTime", "+05:30"), ("DateTime", ""), ("Time", "")]
    for kind, off in kinds:
        units = TIME_UNITS if kind == "Time" else DT_UNITS
        top = 3 if kind == "Time" else (2 if kind == "Date" else 6)
        for bprec in range(0 if kind != "Date" else 0, top + 1):
            if kind == "DateTime" and bprec < 2 and off:
                continue  # a DateTime coarser than the day writes no offset here
            for pidx in range(0, bprec + 1):
                unit = units[pidx]
                for amount in (1, 2, 3):
                    for _ in range(2):
                        lo = rand_dt(kind, bprec, off)
                        span = rnd.choice([0, 1, 2, 3, 5, 7])
                        hi = later(lo, pidx, span * amount + rnd.randint(0, amount))
                        if hi is None or (kind == "Time" and hi.f < lo.f):
                            continue
                        if kind != "Time" and hi.f[0] > 9999:
                            continue
                        lc, hc = rnd.choice([(True, True), (True, True), (False, True), (True, False), (False, False)])
                        if hi.f == lo.f and not (lc and hc):
                            continue
                        iv = Iv(lo, hi, lc, hc)
                        # The successor or predecessor of an open bound must exist,
                        # and the open interval must not be empty.
                        if not lc and lo.at(lo.prec, lo.ordinal(lo.prec) + 1) is None:
                            continue
                        if not hc and hi.at(hi.prec, hi.ordinal(hi.prec) - 1) is None:
                            continue
                        if (not lc or not hc) and hi.ordinal(hi.prec) - lo.ordinal(lo.prec) < 2:
                            continue
                        temporal_row([iv], unit, amount, points=rnd.random() < 0.3)
            # per finer than the bounds: nothing.
            if bprec < top:
                lo = rand_dt(kind, bprec, off)
                hi = later(lo, bprec, 2)
                if hi is not None:
                    temporal_row([Iv(lo, hi)], units[bprec + 1], 1)
    # weeks
    for _ in range(12):
        lo = rand_dt("Date", 2, "")
        hi = later(lo, 2, rnd.randint(0, 30))
        if hi is not None:
            temporal_row([Iv(lo, hi)], "week", rnd.choice([1, 1, 2]))
    # per omitted: one unit of the coarsest precision of the list.
    for kind, off in kinds:
        top = 3 if kind == "Time" else (2 if kind == "Date" else 5)
        for bprec in range(0, top + 1):
            if kind == "DateTime" and bprec < 3 and off:
                continue
            lo = rand_dt(kind, bprec, off)
            hi = later(lo, bprec, rnd.randint(0, 4))
            if hi is not None:
                temporal_row([Iv(lo, hi)], None, 1)

    # 3. Lists: several intervals of one kind and precision, shuffled, overlapping,
    #    meeting or apart, with per of one or several units, or omitted.
    for kind, off in kinds:
        top = 3 if kind == "Time" else (2 if kind == "Date" else 5)
        for bprec in range(1 if kind != "Time" else 0, top + 1):
            if kind == "DateTime" and bprec < 3 and off:
                continue
            units = TIME_UNITS if kind == "Time" else DT_UNITS
            for pidx in sorted({bprec, max(0, bprec - 1)}):
                for amount in (1, 2, 3, None):
                    base = rand_dt(kind, bprec, off)
                    ivs = []
                    cur = base
                    for _ in range(rnd.randint(2, 3)):
                        lo = later(cur, pidx, rnd.randint(-1, 3))
                        if lo is None:
                            break
                        hi = later(lo, pidx, rnd.randint(0, 4))
                        if hi is None:
                            break
                        ivs.append(Iv(lo, hi))
                        cur = hi
                    if len(ivs) < 2 or any(not le(iv.lo, iv.hi) for iv in ivs):
                        continue
                    rnd.shuffle(ivs)
                    if amount is None:
                        temporal_row(ivs, None, 1)
                    else:
                        temporal_row(ivs, units[pidx], amount)

    # 4. Numbers: Integer, Decimal and Quantity of one unit, both signs, closures,
    #    per of one or several units of its scale.
    for _ in range(70):
        kind = rnd.choice(["Decimal", "Decimal", "Quantity", "Integer"])
        if kind == "Integer":
            lo = rnd.randint(-6, 6)
            hi = lo + rnd.randint(0, 8)
            per, ptext = rnd.choice([(Fraction(1), " per 1"), (Fraction(2), " per 2"), (Fraction(3), " per 3"),
                                     (Fraction(1, 10), " per 0.1")])
            lc, hc = rnd.choice([(True, True), (False, True), (True, False), (False, False)])
            if (not lc or not hc) and hi - lo < 2:
                lc = hc = True
            number_row("Integer", [Iv(lo, hi, lc, hc)], per, ptext, points=rnd.random() < 0.3)
            continue
        scale = rnd.choice([1, 2])
        lo = Fraction(rnd.randint(-600, 600), 10 ** scale)
        hi = lo + Fraction(rnd.randint(0, 600), 10 ** scale)
        options = [(Fraction(1), "1"), (Fraction(2), "2"), (Fraction(3), "3"), (Fraction(1, 10), "0.1")]
        if scale == 2:
            options.append((Fraction(1, 100), "0.01"))
        per, p = rnd.choice(options)
        if per < 1 and hi - lo > 3:
            hi = lo + Fraction(rnd.randint(0, 30), 10 ** scale)
        lc, hc = rnd.choice([(True, True), (False, True), (True, False), (False, False)])
        if lo == hi:
            lc = hc = True
        unit = "mg" if kind == "Quantity" else ""
        ptext = f" per {p}" + (f" '{unit}'" if unit else "")
        number_row(kind, [Iv(lo, hi, lc, hc)], per, ptext, points=rnd.random() < 0.3, unit=unit)
    # lists of numbers (D2 and merging)
    for _ in range(25):
        kind = rnd.choice(["Integer", "Decimal"])
        ivs = []
        cur = rnd.randint(-5, 5)
        for _ in range(rnd.randint(2, 3)):
            lo = cur + rnd.randint(-1, 3)
            hi = lo + rnd.randint(0, 5)
            if kind == "Decimal":
                ivs.append(Iv(Fraction(lo * 10 + rnd.randint(0, 9), 10), Fraction(hi * 10 + rnd.randint(0, 9), 10)))
            else:
                ivs.append(Iv(lo, hi))
            cur = hi
        if any(iv.lo > iv.hi for iv in ivs):
            continue
        rnd.shuffle(ivs)
        per, ptext = rnd.choice([(Fraction(1), " per 1"), (Fraction(2), " per 2"), (Fraction(3), " per 3")])
        number_row(kind, ivs, per, ptext)

    # 5. The edges of the calendar and the clock, written by hand.
    D = lambda *f: T("Date", f)
    Tm = lambda *f: T("Time", f)
    DT = lambda off, *f: T("DateTime", f, off)
    for ivs, unit, amount, points in [
        ([Iv(D(2020, 1, 31), D(2020, 5, 31))], "month", 1, False),
        ([Iv(D(2020, 1, 30), D(2020, 3, 2))], "month", 1, False),
        ([Iv(D(2020, 1, 31), D(2020, 3, 31))], "day", 1, True),
        ([Iv(D(2019, 2, 27), D(2019, 3, 2))], "day", 1, False),
        ([Iv(D(2020, 2, 27), D(2020, 3, 2))], "day", 1, False),
        ([Iv(D(2000, 2, 28), D(2000, 3, 1))], "day", 1, False),
        ([Iv(D(1900, 2, 28), D(1900, 3, 1))], "day", 1, False),
        ([Iv(D(9999, 12, 31), D(9999, 12, 31))], "day", 1, False),
        ([Iv(D(9999, 12, 31), D(9999, 12, 31))], "day", 1, True),
        ([Iv(D(9999, 12, 30), D(9999, 12, 31))], "day", 2, False),
        ([Iv(D(9999, 11, 15), D(9999, 12, 31))], "month", 1, False),
        ([Iv(D(9998, 6, 1), D(9999, 12, 31))], "year", 1, True),
        ([Iv(D(1, 1, 1), D(1, 1, 3))], "day", 1, False),
        ([Iv(Tm(23), Tm(23))], "hour", 1, False),
        ([Iv(Tm(22, 30), Tm(23, 59))], "hour", 1, False),
        ([Iv(Tm(23, 58), Tm(23, 59, 59, 999))], "minute", 1, False),
        ([Iv(Tm(0, 0), Tm(0, 2))], "minute", 1, True),
        ([Iv(Tm(10, 59), Tm(12, 0), False, True)], "hour", 1, False),
        ([Iv(Tm(10, 30), Tm(12, 0), True, False)], "hour", 1, False),
        ([Iv(Tm(10), Tm(12), False, True)], "hour", 1, False),
        ([Iv(DT("Z", 2020, 12, 31, 23, 30), DT("Z", 2021, 1, 1, 1, 10))], "hour", 1, False),
        ([Iv(DT("+05:30", 2020, 1, 1, 23, 30), DT("+05:30", 2020, 1, 2, 1, 10))], "hour", 1, True),
        ([Iv(DT("+05:30", 2020, 1, 1, 23, 30), DT("+05:30", 2020, 1, 2, 1, 10))], "day", 1, False),
        ([Iv(DT("", 2020, 2, 28, 10, 0), DT("", 2020, 3, 1, 5, 0))], "day", 1, False),
        ([Iv(DT("Z", 9999, 12, 31, 22, 30), DT("Z", 9999, 12, 31, 23, 59))], "hour", 1, False),
        ([Iv(DT("Z", 2020, 1, 1, 0, 59), DT("Z", 2020, 1, 1, 2, 0), False, True)], "hour", 1, False),
        ([Iv(D(2020, 1, 1), D(2020, 1, 1))], "week", 1, False),
        ([Iv(D(2020, 1, 1), D(2020, 1, 21))], "week", 1, False),
        ([Iv(D(2020, 1, 1), D(2020, 1, 21))], "week", 1, True),
        ([Iv(D(2020, 1, 1), D(2020, 2, 11))], "week", 2, False),
        ([Iv(D(2020, 1, 1), D(2020, 1, 4)), Iv(D(2020, 1, 6), D(2020, 1, 9))], "day", 2, False),
        ([Iv(D(2020, 1, 6), D(2020, 1, 9)), Iv(D(2020, 1, 1), D(2020, 1, 4))], "day", 2, False),
        ([Iv(D(2020, 1, 1), D(2020, 1, 4)), Iv(D(2020, 1, 2), D(2020, 1, 5))], "day", 2, False),
        ([Iv(T("Date", [2020, 1]), T("Date", [2020, 3]))], "day", 1, False),
        ([Iv(T("Date", [2020]), T("Date", [2021]))], "month", 1, False),
    ]:
        temporal_row(ivs, unit, amount, points)
    for ivs, per, ptext in [
        ([Iv(Fraction(-29, 10), Fraction(-11, 10))], Fraction(1), " per 1"),
        ([Iv(Fraction(-15, 10), Fraction(12, 10))], Fraction(1), " per 1"),
        ([Iv(Fraction(-20, 10), Fraction(-10, 10), False, False)], Fraction(1), " per 1"),
        ([Iv(Fraction(15, 10), Fraction(30, 10), False, False)], Fraction(1), " per 1"),
        ([Iv(Fraction(10, 10), Fraction(30, 10), False, False)], Fraction(1), " per 1"),
        ([Iv(Fraction(10, 10), Fraction(30, 10))], Fraction(2), " per 2"),
        ([Iv(Fraction(15, 10), Fraction(42, 10))], Fraction(2), " per 2"),
        ([Iv(Fraction(10), Fraction(10))], Fraction(1, 10), " per 0.1"),
    ]:
        number_row("Decimal", ivs, per, ptext)
        number_row("Decimal", ivs, per, ptext, points=True)
    for ivs, per, ptext in [
        ([Iv(1, 4), Iv(6, 9)], Fraction(2), " per 2"),
        ([Iv(6, 9), Iv(1, 4)], Fraction(2), " per 2"),
        ([Iv(1, 4), Iv(2, 5)], Fraction(2), " per 2"),
        ([Iv(2, 9), Iv(1, 1)], Fraction(3), " per 3"),
        ([Iv(1, 2), Iv(3, 3)], Fraction(1), " per 1"),
        ([Iv(1, 4)], Fraction(3), " per 3"),
    ]:
        number_row("Integer", ivs, per, ptext)
    # Not answered by the oracle: an interval with a null, and an empty or null list.
    add("expand { Interval[1, 2], null, Interval[3, 3] } per 1", None)
    add("expand { Interval[1, null) } per 1", None)
    add("expand List<Interval<Integer>>{} per 1", None)
    add("expand (null as List<Interval<Integer>>) per 1", None)


# ---------------------------------------------------------------------------
# Plan 030: expand over DateTimes at the hour or finer, ordered and cut by instant
#
# A DateTime at the hour or finer is an instant, at the offset it writes or at the
# evaluation's when it writes none (ToDateTime of a String). The oracle of this
# block works on instants in seconds and on no calendar of the engine: each
# interval's first and last instant (the successor of an open low and the
# predecessor of an open high, at the precision of the bound), each cut down to the
# unit of per in the clock of the offset it is written in; an interval written
# coarser than per contributes nothing; the cut bounds make spans [low, high + unit);
# the spans that overlap or touch make a run; the anchor is the earliest cut low (the
# first of the list on a tie, whose offset the partitions are written in); and
# every p = anchor + k * per whose partition lies in a run is an answer.
# The area `expansionsoffset` holds the same rows evaluated at +05:30.

PLAN_030 = "docs/plans/030-expand-orders-by-instant.md"
AREA = sys.argv[sys.argv.index("--area") + 1] if "--area" in sys.argv else "expansions"
DEFAULT_OFFSET = {"expansions": -180, "expansionsoffset": 330}[AREA]  # minutes east: the offset the area is evaluated at
UNIT_SECONDS = {"hour": 3600, "minute": 60, "second": 1}
PREC_SECONDS = {2: 3600, 5: 60, 8: 1}  # digits of «T10», «T10:00», «T10:00:00»

import calendar  # noqa: E402
import datetime  # noqa: E402


class Bd:
    """A DateTime at the hour or finer: its local clock «2020-10-09T10:00:00» at
    the precision written, and the offset it writes ("Z", "+05:30"), or None when
    it writes none, which is the evaluation's."""

    def __init__(self, local, off):
        self.local, self.off = local, off
        self.prec = PREC_SECONDS[len(local.split("T")[1])]

    def minutes(self, dflt):
        if self.off is None:
            return dflt
        if self.off == "Z":
            return 0
        return (-1 if self.off[0] == "-" else 1) * (int(self.off[1:3]) * 60 + int(self.off[4:6]))

    def inst(self, dflt):
        clock = self.local + ":00" * ((8 - len(self.local.split("T")[1])) // 3)
        return calendar.timegm(datetime.datetime.strptime(clock, "%Y-%m-%dT%H:%M:%S").timetuple()) - self.minutes(dflt) * 60

    def cql(self):
        return "ToDateTime('%s')" % self.local if self.off is None else "@" + self.local + self.off

    def suffix(self):
        return "" if self.off is None else self.off


class Ivx:
    def __init__(self, lo, hi, lc=True, hc=True):
        self.lo, self.hi, self.lc, self.hc = lo, hi, lc, hc
        assert lo.prec == hi.prec

    @property
    def prec(self):
        return self.lo.prec

    def first(self, dflt):
        return self.lo.inst(dflt) + (0 if self.lc else self.prec)

    def last(self, dflt):
        return self.hi.inst(dflt) - (0 if self.hc else self.prec)

    def cql(self):
        return "Interval%s%s, %s%s" % ("[" if self.lc else "(", self.lo.cql(), self.hi.cql(), "]" if self.hc else ")")


def cut_instant(x, offset_seconds, unit):
    """x cut down to a multiple of unit in the clock of the offset."""
    return x - (x + offset_seconds) % unit


READ_RULE = {"low": "trunc", "anchor": "first", "reach": "unit"}
READ_JAVA = {"low": "ceil", "anchor": "each", "reach": "unit"}  # the Java engine, as the 026 verdicts read it
READ_JS = {"low": "trunc", "anchor": "each", "reach": "step"}  # cql-execution


def expand_pieces(ivs, unit, amount, dflt, m=READ_RULE):
    """The partitions of the list as (start instant, anchor bound) in order, or
    None when no interval contributes. m is the reading: the rule of the plan, or
    one of the references' (--verdicts)."""
    step = amount * unit
    ranges = []
    for iv in ivs:
        if iv.prec > unit:
            continue  # less precise than per: contributes nothing
        first = iv.first(dflt)
        lo = cut_instant(first, iv.lo.minutes(dflt) * 60, unit)
        if m["low"] == "ceil" and lo != first:
            lo += unit
        hi = cut_instant(iv.last(dflt), iv.hi.minutes(dflt) * 60, unit)
        if lo > hi:
            assert dflt != DEFAULT_OFFSET or m is not READ_RULE  # only another reading makes an interval empty
            continue
        ranges.append((lo, hi + unit, iv.lo, first))
    if not ranges:
        return None
    pick = min(ranges, key=lambda r: r[3] if m["anchor"] == "exact" else r[0])
    anchor, anchor_bound = pick[0], pick[2]
    reach = unit if m["reach"] == "unit" else step
    runs = []
    for lo, hi, _, _ in sorted(ranges, key=lambda r: r[:2]):
        if runs and lo <= runs[-1][1] - unit + reach:
            runs[-1][1] = max(runs[-1][1], hi)
        else:
            runs.append([lo, hi])
    pieces = []
    for lo, hi in runs:
        if m["anchor"] == "each":
            anchor = lo
        p = anchor + -(-(lo - anchor) // step) * step
        while p + step <= hi:
            pieces.append(p)
            p += step
    return pieces, anchor_bound


def snapshot_text(p, bound, unit, dflt):
    """The instant p written the way the snapshot writes a DateTime of the unit's
    precision, in the clock and the offset of the bound."""
    clock = datetime.datetime(1970, 1, 1) + datetime.timedelta(seconds=p + bound.minutes(dflt) * 60)
    fmt = {3600: "%Y-%m-%dT%H", 60: "%Y-%m-%dT%H:%M", 1: "%Y-%m-%dT%H:%M:%S"}[unit]
    return "DateTime " + clock.strftime(fmt) + bound.suffix()


def expand_instants_answer(ivs, unit, amount, points, dflt):
    got = expand_pieces(ivs, unit, amount, dflt)
    if got is None:
        return "List[]"
    pieces, anchor_bound = got
    step = amount * unit
    out = []
    for p in pieces:
        a = snapshot_text(p, anchor_bound, unit, dflt)
        out.append(a if points else "Interval[%s, %s]" % (a, snapshot_text(p + step - unit, anchor_bound, unit, dflt)))
    return "List[" + ", ".join(out) + "]"


inst_rows = {}  # row index (0-based) -> what the verdicts need to read it again


def inst_row(ivs, per, points=False):
    """Adds the row of an expand over the list; per is (amount, unit) or None.
    Returns its index, or None when the row was left out as too long."""
    if per is None:
        unit, amount, text = max(iv.prec for iv in ivs), 1, ""
    else:
        amount, name = per
        unit = UNIT_SECONDS[name]
        text = " per %s" % name if amount == 1 else " per %d %ss" % (amount, name)
    if points:
        expr = "expand " + ivs[0].cql() + text
    else:
        expr = "expand { " + ", ".join(iv.cql() for iv in ivs) + " }" + text
    before = len(rows)
    add(expr, expand_instants_answer(ivs, unit, amount, points, DEFAULT_OFFSET))
    if len(rows) == before:
        return None
    inst_rows[before] = {"ivs": ivs, "unit": unit, "amount": amount, "points": points, "partner": None}
    return before


def build_instants():
    # 1. The probe of the plan (scratchpad r030): ten pairs of intervals, a
    #    DateTime that writes no offset or one that writes +05:30, +05:45 or
    #    -09:30 next to one in Z, each in both orders, at several per.
    N = lambda s: Bd(s, None)
    Z = lambda s: Bd(s, "Z")
    pairs = [
        (Ivx(N("2020-10-09T10:00:00"), N("2020-10-09T12:00:00")), Ivx(Z("2020-10-09T05:00:00"), Z("2020-10-09T13:00:00"))),
        (Ivx(N("2020-10-09T10:00:00"), N("2020-10-09T12:00:00")), Ivx(Z("2020-10-09T05:00:00"), Z("2020-10-09T09:00:00"))),
        (Ivx(N("2020-10-09T10:20:00"), N("2020-10-09T12:10:00")), Ivx(Z("2020-10-09T05:00:00"), Z("2020-10-09T06:00:00"))),
        (Ivx(Bd("2020-10-09T10:00:00", "+05:30"), Bd("2020-10-09T12:00:00", "+05:30")), Ivx(Z("2020-10-09T05:00:00"), Z("2020-10-09T13:00:00"))),
        (Ivx(Bd("2020-10-09T10:00:00", "+05:45"), Bd("2020-10-09T12:00:00", "+05:45")), Ivx(Z("2020-10-09T05:00:00"), Z("2020-10-09T09:00:00"))),
        (Ivx(Bd("2020-10-09T10:00:00", "-09:30"), Bd("2020-10-09T12:00:00", "-09:30")), Ivx(Z("2020-10-09T19:00:00"), Z("2020-10-09T23:00:00"))),
        (Ivx(N("2020-10-09T10:00"), N("2020-10-09T12:00")), Ivx(Z("2020-10-09T05:00"), Z("2020-10-09T09:00"))),
        (Ivx(N("2020-10-09T10"), N("2020-10-09T12")), Ivx(Z("2020-10-09T05"), Z("2020-10-09T09"))),
        (Ivx(Bd("2020-10-09T10", "+05:30"), Bd("2020-10-09T12", "+05:30")), Ivx(Z("2020-10-09T05"), Z("2020-10-09T09"))),
        (Ivx(N("2020-10-09T10:00:00"), N("2020-10-11T12:00:00")), Ivx(Z("2020-10-08T05:00:00"), Z("2020-10-08T09:00:00"))),
    ]
    for a, b in pairs:
        for per in [(1, "hour"), (2, "hour"), (30, "minute"), (1, "minute"), None]:
            i = inst_row([a, b], per)
            j = inst_row([b, a], per)
            if i is not None and j is not None:
                inst_rows[i]["partner"], inst_rows[j]["partner"] = j, i
        for iv in (a, b):
            for per in [(1, "hour"), (30, "minute")]:
                inst_row([iv], per)
    # 2. The single intervals of the review (plan 030, round 1, finding 1): the
    #    two bounds in different offsets, both overloads.
    for lo, hi, hc in [
        (Z("2020-10-09T05"), Bd("2020-10-09T12", "+05:30"), True),
        (Z("2020-10-09T05"), Bd("2020-10-09T12", "+05:30"), False),
        (Bd("2020-10-09T10", "+05:30"), Z("2020-10-09T13"), True),
        (Bd("2020-10-09T10", "+05:45"), Z("2020-10-09T13"), True),
        (Bd("2020-10-09T10", "-09:30"), Z("2020-10-09T22"), True),
        (N("2020-10-09T10:00:00"), Z("2020-10-09T13:00:00"), True),
        (Bd("2020-10-09T10:00", "+14:00"), Z("2020-10-09T05:00"), True),
    ]:
        if lo.inst(DEFAULT_OFFSET) > hi.inst(DEFAULT_OFFSET):
            continue
        iv = Ivx(lo, hi, True, hc)
        for per in [(1, "hour"), (2, "hour")]:
            inst_row([iv], per)
            inst_row([iv], per, points=True)

    # 3. Generated: lists of one to three intervals, each bound in Z, +05:30,
    #    +05:45, -09:30, +14:00 or none, at the hour, the minute or the second, open
    #    or closed, in any order, at per of a few units.
    r30 = random.Random(30)
    zones = ["Z", "+05:30", "+05:45", "-09:30", "+14:00", "-03:00", None]
    pers = [(1, "hour"), (2, "hour"), (3, "hour"), (1, "minute"), (15, "minute"), (30, "minute"), (1, "second"), (30, "second")]
    base = calendar.timegm((2020, 10, 9, 12, 0, 0))
    made = 0
    while made < 150:
        amount, name = r30.choice(pers)
        unit = UNIT_SECONDS[name]
        step = unit * amount
        n = r30.choice([1, 2, 2, 3])
        ivs = []
        tries = 0
        while len(ivs) < n and tries < 200:
            tries += 1
            prec = r30.choice([3600, 60, 1])
            if prec > unit and r30.randrange(6):
                prec = unit
            a = base + r30.randrange(0, 6) * step + r30.randrange(0, max(unit // prec, 1)) * prec
            b = a + r30.randrange(0, 4) * step + r30.randrange(0, max(unit // prec, 1)) * prec
            bounds = []
            for t in (a, b):
                zone = r30.choice(zones)
                m = DEFAULT_OFFSET if zone is None else Bd("2020-10-09T00", zone).minutes(0)
                local = t - (t + m * 60) % prec  # a whole precision in the clock of the zone
                fmt = {3600: "%Y-%m-%dT%H", 60: "%Y-%m-%dT%H:%M", 1: "%Y-%m-%dT%H:%M:%S"}[prec]
                bounds.append(Bd((datetime.datetime(1970, 1, 1) + datetime.timedelta(seconds=local + m * 60)).strftime(fmt), zone))
            iv = Ivx(bounds[0], bounds[1], r30.random() < 0.75, r30.random() < 0.75)
            d = DEFAULT_OFFSET
            if iv.first(d) > iv.last(d) or iv.lo.inst(d) > iv.hi.inst(d):
                continue
            if cut_instant(iv.first(d), iv.lo.minutes(d) * 60, unit) > cut_instant(iv.last(d), iv.hi.minutes(d) * 60, unit) \
                    and prec <= unit:
                continue
            ivs.append(iv)
        if len(ivs) < n or all(iv.prec > unit for iv in ivs):
            continue
        points = n == 1 and r30.random() < 0.3
        orders = [ivs, list(reversed(ivs))] if n > 1 else [ivs]
        idx = [inst_row(o, (amount, name), points) for o in orders]
        if n > 1 and None not in idx:
            inst_rows[idx[0]]["partner"], inst_rows[idx[1]]["partner"] = idx[1], idx[0]
        made += any(i is not None for i in idx)


if AREA == "expansions":
    build()
build_instants()

# ---------------------------------------------------------------------------
# The verdicts of the divergences with the references

SPEC = "CQL 1.5.3, Expand (https://cql.hl7.org/N1A/09-b-cqlreference.html#expand)"
TRUNCATED = (f'{SPEC}: "If the interval boundaries are more precise than the per quantity, the more precise values '
             f'will be truncated to the precision specified by the per quantity"')
WHOLE = ('"contribute all the intervals of size per that start on or after the lower boundary and end on or before '
         'the upper boundary"')
ANCHORED = '"the \'per\' partitions start from the starting boundary of the first input interval, ordered"'
POINTS = ('"If the input argument is an interval, rather than a list of intervals, the result is a list of points, '
          'rather than a list of intervals"')
TYPE_WORDS = {"List", "Decimal", "Integer", "Number", "DateTime", "Date", "Time", "Quantity", "Long"}
VALUE = __import__("re").compile(r"Interval\[|[^\s,\[\]{}()]+")
DT_TOKEN = __import__("re").compile(r"^(\d{4}(?:-\d\d){0,2})(T[\d:.]*)?(Z|[+-]\d\d:\d\d)?$")


def tokens(s, offsets=True, tolerance=False):
    """The values of an answer in order, with Interval[ where one opens: type
    words and punctuation dropped, numbers by value, +00:00 as Z, and with
    offsets=False no offset at all."""
    out = []
    for tok in VALUE.findall(s):
        if tok in TYPE_WORDS:
            continue
        m = DT_TOKEN.match(tok)
        if m and (m.group(2) or "-" in m.group(1)):
            date, time, off = m.group(1), (m.group(2) or "").rstrip("T") if m.group(2) != "T" else "", m.group(3) or ""
            off = "Z" if off == "+00:00" else off
            out.append(date + time + (off if offsets and time else ""))
            continue
        try:
            v = Fraction(tok)
            if tolerance:
                v = round(v * 10 ** 7) / Fraction(10 ** 7)
            out.append(str(v))
        except (ValueError, ZeroDivisionError):
            out.append(tok)
    return out


JAVA = {"low": "ceil", "high": "floor", "anchor": "each", "end8": False}
JS = {"low": "trunc", "high": "trunc", "anchor": "collapse", "end8": False}
JS8 = {"low": "trunc", "high": "trunc", "anchor": "collapse", "end8": True}


# The rows the oracle does not answer, read by hand: an open null bound
# contributes nothing (Expand: "if the boundary is open (e.g., Interval[0, null)),
# the interval will not contribute any results to the output").
BY_HAND = {
    "expand { Interval[5.79, 5.83] } per 0.1": (
        "reference defect", "reference defect: {who} answers {refans}: it does not truncate 5.79 to 5.7 and 5.83 to "
        "5.8, the scale of per, where " + TRUNCATED + ", and a piece of 0.1 from 5.79 ends past 5.83"),
    "expand List<Interval<Integer>>{} per 1": (
        "reference defect", "reference defect: {who} answers {refans} for an empty list, where " + SPEC +
        ': "If the list of intervals is empty, the result is empty"'),
    "expand { Interval[1, null) } per 1": (
        "reference defect", "reference defect: {who} answers {refans} for a list whose only interval has an open null "
        "bound, where " + SPEC + ': "if the boundary is open (e.g., Interval[0, null)), the interval will not '
        'contribute any results to the output", so the list is empty'),
}


# ---------------------------------------------------------------------------
# The rows of plan 030, read by instants: the references write each bound with its
# instant and its precision in their raw answers (testdata/snapshots/<area>.{java,js}.json),
# so the text, which writes an offset as +00:00 or leaves it out, is not needed.

import json  # noqa: E402
import os  # noqa: E402

RAW = {}
REPO = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
TODATETIME = ('CQL 1.5.3, ToDateTime (https://cql.hl7.org/N1A/09-b-cqlreference.html#todatetime): "If no timezone '
              'offset is supplied, the timezone offset of the evaluation request timestamp is assumed"')
ORDERED = ('"the \'per\' partitions start from the starting boundary of the first input interval, ordered"')


def raw_answer(name, ref, area=None):
    key = (area or AREA, ref)
    if key not in RAW:
        path = os.path.join(REPO, "testdata", "snapshots", "%s.%s.json" % key)
        RAW[key] = json.load(open(path, encoding="utf-8"))["results"]
    return RAW[key].get(name)


def epoch(text):
    return int(datetime.datetime.fromisoformat(text.replace("Z", "+00:00")).timestamp())


def read_pieces(ans):
    """The partitions of a reference's raw answer as (low instant, high instant or
    None, precision) in order; None when it is not a list of DateTimes."""
    if not ans or ans.get("type") != "List":
        return None
    out = []
    for e in ans["elements"]:
        if e.get("type") == "Interval":
            lo, hi = e["low"], e["high"]
            if not lo or not hi or "instant" not in lo or "instant" not in hi:
                return None
            out.append((epoch(lo["instant"]), epoch(hi["instant"]), lo["precision"], hi["precision"]))
        elif e.get("type") == "DateTime" and "instant" in e:
            out.append((epoch(e["instant"]), None, e["precision"], None))
        else:
            return None
    return out


def oracle_pieces(info, dflt, m=READ_RULE):
    got = expand_pieces(info["ivs"], info["unit"], info["amount"], dflt, m)
    if got is None:
        return []
    unit = {3600: "hour", 60: "minute", 1: "second"}[info["unit"]]
    step = info["amount"] * info["unit"]
    return [(p, None if info["points"] else p + step - info["unit"], unit, None if info["points"] else unit)
            for p in got[0]]


def instants_text(pieces):
    fmt = lambda x: datetime.datetime.fromtimestamp(x, datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    return "{" + ", ".join(fmt(p[0]) if p[1] is None else "[%s, %s]" % (fmt(p[0]), fmt(p[1])) for p in pieces) + "}"


def instant_verdict(i, name, ref, refans, eng):
    info = inst_rows[i]
    who = "the Java engine" if ref == "java" else "cql-execution"
    if refans.startswith("error"):
        return ("reference defect", f"reference defect: {who} fails ({refans[:80].strip()}) where {SPEC} gives the whole "
                f"partitions of size per inside the bounds, {WHOLE}")
    got = read_pieces(raw_answer(name, ref))
    if got is None:
        return None
    want = oracle_pieces(info, DEFAULT_OFFSET)
    as_list = info["points"] and got and got[0][1] is not None  # intervals where the interval overload gives points
    if as_list:
        got = [(g[0], None, g[2], None) for g in got]
    if got == want and not as_list:
        return ("deliberate", f"deliberate: the same instants, printed otherwise: {who} writes the offset of a DateTime "
                f"another way (+00:00 for Z, the evaluation's for none) and this engine writes the partitions in the offset "
                f"of the bound they are counted from, as that bound is written; decided in {PLAN_030}, which names this row")
    parts = []
    if as_list:
        parts.append(f"{who} answers intervals for the interval overload, where {POINTS}")
        if got == want:
            return ("reference defect", "reference defect: " + parts[0])
    if ref == "js" and any(b.off is None for iv in info["ivs"] for b in (iv.lo, iv.hi)) \
            and got == oracle_pieces(info, 0):
        parts.append(f"cql-execution places the ToDateTime of a String that writes no offset at UTC, not at the "
                     f"evaluation's offset ({TODATETIME}); read at UTC the oracle gives its instants, {instants_text(got)} "
                     f"(the defect of D590 of intervalbounds and D1672 of durationrange)")
    partner = info["partner"]
    if not parts and partner is not None:
        other = read_pieces(raw_answer("D%d" % (partner + 1), ref))
        if other is not None and other != got:
            parts.append(f"{who} answers {instants_text(got)} for this list and {instants_text(other)} for the same list in "
                         f"the other order (D{partner + 1}), where {SPEC}: {ORDERED}; the answer of a list does not depend on "
                         f"the order it is written in")
    if not parts and ref == "js" and any(b.off is None for iv in info["ivs"] for b in (iv.lo, iv.hi)):
        utc = {iv_b.inst(0) for iv in info["ivs"] for iv_b in (iv.lo, iv.hi) if iv_b.off is None}
        if got and any(p[0] in utc for p in got):
            parts.append(f"cql-execution places the ToDateTime of a String that writes no offset at UTC, not at the "
                         f"evaluation's offset ({TODATETIME}): its answer starts at the written clock read as UTC, "
                         f"{instants_text(got[:1])}")
    if not parts:
        has_none = any(b.off is None for iv in info["ivs"] for b in (iv.lo, iv.hi))
        found = None
        for deviations in range(1, 4):
            for d in ([DEFAULT_OFFSET, 0] if ref == "js" and has_none else [DEFAULT_OFFSET]):
                for low in ("trunc", "ceil"):
                    for anchor in ("first", "exact", "each"):
                        for reach in ("unit", "step"):
                            m = {"low": low, "anchor": anchor, "reach": reach}
                            if sum(m[k] != READ_RULE[k] for k in m) != deviations or found:
                                continue
                            if got == oracle_pieces(info, d, m):
                                found = (m, d)
        if found:
            m, d = found
            feats = []
            if m["low"] == "ceil":
                feats.append(f"rounds the low bound up to the next unit of per, where {TRUNCATED}")
            if m["anchor"] == "each":
                feats.append(f"counts the pieces of each merged interval from its own start, where {ANCHORED}")
            if m["anchor"] == "exact":
                feats.append("orders the list by the start of each interval as written, not truncated to the unit of per, so it "
                             "counts from another interval than the one whose truncated start is the earliest")
            if m["reach"] == "step":
                feats.append(f"merges the intervals less than a whole per apart, so its pieces cover values that are in no "
                             f"interval of the input, where {WHOLE}")
            if d != DEFAULT_OFFSET:
                feats.append(f"places the ToDateTime of a String that writes no offset at UTC, where {TODATETIME}")
            if feats == [feats[0]] and m["anchor"] == "exact" and m["low"] == "trunc" and m["reach"] == "unit" and d == DEFAULT_OFFSET:
                return ("deliberate", f"deliberate: {who} {feats[0]}; the order is that of the starts truncated to the unit of "
                        f"per (D2 of plan 026), the partitions are counted from the first one; decided in {PLAN_030}, which names this row")
            parts.append(f"{who} " + "; ".join(feats) + "; read that way, by instants, its answer is the one it gives here")
    # Pieces on more than one grid first: a piece missing from the grid of the first one
    # would only be a consequence of it (D299 of expansionsoffset).
    if not parts and got and any((q[0] - got[0][0]) % (info["amount"] * info["unit"]) for q in got):
        parts.append(f"{who} counts its pieces from more than one start, {instants_text(got)}, where {ANCHORED}; the pieces "
                     f"of one answer are on one grid")
    if not parts or as_list:
        outside = outside_input(info, got, ref, as_list)
        if outside:
            parts.append(outside)
    if not parts or as_list:
        omitted = omits_inside(info, got)
        if omitted:
            parts.append(omitted)
    if not parts and got != want:
        # The list holds the instants the oracle does not: what each reference does differently is by hand.
        return HAND_INSTANTS.get((name, ref)) and ("reference defect", HAND_INSTANTS[(name, ref)].format(who=who, got=instants_text(got), want=instants_text(want)))
    if not parts:
        return None
    return ("reference defect", "reference defect: " + "; ".join(parts))


def outside_input(info, got, ref, as_list):
    """What a partition of the reference's answer holds that no interval of the input
    holds, said by instants (not truncated: the intervals as the list writes them), or
    None when every partition lies in the input."""
    unit, step = info["unit"], info["amount"] * info["unit"]
    for dflt in ([DEFAULT_OFFSET, 0] if ref == "js" else [DEFAULT_OFFSET]):
        # An interval may be cut down by less than a unit at each end, so a partition may
        # start up to a unit before its first instant and end a unit after its last one.
        covered = sorted((iv.first(dflt) - unit + 1, iv.last(dflt) + unit) for iv in info["ivs"] if iv.first(dflt) <= iv.last(dflt))
        union = []
        for lo, hi in covered:
            if union and lo <= union[-1][1]:
                union[-1][1] = max(union[-1][1], hi)
            else:
                union.append([lo, hi])
        bad = [p for p in got if not any(lo <= p[0] and p[0] + step <= hi for lo, hi in union)]
        if not bad:
            return None
    p = bad[0]
    at = lambda x: datetime.datetime.fromtimestamp(x, datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    return (f"it answers a partition from {at(p[0])} to {at(p[0] + step - unit)} that is in no interval of the list, so its "
            f"pieces cover values no interval holds, where {WHOLE}")


def omits_inside(info, got):
    """A partition on the grid of the reference's own answer (from its first piece, by per)
    that lies whole inside an interval of the input, as written (no truncation), and that the
    answer leaves out; None when there is none."""
    unit, step = info["unit"], info["amount"] * info["unit"]
    if not got:
        for iv in info["ivs"]:
            if iv.prec <= unit and iv.last(DEFAULT_OFFSET) + iv.prec - iv.first(DEFAULT_OFFSET) >= 2 * step:
                return (f"it answers an empty list, where {iv.cql()} holds at least two whole partitions of per, {WHOLE}")
        return None
    starts = {p[0] for p in got}
    anchor = got[0][0]
    for iv in info["ivs"]:
        lo, hi = iv.first(DEFAULT_OFFSET), iv.last(DEFAULT_OFFSET) + iv.prec
        if lo > hi - 1 or iv.prec > unit:
            continue
        p = anchor + -(-(lo - anchor) // step) * step
        while p + step <= hi:
            if p not in starts:
                at = lambda x: datetime.datetime.fromtimestamp(x, datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
                return (f"it leaves out the partition from {at(p)} to {at(p + step - unit)}, on the grid of its own pieces, "
                        f"which lies whole inside {iv.cql()}, where {WHOLE}")
            p += step
    return None


HAND_INSTANTS = {}


def verdict(name, ref, refans, eng):
    i = int(name[1:]) - 1
    expr, oracle = rows[i]
    model = models[i]
    who = "the Java engine" if ref == "java" else "cql-execution"
    if i in inst_rows:
        if oracle is None or tokens(oracle) != tokens(eng):
            return None
        return instant_verdict(i, name, ref, refans, eng)
    if ref == "java" and expr == "expand { Interval[8.0, 13.5], Interval[3.0, 7.1] } per 2":
        return ("reference defect", "reference defect: the Java engine merges the intervals of a list before it "
                "truncates them here, so [3.0, 7.1] and [8.0, 13.5], which truncate to [3, 7] and [8, 13] and meet "
                "at the precision of per, stay apart, and it counts the second from its own start, where "
                f"{TRUNCATED} and {ANCHORED}; elsewhere it merges the truncated intervals (D652)")
    if expr in BY_HAND:
        cls, ev = BY_HAND[expr]
        return cls, ev.format(who=who, refans=refans)
    if oracle is None or model is None or tokens(oracle) != tokens(eng):
        return None  # unanswered, or the engine moved: read again once the snapshot follows
    points = not expr.startswith("expand {")
    if refans.startswith("error"):
        return ("reference defect", f"reference defect: {who} fails ({refans[:80].strip()}) where {SPEC} gives "
                f"the whole pieces of size per inside the bounds, {WHOLE}, and the last one ends at the end of the "
                f"calendar, the clock or the high bound")
    if tokens(refans, offsets=False) == tokens(eng, offsets=False):
        return ("deliberate", f"deliberate: the same values, printed otherwise: {who} writes the offset of a DateTime "
                f"another way (+00:00 for Z, the evaluation's offset for none, or none at all), and this engine keeps "
                f"a DateTime's own offset as written; decided in {PLAN}, which names this row")
    open_number = __import__("re").search(r"Interval\((-?\d)|, -?\d[^\]]*\)( |$)", expr) and "@" not in expr
    integer_fraction = __import__("re").match(r"expand \{? ?Interval[\[(]-?\d+, -?\d+[\])] \}? ?per 0\.", expr)
    if ref == "java":
        if integer_fraction:
            return ("reference defect", f"reference defect: the Java engine does not give an Integer interval the "
                    f"precision of a per of a tenth, where {SPEC}: \"For numeric intervals, adding the per to the lower "
                    f"boundary produces a more precise value for the output intervals\", with the example expand "
                    f"{{ Interval[10, 10] }} per 0.1 = {{ Interval[10.0, 10.0], Interval[10.1, 10.1], ..., "
                    f"Interval[10.9, 10.9] }}")
        if tokens(refans, offsets=False) == tokens(model(JAVA), offsets=False):
            return ("reference defect", f"reference defect: the Java engine rounds the low bound up to the next unit "
                    f"of per and the high one down, where {TRUNCATED}, and counts the pieces of each merged interval "
                    f"from its own start, where {ANCHORED}; read that way it answers what it answers here")
        return None
    as_list = points and refans.startswith("{Interval[")
    for m in (JS, JS8):
        for tol in (False, True):
            got = model(m, False if as_list else points)
            if tokens(refans, offsets=False, tolerance=tol) != tokens(got, offsets=False, tolerance=tol):
                continue
            parts = []
            if as_list:
                parts.append(f"cql-execution answers intervals for the interval overload, where {POINTS}")
            if m is JS8:
                parts.append("cql-execution ends a piece of a Decimal 10^-8 before the next, in floating point, where "
                             "the specification's example, expand { Interval[10, 10] } per 0.1, gives "
                             "Interval[10.0, 10.0], Interval[10.1, 10.1], ...")
            plain = model({**m, "anchor": "first", "end8": False}, False if as_list else points)
            if tokens(model({**m, "end8": False}, False if as_list else points), offsets=False) != tokens(plain, offsets=False):
                parts.append(f"cql-execution merges intervals of the list that are less than a whole per apart and "
                             f"counts each merged interval from its own start, so its pieces cover values that are in "
                             f"no interval of the input, where {WHOLE} and {ANCHORED}")
            if not parts:
                return None
            return ("reference defect", "reference defect: " + "; ".join(parts))
    if __import__("re").search(r"\d\.\d*(9999999|0000001)\b", refans):
        parts = []
        if as_list:
            parts.append(f"cql-execution answers intervals for the interval overload, where {POINTS}")
        parts.append("cql-execution computes the pieces of a Decimal in floating point and ends each 10^-8 before the "
                     "next, where the specification's example, expand { Interval[10, 10] } per 0.1, gives "
                     "Interval[10.0, 10.0], Interval[10.1, 10.1], ..., Interval[10.9, 10.9]; a Decimal bound is the "
                     f"point it writes, and a piece ends on or before it ({WHOLE})")
        return ("reference defect", "reference defect: " + "; ".join(parts))
    if open_number:
        return ("deliberate", f"deliberate: an open bound is its successor or predecessor at its own precision, "
                f"10^-8 for a Decimal (Start and End), and is truncated after it, toward zero (D1); {who} drops the "
                f"unit the open bound is in; decided in {PLAN} (rule 3 and D1), which names this row"
                + (f"; besides, cql-execution answers intervals for the interval overload, where {POINTS}"
                   if as_list else ""))
    return None


def verdicts(path):
    out, counts, unexplained = [], {}, []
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


if "--verdicts" in sys.argv:
    verdicts(sys.argv[sys.argv.index("--verdicts") + 1])
    sys.exit(0)

if "--oracle" in sys.argv:
    for i, (_, ans) in enumerate(rows, 1):
        if ans is not None:
            print(f"D{i}\t{ans}")
    sys.exit(0)

print("library Differential version '1.0'")
print(f"""// Generated by scripts/expansions-area.py: the cases of {PLAN},
// where expand … per truncates the bounds to the precision of per, contributes
// the whole intervals of size per, and counts them from the first interval.""")
for i, (expr, _) in enumerate(rows, 1):
    print(f"define D{i}: {expr}")
