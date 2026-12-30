#!/usr/bin/env python3
# Writes testdata/snapshots/overlapsunion.cql, the area of plan 034
# (docs/plans/034-overlaps-and-union-by-start-and-end.md), to standard output.
#
# Usage: python3 scripts/overlapsunion-area.py > testdata/snapshots/overlapsunion.cql
#        python3 scripts/overlapsunion-area.py --check testdata/snapshots/overlapsunion.answers.tsv
#            the answers of this engine held to the two oracles
#        python3 scripts/overlapsunion-area.py --verdicts testdata/snapshots/overlapsunion.divergences.tsv
#            the classification of the divergences with the references
#        python3 scripts/overlapsunion-area.py --annex > docs/plans/034-overlaps-and-union-rows.md
#            the rows the verdicts call deliberate, named for TestTheDivergencesAreConsistent
#
# Two oracles, pure Python, that share nothing with the engine and nothing between them
# but the text of CQL 1.5.3 (https://cql.hl7.org/N1A/09-b-cqlreference.html):
#
#  1. Start/End. Every interval is read by its starting and its ending point (Start and
#     End: an open bound is stepped inwards at the precision it is written, a closed null
#     bound is the extreme of the type, an open null bound is unknown), and the operators
#     are the text of Overlaps, Union, Intersect, Except and Collapse over those points,
#     with the three-valued `and` and `or`, and the decisions D1, D2 and D3 of the plan.
#  2. Enumeration. Over a finite range of Integer, Long or Decimal (a grid of 1e-8) every
#     interval is the set of the points it includes, and the operators are set operations:
#     overlap is a common point, union exists if the sets overlap or are adjacent, and so
#     on. It is checked to agree with the first oracle on every row both can answer.
import collections
import itertools
import random
import re
import sys
from decimal import Decimal as Dc, getcontext

getcontext().prec = 60
STEP = Dc("0.00000001")
PLAN = "docs/plans/034-overlaps-and-union-by-start-and-end.md"
ANNEX = "docs/plans/034-overlaps-and-union-rows.md"
INT_MAX, INT_MIN = 2147483647, -2147483648
LONG_MAX = 9223372036854775807
DEC_MAX = Dc("99999999999999999999.99999999")

# ---------------------------------------------------------------------------- points


class P:
    """A point: a number, a quantity, a temporal or the extreme of a type."""

    def __init__(self, kind, val=None, unit=None, comps=None, sign=0, lit=None):
        self.kind, self.val, self.unit, self.comps, self.sign, self.lit = kind, val, unit, comps, sign, lit

    def __repr__(self):
        return self.lit or f"ext{self.sign}"


# unit -> (dimension, size in the base unit of the dimension)
UNITS = {"mg": ("mass", Dc("0.001")), "g": ("mass", Dc(1)), "cm": ("length", Dc("0.01")), "m": ("length", Dc(1)), "s": ("time", Dc(1))}


def num(kind, text, unit=None):
    v = Dc(text)
    if kind == "int":
        return P("int", v, lit=text)
    if kind == "long":
        return P("long", v, lit=text + "L")
    if kind == "dec":
        return P("dec", v, lit=text)
    return P("qty", v, unit=unit, lit=f"{text} '{unit}'")


def ext(sign):
    return P("ext", sign=sign)


def temporal(kind, comps, ms=False):
    """kind date, dt or time; comps are the written parts, the last being milliseconds if ms."""
    p = P(kind, comps=tuple(comps))
    p.lit = temporal_text(kind, p.comps)
    return p


def temporal_text(kind, c):
    if kind == "time":
        t = "@T" + ":".join(f"{x:02d}" for x in c[:3])
        return t + (f".{c[3]:03d}" if len(c) == 4 else "")
    d = f"@{c[0]:04d}" + "".join(f"-{x:02d}" for x in c[1:3])
    if len(c) <= 3:
        return d + ("T" if kind == "dt" else "")
    t = "T" + ":".join(f"{x:02d}" for x in c[3:6])
    return d + t + (f".{c[6]:03d}" if len(c) == 7 else "")


def klass(p):
    """The precision class of a temporal: seconds and milliseconds are one."""
    return min(len(p.comps), 3 if p.kind == "time" else 6)


def is_temporal(p):
    return p.kind in ("date", "dt", "time")


def order(a, b):
    """-1, 0, 1, or None where the two cannot be ordered."""
    if a is None or b is None:
        return None
    if a.kind == "ext" or b.kind == "ext":
        if a.kind == "ext" and b.kind == "ext":
            return (a.sign > b.sign) - (a.sign < b.sign)
        other = b if a.kind == "ext" else a
        if other.kind == "qty":
            return None
        sign = a.sign if a.kind == "ext" else b.sign
        if other.kind == "long" and other.val == (LONG_MAX if sign > 0 else -LONG_MAX - 1):
            return 0  # the extreme written out is the same point
        if other.kind == "dec" and other.val == DEC_MAX * sign:
            return 0
        return a.sign if a.kind == "ext" else -b.sign
    if is_temporal(a) != is_temporal(b):
        return None
    if is_temporal(a):
        ka, kb = klass(a), klass(b)
        top = 3 if a.kind == "time" else 6
        if ka == top and kb == top:
            pa, pb = pad(a), pad(b)
            return (pa > pb) - (pa < pb)
        k = min(ka, kb)
        ca, cb = a.comps[:k], b.comps[:k]
        if ca != cb:
            return (ca > cb) - (ca < cb)
        return 0 if ka == kb else None
    if a.kind == "qty" or b.kind == "qty":
        if a.kind != "qty" or b.kind != "qty":
            return None  # a bare number against a quantity is not in the area
        da, sa = UNITS.get(a.unit, (a.unit, Dc(1)))
        db, sb = UNITS.get(b.unit, (b.unit, Dc(1)))
        if da != db:
            return None
        x, y = a.val * sa, b.val * sb
        return (x > y) - (x < y)
    return (a.val > b.val) - (a.val < b.val)


def pad(p):
    c = list(p.comps)
    top = 4 if p.kind == "time" else 7
    return tuple(c + [0] * (top - len(c)))


