#!/usr/bin/env python3
# Writes testdata/snapshots/quantitysteps.cql, the area of plan 033
# (docs/plans/033-quantity-step-and-width.md), to standard output; with --verdicts
# FILE the classification of the divergences with the references.
# Usage: python3 scripts/quantitysteps-area.py > testdata/snapshots/quantitysteps.cql
#        python3 scripts/quantitysteps-area.py --verdicts testdata/snapshots/quantitysteps.divergences.tsv
#
# The oracle is pure Python and shares nothing with the engine: CQL 1.5.3
# (https://cql.hl7.org/N1A/09-b-cqlreference.html), Start is "the successor of the
# low value" of an open low boundary, End "the predecessor of the high value" of an
# open high one, Width is "(end of argument – start of argument)" and Size is that
# plus the point size, "successor of minimum T – minimum T": 1 for Integer and Long,
# 1e-8 for Decimal and Quantity. The successor of a Decimal adds 1e-8 and so does the
# one of a Quantity, whatever its number looks like (plan 033, D1). The point size of
# a Quantity is in the unit of the width (D3). Intervals that stepping leaves empty
# are not in the area (they are invalid by the Author's Guide, backlog 1c66).
import re
import sys
from decimal import Decimal as D, getcontext

getcontext().prec = 60
STEP = D("0.00000001")
PLAN = "docs/plans/033-quantity-step-and-width.md"
# metres per unit of a length; every other unit is a dimension of its own.
SCALE = {"cm": D("0.01"), "m": D(1)}