def step(p, up):
    """The successor (up) or the predecessor at the precision the point is written in, or None past the range."""
    if p is None or p.kind == "ext":
        return None
    if p.kind in ("int", "long"):
        v = p.val + (1 if up else -1)
        lo, hi = (INT_MIN, INT_MAX) if p.kind == "int" else (-LONG_MAX - 1, LONG_MAX)
        if not lo <= v <= hi:
            return None
        return P(p.kind, v, lit=str(v) + ("L" if p.kind == "long" else ""))
    if p.kind == "dec":
        v = p.val + (STEP if up else -STEP)
        return P("dec", v, lit=fmt_dec(v))
    if p.kind == "qty":
        v = p.val + (STEP if up else -STEP)
        return P("qty", v, unit=p.unit, lit=f"{fmt_dec(v)} '{p.unit}'")
    c = list(p.comps)
    n = len(c)
    top = 3 if p.kind == "time" else 6
    if p.kind == "time":
        units_ms = [3600000, 60000, 1000, 1]
        total = ((c + [0] * 4)[0] * 3600000 + (c + [0] * 4)[1] * 60000 + (c + [0] * 4)[2] * 1000 + (c + [0] * 4)[3])
        unit = units_ms[n - 1]
        total += unit if up else -unit
        if not 0 <= total < 86400000:
            return None
        h, rest = divmod(total, 3600000)
        mi, rest = divmod(rest, 60000)
        s, ms = divmod(rest, 1000)
        return temporal("time", [h, mi, s, ms][:n])
    import datetime as dt
    if n == 1:
        y2 = c[0] + (1 if up else -1)
        return temporal(p.kind, [y2]) if 1 <= y2 <= 9999 else None
    if n == 2:
        y2, m2 = divmod(c[0] * 12 + (c[1] - 1) + (1 if up else -1), 12)
        return temporal(p.kind, [y2, m2 + 1]) if 1 <= y2 <= 9999 else None
    y, mo, d, h, mi, s, ms = (c + [0] * (7 - n))[:7]
    base = dt.datetime(y, mo, d, h, mi, s, ms * 1000)
    delta = {3: dt.timedelta(days=1), 4: dt.timedelta(hours=1), 5: dt.timedelta(minutes=1), 6: dt.timedelta(seconds=1), 7: dt.timedelta(milliseconds=1)}[n]
    try:
        out = base + delta if up else base - delta
    except OverflowError:
        return None
    parts = [out.year, out.month, out.day, out.hour, out.minute, out.second, out.microsecond // 1000]
    return temporal(p.kind, parts[:n])


def fmt_dec(v):
    s = format(v, "f")
    if "." not in s:
        s += ".0"
    return s


# --------------------------------------------------------------------------- 3-valued


def and3(a, b):
    if a is False or b is False:
        return False
    if a is None or b is None:
        return None
    return True


def or3(a, b):
    if a is True or b is True:
        return True
    if a is None or b is None:
        return None
    return False


def cmp3(a, b, ok):
    c = order(a, b)
    return None if c is None else ok(c)


# ------------------------------------------------------------------------- intervals


class Iv:
    def __init__(self, lo, lc, hi, hc):
        self.lo, self.lc, self.hi, self.hc = lo, lc, hi, hc

    def cql(self):
        return ("Interval[" if self.lc else "Interval(") + (self.lo.lit if self.lo else "null") + ", " + (self.hi.lit if self.hi else "null") + ("]" if self.hc else ")")


def start(iv):
    if iv.lo is None:
        other = iv.hi
        if not iv.lc or other is None:
            return None
        return ext(-1) if other.kind != "qty" else P("qty", None, unit="1", sign=-1, lit="qext")
    return iv.lo if iv.lc else step(iv.lo, True)


def end(iv):
    if iv.hi is None:
        other = iv.lo
        if not iv.hc or other is None:
            return None
        return ext(1) if other.kind != "qty" else P("qty", None, unit="1", sign=1, lit="qext")
    return iv.hi if iv.hc else step(iv.hi, False)


def order_q(a, b):
    """order with the quantity extreme, which is incomparable to a quantity of another unit."""
    qa, qb = a is not None and a.lit == "qext", b is not None and b.lit == "qext"
    if qa and qb:
        return (a.sign > b.sign) - (a.sign < b.sign)
    if qa or qb:
        return None
    return order(a, b)


def O(a, b):  # noqa: E743
    return order_q(a, b)


def c3(a, b, ok):
    c = O(a, b)
    return None if c is None else ok(c)


def overlaps(a, b):
    sa, ea, sb, eb = start(a), end(a), start(b), end(b)
    cross = and3(c3(ea, sb, lambda c: c >= 0), c3(sa, eb, lambda c: c <= 0))
    if cross is not None:
        return cross
    for pt, lo, hi in ((sa, sb, eb), (ea, sb, eb), (sb, sa, ea), (eb, sa, ea)):
        if pt is None:
            continue
        if (lo is None) != (hi is None):
            # an unknown (open null) bound of the interval holds the point only where the point is the
            # other bound of that same interval: its known end is in it whatever the unknown one is
            if c3(pt, hi if lo is None else lo, lambda c: c == 0) is True:
                return True
            continue
        if and3(c3(lo, pt, lambda c: c <= 0), c3(pt, hi, lambda c: c <= 0)) is True:
            return True
    return None


def overlaps_dir(a, b, after):
    ov = overlaps(a, b)
    d = c3(end(a), end(b), lambda c: c > 0) if after else c3(start(a), start(b), lambda c: c < 0)
    return and3(ov, d)


def meets_at(x, y, up):
    if x is None or y is None or y.kind == "ext" or y.lit == "qext":
        return None
    y2 = step(y, up)
    if y2 is None:
        return None
    c = O(x, y2)
    return None if c is None else c == 0


def meets(a, b):
    return or3(meets_at(end(a), start(b), False), meets_at(start(a), end(b), True))


def finer(x, y):
    """x is the finer of two equal bounds."""
    if x is None or y is None:
        return False
    if is_temporal(x) and is_temporal(y):
        return len(x.comps) > len(y.comps)
    if x.kind == "qty" and y.kind == "qty" and x.unit != y.unit:
        dx, sx = UNITS.get(x.unit, (x.unit, Dc(1)))
        dy, sy = UNITS.get(y.unit, (y.unit, Dc(1)))
        return dx == dy and sx < sy
    return False


UNK = "unknown"


def written_extreme(p, high):
    """A bound written out that is the maximum (high) or the minimum of its type: a Long, a Decimal, or a
    Quantity of the unit 1 (the extreme of a Quantity is the one of the unit 1: a maximum written in mg is
    another point)."""
    if p is None:
        return False
    if p.kind == "long":
        return p.val == (LONG_MAX if high else -LONG_MAX - 1)
    if p.kind == "dec" or (p.kind == "qty" and p.unit == "1"):
        return p.val == (DEC_MAX if high else -DEC_MAX)
    return False


def closed_max(iv):
    """The high bound is closed and is the maximum of the type: a closed null, or the maximum written out."""
    return iv.hc and (iv.hi is None or written_extreme(iv.hi, True))


def edge(iv, high):
    bound, closed = (iv.hi, iv.hc) if high else (iv.lo, iv.lc)
    pt = end(iv) if high else start(iv)
    known_extreme = bound is None and closed and pt is not None
    return {"bound": bound, "closed": closed, "pt": pt, "ext": known_extreme or (bound is not None and closed and written_extreme(bound, high))}


def pick(x, y, greater, high):
    """The bound the result takes, or UNK if the two points cannot be ordered."""
    if x["pt"] is None and y["pt"] is None:
        return x
    if x["pt"] is None or y["pt"] is None:
        known, unknown = (y, x) if x["pt"] is None else (x, y)
        return known if known["ext"] and greater == high else unknown
    c = O(x["pt"], y["pt"])
    if c is None:
        return UNK
    if c == 0:
        if x["closed"] != y["closed"]:
            return y if y["closed"] else x
        # A closed null and the extreme written out are one point, and the written one is kept:
        # a later conversion to Long does not move it (plan 039, design 9).
        if x["bound"] is None and y["bound"] is not None:
            return y
        return y if finer(y["bound"], x["bound"]) else x
    return x if (c > 0) == greater else y


def combine(a, b, union):
    lo = pick(edge(a, False), edge(b, False), not union, False)
    hi = pick(edge(a, True), edge(b, True), union, True)
    if lo is UNK or hi is UNK:
        return None
    return Iv(lo["bound"], lo["closed"], hi["bound"], hi["closed"])


def union(a, b):
    if or3(or3(overlaps(a, b), meets(a, b)), meets(b, a)) is not True:
        return None
    return combine(a, b, True)


def intersect(a, b):
    if overlaps(a, b) is not True:
        return None
    return combine(a, b, False)


def point_range(iv, high):
    """The starting (or ending) point as the range it may be: an open null bound is unknown, between the
    other bound and the minimum or the maximum of the type (CQL 1.5.3, Interval Values; plan 036)."""
    pt = end(iv) if high else start(iv)
    bound, closed = (iv.hi, iv.hc) if high else (iv.lo, iv.lc)
    if bound is not None or closed:
        return pt, pt
    other = start(iv) if high else end(iv)

    def extreme(sign):
        like = iv.lo or iv.hi
        return P("qty", None, unit="1", sign=sign, lit="qext") if like is not None and like.kind == "qty" else ext(sign)

    near = other if other is not None else extreme(-1 if high else 1)
    return (near, extreme(1)) if high else (extreme(-1), near)


def at_or_before(x, y):
    if c3(x[1], y[0], lambda c: c <= 0) is True:
        return True
    return False if c3(x[0], y[1], lambda c: c > 0) is True else None


def includes(outer, inner):
    """Includes as plan 031 reads it, over the points; an open null bound is unknown (plan 036), and a
    closed one is included only by a null bound."""
    def half(high):
        o, i = (outer.hi, inner.hi) if high else (outer.lo, inner.lo)
        oc, ic = (outer.hc, inner.hc) if high else (outer.lc, inner.lc)
        if (o is None and not oc) or (i is None and not ic):
            x, y = (inner, outer) if high else (outer, inner)
            return at_or_before(point_range(x, high), point_range(y, high))
        if o is None or i is None:
            return i is not None or o is None
        if high:
            return c3(end(inner), end(outer), lambda c: c <= 0)
        return c3(start(outer), start(inner), lambda c: c <= 0)

    return and3(half(False), half(True))


def low_after(b):
    if not b.hc:
        return b.hi, True
    nxt = step(b.hi, True)
    return (nxt, True) if nxt is not None else (b.hi, False)


def high_before(b):
    if not b.lc:
        return b.lo, True
    prv = step(b.lo, False)
    return (prv, True) if prv is not None else (b.lo, False)


def except_(a, b):
    ov = overlaps(a, b)
    if ov is None:
        return None
    if ov is False:
        return a
    if includes(b, a) is True:
        return None
    if includes(b, a) is None:
        return None
    sb, sa, eb, ea = start(b), start(a), end(b), end(a)
    if sa is not None and sb is not None:
        c = O(sb, sa)
        if c is None:
            return None
        if c <= 0 and b.hi is not None:
            nl, nc = low_after(b)
            return Iv(nl, nc, a.hi, a.hc)
    if ea is not None and eb is not None:
        c = O(eb, ea)
        if c is None:
            return None
        if c >= 0 and b.lo is not None:
            nh, nc = high_before(b)
            return Iv(a.lo, a.lc, nh, nc)
    return None


def greater_high(a, b):
    if a.hi is None and b.hi is None:
        return a.hc and not b.hc
    if b.hi is None:
        return (not b.hc) and closed_max(a)  # a known maximum, written out, wins an unknown (open null) high
    if a.hi is None:
        return a.hc or not closed_max(b)
    ea, eb = end(a), end(b)
    c = O(ea, eb)
    if c is None:
        return False
    return c > 0 or (c == 0 and a.hc and not b.hc)


def collapse(ivs):
    """collapse without per over numbers: the groups of intervals that overlap or meet."""
    def key(iv):
        return (0, Dc(0)) if iv.lo is None else (1, None)

    # order by the starting point, a null low first, then by the bounds as written
    def sort_key(iv):
        if iv.lo is None:
            # a closed null low is the minimum, a known point and the lowest; an open null is unknown
            h = end(iv) if iv.hi is not None else None
            hb = h.val * UNITS.get(h.unit, ("", Dc(1)))[1] if h is not None and h.kind in ("int", "long", "dec", "qty") else None
            return (0, Dc(0), 0 if iv.lc else 1, 1 if hb is None else 0, hb if hb is not None else Dc(0), 0 if iv.hc else 1)
        s = start(iv)
        base = s.val * UNITS.get(s.unit, ("", Dc(1)))[1] if s is not None and s.kind in ("int", "long", "dec", "qty") else Dc(0)
        return (1, base, 0 if iv.lc else 1, 0, Dc(0), 0)

    seq = sorted([i for i in ivs], key=sort_key)

    def group_of(iv):
        return {"iv": Iv(iv.lo, iv.lc, iv.hi, iv.hc), "reach": end(iv) if iv.hi is not None else None, "unb": closed_max(iv), "gstart": start(iv)}

    def joins(g, iv):
        # contact has to be proven: an unknown low (an open null) or an unknown high proves neither overlap nor meets
        known = g["reach"] if g["reach"] is not None else g["gstart"]
        if not (g["unb"] or known is not None):
            return False
        last = g["iv"]
        span = Iv(last.lo, last.lc, None if g["unb"] else known, True)
        return overlaps(span, iv) is True or meets(span, iv) is True or meets(iv, span) is True

    def absorb(g, h):
        if (h["iv"].lo is None and g["iv"].lo is not None and h["iv"].lc) or (h["iv"].lo is not None and g["iv"].lo is not None and O(start(h["iv"]), start(g["iv"])) == -1):
            g["iv"].lo, g["iv"].lc, g["gstart"] = h["iv"].lo, h["iv"].lc, h["gstart"]  # the lesser starting point
        if g["iv"].lo is None and not g["iv"].lc and h["iv"].lo is not None and h["iv"].lc and written_extreme(h["iv"].lo, False):
            # the minimum written out is a known low and wins an unknown one (an open null), as in union
            g["iv"].lo, g["iv"].lc, g["gstart"] = h["iv"].lo, h["iv"].lc, h["gstart"]
        if greater_high(h["iv"], g["iv"]):
            g["iv"].hi, g["iv"].hc = h["iv"].hi, h["iv"].hc
        if g["gstart"] is None:
            g["gstart"] = h["gstart"]
        if h["unb"]:
            g["unb"] = True
        elif h["reach"] is not None and (g["reach"] is None or O(h["reach"], g["reach"]) == 1):
            g["reach"] = h["reach"]

    groups = [group_of(seq[0])]
    for iv in seq[1:]:
        if joins(groups[-1], iv):
            absorb(groups[-1], group_of(iv))
        else:
            groups.append(group_of(iv))
    return [g["iv"] for g in groups]


# ---------------------------------------------------------------------- enumeration


class Grid:
    """A finite set of points a kind of number can take, in order."""

    def __init__(self, kind, values, adjacent=True, scaled=False):
        # values: sorted list of Decimals. adjacent: two consecutive points meet (a lattice that is the
        # step of the type); scaled: a Quantity is read in the base unit of its dimension, the values being in it.
        self.kind, self.values, self.adjacent, self.scaled = kind, values, adjacent, scaled


def points_of(iv, grid):
    """The points of the grid the interval includes, or None where it has an unknown bound."""
    if (iv.lo is None and not iv.lc) or (iv.hi is None and not iv.hc):
        return None
    def val(p):
        return p.val * UNITS[p.unit][1] if grid.scaled and p.kind == "qty" else p.val

    out = []
    for v in grid.values:
        if iv.lo is not None:
            if v < val(iv.lo) or (v == val(iv.lo) and not iv.lc):
                continue
        if iv.hi is not None:
            if v > val(iv.hi) or (v == val(iv.hi) and not iv.hc):
                continue
        out.append(v)
    return out


def contiguous(pts, grid):
    if not pts:
        return False
    idx = [grid.values.index(p) for p in pts]
    return idx == list(range(idx[0], idx[0] + len(idx)))


def enum_answers(op, a, b, grid):
    """The answer by set operations: bool, 'null', or a (first, last) pair of grid values."""
    A, B = points_of(a, grid), points_of(b, grid)
    if A is None or B is None or not A or not B:
        return None
    sa, sb = set(A), set(B)
    overlap = bool(sa & sb)
    if op == "overlaps":
        return overlap
    if op == "overlaps before":
        return overlap and A[0] < B[0]
    if op == "overlaps after":
        return overlap and A[-1] > B[-1]
    if op == "intersect":
        return ("pts", min(sa & sb), max(sa & sb)) if overlap else "null"
    idx = grid.values.index
    adj = grid.adjacent and (idx(A[-1]) + 1 == idx(B[0]) or idx(B[-1]) + 1 == idx(A[0]))
    if op == "except" and not grid.adjacent:
        return None  # a dense set: what is left of an interval is not one the grid can write
    if op == "union":
        if not (overlap or adj):
            return "null"
        u = sa | sb
        return ("pts", min(u), max(u))
    if op == "except":
        d = sa - sb
        if not d or not contiguous(sorted(d), grid):
            return "null"
        return ("pts", min(d), max(d))
    return None


# ------------------------------------------------------------------------- the rows

rows = []  # (expression, oracle) where oracle is a dict or None
seen = set()


def add(expr, oracle=None, family=None, ivs=None, op=None, grid=None):
    if expr in seen:
        return
    seen.add(expr)
    rows.append({"expr": expr, "oracle": oracle, "family": family, "ivs": ivs, "op": op, "grid": grid})


OPS = ["overlaps", "overlaps before", "overlaps after", "union", "intersect", "except"]


def oracle_of(op, a, b):
    if op == "overlaps":
        return ("bool", overlaps(a, b))
    if op == "overlaps before":
        return ("bool", overlaps_dir(a, b, False))
    if op == "overlaps after":
        return ("bool", overlaps_dir(a, b, True))
    fn = {"union": union, "intersect": intersect, "except": except_}[op]
    r = fn(a, b)
    return ("iv", r)


def valid(iv):
    """An interval whose starting point is not after its ending point, the two being orderable (Author's Guide, Interval Values)."""
    if iv.lo is not None and iv.hi is not None:
        c = order(iv.lo, iv.hi)
        if c is None or c > 0:
            return False
        s, e = start(iv), end(iv)
        if s is None or e is None:
            return False
        c = order(s, e)
        return c is not None and c <= 0
    return True


def promote(ivs):
    """The intervals with every Integer or Long bound read as a Decimal where any bound is one (Implicit
    Conversions): the step of an open bound depends on the type, so the promotion comes first."""
    if not any(p is not None and p.kind == "dec" for i in ivs for p in (i.lo, i.hi)):
        return ivs

    def up(p):
        if p is not None and p.kind in ("int", "long"):
            return P("dec", p.val, lit=fmt_dec(p.val))
        return p

    return [Iv(up(i.lo), i.lc, up(i.hi), i.hc) for i in ivs]


def add_pair(op, a, b, family, grid=None):
    if not (valid(a) and valid(b)):
        return
    pa, pb = promote([a, b])
    add(f"{a.cql()} {op} {b.cql()}", oracle_of(op, pa, pb), family, (a, b), op, grid)


def deferred_collapse(ivs):
    """The list shapes that collapse does not promise in plan 034 (backlog 1c71): an open null low among
    three or more intervals, or quantities of units that cannot be compared among three or more. The sweep
    over the order of the lows can leave two groups that are one there, and the oracle does not assert it."""
    if len(ivs) < 3:
        return False
    if any(i.lo is None and not i.lc for i in ivs):
        return True
    dims = {UNITS.get(p.unit, (p.unit, Dc(1)))[0] for i in ivs for p in (i.lo, i.hi) if p is not None and p.kind == "qty"}
    return len(dims) > 1


def add_collapse(ivs, family):
    if deferred_collapse(ivs):
        return
    # An interval with both bounds null is left out of the lists: collapse drops it as it
    # does a null element, a defect that is not this plan's.
    if not all(valid(i) and (i.lo is not None or i.hi is not None) for i in ivs):
        return
    expr = "collapse { " + ", ".join(i.cql() for i in ivs) + " }"
    add(expr, ("list", collapse(promote(ivs))), family, tuple(ivs), "collapse")


def mk(kind, text, unit=None):
    return num(kind, text, unit)


def interval_pool(values, nulls, rng, n, kind_of=None):
    """n random intervals over the values (a list of points sorted ascending), with null bounds if nulls."""
    out = []
    while len(out) < n:
        i = rng.randrange(len(values))
        j = rng.randrange(i, len(values))
        lo, hi = values[i], values[j]
        if nulls and rng.random() < 0.12:
            lo = None
        if nulls and rng.random() < 0.12:
            hi = None
        lc, hc = rng.random() < 0.5, rng.random() < 0.5
        if lo is not None and hi is not None and i == j and not (lc and hc):
            lc = hc = True
        if lo is None and hi is None and not (lc or hc):
            continue
        out.append(Iv(lo, lc, hi, hc))
    return out


def pairs_of(pool, rng, n):
    for _ in range(n):
        yield rng.choice(pool), rng.choice(pool)


SHARE = 0.6  # of the pairs each family draws


def numeric_family(name, values, nulls, seed, n_pairs, n_pool=30, collapse_n=18, ops=OPS, grid=None):
    rng = random.Random(seed)
    n_pairs = max(6, int(n_pairs * SHARE))
    collapse_n = int(collapse_n * SHARE)
    pool = interval_pool(values, nulls, rng, n_pool)
    for a, b in pairs_of(pool, rng, n_pairs):
        for op in ops:
            add_pair(op, a, b, name, grid)
    for _ in range(collapse_n):
        k = rng.choice((2, 2, 3))
        add_collapse([rng.choice(pool) for _ in range(k)], name)


def dec_values(base, count):
    return [mk("dec", fmt_dec(Dc(base) + STEP * k)) for k in range(count)]


def build():
    # Integer: a window, and the edge of the 32 bits.
    ints = [mk("int", str(v)) for v in range(1, 9)]
    numeric_family("int", ints, True, 11, 40, grid=Grid("int", [Dc(v) for v in range(-1, 12)]))
    edge_ints = [mk("int", str(v)) for v in (INT_MIN, INT_MIN + 1, 0, INT_MAX - 1, INT_MAX)]
    numeric_family("intedge", edge_ints, True, 12, 18, n_pool=14, collapse_n=6)
    longs = [mk("long", str(v)) for v in range(1, 9)]
    numeric_family("long", longs, True, 13, 25, n_pool=20, collapse_n=8)
    edge_longs = [mk("long", str(v)) for v in (-LONG_MAX, 0, LONG_MAX - 1, LONG_MAX)]
    numeric_family("longedge", edge_longs, True, 14, 12, n_pool=10, collapse_n=4)
    # Decimal: the 1e-8 neighbours of 1.0 and 2.0, and plain values.
    near = dec_values("1.0", 8)
    numeric_family("decnear", near, True, 15, 40, grid=Grid("dec", [Dc("1.0") + STEP * k for k in range(-1, 10)]))
    plain = [mk("dec", f"{v}.0") for v in range(1, 7)]
    numeric_family("dec", plain, True, 16, 25, n_pool=22, collapse_n=10)
    wide = [mk("dec", "1.0"), mk("dec", "1.00000001"), mk("dec", "1.99999999"), mk("dec", "2.0"), mk("dec", "2.00000001"), mk("dec", "3.0")]
    numeric_family("decwide", wide, True, 17, 25, n_pool=22, collapse_n=10)
    # Integer bounds next to Decimal ones, open or closed: the Integer interval is a Decimal one
    # before the step (Implicit Conversions), so [1, 5) next to [4.5, 4.8] overlaps. A window of
    # the 1e-8 grid around 1 holds the enumeration (the Integer bounds 0 and 2 are past it).
    near_grid = Grid("dec", [Dc("1.0") + STEP * k for k in range(-4, 8)])
    ints_near = [mk("int", v) for v in ("0", "1", "2")]
    decs_near = [mk("dec", fmt_dec(Dc("1.0") + STEP * k)) for k in range(-2, 5)]
    rng = random.Random(41)
    for _ in range(26):
        ia = sorted(rng.sample(ints_near, 2), key=lambda p: p.val)
        db = sorted(rng.sample(decs_near, 2), key=lambda p: p.val)
        a = Iv(ia[0], rng.random() < 0.5, ia[1], rng.random() < 0.5)
        b = Iv(db[0], rng.random() < 0.5, db[1], rng.random() < 0.5)
        for first, second in ((a, b), (b, a)):
            for op in OPS:
                add_pair(op, first, second, "intdecnear", near_grid)
    # The top of the types, with closed and open null bounds: the grid ends at the maximum.
    top_longs = [mk("long", str(LONG_MAX - k)) for k in range(5, -1, -1)]
    numeric_family("longtop", top_longs, True, 42, 30, n_pool=22, collapse_n=0, ops=[o for o in OPS if o != "except"], grid=Grid("long", [Dc(LONG_MAX - k) for k in range(8, -1, -1)]))
    top_decs = [mk("dec", fmt_dec(DEC_MAX - STEP * k)) for k in range(5, -1, -1)]
    numeric_family("dectop", top_decs, True, 43, 30, n_pool=22, collapse_n=0, ops=[o for o in OPS if o != "except"], grid=Grid("dec", [DEC_MAX - STEP * k for k in range(8, -1, -1)]))
    # Integer bounds next to Decimal ones, closed ones only (the older pairs over a wider range).
    mixed = []
    rng = random.Random(18)
    for _ in range(30):
        a_vals = sorted(rng.sample(range(1, 7), 2))
        b_vals = sorted(rng.sample(range(1, 7), 2))
        a = Iv(mk("int", str(a_vals[0])), True, mk("int", str(a_vals[1])), True)
        b = Iv(mk("dec", f"{b_vals[0]}.0"), rng.random() < 0.5, mk("dec", f"{b_vals[1]}.0"), rng.random() < 0.5)
        mixed.append((a, b))
    for a, b in mixed:
        for op in OPS:
            add_pair(op, a, b, "intdec")
    # Quantity: one unit, 1e-8 neighbours.
    qn = [mk("qty", fmt_dec(Dc("1.0") + STEP * k), "mg") for k in range(6)] + [mk("qty", "2.0", "mg"), mk("qty", "3", "mg")]
    numeric_family("qty", qn, True, 19, 30, n_pool=24, collapse_n=10)
    qnear = [mk("qty", fmt_dec(Dc("1.0") + STEP * k), "mg") for k in range(-1, 6)]
    numeric_family("qtynear", qnear, False, 44, 30, n_pool=22, collapse_n=0, grid=Grid("dec", [Dc("1.0") + STEP * k for k in range(-3, 9)]))
    # convertible units: 1 g = 1000 mg, 1 m = 100 cm
    qg = [mk("qty", "1", "g"), mk("qty", "1000", "mg"), mk("qty", "2", "g"), mk("qty", "2000", "mg"), mk("qty", "999.99999999", "mg"), mk("qty", "500", "mg"), mk("qty", "3", "g")]
    qg.sort(key=lambda p: p.val * UNITS[p.unit][1])
    numeric_family("qtyconv", qg, True, 20, 35, n_pool=26, collapse_n=10)
    qc = [mk("qty", "1", "m"), mk("qty", "100", "cm"), mk("qty", "2", "m"), mk("qty", "199.99999999", "cm"), mk("qty", "250", "cm"), mk("qty", "3", "m")]
    qc.sort(key=lambda p: p.val * UNITS[p.unit][1])
    numeric_family("qtyconv2", qc, False, 21, 20, n_pool=16, collapse_n=6)
    # convertible units on a dense grid of the half grams (closed bounds, written in g or in mg): the
    # enumeration reads every quantity in grams, and no two consecutive points meet.
    rng = random.Random(23)
    half = [Dc("0.5") * k for k in range(0, 10)]

    def conv_bound(k):
        grams = Dc("0.5") * k
        if rng.random() < 0.5:
            return mk("qty", fmt_dec(grams), "g")
        return mk("qty", str(int(grams * 1000)), "mg")

    conv_grid = Grid("dec", half, adjacent=False, scaled=True)
    for _ in range(40):
        i = rng.randrange(1, 7)
        j = rng.randrange(i, 8)
        a = Iv(conv_bound(i), True, conv_bound(j), True)
        i = rng.randrange(1, 7)
        j = rng.randrange(i, 8)
        b = Iv(conv_bound(i), True, conv_bound(j), True)
        for op in OPS:
            add_pair(op, a, b, "qtyconvgrid", conv_grid)
    # every order of a list of convertible units (the incomparable ones are deferred, 1c71)
    g = lambda lo, hi, u: Iv(mk("qty", lo, u), True, mk("qty", hi, u), True)  # noqa: E731
    for lst in (
        [g("1", "2", "g"), g("1500", "3000", "mg"), g("5", "6", "g")],
    ):
        for perm in itertools.permutations(lst):
            add_collapse(list(perm), "qtyorders")
    # incompatible units: every comparison across them is unknown.
    qi = [mk("qty", "1", "mg"), mk("qty", "2", "mg"), mk("qty", "1", "s"), mk("qty", "2", "s")]
    rng = random.Random(22)
    for _ in range(14):
        a = Iv(mk("qty", "1", "mg"), rng.random() < 0.5, mk("qty", rng.choice(["2", "3"]), "mg"), rng.random() < 0.5)
        b = Iv(mk("qty", "1", "s"), rng.random() < 0.5, mk("qty", rng.choice(["2", "3"]), "s"), rng.random() < 0.5)
        for op in OPS:
            add_pair(op, a, b, "qtyincompat")
    # Date: years, months and days.
    dates = [temporal("date", c) for c in ([2020], [2020, 1], [2020, 1, 1], [2020, 1, 2], [2020, 1, 3], [2020, 1, 10], [2020, 2], [2020, 2, 1], [2020, 3], [2021], [2021, 1, 1])]
    dates_day = [temporal("date", [2020, 1, d]) for d in range(1, 9)]
    dates_month = [temporal("date", [2020, m]) for m in range(1, 7)]
    dates_year = [temporal("date", [y]) for y in range(2018, 2024)]
    for nm, vals, seed, np_ in (("dateday", dates_day, 31, 30), ("datemonth", dates_month, 32, 20), ("dateyear", dates_year, 33, 20), ("datemixed", dates, 34, 40)):
        rng = random.Random(seed)
        pool = interval_pool(vals if nm != "datemixed" else sorted(vals, key=lambda p: pad_key(p)), True, rng, 24) if nm != "datemixed" else mixed_precision_pool(vals, rng, 26)
        for a, b in pairs_of(pool, rng, max(6, int(np_ * SHARE))):
            for op in OPS:
                add_pair(op, a, b, nm)
    # DateTime: hours to milliseconds.
    dts_s = [temporal("dt", [2020, 1, 1, 10, 0, s]) for s in (0, 1, 2, 3, 30, 59)]
    dts_ms = [temporal("dt", [2020, 1, 1, 10, 0, 0, ms]) for ms in (0, 1, 2, 998, 999)]
    dts_h = [temporal("dt", [2020, 1, 1, h]) for h in (9, 10, 11, 12)]
    dts_mix = [temporal("dt", c) for c in ([2020, 1, 1, 10], [2020, 1, 1, 10, 30], [2020, 1, 1, 10, 30, 0], [2020, 1, 1, 10, 30, 0, 0], [2020, 1, 1, 10, 30, 0, 1], [2020, 1, 1, 10, 30, 1], [2020, 1, 1, 10, 31], [2020, 1, 1, 11], [2020, 1, 2], [2020, 1, 1])]
    for nm, vals, seed, np_ in (("dtsecond", dts_s, 41, 24), ("dtms", dts_ms, 42, 24), ("dthour", dts_h, 43, 16), ("dtmixed", dts_mix, 44, 40)):
        rng = random.Random(seed)
        pool = mixed_precision_pool(vals, rng, 26) if nm == "dtmixed" else interval_pool(sorted(vals, key=pad_key), True, rng, 22)
        for a, b in pairs_of(pool, rng, max(6, int(np_ * SHARE))):
            for op in OPS:
                add_pair(op, a, b, nm)
    # Time: minutes, seconds and milliseconds, and the ones that meet at two precisions.
    tms = [temporal("time", [10, 0, 0, 0]), temporal("time", [10, 0, 0, 1]), temporal("time", [10, 29, 59, 999]), temporal("time", [10, 30, 0, 0]), temporal("time", [10, 30, 0, 1]), temporal("time", [11, 0, 0, 0])]
    tss = [temporal("time", [10, 0, 0]), temporal("time", [10, 0, 1]), temporal("time", [10, 29, 59]), temporal("time", [10, 30, 0]), temporal("time", [10, 30, 1]), temporal("time", [11, 0, 0])]
    tmin = [temporal("time", [10, 0]), temporal("time", [10, 1]), temporal("time", [10, 29]), temporal("time", [10, 30]), temporal("time", [10, 31]), temporal("time", [11, 0])]
    tmix = tms[:2] + tss[1:4] + tmin[1:5] + [temporal("time", [10])]
    for nm, vals, seed, np_ in (("timems", tms, 51, 18), ("timesec", tss, 52, 18), ("timemin", tmin, 53, 18), ("timemixed", tmix, 54, 40)):
        rng = random.Random(seed)
        pool = mixed_precision_pool(vals, rng, 26) if nm == "timemixed" else interval_pool(sorted(vals, key=pad_key), True, rng, 20)
        for a, b in pairs_of(pool, rng, max(6, int(np_ * SHARE))):
            for op in OPS:
                add_pair(op, a, b, nm)
    # The pairs of the plan: closed, open and unknown bounds, one by one.
    plan_rows()


def pad_key(p):
    return pad(p) if is_temporal(p) else (p.val,)


def mixed_precision_pool(vals, rng, n):
    """Intervals whose two bounds are of different precisions, over values that are not sorted by precision."""
    out = []
    while len(out) < n:
        x, y = rng.choice(vals), rng.choice(vals)
        cx, cy = O(x, y), O(y, x)
        if cx is None:
            # cannot be ordered: take them as they come
            lo, hi = x, y
        elif cx <= 0:
            lo, hi = x, y
        else:
            lo, hi = y, x
        if rng.random() < 0.1:
            lo = None
        if rng.random() < 0.1:
            hi = None
        lc, hc = rng.random() < 0.5, rng.random() < 0.5
        if lo is None and hi is None and not (lc or hc):
            continue
        out.append(Iv(lo, lc, hi, hc))
    return out


def plan_rows():
    """The rows of the plan's table, in the order of the probes, and their neighbours."""
    I = lambda t: mk("int", str(t))  # noqa: E731
    f = lambda t: mk("dec", t)  # noqa: E731
    ivs = [
        (Iv(I(1), True, I(5), False), Iv(I(4), False, I(10), True)),
        (Iv(I(1), False, I(10), True), Iv(I(1), True, I(5), True)),
        (Iv(I(5), True, I(10), False), Iv(I(1), True, I(10), True)),
        (Iv(I(1), True, mk("int", str(INT_MAX)), False), Iv(mk("int", str(INT_MAX - 1)), False, mk("int", str(INT_MAX)), True)),
        (Iv(f("1.0"), True, f("2.0"), False), Iv(f("1.99999999"), False, f("3.0"), True)),
        (Iv(I(1), False, I(5), False), Iv(I(4), False, I(10), False)),
        (Iv(I(1), True, I(5), False), Iv(I(4), False, None, True)),
        (Iv(I(1), True, I(5), False), Iv(I(4), False, None, False)),
        (Iv(None, False, I(5), True), Iv(I(4), True, I(6), True)),
        (Iv(None, False, I(5), True), Iv(I(1), True, I(3), True)),
        (Iv(None, False, I(5), True), Iv(I(10), True, I(12), True)),
        (Iv(I(1), True, I(10), True), Iv(I(5), True, None, False)),
        (Iv(I(1), True, I(10), True), Iv(I(5), True, None, True)),
        (Iv(I(1), True, I(10), True), Iv(None, True, I(5), True)),
        (Iv(None, True, None, True), Iv(I(1), True, I(10), True)),
        (Iv(None, False, None, False), Iv(I(1), True, I(10), True)),
    ]
    for a, b in ivs:
        for op in OPS:
            add_pair(op, a, b, "plan")
            add_pair(op, b, a, "plan")
    # collapse: the open null high is unknown, the known reach joins
    c = lambda lo, hi, lc=True, hc=True: Iv(f(lo) if lo else None, lc, f(hi) if hi else None, hc)  # noqa: E731
    for lst in (
        [c("1.0", None, True, False), c("10.0", "12.0")],
        [c("10.0", "12.0"), c("1.0", None, True, False)],
        [c("1.0", "10.0"), c("2.0", None, True, False), c("8.0", "12.0")],
        [c("1.0", "10.0"), c("2.0", None, True, False), c("11.0", "12.0")],
        [c("1.0", "10.0"), c("2.0", None, True, False), c("10.00000001", "12.0")],
        [c("1.0", "10.0"), c("2.0", None, True, False), c("10.00000002", "12.0")],
        [c("1.0", None, True, True), c("10.0", "12.0")],
        [c(None, "5.0", True, True), c("6.0", None, True, False)],
        [c("1.0", "5.0"), c("2.0", "6.0", True, False)],
        [c("1.0", "5.0", False, True), c("1.0", "5.0", True, False)],
    ):
        add_collapse(lst, "plan")


# --------------------------------------------------------------- hand rows (no oracle)

HAND = []


def hand(expr, family="hand"):
    add(expr, None, family)


def build_hand():
    # The rows of the hand tests (engine_overlaps_union_test.go; the list is written by it), which
    # the area holds too, with the oracle where there is one.
    import os
    path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "overlapsunion-hand.txt")
    for line in open(path, encoding="utf-8").read().split("\n"):
        if line:
            hand(line, "hand")
    # The ties, written out: the successor of the end of the result in both orders.
    hand("successor of end of (Interval[@T10:00:00, @T10:30:00] union Interval[@T10:00:00, @T10:30:00.000])")
    hand("successor of end of (Interval[@T10:00:00, @T10:30:00.000] union Interval[@T10:00:00, @T10:30:00])")
    hand("predecessor of start of (Interval[@T10:00:00.000, @T10:30:00] union Interval[@T10:00:00, @T10:30:00])")
    hand("predecessor of start of (Interval[@T10:00:00, @T10:30:00] union Interval[@T10:00:00.000, @T10:30:00])")
    hand("successor of end of (Interval[0 'g', 1 'g'] union Interval[0 'mg', 1000 'mg'])")
    hand("successor of end of (Interval[0 'mg', 1000 'mg'] union Interval[0 'g', 1 'g'])")
    # Controls: the phrases with a precision, which this plan does not move (also at fractional offsets).
    for a, b in (
        ("Interval[@2020-01-01T10:00:00Z, @2020-01-10T00:00:00Z]", "Interval[@2020-01-05T00:00:00Z, @2020-01-20T00:00:00Z]"),
        ("Interval[@2020-01-01T10:00:00+05:30, @2020-01-10T00:00:00+05:30]", "Interval[@2020-01-10T00:00:00Z, @2020-01-20T00:00:00Z]"),
        ("Interval[@2020-01-01T10:00:00+05:30, @2020-01-10T20:00:00+05:30]", "Interval[@2020-01-10T10:00:00+05:45, @2020-01-20T00:00:00+05:45]"),
        ("Interval[@2020-01-01, @2020-01-10]", "Interval[@2020-01-10, @2020-01-20]"),
        ("Interval[@2020-01-01, @2020-01-10)", "Interval(@2020-01-09, @2020-01-20]"),
        ("Interval[@2020-01-05T00:00:00Z, @2020-01-20T00:00:00Z]", "Interval(null, @2020-01-10T00:00:00Z]"),
        ("Interval[@2020-01-01T00:00:00Z, @2020-01-10T00:00:00Z]", "Interval[@2020-01-05T00:00:00Z, null)"),
        ("Interval[@2020-01-01T00:00:00Z, null]", "Interval[@2020-03-01T00:00:00Z, @2020-04-01T00:00:00Z]"),
    ):
        for precision in (("day of", "hour of", "month of", "year of") if "T" in a else ("day of", "month of", "year of")):
            for op in ("overlaps", "overlaps before", "overlaps after"):
                hand(f"{a} {op} {precision} {b}", "precision")
    # The nulls: a list that is null, an element that is null, a list of one.
    hand("collapse (null as List<Interval<Integer>>)", "nulls")
    hand("collapse { Interval[1, 5], null }", "nulls")
    hand("collapse { null, Interval[1, 5], Interval[6, 9] }", "nulls")
    hand("collapse { Interval[1, 5] }", "nulls")
    hand("collapse { Interval[1.0, null) }", "nulls")
    hand("collapse { null as Interval<Integer> }", "nulls")
    hand("(null as Interval<Integer>) overlaps Interval[1, 5]", "nulls")
    hand("Interval[1, 5] overlaps (null as Interval<Integer>)", "nulls")
    hand("(null as Interval<Integer>) union Interval[1, 5]", "nulls")
    hand("Interval[1, 5] intersect (null as Interval<Integer>)", "nulls")
    hand("Interval[1, 5] except (null as Interval<Integer>)", "nulls")
    hand("(null as Interval<Integer>) overlaps before Interval[1, 5]", "nulls")


# --------------------------------------------------------------------- verdict parts


def bound_text(p):
    return p.lit if p is not None else "null"


def expected_text(entry):
    kind, val = entry
    if kind == "bool":
        return "null" if val is None else ("true" if val else "false")
    if kind == "iv":
        return "null" if val is None else val.cql()
    return "{" + ", ".join(i.cql() for i in val) + "}"


# canonical forms of an answer, from the engine's or a reference's text
BOUND = r"(?:null|(?:Integer|Long|Decimal) -?[\d.]+L?|Quantity -?[\d.]+ '[^']*'|Date [\d-]+|DateTime [\d\-T:.]+|Time [\d:.]+)"
IVTEXT = re.compile(r"Interval([\[(])(%s), (%s)([\])])$" % (BOUND, BOUND))


def parse_bound(t):
    """A bound as (family, value, unit, type name): numbers by value, temporals by their parts."""
    if t == "null":
        return None
    m = re.match(r"(Integer|Long|Decimal) (-?[\d.]+)L?$", t)
    if m:
        tn = m.group(1)
        if tn == "Long":
            tn = "Integer"  # the snapshot writes a Long as Integer: one integral type
        return ("num", Dc(m.group(2)), None, tn)
    m = re.match(r"Quantity (-?[\d.]+) '([^']*)'$", t)
    if m:
        return ("qty", Dc(m.group(1)), m.group(2), "Quantity")
    m = re.match(r"(Date|DateTime|Time) (.*)$", t)
    return (m.group(1), tuple(int(x) for x in re.split(r"[-T:.]", m.group(2)) if x != ""), None, m.group(1))