# The expressions of the hand tests (engine_quantity_step_test.go) and the answer
# the text gives each.
HAND = [
    ("successor of 4 'mg'", "4.00000001 'mg'"),
    ("successor of 4.0 'mg'", "4.00000001 'mg'"),
    ("successor of 4.5 'mg'", "4.50000001 'mg'"),
    ("successor of 4.00000000 'mg'", "4.00000001 'mg'"),
    ("successor of 0 'mg'", "0.00000001 'mg'"),
    ("successor of -3 'mg'", "-2.99999999 'mg'"),
    ('successor of 4 days', '4.00000001 days'),
    ("successor of 4 '1'", "4.00000001 '1'"),
    ('successor of ToQuantity(4)', "4.00000001 '1'"),
    ('successor of ToQuantity(4.0)', "4.00000001 '1'"),
    ("successor of (2 'mg' * 2)", "4.00000001 'mg'"),
    ("predecessor of 4 'mg'", "3.99999999 'mg'"),
    ("predecessor of 4.0 'mg'", "3.99999999 'mg'"),
    ("predecessor of 1.0 'cm'", "0.99999999 'cm'"),
    ("predecessor of 0 'mg'", "-0.00000001 'mg'"),
    ('predecessor of 4 days', '3.99999999 days'),
    ("predecessor of (2 'mg' * 2)", "3.99999999 'mg'"),
    ('successor of 4.0', '4.00000001'),
    ('predecessor of 4.0', '3.99999999'),
    ('successor of 4', '5'),
    ('predecessor of 4', '3'),
    ("start of Interval(4 'mg', 8 'mg']", "4.00000001 'mg'"),
    ("end of Interval[4 'mg', 8 'mg')", "7.99999999 'mg'"),
    ("start of Interval[4 'mg', 8 'mg']", "4 'mg'"),
    ("end of Interval[4 'mg', 8 'mg']", "8 'mg'"),
    ("Interval(4 'mg', 8 'mg') = Interval[4.00000001 'mg', 7.99999999 'mg']", 'true'),
    ("Interval(4 'mg', 8 'mg') = Interval[5 'mg', 7 'mg']", 'false'),
    ("Interval[1 'mg', 4 'mg') meets Interval[4 'mg', 8 'mg']", 'true'),
    ("Interval[1 'mg', 4 'mg'] meets Interval[4.00000001 'mg', 8 'mg']", 'true'),
    ("Interval[1 'mg', 4 'mg'] meets Interval[5 'mg', 8 'mg']", 'false'),
    ("Interval[4.00000001 'mg', 8 'mg'] meets Interval[1 'mg', 4 'mg']", 'true'),
    ("Interval(1 'mg', 4 'mg'] contains 1.00000001 'mg'", 'true'),
    ("Interval(1 'mg', 4 'mg'] contains 1 'mg'", 'false'),
    ('width of Interval[1.0, 4.0)', '2.99999999'),
    ('Width(Interval[1.0, 4.0))', '2.99999999'),
    ('width of Interval(1.0, 4.0]', '2.99999999'),
    ('Width(Interval(1.0, 4.0])', '2.99999999'),
    ('width of Interval(1.0, 4.0)', '2.99999998'),
    ('Width(Interval(1.0, 4.0))', '2.99999998'),
    ('width of Interval[1.5, 2.5)', '0.99999999'),
    ('Width(Interval[1.5, 2.5))', '0.99999999'),
    ('width of Interval[-1.0, 1.0)', '1.99999999'),
    ('Width(Interval[-1.0, 1.0))', '1.99999999'),
    ('width of Interval(1.00000000, 4.00000000)', '2.99999998'),
    ('Width(Interval(1.00000000, 4.00000000))', '2.99999998'),
    ('width of Interval(1.0, 1.00000002)', '0.00000000'),
    ('Width(Interval(1.0, 1.00000002))', '0.00000000'),
    ("width of Interval[1 'mg', 4 'mg')", "2.99999999 'mg'"),
    ("Width(Interval[1 'mg', 4 'mg'))", "2.99999999 'mg'"),
    ("width of Interval(1 'mg', 4 'mg']", "2.99999999 'mg'"),
    ("Width(Interval(1 'mg', 4 'mg'])", "2.99999999 'mg'"),
    ("width of Interval(1 'mg', 4 'mg')", "2.99999998 'mg'"),
    ("Width(Interval(1 'mg', 4 'mg'))", "2.99999998 'mg'"),
    ("width of Interval[5.0 'g', 10.0 'g')", "4.99999999 'g'"),
    ("Width(Interval[5.0 'g', 10.0 'g'))", "4.99999999 'g'"),
    ("width of Interval[100 'cm', 2 'm')", "0.99999999 'm'"),
    ("Width(Interval[100 'cm', 2 'm'))", "0.99999999 'm'"),
    ("width of Interval(100 'cm', 2 'm']", "0.9999999999 'm'"),
    ("Width(Interval(100 'cm', 2 'm'])", "0.9999999999 'm'"),
    ('width of Interval[4 days, 8 days)', '3.99999999 days'),
    ('Width(Interval[4 days, 8 days))', '3.99999999 days'),
    ('width of Interval[1, 4.0)', '2.99999999'),
    ('Width(Interval[1, 4.0))', '2.99999999'),
    ('width of Interval(1, 4.0]', '2.99999999'),
    ('Width(Interval(1, 4.0])', '2.99999999'),
    ('width of Interval(1.0, 4)', '2.99999998'),
    ('Width(Interval(1.0, 4))', '2.99999998'),
    ('width of Interval[1.0, 4.0) = 2.99999999', 'true'),
    ("width of Interval[1 'mg', 4 'mg') = 2.99999999 'mg'", 'true'),
    ('width of Interval[1.0, 4.0) = 3', 'false'),
    ('width of Interval[1.0, 4.0]', '3.0'),
    ('Width(Interval[1.0, 4.0])', '3.0'),
    ("width of Interval[1 'mg', 4 'mg']", "3 'mg'"),
    ("Width(Interval[1 'mg', 4 'mg'])", "3 'mg'"),
    ('width of Interval[1, 4)', '2'),
    ('Width(Interval[1, 4))', '2'),
    ('width of Interval(1, 4]', '2'),
    ('Width(Interval(1, 4])', '2'),
    ('width of Interval(1, 4)', '1'),
    ('Width(Interval(1, 4))', '1'),
    ('width of Interval[1, 4]', '3'),
    ('Width(Interval[1, 4])', '3'),
    ('width of Interval[1L, 4L)', '2'),
    ('Width(Interval[1L, 4L))', '2'),
    ('width of Interval(1L, 4L)', '1'),
    ('Width(Interval(1L, 4L))', '1'),
    ('width of Interval[1L, 4L]', '3'),
    ('Width(Interval[1L, 4L])', '3'),
    ('width of Interval[0, null)', 'null'),
    ('Width(Interval[0, null))', 'null'),
    ('Size(Interval[0, null))', 'null'),
    ('width of Interval(null, 5)', 'null'),
    ('Width(Interval(null, 5))', 'null'),
    ('Size(Interval(null, 5))', 'null'),
    ('width of Interval[1.0, null)', 'null'),
    ('Width(Interval[1.0, null))', 'null'),
    ('Size(Interval[1.0, null))', 'null'),
    ('width of Interval(null, 5.0]', 'null'),
    ('Width(Interval(null, 5.0])', 'null'),
    ('Size(Interval(null, 5.0])', 'null'),
    ("width of Interval[1 'mg', null)", 'null'),
    ("Width(Interval[1 'mg', null))", 'null'),
    ("Size(Interval[1 'mg', null))", 'null'),
    ('width of Interval[-1, 2147483647]', 'null'),
    ('Width(Interval[-1, 2147483647])', 'null'),
    ('width of Interval[0, 2147483647]', '2147483647'),
    ('width of Interval[-1, 2147483646]', '2147483647'),
    ('width of Interval[-2147483648, 0]', 'null'),
    ('width of Interval[-2147483647, 0]', '2147483647'),
    ('width of Interval[-1L, 9223372036854775807L]', 'null'),
    ('Width(Interval[-1L, 9223372036854775807L])', 'null'),
    ('width of Interval[minimum Long, 0L]', 'null'),
    ('width of Interval[0L, 9223372036854775807L]', '9223372036854775807L'),
    ('width of Interval[-1L, 9223372036854775806L]', '9223372036854775807L'),
    ('width of Interval[minimum Long + 1L, 0L]', '9223372036854775807L'),
    ('width of Interval[3000000000L, 5000000000L]', '2000000000L'),
    ("width of Interval(99999999999999999999.99999999 'cm', 1000000000000000001 'm']", 'null'),
    ("Width(Interval(99999999999999999999.99999999 'cm', 1000000000000000001 'm'])", 'null'),
    ("Size(Interval(99999999999999999999.99999999 'cm', 1000000000000000001 'm'])", 'null'),
    ("width of Interval[-1000000000000000001 'm', -99999999999999999999.99999999 'cm')", 'null'),
    ("Width(Interval[-1000000000000000001 'm', -99999999999999999999.99999999 'cm'))", 'null'),
    ("Size(Interval[-1000000000000000001 'm', -99999999999999999999.99999999 'cm'))", 'null'),
    ('width of Interval(99999999999999999998.0, 99999999999999999999.0]', '0.99999999'),
    ("width of Interval[99999999999999999998.0 'cm', 99999999999999999999.0 'cm')", "0.99999999 'cm'"),
    ('Size(Interval[1.0, 4.0))', '3.0'),
    ('Size(Interval[1.0, 4.0])', '3.00000001'),
    ('Size(Interval(1.0, 4.0])', '3.0'),
    ('Size(Interval(1.0, 4.0))', '2.99999999'),
    ('Size(Interval[1.5, 2.5])', '1.00000001'),
    ("Size(Interval[1 'mg', 4 'mg'))", "3 'mg'"),
    ("Size(Interval[1 'mg', 4 'mg'])", "3.00000001 'mg'"),
    ("Size(Interval(1 'mg', 4 'mg'))", "2.99999999 'mg'"),
    ('Size(Interval[4 days, 8 days])', '4.00000001 days'),
    ('Size(Interval(1, 4.0])', '3.0'),
    ('Size(Interval[1, 4.0])', '3.00000001'),
    ('Size(Interval[1, 4.0))', '3.0'),
    ('Size(Interval[1.0, 4])', '3.00000001'),
    ("Size(Interval[100 'cm', 2 'm'])", "100.00000001 'cm'"),
    ("Size(Interval[2 'm', 300 'cm'])", "100.00000001 'cm'"),
    ("width of Interval[100 'cm', 2 'm']", "100 'cm'"),
    ("width of Interval[2 'm', 300 'cm']", "100 'cm'"),
    ("Size(Interval[1 'cm', 1 's'])", 'null'),
    ('Size(Interval[1, 4])', '4'),
    ('Size(Interval[1, 4))', '3'),
    ('Size(Interval(1, 4))', '2'),
    ('Size(Interval[1L, 4L])', '4'),
    ('Size(Interval(1L, 4L))', '2'),
    ('Size(Interval[0, 2147483646])', '2147483647'),
    ('Size(Interval[0L, 9223372036854775806L])', '9223372036854775807L'),
    ('Size(Interval[0, 2147483647])', 'null'),
    ('Size(Interval[-1, 2147483646])', 'null'),
    ('Size(Interval[0L, 9223372036854775807L])', 'null'),
    ('Size(Interval[-1L, 9223372036854775806L])', 'null'),
]