def split_top(text):
    items, depth, cur = [], 0, ""
    for ch in text:
        if ch in "[(":
            depth += 1
        elif ch in "])":
            depth -= 1
        if ch == "," and depth == 0:
            items.append(cur.strip())
            cur = ""
        else:
            cur += ch
    if cur.strip():
        items.append(cur.strip())
    return items


def parse_answer(text):
    """An answer text as a comparable value, or the text itself if it is not one of the shapes."""
    text = text.strip()
    m = IVTEXT.match(text)
    if m:
        return ("iv", m.group(1) == "[", parse_bound(m.group(2)), parse_bound(m.group(3)), m.group(4) == "]")
    m = re.match(r"List\[(.*)\]$", text)
    if m:
        return ("list", tuple(parse_answer(i) for i in split_top(m.group(1))))
    return text


def oracle_value(entry):
    kind, val = entry
    if kind == "bool":
        return "null" if val is None else ("Boolean true" if val else "Boolean false")
    if kind == "iv":
        return "null" if val is None else iv_value(val)
    return ("list", tuple(iv_value(i) for i in val))


def point_value(p):
    """A point as the answers read it: its value and its type, so that a bound that changes type
    (a Decimal that comes back as an Integer) is a different answer."""
    if p is None:
        return None
    if p.kind in ("int", "long", "dec"):
        return ("num", p.val, None, "Decimal" if p.kind == "dec" else "Integer")
    if p.kind == "qty":
        return ("qty", p.val, p.unit, "Quantity")
    name = {"date": "Date", "dt": "DateTime", "time": "Time"}[p.kind]
    return (name, p.comps, None, name)