# name of a point type, how a number is written, and the pairs of bounds.
INT, LONG, DEC, QTY, MIXED = "Integer", "Long", "Decimal", "Quantity", "mixed"
PAIRS = [
    (INT, [(1, 4), (0, 10), (-3, 3), (2, 7), (-10, -2)]),
    (LONG, [(1, 4), (0, 10), (-3, 3), (3000000000, 5000000000)]),
    (DEC, [(D("1.0"), D("4.0")), (D("1.50"), D("2.5")), (D("-1.0"), D("1.0")), (D("0.0"), D("0.5")),
           (D("1.00000000"), D("4.00000000")), (D("10.25"), D("20.75"))]),
    (QTY, [((D(1), "mg"), (D(4), "mg")), ((D("1.5"), "mg"), (D("3.5"), "mg")), ((D(0), "mg"), (D(10), "mg")),
           ((D(100), "cm"), (D(2), "m")), ((D(2), "m"), (D(300), "cm")), ((D(1), "m"), (D(150), "cm")),
           ((D(1), "1"), (D(4), "1")), ((D(4), "days"), (D(8), "days")), ((D("5.0"), "g"), (D("10.0"), "g"))]),
    (MIXED, [(1, D("4.0")), (D("1.0"), 4), (0, D("2.5"))]),
]