def iv_value(iv):
    return ("iv", iv.lc, point_value(iv.lo), point_value(iv.hi), iv.hc)


def same_value(want, got):
    """Two answers are the same: numbers by value, the rest as written."""
    if want == got:
        return True
    if isinstance(want, tuple) and isinstance(got, tuple) and want[0] == got[0]:
        if want[0] == "list":
            return len(want[1]) == len(got[1]) and all(same_value(a, b) for a, b in zip(want[1], got[1]))
        if want[0] == "iv":
            return want[1] == got[1] and want[4] == got[4] and same_bound(want[2], got[2]) and same_bound(want[3], got[3])
    return False


def same_bound(a, b):
    if a is None or b is None:
        return a is b
    return a[:4] == b[:4]


def parsed_point(b):
    if b is None:
        return None
    fam, v, u, tname = b
    if fam == "num":
        kind = {"Integer": "int", "Long": "long", "Decimal": "dec"}[tname]
        if kind == "int" and not INT_MIN <= v <= INT_MAX:
            kind = "long"  # the snapshot writes a Long as Integer
        return P(kind, v, lit=str(v))
    if fam == "qty":
        return P("qty", v, unit=u, lit=f"{v} '{u}'")
    return temporal({"Date": "date", "DateTime": "dt", "Time": "time"}[fam], list(v))


def parsed_to_iv(x):
    return Iv(parsed_point(x[2]), x[1], parsed_point(x[3]), x[4])


def same_points(x, y):
    """Two interval answers include the same points: the form `=` recognizes."""
    if not (isinstance(x, tuple) and isinstance(y, tuple) and x[0] == "iv" and y[0] == "iv"):
        return False
    try:
        px, py = parsed_to_iv(x), parsed_to_iv(y)
        start(px), end(px), start(py), end(py)
    except (KeyError, ValueError, OverflowError):
        return False  # a bound written in a way this does not read

    def eqp(a, b):
        return (a is None and b is None) or (a is not None and b is not None and O(a, b) == 0)

    return eqp(start(px), start(py)) and eqp(end(px), end(py)) and (px.lo is None) == (py.lo is None) and (px.hi is None) == (py.hi is None)


# ------------------------------------------------------------------------ verdicts

NUM = r"-?\d+(?:\.\d+)?"


def ref_bound(t, hint):
    """A bound of a reference's answer, where the type is not written: read by its shape and the hint."""
    t = re.sub(r"^(Integer|Long|Decimal|Quantity|DateTime|Date|Time) ", "", t.strip())
    if t == "null":
        return None
    # The harness evaluates at -03:00, where the engine writes a DateTime without an offset.
    t = re.sub(r"(\d)-03:00$", r"\1", t)
    m = re.match(r"(%s) '([^']*)'$" % NUM, t)
    if m:
        return ("qty", Dc(m.group(1)), m.group(2), "Quantity")
    if re.match(r"\d{4}-|\d{4}$", t) and ":" not in t or re.match(r"\d{4}-\d\d-\d\dT", t):
        fam = "DateTime" if hint == "dt" else "Date"
        return (fam, tuple(int(x) for x in re.split(r"[-T:.]", t) if x != ""), None, fam)
    if ":" in t:
        fam = "DateTime" if hint == "dt" else "Time"
        return (fam, tuple(int(x) for x in re.split(r"[-T:.]", t) if x != ""), None, fam)
    if re.match(NUM + "$", t):
        tn = "Decimal" if "." in t else ("Integer" if INT_MIN <= int(t) <= INT_MAX else "Long")
        return ("num", Dc(t), None, tn)
    return ("text", t, None, t)


def ref_bound_safe(t, hint):
    try:
        return ref_bound(t, hint)
    except ValueError:
        return ("text", t, None, t)


def ref_answer(text, hint):
    text = text.strip()
    m = re.match(r"Interval([\[(])(.*), (.*)([\])])$", text)
    if m and "{" not in text:
        return ("iv", m.group(1) == "[", ref_bound_safe(m.group(2), hint), ref_bound_safe(m.group(3), hint), m.group(4) == "]")
    m = re.match(r"\{(.*)\}$", text)
    if m:
        return ("list", tuple(ref_answer(i, hint) for i in split_top(m.group(1))))
    return {"true": "Boolean true", "false": "Boolean false"}.get(text, text)


def hint_of(expr):
    if "@T" in expr:
        return "time"
    return "dt" if re.search(r"@\d{4}[-\dT:.]*T", expr) else "date"


def engine_answers(path="testdata/snapshots/overlapsunion.answers.tsv"):
    out = {}
    for line in open(path, encoding="utf-8"):
        n, _, a = line.rstrip("\n").partition("\t")
        out[n] = a
    return out


DEC_EXT = Dc("99999999999999999999.99999999")
INT_EXTREMES = {2147483647, -2147483648}
LONG_EXTREMES = {9223372036854775807, -9223372036854775808}
INT_EXTREME_SEEN = []  # the rows whose reference wrote the extreme of Integer (backlog 1c65)


def is_extreme(b):
    """Whether a bound is the minimum or the maximum of its type (CQL 1.5.3, Minimum and Maximum),
    as the references write it: Integer, Long, Decimal, Quantity (any unit), Date, DateTime, Time."""
    if b is None:
        return False
    fam, v = b[0], b[1]
    if fam == "num":
        return v in (DEC_EXT, -DEC_EXT) or (v == int(v) and int(v) in INT_EXTREMES | LONG_EXTREMES and (INT_EXTREME_SEEN.append(1) or True))
    if fam == "qty":
        return v in (DEC_EXT, -DEC_EXT)
    if fam == "text":
        return bool(re.match(r"(0001-01-01T00:00:00\.000|9999-12-31T23:59:59\.999)", str(v)))
    if fam in ("Date", "DateTime", "Time") and isinstance(v, tuple):
        mins = {"Date": (1, 1, 1), "DateTime": (1, 1, 1, 0, 0, 0, 0), "Time": (0, 0, 0, 0)}[fam]
        maxs = {"Date": (9999, 12, 31), "DateTime": (9999, 12, 31, 23, 59, 59, 999), "Time": (23, 59, 59, 999)}[fam]
        return v[: len(mins)] in (mins, maxs)
    return False


def align_extremes(r, e):
    """The two answers with a closed bound that is the extreme of its type in one and a closed null
    in the other read as the same closed null: the explicit extreme and the null name one point."""
    if isinstance(r, tuple) and isinstance(e, tuple) and r[0] == e[0] == "iv":
        out = []
        for i in (2, 3):
            lo = (r, e)
            closed = (r[1], e[1]) if i == 2 else (r[4], e[4])
            x, y = r[i], e[i]
            if closed[0] and closed[1] and ((x is None and is_extreme(y)) or (y is None and is_extreme(x))):
                x = y = None
            out.append((x, y))
        return (("iv", r[1], out[0][0], out[1][0], r[4]), ("iv", e[1], out[0][1], out[1][1], e[4]))
    return r, e


def same_form(r, e):
    if isinstance(r, tuple) and isinstance(e, tuple) and r[0] == e[0] == "list":
        return len(r[1]) == len(e[1]) and all(same_form(a, b) for a, b in zip(r[1], e[1]))
    r, e = align_extremes(r, e)
    return same_points(r, e)


def pts_text(iv):
    s, e = start(iv), end(iv)
    show = lambda p: "unknown" if p is None else ("the extreme of the type" if p.kind == "ext" or p.lit == "qext" else p.lit)  # noqa: E731
    return f"{show(s)} to {show(e)}"


def op_name(expr):
    for o in ("overlaps before", "overlaps after", "overlaps", "union", "intersect", "except"):
        if f" {o} " in expr and not expr.startswith("collapse"):
            return o
    return "collapse" if expr.startswith("collapse") else None


SPEC_URL = "https://cql.hl7.org/N1A/09-b-cqlreference.html"
SPEC = {
    "overlaps": "Overlaps: \"if the starting or ending point of either interval is in the other, or if the ending point of the first interval is greater than or equal to the starting point of the second interval, and the starting point of the first interval is less than or equal to the ending point of the second interval\"",
    "overlaps before": "Overlaps Before: the overlap \"and starts before it\", by the starting points",
    "overlaps after": "Overlaps After: the overlap \"and ends after it\", by the ending points",
    "union": "Union: \"starts at the earliest starting point in either argument, and ends at the latest [ending] point\"; null if the arguments neither overlap nor meet",
    "intersect": "Intersect: \"the overlapping portion of the two\"; null if they do not overlap",
    "except": "Except: the part of the first that the second does not cover, by the starting and ending points",
    "collapse": "Collapse: \"adjacent intervals within a sorted list are merged if they either overlap or meet\"",
}
REFNAME = {"java": "the Java engine", "js": "cql-execution"}


def ivs_text(ivs):
    return "; ".join(f"{i.cql()} is {pts_text(i)}" for i in ivs)


def has_open_null(ivs):
    return any((i.lo is None and not i.lc) or (i.hi is None and not i.hc) for i in ivs)


def has_qext(ivs):
    return any(((i.lo is None and i.lc and i.hi is not None and i.hi.kind == "qty") or (i.hi is None and i.hc and i.lo is not None and i.lo.kind == "qty")) for i in ivs)


def verdict(name, ref, refans, eng_untyped, eng_typed, row):
    """(class, evidence) of a divergence, or None where it is left for the hand."""
    expr, op, ivs = row["expr"], op_name(row["expr"]), row["ivs"]
    hint = hint_of(expr)
    want = row["oracle"]
    if re.search(r"Interval[\[(]null, null[\])]", expr) and not refans.startswith("error"):
        expected = null_null_expected(expr)
        note = "" if expected == refans else f"; {REFNAME[ref]}'s {refans[:60]} is not it either"
        return ("own defect", f"own defect: `{expr}` has an `Interval[null, null]` literal, which the evaluator reads as null (eval/evaluator.go, pre-existing; plan 034, out of scope), so the engine answers from a null operand, where the bounds are the minimum and the maximum of the type (CQL 1.5.3 ({SPEC_URL}), Start and End) and the Start/End oracle gives {expected}{note}", expected)
    E = parse_answer(eng_typed)
    if want is not None and not same_value(oracle_value(want), E) and not (len(dimensions(ivs)) > 1 and same_multiset(oracle_value(want), E)):
        return None  # an own defect, decided by hand
    who = REFNAME[ref]
    if ivs is None:
        return hand_verdict(name, ref, refans, eng_untyped, eng_typed, expr, who, hint, op)
    pts = ivs_text(ivs)
    where = f"CQL 1.5.3 ({SPEC_URL}), {SPEC[op]}"
    if refans.startswith("error"):
        msg = re.sub(r"\s+", " ", refans.replace("\\n", " ").replace("\\t", " "))[:120]
        return ("reference defect", f"reference defect: {who} fails on `{expr}` with \"{msg}\", where the answer is {eng_untyped}; by Start and End {pts}; {where}")
    R = ref_answer(refans, hint)
    if same_form(R, parse_answer(eng_typed)) or (isinstance(R, tuple) and R[0] == "list" and same_form(R, E)):
        return ("deliberate", f"deliberate: the same {'intervals' if op == 'collapse' else 'interval'}, written otherwise: its starting and ending points are the same as the engine's ({pts}), and `=` decides intervals by them (CQL 1.5.3, Equal for intervals); the result keeps the bounds as written of the interval that wins, and on a tie the closed one, then the finer precision, then the finer unit (plan 034, D1); {who} writes it as the closed interval next to it or takes the other operand; decided in {ANNEX}, which names this row")
    if has_qext(ivs) and (E == "null" or op in ("overlaps", "overlaps before", "overlaps after")):
        return ("deliberate", f"deliberate: a closed null bound of a Quantity interval is the minimum or the maximum Quantity, whose unit is the default one (CQL 1.5.3, Minimum and Maximum, Start and End), and no Quantity of another unit can be ordered against it, so the points are unknown; decided in {ANNEX} (plan 032, closed null points), which names this row")
    if op == "union" and len(ivs) == 2:
        a, b = ivs
        if meets(a, b) != meets(b, a) and E != "null":
            return ("deliberate", f"deliberate: `meets` is not symmetric with seconds against milliseconds (the successor of 10:29:59.999 is 10:30:00.000, the predecessor of 10:30:00 is 10:29:59), and union joins when either order meets (plan 034, D3: {pts}); decided in {ANNEX}, which names this row")
        if has_open_null(ivs) and isinstance(E, tuple) and ((E[2] is None and not E[1]) or (E[3] is None and not E[4])):
            return ("deliberate", f"deliberate: an open null bound is unknown and a union keeps it as null (plan 034, D2: {pts}); the Java engine answers null where an unknown bound is part of it, and cql-execution keeps it; decided in {ANNEX}, which names this row")
    if op in ("union", "intersect") and E == "null" and len(ivs) == 2 and overlaps(*ivs) is True:
        return ("deliberate", f"deliberate: two points of the result cannot be ordered ({pts}), and then there is no interval to give: null (plan 034, D1); decided in {ANNEX}, which names this row")
    if want is not None and row["family"] and (row["grid"] is not None):
        tail = "; confirmed by enumerating the points of both intervals"
    else:
        tail = ""
    return ("reference defect", f"reference defect: {who} answers {refans[:100]} to `{expr}`, where {where}: by Start and End {pts}, and the answer is {eng_untyped}{tail}")


def lit_point(text):
    """A literal of an operand written in the rows with a null bound: null, a number, a Date."""
    text = text.strip()
    if text == "null":
        return None
    if re.match(r"-?\d+L$", text):
        return num("long", text[:-1])
    if re.match(r"-?\d+$", text):
        return num("int", text)
    if re.match(r"-?\d+\.\d+$", text):
        return num("dec", text)
    m = re.match(r"@(\d{4})(?:-(\d\d))?(?:-(\d\d))?$", text)
    if m:
        return temporal("date", [int(g) for g in m.groups() if g])
    raise ValueError(text)


def written_ext(sign):
    """The extreme of a type, written as the closed null bound it stands for."""
    p = ext(sign)
    p.lit = "null"
    return p


def null_null_expected(expr):
    """The answer of `A op B` with an Interval[null, null] operand, by the Start/End oracle (the
    interval is the minimum to the maximum of the type), as the text of the answer."""
    m = re.match(r"^(Interval[\[(][^,]+, [^\])]+[\])]) (overlaps before|overlaps after|overlaps|union|intersect|except) (Interval[\[(][^,]+, [^\])]+[\])])$", expr)
    ivs = []
    for t in (m.group(1), m.group(3)):
        mm = re.match(r"Interval([\[(])([^,]+), ([^\])]+)([\])])$", t)
        lo, hi = lit_point(mm.group(2)), lit_point(mm.group(3))
        lc, hc = mm.group(1) == "[", mm.group(4) == "]"
        # a closed null bound is the minimum or the maximum of the type: a point, which is known
        ivs.append(Iv(written_ext(-1) if lo is None and lc else lo, lc, written_ext(1) if hi is None and hc else hi, hc))
    kind, val = oracle_of(m.group(2), ivs[0], ivs[1])
    if kind == "bool":
        return "null" if val is None else ("true" if val else "false")
    if val is None:
        return "null"
    return val.cql()


def hand_verdict(name, ref, refans, eng_untyped, eng_typed, expr, who, hint, op):
    if not expr.startswith(("successor", "predecessor")) and not refans.startswith("error") and op in ("union", "intersect", "except", "collapse"):
        R = ref_answer(refans, hint)
        if same_form(R, parse_answer(eng_typed)):
            return ("deliberate", f"deliberate: the same {'intervals' if op == 'collapse' else 'interval'}, written otherwise: the starting and ending points are the same as the engine's, and `=` decides intervals by them (CQL 1.5.3, Equal for intervals); the result keeps the bounds as written of the interval that wins, and on a tie the closed one, then the finer precision, then the finer unit (plan 034, D1); {who} writes the closed form or takes the other operand; decided in {ANNEX}, which names this row")
        if op == "union" and refans == "null" and "@T" in expr:
            return ("deliberate", f"deliberate: `meets` is not symmetric with seconds against milliseconds (the successor of 10:29:59.999 is 10:30:00.000, the predecessor of 10:30:00 is 10:29:59), and union joins when either order meets (plan 034, D3); {who} answers null; decided in {ANNEX}, which names this row")
    return hand_verdict_rest(name, ref, refans, eng_untyped, expr)