def lit(kind, v):
    if kind == INT:
        return str(v)
    if kind == LONG:
        return str(v) + "L"
    if kind in (DEC, MIXED):
        return fmt(v) if isinstance(v, D) else str(v)
    n, u = v
    return f"{fmt(n)} '{u}'"


def fmt(d):
    s = format(d, "f")
    return s if "." in s else s


def literal(kind, v):
    return lit(kind, v)


def dec(v):
    return v[0] if isinstance(v, tuple) else D(v)


def metres(v):
    n, u = v
    return n * SCALE.get(u, D(1))


def stepped(kind, v, up):
    """The successor (up) or the predecessor of a bound, in its own unit."""
    if kind in (INT, LONG):
        return v + (1 if up else -1)
    if kind in (DEC, MIXED):
        d = D(v)
        return d + STEP if up else d - STEP
    n, u = v
    return (n + STEP if up else n - STEP, u)


def points(kind, lo, hi, lc, hc):
    """The starting and the ending point of the interval, or None where stepping empties it."""
    if kind == MIXED:
        lo, hi = D(lo), D(hi)
    start = lo if lc else stepped(INT if kind == MIXED and False else (DEC if kind == MIXED else kind), lo, True)
    end = hi if hc else stepped(DEC if kind == MIXED else kind, hi, False)
    key = metres if kind == QTY else D
    if key(start) > key(end):
        return None
    return start, end


def width(kind, start, end):
    if kind in (INT, LONG):
        return end - start
    if kind in (DEC, MIXED):
        return D(end) - D(start)
    (a, ua), (b, ub) = start, end
    unit = ua if SCALE.get(ua, D(1)) <= SCALE.get(ub, D(1)) else ub
    s = SCALE.get(unit, D(1))
    return ((metres(end) - metres(start)) / s, unit)


def num(kind, v):
    """An answer as text: the number, and the unit of a Quantity."""
    if isinstance(v, tuple):
        n, u = v
        return f"{format(n, 'f')} {u if u == 'days' else repr(u)}"
    return format(v, "f") if isinstance(v, D) else str(v)


rows = []  # (expression, expected text)
seen = set()


def add(expr, want):
    if expr not in seen:
        seen.add(expr)
        rows.append((expr, want))


for expr, want in HAND:
    add(expr, want)