def hand_verdict_rest(name, ref, refans, eng_untyped, expr):
    who = REFNAME[ref]
    spec = f"CQL 1.5.3 ({SPEC_URL})"
    note = f"decided in {ANNEX}, which names this row"
    ans = f"{who} answers {refans[:90]} to `{expr}`, where the engine answers {eng_untyped}"
    if ref == "js" and "minimum Long" in expr and "Minimum not supported" in refans:
        return ("reference defect", f"reference defect: {ans}; `minimum Long` is the minimum of the type, which a closed null low stands for ({spec}, Minimum), and cql-execution does not evaluate it")
    if ref == "java" and " overlaps " in expr and re.fullmatch(r"Interval\(null, (\S+)\] overlaps Interval\(null, \1\]", expr) and refans == "null":
        return ("deliberate", f"deliberate: the known closed end of an interval is a point of it whatever its unknown (open null) low is, and the same end is a point of the other interval, so the two overlap (plan 034, review round 3; `Interval(null, 4.0] contains 4.0` is true, and main answers true); {ans}; {note}")
    if "99999999999999999999.99999999 'mg'" in expr:
        # A maximum Decimal written in mg is not the maximum of the Quantity type, whose unit is 1: a
        # known point like any other, and the open null high next to it stays unknown (plan 034, D2).
        if refans.startswith("error"):
            msg = re.sub(r"\s+", " ", refans.replace("\\n", " ").replace("\\t", " "))[:100]
            return ("reference defect", f"reference defect: {who} fails on `{expr}` with \"{msg}\", where the answer is {eng_untyped}: the end of the interval is the open null high, unknown ({spec}, Start and End; plan 034, D2)")
        return ("deliberate", f"deliberate: a maximum Decimal written in mg is a Quantity of that unit, not the extreme of the type (the extreme is the one of the unit 1: {spec}, Maximum), so it does not win the open null high, which is unknown and stays null (plan 034, D2, round 2 of the review); {ans}; {note}")
    if " meets " in expr and ref == "js" and re.search(r"Interval[\[(]\d+, \d+[\])]", expr) and re.search(r"\d+\.\d+", expr):
        return ("reference defect", f"reference defect: {ans}; an Integer interval next to a Decimal one is a Decimal one before its point is stepped (Implicit Conversions, {spec}), so Interval[5, 6] starts at 5.0, its predecessor is 4.99999999 and it does not meet an interval that ends at 4.0")
    if expr.startswith(("successor of", "predecessor of")) and ref == "js":
        # A step of a Quantity is the smallest increment of its type, 1e-8 (CQL 1.5.3, Successor and
        # Predecessor). Where cql-execution chose the same unit as the engine and only the answer
        # differs, it stepped by 1: its defect, and not a choice of the unit (plan 034, round 2).
        mr = re.match(r"(-?[\d.]+) '([^']*)'$", refans.strip())
        me = re.match(r"(-?[\d.]+) '([^']*)'$", eng_untyped.strip())
        if mr and me and mr.group(2) == me.group(2) and abs(Dc(mr.group(1)) - Dc(me.group(1))) == 1 - STEP:
            # the step is 1 and not 1e-8: the answers differ by 1 - 1e-8 (a successor or a predecessor)
            return ("reference defect", f"reference defect: {ans}; both answer in {me.group(2)}, so the unit is not what differs: cql-execution's successor and predecessor of a Quantity step by 1, and not by the smallest increment 1e-8 ({spec}, Successor and Predecessor)")
    if "'[degF]'" in expr and " union " in expr:
        if ref == "java":
            return ("reference defect", f"reference defect: {ans}; the two intervals are the same range (273.15 K is 32 [degF] and 373.15 K is 212 [degF]), so they overlap and the union is an interval ({spec}, Union)")
        return ("deliberate", f"deliberate: on equal points the result takes the finer unit, and a degree Fahrenheit is a smaller step than a kelvin (its scale, not the offset of the two scales), so the bounds are those of [degF] (plan 034, D1, tie rule); {ans}; {note}")
    if ref == "js" and " overlaps " in expr and re.search(r"Interval[\[(]\d+, \d+[\])]", expr) and re.search(r"\d+\.\d+", expr):
        return ("reference defect", f"reference defect: {ans}; an Integer interval next to a Decimal one is a Decimal one before its open bound is stepped (Implicit Conversions, {spec}), so Interval[1, 5) ends at 4.99999999 and the pair overlaps")
    if ref == "js" and " union " in expr and re.search(r"Interval[\[(]\d+, \d+[\])]", expr) and re.search(r"\d+\.\d+", expr):
        return ("reference defect", f"reference defect: {ans}; Interval[5, 6] is Interval[5.0, 6.0] next to a Decimal interval, which ends at 4.0 and does not meet it or overlap it, so the union is null ({spec}, Union)")
    if ref == "js" and expr.startswith("Count(collapse") and "(null," in expr:
        return ("reference defect", f"reference defect: {ans}; an open null low is unknown, so whether the two intervals overlap or meet is unknown and Collapse keeps them apart ({spec}, Collapse)")
    if ref == "js" and " union " in expr and "99999999999999999999.99999999" in expr:
        return ("reference defect", f"reference defect: {ans}; the known extreme is written out and wins the open null bound that is unknown, and the result keeps it as written, 99999999999999999999.99999999, not rounded to 1e20 (plan 034, D1, D2)")
    if ref == "js" and " intersect " in expr and "9223372036854775807L" in expr:
        return ("reference defect", f"reference defect: {ans}; the starting point of the second interval is in the first, so they overlap, and the intersection is Interval[2, null), the end staying the open null bound (plan 034, D2; {spec}, Intersect)")
    for o in ("overlaps", "overlaps before"):
        if f" {o} " in expr and ("1.99999999" in expr or "3L" in expr):
            return ("reference defect", f"reference defect: {ans}; an open bound is stepped inward by the smallest step of its type before the two are compared (Start and End, {spec}: \"the successor/predecessor of the open bound\"), so [1.0, 2.0) ends at 1.99999999 and [1L, 3L) at 2L, and {who} reads the open bound as written")
    if " overlaps before " in expr and "@T" in expr:
        return ("reference defect", f"reference defect: {ans}; seconds and milliseconds are one decimal precision, so 10:00:00 and 10:00:00.000 are the same starting point and the first does not start before the second (plan 032, one precision; {spec}, Overlaps Before)")
    if " union " in expr and "'cm'" in expr:
        return ("deliberate", f"deliberate: `meets` is not symmetric when the precision or the unit of the two points differs (the predecessor of 200.00000001 cm is 200 cm, which is 2 m, while the successor of 2 m is 2.00000001 m), and union joins when either order meets (plan 034, D3); {ans}; {note}")
    if " union " in expr and "null" in expr and refans == "null":
        return ("deliberate", f"deliberate: an open null bound is unknown and a union keeps it as null or leaves the closed null, which is the extreme, to win a tie (plan 034, D2); {ans}; {note}")
    if " union " in expr and "null" in expr and "-2147483648" in refans:
        return ("deliberate", f"deliberate: the same interval written otherwise: a closed null bound is the minimum of the type, and the result keeps the bound as written (plan 034, D1); {ans}; {note}")
    if " union " in expr and "@2020-01" in expr or " intersect " in expr and "@2020-01" in expr:
        return ("deliberate", f"deliberate: Date points of different precision (2020-01 and 2020-01-10) cannot be ordered, so the two candidates of the result bound cannot be chosen and the result is null (plan 034, D1); {ans}; {note}")
    if " intersect " in expr and eng_untyped == "null" and "null" in expr:
        return ("deliberate", f"deliberate: the open null bound is unknown, so whether the two intervals overlap is unknown, and an intersection is null unless `overlaps` is true (plan 034, item 4, Intersect: \"If the arguments do not overlap, this operator returns null\"; the overlap is true by a witness only where a starting or an ending point is certainly in the other, as in `Interval[1, 10] intersect Interval[5, null)`); {ans}; {note}")
    if " intersect " in expr and "Uncertainty" in refans:
        return ("deliberate", f"deliberate: cql-execution answers a bound that is an Uncertainty, its way to the unknown low of an open null; the engine keeps the written open null (plan 034, D2); {ans}; {note}")
    if " intersect " in expr and expr.endswith("= Interval[5, null)"):
        return ("reference defect", f"reference defect: {ans}; the intersection is Interval[5, null) because both starting points and the ending points are known to overlap (the ending point of the first, 10, is in the second), and Intersect is \"the overlapping portion\" ({spec})")
    if expr.startswith("collapse"):
        if "[1, 5], Interval[2, null)" in expr and ref == "java":
            return ("reference defect", f"reference defect: {ans}; the starting point 2 of the second interval is in the first, so they overlap and Collapse merges them ({spec}, Collapse)")
        if "[1, 5], Interval[2, null)" in expr:
            return ("deliberate", f"deliberate: cql-execution writes the open null as closed (the extreme); the engine keeps the bound as written, an open null (plan 034, D2); {ans}; {note}")
        if "(4, null]" in expr and ref == "java":
            return ("deliberate", f"deliberate: the same interval written otherwise: the closed null bound is the maximum of the type and the engine keeps the bound as written (plan 034, D1); {ans}; {note}")
        return ("reference defect", f"reference defect: {ans}; the merged interval ends where the greatest ending point is, and takes its bound as written, closed where the interval with that ending point is closed, and only intervals that overlap or meet are merged ({spec}, Collapse)")
    return hand_verdict_old(name, ref, refans, eng_untyped, expr)


def hand_verdict_old(name, ref, refans, eng_untyped, expr):
    if expr.startswith(("successor of end of", "predecessor of start of")) or re.match(r"(successor|predecessor) of (end|start) of .* = @T", expr):
        return ("deliberate", f"deliberate: on equal points the result takes the closed bound, then the finer precision, then the finer unit, so its {'end' if 'end of' in expr else 'start'} is the one written to the millisecond or in the more granular unit, and its {'successor' if expr.startswith('succ') else 'predecessor'} is {eng_untyped}; {REFNAME[ref]} takes one operand's bound whichever it is, {refans} (plan 034, D1); decided in {ANNEX}, which names this row")
    if " of Interval" in expr and eng_untyped == "true" and refans == "null" and ref == "java":
        return ("reference defect", f"reference defect: the Java engine answers null to `{expr}`, where the crossing is unknown because an end is an open null, and the starting or ending point of one interval is in the other, which is true (CQL 1.5.3 ({SPEC_URL}), Overlaps: \"if the starting or ending point of either interval is in the other\"); cql-execution answers true (plan 034, round 1, finding 1)")
    return None