for kind, pairs in PAIRS:
    for lo, hi in pairs:
        for lc in (True, False):
            for hc in (True, False):
                p = points(kind, lo, hi, lc, hc)
                if p is None:
                    continue
                start, end = p
                iv = ("Interval[" if lc else "Interval(") + literal(kind, lo) + ", " + literal(kind, hi) + ("]" if hc else ")")
                add(f"start of {iv}", num(kind, start))
                add(f"end of {iv}", num(kind, end))
                w = width(kind, start, end)
                add(f"width of {iv}", num(kind, w))
                add(f"Width({iv})", num(kind, w))
                if kind in (INT, LONG):
                    size = w + 1
                elif kind in (DEC, MIXED):
                    size = D(w) + STEP
                else:
                    size = (w[0] + STEP, w[1])
                add(f"Size({iv})", num(kind, size))
                ck = DEC if kind == MIXED else kind
                closed = "Interval[" + literal(ck, start) + ", " + literal(ck, end) + "]"
                add(f"{iv} = {closed}", "true")
    # the neighbours of each bound
    for lo, hi in pairs:
        for v in (lo, hi):
            ck = DEC if kind == MIXED else kind
            v2 = D(v) if kind == MIXED else v
            add(f"successor of {literal(ck, v2)}" if ck not in (LONG,) else f"successor of {literal(ck, v2)}",
                num(ck, stepped(ck, v2, True)))
            add(f"predecessor of {literal(ck, v2)}", num(ck, stepped(ck, v2, False)))


def parse(text):
    """An answer as a comparable value: (dimension, number) or the word."""
    text = re.sub(r"^(Integer|Long|Decimal|Quantity|Boolean) ", "", text.strip())
    m = re.fullmatch(r"(-?\d+(?:\.\d+)?)L?(?: '?([^']+)'?)?", text)
    if not m:
        return text
    n, u = D(m.group(1)), m.group(2)
    if u is None:
        return ("", n)
    return ("length" if u in SCALE else u, n * SCALE.get(u, D(1)))


def same(a, b):
    return parse(a) == parse(b)


def verdict(name, ref, refans, eng):
    expr, want = ORACLE[name]
    if not same(want, eng):
        return None  # an own defect: decided by hand
    if ref == "java" and unit_of(refans) and unit_of(eng) and unit_of(refans) != unit_of(eng) and parse(refans) == parse(eng):
        return ("deliberate",
                f"{PLAN}: the unit of a difference is \"the most granular unit of either input\" (CQL Reference, Add and Subtract), "
                f"and the width and the size of an interval are one; the Java engine answers {refans}, the same quantity in the least "
                "granular one. Decided by the user in docs/plans/008-fhirpath-1-16.md")
    if re.match(r"Size\(", expr) and ref == "java" and isunits(expr) and parse(refans) != parse(eng) and not refans.startswith("error"):
        # Only the answer the point size added in metres gives, exactly: the width in
        # the unit Java answers in, plus 1e-8 of that unit.
        uj = unit_of(refans)
        wq = re.fullmatch(r"(?:\w+ )?(-?\d+(?:\.\d+)?) '?([^']+)'?", want.strip())
        if uj in SCALE and wq:
            width_m = (D(wq.group(1)) - STEP) * SCALE.get(wq.group(2), D(1))
            java = width_m / SCALE.get(uj, D(1)) + STEP
            if parse(refans) == ("length" if uj in SCALE else uj, java * SCALE.get(uj, D(1))):
                return ("deliberate",
                        f"{PLAN}: the point size of a Quantity in Size is 1e-8 in the unit of the width, a unit it can be added in "
                        f"(D3); the Java engine adds it in metres, {refans}, where Size is \"(end of argument – start of argument) + point-size\" "
                        "(CQL 1.5.3, Appendix B, Size)")
        return None
    if want == "null" and ("Invalid Interval" in refans or "different units" in refans) and incompatible_bounds(expr):
        who = "the Java engine rejects" if ref == "java" else "cql-execution fails on"
        return ("own defect",
                f"{who} `{expr}`: the bounds 1 'cm' and 1 's' cannot be ordered, and by the Author's Guide (Interval Values, "
                "https://cql.hl7.org/N1A/02-authorsguide.html) an interval whose bounds cannot be ordered is invalid, which this engine "
                "builds instead of rejecting: backlog 1c66 of docs/plans/README.md", "error")
    what = describe(expr)
    return ("reference defect",
            f"reference defect: {REFNAME[ref]} answers {oneline(refans)} to {what}, where {SPEC[specof(expr)]}")