def reclass(area):
    """The rows of another area that the plan moves (its answers changed): unclassified rows whose
    reference and engine answers are the same points, or where the engine's null is an unorderable
    pair of points, or whose union is joined by D3; the rest is printed to be settled by hand."""
    path = f"testdata/snapshots/{area}.divergences.tsv"
    cql = open(f"testdata/snapshots/{area}.cql", encoding="utf-8").read()
    exprs = dict(re.findall(r"^define (D\d+): (.*)$", cql, re.M))
    lines, left, counts = [], [], collections.Counter()
    for line in open(path, encoding="utf-8").read().split("\n"):
        f = line.split("\t")
        if len(f) != 7 or f[2] != "unclassified":
            lines.append(line)
            continue
        name, ref, refans, engans = f[0], f[1], f[5], f[6]
        expr = exprs[name]
        who = REFNAME[ref]
        hint = "dt" if re.search(r"@\d{4}[-\dT:.]*T|DateTime", expr) else "date"
        v = None
        if not refans.startswith("error"):
            R, E = ref_answer(refans, hint), ref_answer(engans, hint)
            if same_form(R, E):
                if " except " in expr:
                    v = ("deliberate", f"deliberate: the same interval written otherwise: the starting and ending points of `{expr}` are those of the first operand, which does not overlap the second by them, and `except` returns it as written (plan 034, item 5: except reads the starting and ending points, and an interval that does not overlap is returned as it is); {who} writes the closed form of it; decided in {ANNEX}, which names this row")
                elif " union " in expr or expr.startswith("collapse"):
                    v = ("deliberate", f"deliberate: the same {'intervals' if expr.startswith('collapse') else 'interval'}, written otherwise: its starting and ending points are the same as the engine's and `=` decides intervals by them; the result keeps the bounds as written of the interval that wins the End, and on a tie the closed one, then the finer precision (plan 034, D1); {who} takes another operand's bound or writes it closed; decided in {ANNEX}, which names this row")
        if v is None and expr.startswith("collapse") and not refans.startswith("error"):
            v = ("reference defect", f"reference defect: {who} answers {refans[:100]} to `{expr}`, where the merged interval ends at the greatest ending point (the End of the open bound, not the written bound), with its written bound, and only intervals that overlap or meet are merged (CQL 1.5.3 ({SPEC_URL}), Collapse); the engine's answer, {engans[:100]}, has those starting and ending points")
        if v is None and engans == "null" and " union " in expr and ("T10:00:00.000" in expr or "@2020-03" in expr):
            v = ("deliberate", f"deliberate: a Date and a DateTime of different precisions cannot be ordered, so the two candidates of the starting and ending point of the union cannot be chosen and the result is null (plan 034, D1; `mixeddates.cql:67-84` is named in its differential); {who} answers {refans[:80]}; decided in {ANNEX}, which names this row")
        if v is None and " union " in expr and "@T" not in expr and "T10:" in expr and "T10:30:00.001" in expr:
            v = ("deliberate", f"deliberate: `meets` is not symmetric with seconds against milliseconds, and union joins when either order meets (plan 034, D3); {who} answers {refans[:80]}; decided in {ANNEX}, which names this row")
        if v is None and " union " in expr and "T10:30:00.001" in expr and "@T" in expr:
            v = ("deliberate", f"deliberate: `meets` is not symmetric with seconds against milliseconds, and union joins when either order meets (plan 034, D3); {who} answers {refans[:80]}; decided in {ANNEX}, which names this row")
        if v is None:
            left.append((name, ref, expr, refans[:90], engans[:90]))
            lines.append(line)
            continue
        counts[v[0]] += 1
        lines.append("\t".join([name, ref, v[0], engans, v[1], refans, engans]))
    open(path, "w", encoding="utf-8").write("\n".join(lines))
    print(area, dict(counts), "left", len(left), file=sys.stderr)
    for l in left:
        print("  ", *l, sep=" | ", file=sys.stderr)


# -------------------------------------------------------------------- the commands


def definitions():
    """The rows by the name of their definition: D1, D2, ... in the order of the corpus."""
    return {f"D{i + 1}": r for i, r in enumerate(rows)}


def completions(r):
    """The answers an overlaps row gives when each open null bound is a closed bound at every point of the grid."""
    a, b = r["ivs"]
    grid = r["grid"]

    def fill(iv):
        los = [iv.lo] if not (iv.lo is None and not iv.lc) else [P("dec", g, lit=str(g)) for g in grid.values]
        his = [iv.hi] if not (iv.hi is None and not iv.hc) else [P("dec", g, lit=str(g)) for g in grid.values]
        out = []
        for lo in los:
            for hi in his:
                c = Iv(lo, iv.lc if iv.lo is not None or iv.lc else True, hi, iv.hc if iv.hi is not None or iv.hc else True)
                if lo is not None and hi is not None and lo.val > hi.val:
                    continue
                out.append(c)
        return out

    got = set()
    for x in fill(a):
        for y in fill(b):
            v = enum_answers(r["op"], x, y, grid)
            if isinstance(v, bool):
                got.add(v)
    return got


def check(path):
    """The answers of the engine held to the Start/End oracle and to the enumeration."""
    answers = engine_answers(path)
    start_end = enumerated = unknown = bad = 0
    for name, r in definitions().items():
        got = parse_answer(answers[name])
        if r["family"] == "qtyincompat" and r["ivs"] is not None and len(r["ivs"]) == 2:
            # The enumeration of two dimensions: no point of one is ever ordered against one of the other,
            # so neither overlap, nor adjacency, nor inclusion is known: every answer is null.
            enumerated += 1
            if answers[name] != "null":
                bad += 1
                print(f"{name}: {r['expr']}: engine {answers[name]}, two dimensions are never ordered: null")
        if r["oracle"] is not None:
            start_end += 1
            exp = oracle_value(r["oracle"])
            if not (same_value(exp, got) or (len(dimensions(r["ivs"])) > 1 and same_multiset(exp, got))):
                bad += 1
                print(f"{name}: {r['expr']}: engine {answers[name]}, Start/End oracle {oracle_value(r['oracle'])}")
        if r["grid"] is not None and r["ivs"] is not None and len(r["ivs"]) == 2:
            want = enum_answers(r["op"], r["ivs"][0], r["ivs"][1], r["grid"])
            if want is None:
                # An open null bound is unknown: a Boolean answer has to hold for every value the
                # bound may take (a closed bound at each point of the grid), and null is always sound.
                if r["op"] in ("overlaps", "overlaps before", "overlaps after") and answers[name] in ("Boolean true", "Boolean false"):
                    unknown += 1
                    seen_answers = completions(r)
                    if seen_answers != {answers[name].endswith("true")}:
                        bad += 1
                        print(f"{name}: {r['expr']}: engine {answers[name]}, the completions of the unknown bound give {seen_answers}")
                continue
            enumerated += 1
            if isinstance(want, bool):
                ok = answers[name].endswith("true" if want else "false")
            elif want == "null":
                ok = answers[name] == "null"
            else:
                pts = points_of(Iv(point_of_answer(got[2]), got[1], point_of_answer(got[3]), got[4]), r["grid"]) if got[0] == "iv" else None
                ok = bool(pts) and (min(pts), max(pts)) == (want[1], want[2])
            if not ok:
                bad += 1
                print(f"{name}: {r['expr']}: engine {answers[name]}, enumeration {want}")
    print(f"checked {start_end} rows against the Start/End oracle, {enumerated} against the enumeration and {unknown} answers over an unknown bound against its completions; {bad} disagreements")
    return bad


def dimensions(ivs):
    """The dimensions of the units of the quantities in a row."""
    return {UNITS.get(p.unit, (p.unit, 1))[0] for i in (ivs or ()) for p in (i.lo, i.hi) if p is not None and p.kind == "qty"}


def same_multiset(want, got):
    """Two lists of intervals hold the same ones, in any order: the order of intervals that cannot be
    ordered is the one of the list."""
    if not (isinstance(want, tuple) and isinstance(got, tuple) and want[0] == got[0] == "list" and len(want[1]) == len(got[1])):
        return False
    rest = list(got[1])
    for w in want[1]:
        hit = next((k for k, g in enumerate(rest) if same_value(w, g)), None)
        if hit is None:
            return False
        del rest[hit]
    return True


def point_of_answer(b):
    if b is None:
        return None
    if b[0] == "qty":
        return P("qty", b[1], unit=b[2], lit=f"{b[1]} '{b[2]}'")
    return P("dec", b[1], lit=str(b[1]))


def verdicts(path):
    defs = definitions()
    eng = engine_answers()
    lines, counts, left = [], collections.Counter(), []
    for line in open(path, encoding="utf-8").read().split("\n"):
        if not line or line.startswith("#"):
            lines.append(line)
            continue
        f = line.split("\t")
        name, ref, refans, engans = f[0], f[1], f[5], f[6]
        v = verdict(name, ref, refans, engans, eng[name], defs[name])
        if v is None:
            left.append((name, ref, defs[name]["expr"], refans[:80], engans[:80]))
            lines.append(line)
            continue
        counts[(ref, v[0])] += 1
        lines.append("\t".join([name, ref, v[0], v[2] if len(v) > 2 else engans, v[1], refans, engans]))
    open(path, "w", encoding="utf-8").write("\n".join(lines))
    for k in sorted(counts):
        print(k, counts[k], file=sys.stderr)
    print("left:", len(left), file=sys.stderr)
    for l in left:
        print("  ", *l, sep=" | ", file=sys.stderr)


def annex(path="testdata/snapshots/overlapsunion.divergences.tsv"):
    """The rows decided here: those of the area and the ones of other areas the plan moves."""
    def deliberate(area):
        p = f"testdata/snapshots/{area}.divergences.tsv"
        rows = [l.split("\t") for l in open(p, encoding="utf-8").read().split("\n") if l and not l.startswith("#")]
        return sorted({r[0] for r in rows if len(r) == 7 and r[2] == "deliberate" and "docs/plans/034-overlaps-and-union-rows.md" in r[4]}, key=lambda n: int(n[1:]))
    print("# 034: filas deliberadas del área `overlapsunion` y de las que el plan mueve\n")
    print("Anexo del plan `docs/plans/034-overlaps-and-union-by-start-and-end.md`, generado por")
    print("`python3 scripts/overlapsunion-area.py --annex`. Cada fila es una diferencia deliberada con las")
    print("referencias, decidida por D1 (la forma del resultado: los límites escritos del intervalo que gana, y los")
    print("empates), D2 (el null abierto se conserva), D3 (`union` prueba `meets` en los dos órdenes) o por el punto 5")
    print("del plan (`except` lee Start y End y devuelve el primero tal como está si no se cruzan). Las filas:\n")
    for area in ("overlapsunion", "mixeddates", "collapses", "openbounds", "openboundsoffset", "millis"):
        names = deliberate(area)
        if names:
            print(f"**{area}:** " + " ".join(names) + "\n")


if "--verdicts" in sys.argv:
    import collections
    build(); build_hand()
    verdicts(sys.argv[sys.argv.index("--verdicts") + 1])
    sys.exit(0)

if "--reclass" in sys.argv:
    import collections
    reclass(sys.argv[sys.argv.index("--reclass") + 1])
    sys.exit(0)

if "--annex" in sys.argv:
    annex()
    sys.exit(0)

if "--check" in sys.argv:
    build(); build_hand()
    sys.exit(1 if check(sys.argv[sys.argv.index("--check") + 1]) else 0)

build()
build_hand()

print("library Differential version '1.0'")
print("using FHIR version '4.0.1'")
print("include FHIRHelpers version '4.0.1'")
print(f"""// Generated by scripts/overlapsunion-area.py: the cases of {PLAN},
// where overlaps, overlaps before, overlaps after, union, intersect, except and
// collapse without per read the starting and the ending points of the intervals
// (CQL 1.5.3, Appendix B, Overlaps, Union, Intersect, Except, Collapse, Start and End),
// over Integer, Long, Decimal, Quantity (one unit, convertible and incompatible ones),
// Date, DateTime and Time at one and at mixed precisions, with closed and open bounds,
// closed and open null bounds, and the edge of the types.""")
for name, r in definitions().items():
    print(f"define {name}: {r['expr']}")