REFNAME = {"java": "the Java engine", "js": "cql-execution"}
SPEC = {
    "step": "Successor (https://cql.hl7.org/N1A/09-b-cqlreference.html#successor): \"For Quantity values, the successor is equivalent to "
            "adding 1 if the quantity is an integer, and the minimum precision value for the Decimal type if the quantity is a decimal\", "
            "and the value of a Quantity is always a Decimal; the official test PredecessorOf1QCM expects 0.99999999 'cm' for "
            "predecessor of 1.0 'cm' (plan 033, D1)",
    "bound": "Start and End (https://cql.hl7.org/N1A/09-b-cqlreference.html#start): an open boundary is the successor of the low value, "
             "or the predecessor of the high value, and the step of a Decimal and of a Quantity is 1e-8",
    "width": "Width (https://cql.hl7.org/N1A/09-b-cqlreference.html#width): \"equivalent to invoking: (end of argument – start of argument)\"",
    "size": "Size (https://cql.hl7.org/N1A/09-b-cqlreference.html#size): \"(end of argument – start of argument) + point-size\", "
            "with the point size 1 for Integer and Long and 1e-8 for Decimal and Quantity",
    "eq": "Equal for intervals (https://cql.hl7.org/N1A/09-b-cqlreference.html#equal-1): the intervals have the same starting and ending points",
    "range": "Width and Size past the range of the type are null, as the arithmetic is (CQL 1.5.3, Appendix B, Add)",
}


def unit_of(text):
    m = re.fullmatch(r"(?:(?:Integer|Long|Decimal|Quantity) )?-?\d+(?:\.\d+)? '?([^']+)'?", text.strip())
    return m.group(1) if m else None


def incompatible_bounds(expr):
    """The two bounds of the interval written in the expression are in units that cannot be ordered."""
    units = re.findall(r"'([^']+)'", expr)
    if len(units) != 2 or units[0] == units[1]:
        return False
    return not (units[0] in SCALE and units[1] in SCALE)


def isunits(expr):
    return re.search(r"'(cm|m)'", expr) is not None and re.search(r"'cm'.*'m'|'m'.*'cm'", expr) is not None


def specof(expr):
    if re.match(r"(successor|predecessor) of", expr):
        return "step"
    if re.match(r"(start|end) of", expr):
        return "bound"
    if re.match(r"(width of|Width\()", expr):
        return "range" if re.search(r"2147483647|9223372036854775807|minimum Long|2147483648", expr) and "null" == ORACLE_BY_EXPR.get(expr) else "width"
    if expr.startswith("Size("):
        return "range" if "null" == ORACLE_BY_EXPR.get(expr) and re.search(r"2147483647|9223372036854775807", expr) else "size"
    return "eq"


def describe(expr):
    return "`" + expr + "`"


def oneline(s):
    return s.replace("\n", " ").replace("\t", " ")[:200]


ORACLE = {f"D{i}": r for i, r in enumerate(rows, 1)}
ORACLE_BY_EXPR = dict(rows)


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
            unexplained.append(f"{name} {ref}: {ORACLE[name][0]}: oracle {ORACLE[name][1]}, engine {eng}, reference {refans}")
            out.append(line)
            continue
        cls, ev = v[0], v[1]
        counts[(ref, cls)] = counts.get((ref, cls), 0) + 1
        out.append("\t".join([name, ref, cls, v[2] if len(v) > 2 else eng, ev, refans, eng]))
    open(path, "w", encoding="utf-8").write("\n".join(out))
    for k in sorted(counts):
        print(k, counts[k], file=sys.stderr)
    print("unexplained:", len(unexplained), file=sys.stderr)
    for u in unexplained:
        print("  " + u, file=sys.stderr)
    if unexplained:
        sys.exit(1)


if "--verdicts" in sys.argv:
    verdicts(sys.argv[sys.argv.index("--verdicts") + 1])
    sys.exit(0)

print("library Differential version '1.0'")
print("using FHIR version '4.0.1'")
print("include FHIRHelpers version '4.0.1'")
print(f"""// Generated by scripts/quantitysteps-area.py: the cases of {PLAN},
// where the successor and the predecessor of a Quantity step by 1e-8 whatever its
// number looks like, and the width and the size of an interval move an open
// boundary by the step of the type before the subtraction (CQL 1.5.3, Appendix B,
// Successor, Start, End, Width and Size), over Integer, Long, Decimal, Quantity and
// the Integer next to a Decimal.""")
for i, (expr, _) in enumerate(rows, 1):
    print(f"define D{i}: {expr}")
