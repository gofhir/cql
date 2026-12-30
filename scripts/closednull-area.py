#!/usr/bin/env python3
# Writes testdata/snapshots/closednull.cql, the area of plan 039
# (docs/plans/039-numeric-null-end-of-type.md), to standard output.
#
# Usage: python3 scripts/closednull-area.py > testdata/snapshots/closednull.cql
#        python3 scripts/closednull-area.py --check testdata/snapshots/closednull.answers.tsv
#            the answers of this engine held to the oracle
#        python3 scripts/closednull-area.py --verdicts testdata/snapshots/closednull.divergences.tsv
#            the classification of the divergences with the references
#
# The oracle is pure Python and shares nothing with the engine but the text of CQL
# 1.5.3 and the reading the plan records. It reads the subset of CQL the phrases use
# and keeps a closed null bound as written until an operator reads it: then it is
# the minimum or the maximum of the point type the operands share (Appendix B, Start
# and End). A bound, a starting or an ending point is the range of the values it may
# have, so that an open null and an uncertainty answer only where every value agrees.
# What the oracle does not model it refuses; it never guesses.
import datetime as dt
import re
import sys
from decimal import Context, Decimal, setcontext

setcontext(Context(prec=60))

SPEC = "https://cql.hl7.org/N1A/09-b-cqlreference.html"
NUMERIC = ("Integer", "Long", "Decimal", "Quantity")
STEP = Decimal("0.00000001")
BIG = Decimal("99999999999999999999.99999999")
UNITS = {"1": ("1", Decimal(1)), "%": ("1", Decimal("0.01")), "cm": ("m", Decimal("0.01")), "m": ("m", Decimal(1))}
DAYS = dt.date.max.toordinal()
EXTREMES = {
    "Integer": (Decimal(-2**31), Decimal(2**31 - 1)),
    "Long": (Decimal(-2**63), Decimal(2**63 - 1)),
    "Decimal": (-BIG, BIG),
    "Quantity": (-BIG, BIG),
    "Date": (Decimal(1), Decimal(DAYS)),
    "DateTime": (Decimal(86400000), Decimal(DAYS * 86400000 + 86399999)),
    "Time": (Decimal(0), Decimal(86399999)),
}


class Refused(Exception):
    """What the oracle does not model."""


class Failed(Exception):
    """An expression the text makes a run-time error."""


# ------------------------------------------------------------------------- values


class Val:
    """A point: the values [lo, hi] it may have, its type, its unit and the offset
    it is written with."""

    def __init__(self, kind, lo, hi=None, unit=None, offset=""):
        self.kind, self.lo, self.hi, self.unit = kind, lo, lo if hi is None else hi, unit
        self.offset = offset

    def known(self):
        return self.lo == self.hi


class Iv:
    """An interval as written: a bound is None for a null."""

    def __init__(self, low, high, lc, hc, kind):
        self.low, self.high, self.lc, self.hc, self.kind = low, high, lc, hc, kind


class Null:
    def __init__(self, kind):
        self.kind = kind


def common(*kinds):
    got = {k for k in kinds if k}
    if not got:
        raise Refused("no type is known")
    if got <= set(NUMERIC):
        return max(got, key=NUMERIC.index)
    if len(got) == 1:
        return got.pop()
    raise Refused(f"types {sorted(got)}")


def convert(v, kind):
    """A point as a value of a wider type."""
    if v is None:
        return None
    if kind == "Quantity" and v.unit is None:
        return Val(kind, v.lo, v.hi, "1")
    return Val(kind, v.lo, v.hi, v.unit, v.offset)


def step(kind):
    return STEP if kind in ("Decimal", "Quantity") else Decimal(1)


def extreme(kind, end):
    """minimum T (end 0) or maximum T (end 1), a Quantity with the unit 1 and a
    DateTime at UTC (plan 023)."""
    return Val(kind, EXTREMES[kind][end], unit="1" if kind == "Quantity" else None,
               offset="Z" if kind == "DateTime" else "")


def shift(v, n):
    """The successor (n = 1) or predecessor (n = -1), None past the type."""
    lo, hi = v.lo + n * step(v.kind), v.hi + n * step(v.kind)
    least, most = EXTREMES[v.kind]
    if lo > most or hi < least:
        return None
    return Val(v.kind, max(lo, least), min(hi, most), v.unit, v.offset)


def scaled(v):
    """The range of a point in the base unit of its dimension."""
    if v.unit is None:
        return "", v.lo, v.hi
    dim, factor = UNITS[v.unit]
    return dim, v.lo * factor, v.hi * factor


def lt(a, b):
    (da, alo, ahi), (db, blo, bhi) = scaled(a), scaled(b)
    if da != db:
        return None
    return True if ahi < blo else False if alo >= bhi else None


def eq(a, b):
    (da, alo, ahi), (db, blo, bhi) = scaled(a), scaled(b)
    if da != db:
        return None
    if alo == ahi == blo == bhi:
        return True
    return False if ahi < blo or bhi < alo else None


def not3(a):
    return None if a is None else not a


def and3(a, b):
    return False if False in (a, b) else None if None in (a, b) else True


def or3(a, b):
    return not3(and3(not3(a), not3(b)))


def le(a, b):
    return not3(lt(b, a))


def bounds(iv, kind):
    """The starting and the ending points of an interval read at a type (Start and
    End): a closed null is the end of the type, an open one is between the other
    bound and that end."""
    low, high = convert(iv.low, kind), convert(iv.high, kind)
    start = end = None
    if low is not None:
        start = low if iv.lc else shift(low, 1)
    elif iv.lc:
        start = extreme(kind, 0)
    if high is not None:
        end = high if iv.hc else shift(high, -1)
    elif iv.hc:
        end = extreme(kind, 1)
    if low is not None and start is None or high is not None and end is None:
        raise Refused("an open bound with no successor or predecessor (backlog 1c66)")
    least, most = extreme(kind, 0), extreme(kind, 1)
    if start is None:
        start = Val(kind, least.lo, end.hi if end else most.lo, (end or least).unit)
    if end is None:
        end = Val(kind, start.lo, most.lo, start.unit)
    if lt(end, start) is True:
        raise Refused("an interval that ends before it starts (backlog 1c66)")
    return start, end


def paired(a, b):
    kind = common(a.kind, b.kind)
    return kind, bounds(a, kind), bounds(b, kind)


# ----------------------------------------------------------------------- operators


def contains(iv, p):
    """Contains: at a closed null bound the comparison is true."""
    kind = common(iv.kind, p.kind)
    p = convert(p, kind)
    low, high = convert(iv.low, kind), convert(iv.high, kind)
    start, end = bounds(iv, kind)
    above = True if low is None and iv.lc else le(start, p)
    below = True if high is None and iv.hc else le(p, end)
    return and3(above, below)


def relation(op, a, b):
    """A phrase over two intervals, or over an interval and a point."""
    if isinstance(b, list):
        if op in ("in", "during") and isinstance(a, Val):
            return any(x is not None and isinstance(x, Val) and eq(a, x) is True for x in b)
        if op == "contains":
            raise Refused("contains on a list is asked through equality")
        raise Refused(f"{op} a list")
    if isinstance(a, list):
        if op == "contains":
            return any(equal(x, b) is True for x in a)
        raise Refused(f"a list {op}")
    if isinstance(a, (type(None), Null)) or isinstance(b, (type(None), Null)):
        raise Refused(f"{op} with a null operand")
    if isinstance(a, Val) and isinstance(b, Iv):
        if op in ("in", "during", "included in"):
            return contains(b, a)
        if op == "properly included in":
            return relation("properly includes", b, a)
        kind = common(a.kind, b.kind)
        start, _ = bounds(b, kind)
        if op == "before":
            return lt(convert(a, kind), start)
        raise Refused(f"point {op} interval")
    if isinstance(a, Iv) and isinstance(b, Val):
        if op == "contains":
            return contains(a, b)
        kind = common(a.kind, b.kind)
        start, end = bounds(a, kind)
        p = convert(b, kind)
        if op == "properly includes":
            return and3(contains(a, b), not3(and3(eq(start, p), eq(end, p))))
        if op == "before":
            return lt(end, p)
        if op == "same or before":
            return le(end, p)
        raise Refused(f"interval {op} point")
    if isinstance(a, Val) and isinstance(b, Val):
        if op == "before":
            return lt(a, b)
        raise Refused(f"point {op} point")
    if op in ("in", "during", "included in"):
        return relation("includes", b, a)
    if op == "properly included in":
        return relation("properly includes", b, a)
    kind, (s1, e1), (s2, e2) = paired(a, b)
    same = and3(eq(s1, s2), eq(e1, e2))
    if op == "includes":
        return and3(le(s1, s2), le(e2, e1))
    if op == "properly includes":
        return and3(relation("includes", a, b), not3(same))
    if op == "same as":
        return same
    if op == "starts":
        return and3(eq(s1, s2), le(e1, e2))
    if op == "ends":
        return and3(le(s2, s1), eq(e1, e2))
    if op == "before":
        return lt(e1, s2)
    if op == "after":
        return lt(e2, s1)
    if op == "same or before":
        return le(e1, s2)
    meets_before = False if shift(e1, 1) is None else eq(shift(e1, 1), s2)
    meets_after = False if shift(e2, 1) is None else eq(shift(e2, 1), s1)
    if op == "meets before":
        return meets_before
    if op == "meets":
        return or3(meets_before, meets_after)
    overlaps = and3(le(s1, e2), le(s2, e1))
    if op == "overlaps":
        return overlaps
    if op == "overlaps before":
        return and3(lt(s1, s2), le(s2, e1))
    if op == "overlaps after":
        return and3(lt(e2, e1), le(s1, e2))
    raise Refused(op)


def equal(a, b):
    if isinstance(a, Iv) and isinstance(b, Iv):
        _, (s1, e1), (s2, e2) = paired(a, b)
        return and3(eq(s1, s2), eq(e1, e2))
    if isinstance(a, Val) and isinstance(b, Val):
        return eq(a, b)
    if isinstance(a, list) and isinstance(b, list):
        if len(a) != len(b):
            return False
        out = True
        for x, y in zip(a, b):
            out = and3(out, equal(x, y))
        return out
    raise Refused("= over these operands")


def equivalent(a, b):
    if isinstance(a, Iv) and isinstance(b, Iv):
        _, x, y = paired(a, b)
        if not all(v.known() for v in (*x, *y)):
            raise Refused("~ with an unknown bound")
        return x[0].unit is not None and scaled(x[0])[0] != scaled(y[0])[0] and False or all(eq(p, q) is True for p, q in zip(x, y))
    raise Refused("~ over these operands")


def combine(op, a, b):
    """union, intersect and except of two intervals. A null bound stays as
    written, and wins no tie with a written one (plan 039, design 9)."""
    if isinstance(a, list) or isinstance(b, list):
        raise Refused(f"{op} of lists")
    kind, (s1, e1), (s2, e2) = paired(a, b)
    if (a.low is None and not a.lc) or (a.high is None and not a.hc) or (b.low is None and not b.lc) \
            or (b.high is None and not b.hc):
        raise Refused(f"{op} with an open null")

    def pick(first, ours, theirs, mine, other):
        """The side (point, bound, closed) of the operand that comes first."""
        if eq(ours, theirs) is True:
            return mine if mine[0] is not None else other
        before = lt(ours, theirs)
        if before is None:
            raise Refused(f"{op} of bounds that do not compare")
        return mine if before is first else other

    low1, low2 = (convert(a.low, kind), a.lc), (convert(b.low, kind), b.lc)
    high1, high2 = (convert(a.high, kind), a.hc), (convert(b.high, kind), b.hc)
    overlap = and3(le(s1, e2), le(s2, e1))
    if overlap is None:
        raise Refused(f"{op} of bounds that do not compare")
    if op == "union":
        if not (overlap or relation("meets", a, b) is True):
            return None
        low, high = pick(True, s1, s2, low1, low2), pick(False, e1, e2, high1, high2)
    elif op == "intersect":
        if not overlap:
            return None
        low, high = pick(False, s1, s2, low1, low2), pick(True, e1, e2, high1, high2)
    else:
        if not overlap:
            return a
        left, right = lt(s1, s2), lt(e2, e1)
        if left and right or not left and not right:
            return None
        low, high = (low1, (shift(s2, -1), True)) if left else ((shift(e2, 1), True), high1)
    return Iv(low[0], high[0], low[1], high[1], kind)


def collapse(items):
    if not all(isinstance(i, Iv) for i in items):
        raise Refused("collapse of other than intervals")
    kind = common(*[i.kind for i in items])
    order = sorted(items, key=lambda i: (bounds(i, kind)[0].lo,))
    out = [Iv(order[0].low, order[0].high, order[0].lc, order[0].hc, kind)]
    for i in order[1:]:
        last = out[-1]
        _, end = bounds(last, kind)
        start, _ = bounds(i, kind)
        after = shift(end, 1)
        if after is None or le(start, after) is True:
            out[-1] = combine("union", last, i)
        elif le(start, after) is False:
            out.append(Iv(i.low, i.high, i.lc, i.hc, kind))
        else:
            raise Refused("collapse of bounds that do not compare")
    return out


def point_of(iv, end):
    return bounds(iv, common(iv.kind))[end]


def arithmetic(a, b, sign):
    """a + b or a - b, null where the type cannot hold the result (Appendix B,
    Arithmetic Operators)."""
    kind = common(a.kind, b.kind)
    a, b = convert(a, kind), convert(b, kind)
    unit = a.unit
    if a.unit != b.unit:
        if UNITS[a.unit][0] != UNITS[b.unit][0]:
            return None
        raise Refused("arithmetic across units")
    lo = a.lo + sign * (b.lo if sign > 0 else b.hi)
    hi = a.hi + sign * (b.hi if sign > 0 else b.lo)
    if lo < EXTREMES[kind][0] or hi > EXTREMES[kind][1]:
        return None
    return Val(kind, lo, hi, unit)


def known(v):
    """A range that is not one value is null as a result."""
    return v if v is None or v.known() else None


def width(iv, size):
    if not isinstance(iv, Iv):
        raise Refused("width of a null")
    kind = common(iv.kind)
    if kind not in NUMERIC:
        raise Refused("width of a temporal interval")
    start, end = bounds(iv, kind)
    out = known(arithmetic(end, start, -1))
    if out is not None and size:
        out = arithmetic(out, Val(kind, step(kind), unit=out.unit), 1)
    return out


def converted(v, to, strict):
    """`convert` (strict False) and `as` (strict True) to a type."""
    if isinstance(v, Val) and strict:
        return v if v.kind == to else None
    listed = to.startswith("List<")
    if listed:
        if not isinstance(v, list):
            raise Refused(f"as {to}")
        out = [converted(x, to[5:-1], strict) for x in v]
        return None if any(x is None for x in out) else out
    if not to.startswith("Interval<") or not isinstance(v, Iv):
        raise Refused(f"as or convert to {to}")
    kind = to[9:-1]
    if strict:
        # "If the argument is not of the specified type at run-time the result is null."
        return v if v.kind == kind else None
    return Iv(convert(v.low, kind), convert(v.high, kind), v.lc, v.hc, kind)


# -------------------------------------------------------------------------- reader

TOKEN = re.compile(r"""\s*(?:
      (?P<date>@T?[0-9][0-9T:.\-Z]*)
    | (?P<num>\d+(?:\.\d+)?L?(?:\s*'[^']*')?)
    | (?P<name>[A-Za-z_][A-Za-z0-9_]*)
    | (?P<op>!~|<=|>=|\.\.|[\[\]\(\)\{\},:+\-=~<>.])
)""", re.X)

PHRASES = ("properly included in", "properly includes", "included in", "includes", "same or before", "same as",
           "meets before", "meets", "overlaps before", "overlaps after", "overlaps", "ends during", "starts", "ends",
           "during", "before", "after", "contains", "in")


def tokens(text):
    out, at = [], 0
    text = text.strip()
    while at < len(text):
        m = TOKEN.match(text, at)
        if not m:
            raise Refused(f"cannot read {text[at:]!r}")
        out.append((m.lastgroup, m.group(m.lastgroup)))
        at = m.end()
    return out


def temporal(text):
    if m := re.fullmatch(r"@(\d{4})-(\d\d)-(\d\d)", text):
        return Val("Date", Decimal(dt.date(*map(int, m.groups())).toordinal()))
    if m := re.fullmatch(r"@(\d{4})-(\d\d)-(\d\d)T(\d\d):(\d\d):(\d\d)\.(\d{3})", text):
        y, mo, d, h, mi, s, ms = map(int, m.groups())
        return Val("DateTime", Decimal(dt.date(y, mo, d).toordinal() * 86400000 + ((h * 60 + mi) * 60 + s) * 1000 + ms))
    if m := re.fullmatch(r"@T(\d\d):(\d\d):(\d\d)\.(\d{3})", text):
        h, mi, s, ms = map(int, m.groups())
        return Val("Time", Decimal(((h * 60 + mi) * 60 + s) * 1000 + ms))
    raise Refused(f"a partial value or an offset: {text}")


class Reader:
    """Reads an expression and evaluates it."""

    def __init__(self, text, names, functions):
        # The Quantity selector reads as the literal it builds.
        text = re.sub(r"System\.Quantity \{ value: ([0-9.]+), unit: ('[^']*') \}", r"\1 \2", text)
        self.t, self.i, self.names, self.functions = tokens(text), 0, names, functions

    def peek(self, k=0):
        return self.t[self.i + k][1] if self.i + k < len(self.t) else None

    def take(self, *words):
        if [self.peek(k) for k in range(len(words))] == list(words):
            self.i += len(words)
            return True
        return False

    def next(self):
        if self.i >= len(self.t):
            raise Refused("the expression ends early")
        self.i += 1
        return self.t[self.i - 1]

    def expect(self, word):
        if not self.take(word):
            raise Refused(f"expected {word} at {self.peek()}")

    def whole(self):
        out = self.expression()
        if self.i != len(self.t):
            raise Refused(f"not read past {self.peek()}")
        return out

    def expression(self):
        a = self.phrase()
        while True:
            if self.take("="):
                a = equal(a, self.phrase())
            elif self.take("~"):
                a = equivalent(a, self.phrase())
            elif self.take("!~"):
                a = not equivalent(a, self.phrase())
            else:
                return a

    def phrase(self):
        a = self.sets()
        if self.take(">"):
            b = self.sets()
            return lt(b, a)
        for p in PHRASES:
            if self.take(*p.split()):
                b = self.sets()
                if p == "ends during":
                    if not isinstance(a, Iv):
                        raise Refused("ends of other than an interval")
                    return relation("during", known(point_of(a, 1)), b)
                return relation(p, a, b)
        if self.take("is"):
            if self.take("null"):
                if isinstance(a, Iv):
                    return False
                raise Refused("is null")
            to = self.type_name()
            if isinstance(a, Iv):
                return to == f"Interval<{a.kind}>"
            if isinstance(a, Val):
                return to == a.kind
            raise Refused("is")
        return a

    def sets(self):
        a = self.sum()
        while self.peek() in ("union", "intersect", "except"):
            op = self.next()[1]
            a = combine(op, a, self.sum())
        return a

    def sum(self):
        a = self.unary()
        while self.take("+"):
            b = self.unary()
            a = None if a is None or b is None else arithmetic(a, b, 1)
        return a

    def type_name(self):
        name = self.next()[1]
        if name == "System":
            self.expect(".")
            name = self.next()[1]
        elif name == "Quantity" and self.i > 1 and self.peek(-2) == "<":
            raise Refused("Quantity names FHIR.Quantity in a library that uses FHIR")
        if self.take("<"):
            inner = self.type_name()
            self.expect(">")
            return f"{name}<{inner}>"
        return name

    def unary(self):
        for word, side in (("start", 0), ("end", 1)):
            if self.take(word, "of"):
                v = self.unary()
                if v is None:  # "If the argument is null, the result is null."
                    return None
                if not isinstance(v, Iv):
                    raise Refused(f"{word} of another value")
                return known(point_of(v, side))
        if self.take("width", "of"):
            return width(self.unary(), False)
        if self.take("point", "from"):
            iv = self.operand()
            start, end = bounds(iv, common(iv.kind))
            if eq(start, end) is True:
                return start
            raise Failed("not a unit interval")
        for word, n in (("successor", 1), ("predecessor", -1)):
            if self.take(word, "of"):
                v = self.unary()
                return None if v is None else known(shift(v, n))
        if self.take("distinct"):
            items = self.unary()
            if absent(items):
                return None
            out = []
            for x in items:  # nulls are equal to each other (Appendix B, Distinct)
                if not any(same(x, y) for y in out):
                    out.append(x)
            return out
        if self.take("collapse"):
            items = self.unary()
            if absent(items):  # "If the argument is null, the result is null."
                if self.take("per"):
                    self.unary()
                return None
            if self.take("per"):
                if self.unary().lo != 1 or common(*[i.kind for i in items]) not in ("Integer", "Long"):
                    raise Refused("collapse per")
            return collapse(items)
        if self.peek() == "expand":
            raise Refused("expand of a closed null gives no points (plan 039, design 9)")
        if self.take("duration", "in", "days", "of"):
            iv = self.operand()
            if iv.kind != "Date":
                raise Refused("duration")
            start, end = bounds(iv, "Date")
            return known(Val("Integer", end.lo - start.hi, end.hi - start.lo))
        if self.take("convert"):
            v = self.sets()
            self.expect("to")
            return converted(v, self.type_name(), False)
        return self.postfix()

    def operand(self):
        v = self.unary()
        if isinstance(v, Null) or v is None:
            raise Refused("an interval operator over a null")
        if not isinstance(v, Iv):
            raise Refused("an interval operator over another value")
        return v

    def postfix(self):
        v = self.primary()
        while True:
            if self.take("as"):
                v = converted(v, self.type_name(), True)
            elif self.peek() in (".", "[") and not (self.peek() == "[" and not isinstance(v, list)):
                raise Refused("a property or an indexer")
            else:
                return v

    def arguments(self):
        out = [self.expression()]
        while self.take(","):
            out.append(self.expression())
        self.expect(")")
        return out

    def primary(self):
        kind, word = self.next()
        if kind == "num":
            number, _, unit = word.partition("'")
            number = number.strip()
            if unit:
                return Val("Quantity", Decimal(number), unit=unit[:-1])
            if number.endswith("L"):
                return Val("Long", Decimal(number[:-1]))
            return Val("Decimal" if "." in number else "Integer", Decimal(number))
        if kind == "date":
            return temporal(word)
        if word == "-":
            v = self.primary()
            return Val(v.kind, -v.hi, -v.lo, v.unit)
        if word == "(":
            if self.take("years", "between"):
                for w in ("@2012", "and", "@2014"):
                    self.expect(w)
                self.expect(")")
                return Val("Integer", Decimal(1), Decimal(2))
            out = self.expression()
            self.expect(")")
            return out
        if word == "{":
            out = []
            while not self.take("}"):
                out.append(self.expression())
                self.take(",")
            return [widen(x, out) for x in out]
        if word == "Interval":
            closed = self.next()[1]
            low = self.expression()
            self.expect(",")
            high = self.expression()
            closing = self.next()[1]
            kinds = [v.kind for v in (low, high) if isinstance(v, (Val, Null)) and v.kind]
            low, high = [None if isinstance(v, Null) else v for v in (low, high)]
            if low is None and high is None:
                raise Refused("an interval written with two nulls (backlog 1c63)")
            kind = common(*kinds)
            return Iv(convert(low, kind), convert(high, kind), closed == "[", closing == "]", kind)
        if word == "null":
            return Null(self.type_name()) if self.take("as") else None
        if word in ("true", "false"):
            return word == "true"
        if word in ("maximum", "minimum"):
            return extreme(self.type_name(), 1 if word == "maximum" else 0)
        if word == "if":
            c = self.expression()
            self.expect("then")
            a = self.expression()
            self.expect("else")
            b = self.expression()
            return widen(a if c is True else b, (a, b))
        if kind != "name":
            raise Refused(f"cannot read {word}")
        if self.take("("):
            args = self.arguments()
            if word == "Coalesce":
                first = next((a for a in args if a is not None), None)
                return widen(first, args)
            if word == "Size":
                return width(args[0], True)
            if word == "Width":
                return width(args[0], False)
            if word == "Min":
                items = [x for x in elements(args[0]) if not absent(x)]
                return min(items, key=lambda x: x.lo, default=None)
            if word == "First":
                items = elements(args[0])
                return items[0] if items else None
            if word == "Count":  # "the number of non-null elements" (Appendix B, Count)
                return Val("Integer", Decimal(len([x for x in elements(args[0]) if not absent(x)])))
            if word == "IndexOf":
                if absent(args[0]) or absent(args[1]):
                    return None
                found = [i for i, x in enumerate(args[0]) if same(x, args[1])]
                return Val("Integer", Decimal(found[0] if found else -1))
            if word == "ToString":
                if isinstance(args[0], Val) and args[0].kind == "Integer":
                    return str(args[0].lo)
                raise Refused("ToString of this value")
            if word in self.functions:
                return self.functions[word](args[0])
            raise Refused(f"function {word}")
        if word in self.names:
            return self.names[word]
        raise Refused(f"cannot read {word}")


def absent(x):
    """Whether x is a null, typed or not."""
    return x is None or isinstance(x, Null)


def elements(v):
    """What an aggregate walks: nothing for a null list ("If the list is null,
    the result is 0", Count; "If the source is null, the result is null", Min)."""
    if absent(v):
        return []
    if not isinstance(v, list):
        raise Refused("an operator of a list over another value")
    return v


def same(x, y):
    """Equality as distinct and IndexOf use it: nulls are equal."""
    if absent(x) or absent(y):
        return absent(x) and absent(y)
    return equal(x, y) is True


def widen(chosen, all_values):
    """A branch of a conditional is converted to the type the branches share."""
    if not isinstance(chosen, Iv):
        return chosen
    kind = common(*[v.kind for v in all_values if isinstance(v, Iv)])
    return converted(chosen, f"Interval<{kind}>", False)


# -------------------------------------------------------------------------- header

HEADER = """define function W(x Interval<Long>): Width(x)
define function Wo(x Interval<Long>): width of x
define function Sz(x Interval<Long>): Size(x)
define function En(x Interval<Long>): end of x
define function P1(x Integer): x + 1
define J: First(({1}) X return Interval[X, null])"""


def definitions_of_header():
    j = Iv(Val("Integer", Decimal(1)), None, True, True, "Integer")

    def long(f):
        return lambda x: f(converted(x, "Interval<Long>", False))

    return {"J": j}, {
        "W": long(lambda x: width(x, False)),
        "Wo": long(lambda x: width(x, False)),
        "Sz": long(lambda x: width(x, True)),
        "En": long(lambda x: known(point_of(x, 1))),
        "P1": lambda v: None if v is None else arithmetic(v, Val("Integer", Decimal(1)), 1),
    }


def oracle(expr):
    """The answer of the text, or Refused."""
    names, functions = definitions_of_header()
    try:
        out = Reader(expr, names, functions).whole()
    except Failed:
        return Failed
    return out.kind and None if isinstance(out, Null) else out


# --------------------------------------------------------------------------- cases

# The expressions probed while the plan was written, and the rows of its tables.
PROBES = """
end of Interval[0, null]
width of Interval[0, null]
Size(Interval[0, null])
start of Interval[null, 0]
width of Interval[null, 0]
Size(Interval[null, 0])
end of Interval[0L, null]
width of Interval[0L, null]
Size(Interval[0L, null])
start of Interval[null, 0L]
width of Interval[null, 0L]
Size(Interval[null, 0L])
end of Interval[1.0, null]
width of Interval[1.0, null]
Size(Interval[1.0, null])
start of Interval[null, 1.0]
width of Interval[null, 1.0]
Size(Interval[null, 1.0])
end of Interval[1 'cm', null]
width of Interval[1 'cm', null]
Size(Interval[1 'cm', null])
start of Interval[null, 1 'cm']
width of Interval[null, 1 'cm']
Size(Interval[null, 1 'cm'])
end of Interval[1 '1', null]
width of Interval[1 '1', null]
Size(Interval[1 '1', null])
end of Interval(0, null]
start of Interval[null, 5)
width of Interval(0, null]
Interval[null as Integer, null as Integer] is null
start of Interval[null as Integer, null as Integer]
end of Interval[null as Integer, null as Integer]
Interval[null as Long, null as Long] is null
start of Interval[null as Long, null as Long]
end of Interval[null as Long, null as Long]
Interval[null as Decimal, null as Decimal] is null
start of Interval[null as Decimal, null as Decimal]
end of Interval[null as Decimal, null as Decimal]
Interval[null as Quantity, null as Quantity] is null
start of Interval[null as Quantity, null as Quantity]
end of Interval[null as Quantity, null as Quantity]
Interval[null as Date, null as Date] is null
start of Interval[null as Date, null as Date]
end of Interval[null as Date, null as Date]
Interval[null as DateTime, null as DateTime] is null
start of Interval[null as DateTime, null as DateTime]
end of Interval[null as DateTime, null as DateTime]
Interval[null as Time, null as Time] is null
start of Interval[null as Time, null as Time]
end of Interval[null as Time, null as Time]
Interval[null, null] is null
Interval[null as Integer, null as Integer] contains 5
Interval[null as Integer, null as Integer) contains 5
Interval[null as Integer, null as Integer] includes Interval[1, 5]
Interval[null as Time, null as Time] meets Interval[@T10, @T11]
Interval(null as Integer, null as Integer) contains 5
Interval[null as Integer, null as Integer) includes Interval[1, 5]
width of Interval[null as Integer, null as Integer]
width of Interval[null as Long, null as Long]
Interval[-2147483648, 9] includes Interval[null, 9]
Interval[-2147483648L, 9L] includes Interval[null, 9L]
Interval[1, 2147483647] includes Interval[1, null]
Interval[1, 2147483647] = Interval[1, null]
Interval[1, 2147483647] ~ Interval[1, null]
Interval[1, null] = Interval[1, null]
Interval[1, 9] includes Interval[1, null]
Interval[1, null] included in Interval[1, 9]
Interval[2147483647, null] properly includes 2147483647
Interval[2147483647, null) properly includes 2147483647
Interval[2147483647, null) contains 2147483647
Interval[2147483647L, null] properly includes 2147483647L
Interval[2147483647L, null) contains 2147483647L
Interval[2147483647, null) includes Interval[2147483647, null)
Interval[2147483647, 2147483647] includes Interval[2147483647, null)
Interval[2147483647L, 2147483647L] includes Interval[2147483647L, null)
Interval[1, null] before Interval[5, 9]
Interval[5, 9] after Interval[1, null]
Interval[1, null] overlaps Interval[5, 9]
Interval[1, null] overlaps after Interval[0, 9]
Interval[1, null] overlaps before Interval[0, 9]
Interval[1, null] ends Interval[0, null]
Interval[1, null] ends Interval[0, 2147483647]
Interval[1, null] starts Interval[1, 5]
Interval[null, 4] meets Interval[5, 9]
Interval[1, null] meets Interval[5, 9]
Interval[1, null] same or before Interval[5, 9]
Interval[1.0, null] before Interval[5.0, 9.0]
Interval[1 'cm', null] before Interval[5 'cm', 9 'cm']
Interval[1 'cm', null] ends during Interval[5 'cm', 9 'cm']
Interval[1 'cm', 9 'cm'] includes Interval[1 'cm', null]
Interval[1, null] contains 3000000000L
Interval[1, null] contains 2147483648L
Interval[1, null] contains 2147483647.5
Interval[1, null] includes Interval[1L, null]
Interval[1L, null] includes Interval[1, null]
Interval[1, 2147483647L] includes Interval[1, null]
Interval[1, 2147483647.0] includes Interval[1, null]
Interval[1.0, null] includes Interval[1, null]
Interval[1, null] = Interval[1L, null]
Interval[1, null] = Interval[1.0, null]
Interval[1, null] includes Interval[1 '1', 2 '1']
Interval[1, null] union Interval[5, 9]
Interval[1, null] intersect Interval[5, 9]
Interval[1, null] intersect Interval[5, null]
Interval[1, null] except Interval[5, 9]
Interval[1, null] except Interval[5, 2147483647]
Interval[1, 9] except Interval[5, null]
collapse { Interval[1, null], Interval[5, 9] }
collapse { Interval[1, 4], Interval[5, null] }
collapse { Interval[1, null], Interval[2, null] }
Interval[1L, null] except Interval[5L, 9L]
Interval[1.0, null] except Interval[5.0, 9.0]
Interval[1 'cm', null] except Interval[5 'cm', 9 'cm']
end of (Interval[1, null] intersect Interval[5, null])
end of (Interval[1, null] union Interval[5, 9])
Interval[1, null].high
point from Interval[2147483647, null]
{ Interval[1, null] } contains Interval[1, 2147483647]
expand Interval[2147483645, null]
end of (First({ Interval[1, null], Interval[2, 3] }))
end of (if true then Interval[1, null] else Interval[2L, 3L])
end of Coalesce(Interval[1, null], Interval[1.0, 2.0])
end of (Interval[1, null] as Interval<Integer>)
end of Interval[1, null as Long]
end of Interval[null as Integer, null]
end of (from { 1 } X return Interval[X, null])[0]
(end of Interval[1, null]) + 1
end of Interval[1, null] in {null as Integer}
Interval[2, null] ends during {null as Integer}
5 in Interval[null, null as Integer]
maximum Quantity
minimum Quantity
end of Interval[1 'cm', null] > 5 'cm'
Interval[1 'cm', null] before Interval[5 'm', 9 'm']
Interval[1 'cm', null] includes Interval[1 'cm', 99999999999999999999.99999999 'cm']
Interval[1 'cm', 99999999999999999999.99999999 'cm'] includes Interval[1 'cm', null]
Interval[1 'cm', 99999999999999999999.99999999 'cm'] = Interval[1 'cm', null]
Interval[1 'cm', null] ends Interval[0 'cm', null]
Interval[1 'cm', null] ends Interval[0 'm', null]
Interval[2147483647, null] properly includes 2147483647L
Interval[2147483647, null] properly includes 2147483647.0
Interval[2147483647, null) properly includes 2147483647L
2147483647L properly included in Interval[2147483647, null]
Interval[1, null] ends Interval[0L, null]
Interval[1, null] ends Interval[0L, 2147483647L]
Interval[1, null] ends Interval[0L, 9223372036854775807L]
Interval[1, null] ends Interval[0.0, null]
Interval[1, null] ends Interval[0.0, 2147483647.0]
Interval[1, null] same or before Interval[2147483647, null]
Interval[1, null] same or before 2147483647
Interval[1, null] before 2147483647L
Interval[1, null] before 3000000000L
Interval[1, null] before 3000000000.0
Interval[1, null] meets Interval[3000000000L, 4000000000L]
Interval[1, null] meets before Interval[2147483648L, 4000000000L]
Interval[0, 2147483647] same as Interval[0, null]
Interval[1, null] starts Interval[1, null]
Interval[1, 5] starts Interval[1, null]
Interval[1L, null] starts Interval[1L, 5L]
Interval[1.0, null] starts Interval[1.0, 5.0]
Interval[null, 5] ends Interval[1, 5]
Interval[@2020-01-01, null] starts Interval[@2020-01-01, @2020-01-05]
Interval[1, null) starts Interval[1, 5]
Interval[1, null] during Interval[0, null]
Interval[1, null] properly included in Interval[0, null]
Interval[1, null] properly includes Interval[1, 2147483647]
Interval[1, null] properly includes Interval[1, 5]
Interval[1L, null] properly includes Interval[1L, 9223372036854775807L]
Interval[1, null] union Interval[2147483647, null]
Interval[null, 5] except Interval[3, 9]
Interval[null, 5] except Interval[null, 3]
Interval[1, null] except Interval[5, null]
Interval[1L, null] except Interval[5L, null]
Interval[1 'cm', null] except Interval[5 'cm', null]
Interval[1.0, null] except Interval[5.0, null]
Interval[1, null] !~ Interval[1, 2147483647]
Interval[1L, null] ~ Interval[1, null]
distinct { Interval[1, null], Interval[1, 2147483647] }
IndexOf({ Interval[1, 2147483647] }, Interval[1, null])
Min({ end of Interval[1, null], 5 })
end of Interval[(years between @2012 and @2014), null]
Interval[(years between @2012 and @2014), null] before Interval[5, 9]
collapse { Interval[1, null], Interval[5, 9] } per 1
collapse { Interval[null, 5], Interval[7, 9] }
collapse { Interval[null, 5], Interval[6, 9] }
expand Interval[2147483645, null] per 1
expand { Interval[2147483645, null] } per 1
expand Interval[null, -2147483646] per 1
successor of (end of Interval[1, null])
predecessor of (start of Interval[null, 1])
(end of Interval[1, null]) is Integer
(end of Interval[1L, null]) is Long
(end of Interval[1, null]) = maximum Integer
(end of Interval[1L, null]) = maximum Long
(end of Interval[1.0, null]) = maximum Decimal
Interval[1, null] overlaps before Interval[0, null]
Interval[1, null] overlaps after Interval[0, null]
Interval[0, 9] overlaps after Interval[5, null]
Interval[5, 9] overlaps before Interval[1, null]
Interval[0, 9] overlaps before Interval[5, null]
duration in days of Interval[@2020-01-01, null]
Interval[null as Integer, 5] contains 3
Interval[1, 5 as Integer] contains 3
width of Interval[2.0, null as Decimal]
ToString(end of Interval[1, null])
ToString(Interval[1, null])
Interval[1, null].highClosed
Interval[System.Quantity { value: 1.0, unit: 'cm' }, null] before Interval[5 'cm', 9 'cm']
successor of (end of First({Interval[1, null]}))
(end of First({Interval[1, null]})) + 1
Size(First({Interval[0, null]}))
W(Interval[1, null])
Wo(Interval[1, null])
Sz(Interval[1, null])
En(Interval[1, null])
end of (Interval[1, null] as Interval<Long>)
Interval[1, 5] as Interval<Long>
end of (convert Interval[1, null] to Interval<Long>)
Interval[1 '%', 5 '%'] starts Interval[1 '%', null]
end of (Interval[null, 3] union Interval[1, null])
(Interval[null, 3] union Interval[1, null])
(Interval[null, 3] union Interval[1, null]) contains 0
J properly includes Interval[1, 2147483647]
J except Interval[1, 2147483647]
Interval[1, null] except Interval[1, 2147483647]
Count(expand Interval[2147483645, null] per 1)
J starts Interval[1, 2147483647]
J includes Interval[1, 2147483647]
J includes Interval[1, 5]
Interval[1, 5] includes J
J includes J
J = J
J before Interval[2147483648L, null]
Interval[1, 5] is Interval<Long>
Interval[1, null] as Interval<Integer>
Interval[1L, null] as Interval<Long>
end of Interval[1 '%', null]
Interval[1 'cm', null] includes Interval[1 'cm', 5 'cm']
end of (Interval[1.0, null] union Interval[null, 3.0])
First({Interval[1, null]}) before Interval[5, 9]
First({end of Interval[1, null]}) + 1
First({2147483647}) + 1
(if true then end of Interval[1, null] else 1) + 1
(if true then 2147483647 else 1) + 1
P1(end of Interval[1, null])
P1(2147483647)
Size(First({Interval[0, 2147483647]}))
(end of First({Interval[1, 2147483647]})) + 1
(Interval[1, null] intersect Interval[0, 2147483647]) ~ Interval[1L, 2147483647L]
(Interval[0, 2147483647] intersect Interval[1, null]) ~ Interval[1L, 2147483647L]
First(collapse {Interval[1, null], Interval[2, 5], Interval[3L, 6L]}) ~ Interval[1, 2147483647]
end of (Interval[First({1}), null] as Interval<Long>)
Interval[First({1}), 5] as Interval<Long>
end of First({Interval[1, null]} as List<Interval<Long>>)
{Interval[1, 5]} as List<Interval<Long>>
start of ((convert Interval[1,3] to Interval<Long>) as Interval<Long>)
Interval[1,1] starts Interval[1,null)
Interval[@2020-01-01,@2020-01-01] starts Interval[@2020-01-01,null)
Interval[5,5] ends Interval(null, 5]
Interval[1, 5] starts Interval[1,null)
J overlaps after Interval[1,2147483647]
J overlaps Interval[1,2147483647]
J meets before Interval[2147483648L, 2147483650L]
J overlaps after Interval[1, 5]
J overlaps before Interval[2, 5]
J before Interval[5, 9]
J starts Interval[1, 5]
J starts J
Interval[1, 5] starts J
Interval[5, 9] starts Interval[1, null)
Interval[2,null] includes Interval[2 '1', 99999999999999999999.99999999 '1']
Interval[2 '1', 99999999999999999999.99999999 '1'] = Interval[2,null]
end of ((Interval[1,4] union Interval[3L,6L]) as Interval<Long>)
end of ((Interval[3L,6L] union Interval[1,4]) as Interval<Long>)
end of ((Interval[1,4] intersect Interval[3L,6L]) as Interval<Long>)
First({Interval[2,null], Interval[2L,4L]}) = Interval[2,2147483647]
First({Interval[2,null], Interval[2L,4L]}) = Interval[2,9223372036854775807L]
(if true then Interval[2,null] else Interval[2L,4L]) = Interval[2,2147483647]
Coalesce(Interval[2,null], Interval[2L,4L]) = Interval[2,2147483647]
end of (convert Interval[2,null] to Interval<Decimal>)
end of (convert Interval[2,null] to Interval<Quantity>)
end of (convert Interval[2,null] to Interval<System.Quantity>)
Interval[1 'cm', null] contains 5 'cm'
5 'cm' in Interval[null, 9 'cm']
convert Interval[2,4] to Interval<Decimal>
First(collapse {Interval[1,null], Interval[2,2147483647]}) ends Interval[0L,2147483647L]
First(collapse {Interval[2,2147483647], Interval[1,null]}) ends Interval[0L,2147483647L]
First(collapse {Interval[null,9], Interval[-2147483648,5]}) starts Interval[-2147483648L,20L]
First(collapse {Interval(2147483647.0, null], Interval[null, 9223372036854775807L]}) ends Interval[null, 9223372036854775807L]
First(collapse {Interval[null, 9223372036854775807L], Interval(2147483647.0, null]}) starts Interval[null, 9223372036854775807L]
First(collapse {Interval[1.0, null], Interval[null, 5L]}) ends Interval[null, 9223372036854775807L]
collapse {Interval[1.0, null], Interval[null, 9223372036854775807L]}
(Interval[1.0, null] union Interval[null, 5.0]) ends Interval[null, 9223372036854775807L]
start of (Interval[1.0, 3.0] union Interval[1 '1', 5 '1'])
end of (Interval[1 '1', 5 '1'] intersect Interval[1.0, 3.0])
Interval(null, 5] = Interval[null, 5]
end of Interval[1, null as Decimal]
start of (Interval[1.0, null] union Interval[null, 1L))
end of Interval[First({1}), null]
end of Interval[if true then 1 else 2, null]
({1, 2}) X return end of Interval[X, null]
end of Interval[Count({1}), null]
end of Interval[1 + 1, null]
end of First({ Interval[1, null] })
First({ Interval[1, null] }) before Interval[5, 9]
Interval[2, null] before start of Interval[5, 20]
"""

# Each type: two values, the extreme in words or, for a Quantity, as written.
GRID = {
    "Integer": ("1", "5", "maximum Integer", "minimum Integer"),
    "Long": ("1L", "5L", "maximum Long", "minimum Long"),
    "Decimal": ("1.0", "5.0", "maximum Decimal", "minimum Decimal"),
    "Quantity": ("1 '1'", "5 '1'", "99999999999999999999.99999999 '1'", "-99999999999999999999.99999999 '1'"),
    "Date": ("@2020-01-01", "@2020-01-05", "maximum Date", "minimum Date"),
    "DateTime": ("@2020-01-01T10:00:00.000", "@2020-01-05T10:00:00.000", "maximum DateTime", "minimum DateTime"),
    "Time": ("@T10:00:00.000", "@T14:00:00.000", "maximum Time", "minimum Time"),
}


def grid():
    out = []
    for kind, (a, b, most, least) in GRID.items():
        high, low = f"Interval[{a}, null]", f"Interval[null, {b}]"
        up, down = f"Interval[{a}, {most}]", f"Interval[{least}, {b}]"
        out += [f"end of {high}", f"start of {low}", f"point from Interval[{most}, null]",
                f"point from Interval[null, {least}]", f"predecessor of (start of {low})",
                f"successor of (end of {high})", f"{high} contains {most}", f"{low} contains {least}"]
        if kind in NUMERIC:
            out += [f"width of {high}", f"Size({high})", f"width of {low}", f"Size({low})"]
        for iv, written, other in ((high, up, f"Interval[{a}, {b}]"), (low, down, f"Interval[{a}, {b}]")):
            out += [f"{iv} = {written}", f"{iv} ~ {written}", f"{iv} includes {written}", f"{written} includes {iv}",
                    f"{iv} properly includes {written}", f"{iv} properly includes {other}",
                    f"{other} starts {iv}", f"{other} ends {iv}", f"{iv} starts {other}", f"{iv} ends {other}",
                    f"{iv} before {other}", f"{iv} after {other}", f"{iv} meets {other}", f"{iv} overlaps {other}",
                    f"{iv} union {other}", f"{iv} intersect {other}", f"{iv} except {other}",
                    f"collapse {{ {iv}, {other} }}"]
    # Integer, Long and Decimal against each other, in both orders.
    for x in ("Integer", "Long", "Decimal"):
        for y in ("Integer", "Long", "Decimal"):
            if x == y:
                continue
            (a, _, _, _), (c, d, most, _) = GRID[x], GRID[y]
            iv = f"Interval[{a}, null]"
            out += [f"{iv} ends Interval[{c}, {most}]", f"{iv} = Interval[{c}, {most}]",
                    f"{iv} includes Interval[{c}, {most}]", f"Interval[{c}, {most}] includes {iv}",
                    f"{iv} before Interval[{d}, {most}]", f"end of ({iv} union Interval[{c}, {d}])"]
    return out


def expressions():
    out, seen = [], set()
    for expr in [line.strip() for line in PROBES.split("\n") if line.strip()] + grid():
        if expr not in seen:
            seen.add(expr)
            out.append(expr)
    return out


def definitions():
    return {f"D{i + 1}": expr for i, expr in enumerate(expressions())}


# What the oracle does not model, and must refuse rather than answer.
REFUSED = (
    "Interval[null as Integer, null] contains 5",
    "Interval[null, null] is null",
    "Interval[1, null].high",
    "expand Interval[2147483645, null] per 1",
    "start of Interval(2147483647, null]",
    "Interval[5, 1] contains 3",
    "Interval[@2020-01, null] contains @2020-01-01",
    "Interval[@2020-01-01T10:00:00.000Z, null] contains @2020-01-01T10:00:00.000",
    "Interval[1, null) ~ Interval[1, 5]",
    "Interval[1, null] union Interval[5, null)",
)


def accepted():
    out = []
    for expr in REFUSED:
        try:
            oracle(expr)
            out.append(expr)
        except Refused:
            pass
    return out


# ------------------------------------------------------------------------ checking


def split(text):
    """The parts of a list or an interval of the snapshot, at the top level."""
    out, depth, at = [], 0, 0
    for i, c in enumerate(text):
        depth += c in "[("
        depth -= c in "])"
        if c == "," and depth == 0:
            out.append(text[at:i].strip())
            at = i + 1
    return out + [text[at:].strip()] if text.strip() else []


# The offset an answer writes: the oracle reads the digits, and holds the offset to
# the one of the value it expects. A literal of the area writes none, and the
# extreme DateTime is at UTC (plan 023).
OFFSET = re.compile(r"(Z|[+-]\d\d:\d\d)$")


def written(kind):
    """The type a snapshot writes for a value of a kind: this engine does not tell a
    Long from an Integer at run time, and writes both as Integer."""
    return "Integer" if kind == "Long" else kind


def offset_of(text):
    m = OFFSET.search(text)
    return m.group(1) if m else ""


def matches(want, got, pinned=False):
    """Whether an answer of the snapshot is the oracle's. An answer pinned by
    hand, or a reference's, may write a bound without its type."""
    if want is Failed or got.startswith("error:"):
        return want is Failed and got.startswith("error:")
    if want is None or got == "null":
        return want is None and got == "null"
    if isinstance(want, bool):
        return got == f"Boolean {str(want).lower()}"
    if isinstance(want, str):
        return got == f'String "{want}"'
    if isinstance(want, list):
        if not got.startswith(("List[", "{")):
            return False
        parts = split(got[got.index("[" if got[0] == "L" else "{") + 1:-1])
        return len(parts) == len(want) and all(matches(w, g, pinned) for w, g in zip(want, parts))
    if isinstance(want, Val):
        head, _, rest = got.partition(" ")
        if want.kind in ("Date", "DateTime", "Time"):
            shown = rest.removeprefix("@").removeprefix("T")
            prefix = {"Date": "@", "DateTime": "@", "Time": "@T"}[want.kind]
            try:
                value = temporal(prefix + OFFSET.sub("", shown))
            except Refused:
                return False
            return head == want.kind and value.lo == want.lo and (pinned or offset_of(shown) == want.offset)
        if head == "Quantity":
            number, _, unit = rest.partition(" ")
            return want.kind == "Quantity" and Decimal(number) == want.lo and unit.strip("'") == want.unit
        return head == written(want.kind) and Decimal(rest) == want.lo
    if not got.startswith("Interval"):
        return False
    low, high = split(got[9:-1])
    closed = (got[8] == "[", got[-1] == "]")
    ends = []
    for text in (low, high):
        if text == "null":
            ends.append(None)
            continue
        head, _, rest = text.partition(" ")
        if pinned and head[0] in "-0123456789":
            head, rest = "Quantity" if rest else written(want.kind), text
        if head != written(want.kind):
            return False
        if head == "Quantity":
            number, _, unit = rest.partition(" ")
            ends.append(Val("Quantity", Decimal(number), unit=unit.strip("'")))
        elif head in NUMERIC:
            ends.append(Val(head, Decimal(rest)))
        else:
            prefix = "@T" if head == "Time" else "@"
            try:
                ends.append(temporal(prefix + OFFSET.sub("", rest.removeprefix("@").removeprefix("T"))))
            except Refused:  # another offset than the oracle reads
                return False
    other = Iv(ends[0], ends[1], closed[0], closed[1], want.kind)
    # What the engine answers is held to the written form too, which the design
    # fixes: a bound stays null or written as the operand gave it, a set operator
    # and collapse preferring the written one on a tie (plan 039, design 9).
    if not pinned:
        if closed != (want.lc, want.hc):
            return False
        for bound, text in ((want.low, low), (want.high, high)):
            if (bound is None) != (text == "null") or bound is not None and offset_of(text) != bound.offset:
                return False
    return all(x.lo == y.lo and x.hi == y.hi and x.unit == y.unit
               for x, y in zip(bounds(want, want.kind), bounds(other, want.kind)))


def show(v):
    if v is Failed:
        return "an error"
    if v is None:
        return "null"
    if isinstance(v, bool):
        return str(v).lower()
    if isinstance(v, str):
        return repr(v)
    if isinstance(v, list):
        return "{" + ", ".join(show(x) for x in v) + "}"
    if isinstance(v, Iv):
        return f"Interval{'[' if v.lc else '('}{show(v.low)}, {show(v.high)}{']' if v.hc else ')'} of {v.kind}"
    if v.kind == "Date":
        return f"@{dt.date.fromordinal(int(v.lo))}"
    if v.kind in ("DateTime", "Time"):
        day, ms = divmod(int(v.lo), 86400000)
        clock = f"{ms // 3600000:02}:{ms // 60000 % 60:02}:{ms // 1000 % 60:02}.{ms % 1000:03}"
        return f"@T{clock}" if v.kind == "Time" else f"@{dt.date.fromordinal(day)}T{clock}"
    return f"{v.lo}" + (f" '{v.unit}'" if v.unit else "")


# The rows where this engine does not give the oracle's answer and the plan says
# so, and the rows the oracle refuses: the expression, the answer of the engine as
# the snapshot writes it, and the entry of the plan.
NULLS = "1c63: an interval written with two nulls is a null interval, or is compared as one"
UNIT = "D2: the maximum Quantity has the unit 1, and beside another unit the operators stay as main has them"
TRANSLATION = "not modeled: the translator, not the evaluation of a closed null, decides the answer"
EXPAND = "design 9: expand of a closed null gives no points"
CERTAIN = "D3, 1c67: an Integer that is not certain to be one leaves the closed null unread"
MAXQ = "out of scope: maximum Quantity is null"
OVERFLOW = "D4, 1c67: an end of type that went through First, if or a function adds past 32 bits, as 2147483647 does"
CAST = "limit: a cast main accepts unchecked takes the type asked for"
UNION = "1c63: a union or a collapse leaves Interval[null, null], whose Decimal points are not read"
MIXED = "limit: union and intersect of Decimal and Quantity give a Decimal bound without a unit"
PROPERTY = "pre-existing defect: `.high` and `.highClosed` of an interval are valid CQL, and refused"
LONG = "pre-existing: a Long is not told from an Integer at run time, and `is Long` is false"

LIMITS = {
    "Interval[1 'cm', 9 'cm'] includes Interval[1 'cm', null]":
        ('Boolean false', UNIT),
    "Interval[1 'cm', null] includes Interval[1 'cm', 99999999999999999999.99999999 'cm']":
        ('Boolean true', UNIT),
    "Interval[1 'cm', 99999999999999999999.99999999 'cm'] includes Interval[1 'cm', null]":
        ('Boolean false', UNIT),
    "Interval[1 'cm', null] includes Interval[1 'cm', 5 'cm']":
        ('Boolean true', UNIT),
    'maximum Quantity':
        ('null', MAXQ),
    'minimum Quantity':
        ('null', MAXQ),
    'successor of (end of First({Interval[1, null]}))':
        ('Integer 2147483648', OVERFLOW),
    '(end of First({Interval[1, null]})) + 1':
        ('Integer 2147483648', OVERFLOW),
    'First({end of Interval[1, null]}) + 1':
        ('Integer 2147483648', OVERFLOW),
    'First({2147483647}) + 1':
        ('Integer 2147483648', OVERFLOW),
    '(if true then end of Interval[1, null] else 1) + 1':
        ('Integer 2147483648', OVERFLOW),
    '(if true then 2147483647 else 1) + 1':
        ('Integer 2147483648', OVERFLOW),
    'P1(end of Interval[1, null])':
        ('Integer 2147483648', OVERFLOW),
    'P1(2147483647)':
        ('Integer 2147483648', OVERFLOW),
    '(end of First({Interval[1, 2147483647]})) + 1':
        ('Integer 2147483648', OVERFLOW),
    'J properly includes Interval[1, 2147483647]':
        ('null', CERTAIN),
    'J starts Interval[1, 2147483647]':
        ('null', CERTAIN),
    'J overlaps after Interval[1,2147483647]':
        ('null', CERTAIN),
    'end of Interval[First({1}), null]':
        ('null', CERTAIN),
    'end of Interval[if true then 1 else 2, null]':
        ('null', CERTAIN),
    'end of (Interval[First({1}), null] as Interval<Long>)':
        ('Integer 9223372036854775807', CAST),
    'Interval[First({1}), 5] as Interval<Long>':
        ('Interval[Integer 1, Integer 5]', CAST),
    'end of First({Interval[1, null]} as List<Interval<Long>>)':
        ('Integer 9223372036854775807', CAST),
    '{Interval[1, 5]} as List<Interval<Long>>':
        ('List[Interval[Integer 1, Integer 5]]', CAST),
    'end of (Interval[1.0, null] union Interval[null, 3.0])':
        ('null', UNION),
    'First(collapse {Interval(2147483647.0, null], Interval[null, 9223372036854775807L]}) ends Interval[null, 9223372036854775807L]':
        ('null', UNION),
    'First(collapse {Interval[null, 9223372036854775807L], Interval(2147483647.0, null]}) starts Interval[null, 9223372036854775807L]':
        ('null', UNION),
    'First(collapse {Interval[1.0, null], Interval[null, 5L]}) ends Interval[null, 9223372036854775807L]':
        ('null', UNION),
    '(Interval[1.0, null] union Interval[null, 5.0]) ends Interval[null, 9223372036854775807L]':
        ('null', UNION),
    'start of (Interval[1.0, null] union Interval[null, 1L))':
        ('null', UNION),
    "start of (Interval[1.0, 3.0] union Interval[1 '1', 5 '1'])":
        ('Decimal 1.0', MIXED),
    "end of (Interval[1 '1', 5 '1'] intersect Interval[1.0, 3.0])":
        ('Decimal 3.0', MIXED),
}

UNMODELED = {
    'Interval[1, null].high':
        ('error:', PROPERTY),
    'Interval[1, null].highClosed':
        ('error:', PROPERTY),
    'Interval[null as Integer, null as Integer] is null':
        ('Boolean true', NULLS),
    'start of Interval[null as Integer, null as Integer]':
        ('null', NULLS),
    'end of Interval[null as Integer, null as Integer]':
        ('null', NULLS),
    'Interval[null as Long, null as Long] is null':
        ('Boolean true', NULLS),
    'start of Interval[null as Long, null as Long]':
        ('null', NULLS),
    'end of Interval[null as Long, null as Long]':
        ('null', NULLS),
    'Interval[null as Decimal, null as Decimal] is null':
        ('Boolean true', NULLS),
    'start of Interval[null as Decimal, null as Decimal]':
        ('null', NULLS),
    'end of Interval[null as Decimal, null as Decimal]':
        ('null', NULLS),
    'Interval[null as Quantity, null as Quantity] is null':
        ('Boolean true', NULLS),
    'start of Interval[null as Quantity, null as Quantity]':
        ('null', NULLS),
    'end of Interval[null as Quantity, null as Quantity]':
        ('null', NULLS),
    'Interval[null as Date, null as Date] is null':
        ('Boolean true', NULLS),
    'start of Interval[null as Date, null as Date]':
        ('null', NULLS),
    'end of Interval[null as Date, null as Date]':
        ('null', NULLS),
    'Interval[null as DateTime, null as DateTime] is null':
        ('Boolean true', NULLS),
    'start of Interval[null as DateTime, null as DateTime]':
        ('null', NULLS),
    'end of Interval[null as DateTime, null as DateTime]':
        ('null', NULLS),
    'Interval[null as Time, null as Time] is null':
        ('Boolean true', NULLS),
    'start of Interval[null as Time, null as Time]':
        ('null', NULLS),
    'end of Interval[null as Time, null as Time]':
        ('null', NULLS),
    'Interval[null, null] is null':
        ('Boolean true', NULLS),
    'Interval[null as Integer, null as Integer] contains 5':
        ('Boolean false', NULLS),
    'Interval[null as Integer, null as Integer) contains 5':
        ('Boolean false', NULLS),
    'Interval[null as Integer, null as Integer] includes Interval[1, 5]':
        ('null', NULLS),
    'Interval[null as Time, null as Time] meets Interval[@T10, @T11]':
        ('null', NULLS),
    'Interval(null as Integer, null as Integer) contains 5':
        ('Boolean false', NULLS),
    'Interval[null as Integer, null as Integer) includes Interval[1, 5]':
        ('null', NULLS),
    'width of Interval[null as Integer, null as Integer]':
        ('null', NULLS),
    'width of Interval[null as Long, null as Long]':
        ('null', NULLS),
    'end of Interval[null as Integer, null]':
        ('null', NULLS),
    '5 in Interval[null, null as Integer]':
        ('Boolean false', NULLS),
    "Interval[1 'cm', null] except Interval[5 'cm', 9 'cm']":
        ('null', UNIT),
    "Interval[1 'cm', null] except Interval[5 'cm', null]":
        ('null', UNIT),
    'end of (from { 1 } X return Interval[X, null])[0]':
        ('error:', TRANSLATION),
    'ToString(Interval[1, null])':
        ('String "Interval[1, null]"', TRANSLATION),
    'end of (convert Interval[2,null] to Interval<Quantity>)':
        ('Integer 2147483647', TRANSLATION),
    'expand Interval[2147483645, null]':
        ('List[]', EXPAND),
    'expand Interval[2147483645, null] per 1':
        ('List[]', EXPAND),
    'expand { Interval[2147483645, null] } per 1':
        ('List[]', EXPAND),
    'expand Interval[null, -2147483646] per 1':
        ('List[]', EXPAND),
    'Count(expand Interval[2147483645, null] per 1)':
        ('Integer 0', EXPAND),
    '({1, 2}) X return end of Interval[X, null]':
        ('List[null]', CERTAIN),
}

# Answers that differ from the text and that the plan does not write: defects of
# this engine, kept with the oracle's answer as the expected one.
FINDINGS = {
    '(end of Interval[1L, null]) is Long':
        ('Boolean false', LONG),
}


def engine_answers(path):
    out = {}
    for line in open(path, encoding="utf-8"):
        n, _, a = line.rstrip("\n").partition("\t")
        out[n] = a
    return out


def recorded(answer, got):
    """An error is recorded by its kind: its message names a position."""
    return got.startswith(answer) if answer == "error:" else got == answer


def judge(expr, got):
    """(state, expected, reason) of an answer: agrees, limit, defect, unmodeled
    or finding."""
    try:
        want = oracle(expr)
    except Refused as why:
        if expr in UNMODELED and recorded(UNMODELED[expr][0], got):
            return "unmodeled", None, UNMODELED[expr][1]
        return "finding", None, f"refused by the oracle ({why}) and not recorded"
    if matches(want, got):
        return "agrees", want, ""
    for state, table in (("limit", LIMITS), ("defect", FINDINGS)):
        if expr in table and recorded(table[expr][0], got):
            return state, want, table[expr][1]
    return "finding", want, "not the answer of the oracle"


# What no row of the area asks, asked of the oracle itself: nulls in a list
# (Appendix B, Count, Distinct, IndexOf, Min).
NULLS_IN_LISTS = {
    "Count({1, null as Integer})": "Integer 1",
    "Count({null as Integer})": "Integer 0",
    "Count(distinct {null as Integer, 5, null as Integer})": "Integer 1",
    "IndexOf({null as Integer, 5}, 5)": "Integer 1",
    "IndexOf({null as Integer, 5}, null)": "null",
    "Min({null as Integer, 5})": "Integer 5",
    "Min({null as Integer})": "null",
    "Count(null as List<Integer>)": "Integer 0",
    "Count(collapse (null as List<Interval<Integer>>))": "Integer 0",
    "Count(distinct (null as List<Integer>))": "Integer 0",
    "First(null as List<Integer>)": "null",
    "IndexOf(null as List<Integer>, 1)": "null",
    "Min(null as List<Integer>)": "null",
    "collapse (null as List<Interval<Integer>>)": "null",
    "collapse null": "null",
    "distinct (null as List<Integer>)": "null",
}

# Only a bound written by hand may lack its type: the answer, whether it is one,
# and whether it matches `Interval[1, 5]`.
UNTYPED_BOUNDS = [
    ("Interval[Integer 1, Integer 5]", False, True),
    ("Interval[1, Integer 5]", False, False),
    ("Interval[Integer 1, 5]", False, False),
    ("Interval[1, 5]", True, True),
]


def check(path):
    answers = engine_answers(path)
    count, limits, bad = {}, {}, 0
    for expr, want in NULLS_IN_LISTS.items():
        said = pin(oracle(expr))
        if said != want:
            bad += 1
            print(f"the oracle answers {said} to {expr}, the text {want}")
    for got, pinned, want in UNTYPED_BOUNDS:
        if matches(oracle("Interval[1, 5]"), got, pinned) is not want:
            bad += 1
            print(f"{got} {'pinned' if pinned else 'answered'} matches Interval[1, 5]: {not want}")
    for expr in accepted():
        bad += 1
        print(f"not modeled and not refused: {expr}")
    defs = definitions()
    for name, expr in defs.items():
        state, want, why = judge(expr, answers[name])
        count[state] = count.get(state, 0) + 1
        if state in ("limit", "defect", "unmodeled"):
            limits[why.split(":")[0]] = limits.get(why.split(":")[0], 0) + 1
        if state == "defect":
            print(f"known defect {name}: {expr}: engine {answers[name]}, oracle {show(want)}")
        if state == "finding":
            bad += 1
            said = show(want) if "oracle" in why and "refused" not in why else why
            print(f"{name}: {expr}: engine {answers[name]}, oracle {said}")
    for expr in (set(LIMITS) | set(UNMODELED) | set(FINDINGS)) - set(defs.values()):
        bad += 1
        print(f"recorded and not a row: {expr}")
    print(f"checked {len(defs)} rows: {dict(sorted(count.items()))}, by entry {dict(sorted(limits.items()))}, "
          f"{bad} disagreements")
    return bad


# -------------------------------------------------------------------- verdicts

REFNAME = {"java": "the Java engine", "js": "cql-execution"}


def pin(v):
    """The oracle's answer as a manifest writes one."""
    if v is Failed:
        return "error"
    if v is None:
        return "null"
    if isinstance(v, bool):
        return f"Boolean {str(v).lower()}"
    if isinstance(v, Val) and v.kind in NUMERIC:
        return f"{v.kind} {v.lo}" + (f" '{v.unit}'" if v.unit else "")
    raise Refused(f"no pin for {show(v)}")


RULE = (f'a closed null bound is read as the minimum or the maximum of the point type: "If the low bound of the interval is '
        f'null and closed, the interval is interpreted to start at the minimum value of the point type, and computations '
        f'involving the low boundary will be performed with that value", and the same of the high one (CQL 1.5.3, Logical '
        f'Specification, Interval, https://cql.hl7.org/N1A/04-logicalspecification.html; Appendix B, Start, End, {SPEC}; plan 039)')

ROWS = "docs/plans/039-closednull-rows.md"

# The verdicts about rows the oracle refuses, by expression and reference: the
# class, the answer expected, as a manifest writes it, and why.
ELM = "the Logical Specification makes no null interval of one whose bounds are two closed nulls (backlog 1c63)"
TRANSLATOR = "CQL 1.5.3 has no such operator or conversion, and the translator refuses it"
PROPERTIES = ('"Property expressions can also be used to access the boundary points and closed indicators for interval '
              'types using the property names low, high, lowClosed, and highClosed" (CQL 1.5.3, Author\'s Guide); this '
              'engine refuses the property, as before this change')


def unmodeled_verdict(expr, ref, refans):
    """(class, expected, why) of a divergence in a row the oracle refuses."""
    tag = UNMODELED.get(expr, ("", ""))[1]
    if expr in ("Interval[1, null].high", "Interval[1, null].highClosed"):
        return "own defect", "null" if expr.endswith(".high") else "Boolean true", PROPERTIES
    if expr == "ToString(Interval[1, null])":
        return "own defect", "error", "ToString takes no interval (Appendix B, ToString): " + TRANSLATOR
    if expr == "end of (convert Interval[2,null] to Interval<Quantity>)":
        return "own defect", "error", ("Quantity is FHIR.Quantity in a library that uses FHIR: " + TRANSLATOR
                                       + "; this engine hands the operand back unconverted")
    if tag == NULLS:
        if refans == "Integer 4294967295":
            return "reference defect", None, ('the width does not fit the type: "overflow and underflow will result in '
                                              'null" (Appendix B, Arithmetic Operators)')
        return "own defect", refans, ELM
    if tag == EXPAND:
        return "deliberate", None, (
            'the interval contributes no points: "implementations are allowed to not return results for such an interval" '
            f"(Appendix B, Expand), design 9; decided in plan 039, rows named in {ROWS}"
        )
    if tag == UNIT:
        return "reference defect", None, ('the maximum Quantity is "the maximum representable decimal value with a default '
                                          'unit (1)" (Appendix B, Maximum), which is not comparable with centimetres; the '
                                          "reference gives the extreme the unit of the other bound (plan 039, D2)")
    if tag == CERTAIN:
        return "own defect", refans, "an Integer from a query is not certain to be one (plan 039, D3; backlog 1c67)"
    return None


def why_wrong(expr, ref, refans, want):
    """Why a reference is wrong where this engine gives the oracle's answer."""
    quantity = "'cm'" in expr or "'%'" in expr
    wider = quantity or "Long" in expr or "Decimal" in expr or re.search(r"\d(L|\.\d)", expr)
    size = re.match(r"(width of|Size\(|W\(|Wo\(|Sz\(|width of)", expr)
    error = refans.startswith("error:")
    if ref == "java":
        if quantity:
            return ('it gives the extreme of a Quantity interval the unit of the other bound, and the maximum Quantity is '
                    '"the maximum representable decimal value with a default unit (1)" (Appendix B, Maximum; plan 039, D2)')
        if size:
            return ('the width or the size is the one of the written extreme: null where the type cannot hold it ("overflow '
                    'and underflow will result in null", Appendix B, Arithmetic Operators) and its value where it can '
                    '(Appendix B, Width, Size)')
        if re.match(r"\(?(successor|predecessor) of|\(end of", expr):
            return ('"If the argument is already the maximum value for the type, a null is returned", and the same of the '
                    'minimum (Appendix B, Successor, Predecessor)')
        if " per " in expr and error:
            return "it fails on the successor of the maximum of the type, where Collapse defines a result (Appendix B, Collapse)"
        if "properly include" in expr:
            return ("it asks the point to differ from the starting and the ending points (cqframework/cql-tests issue 152; "
                    "cqframework/clinical_quality_language 1854)")
        if error and "Low and high boundary values" in refans:
            return ("it fails to build the interval the closed null makes, whose starting point is the minimum of the type "
                    "and is before its ending point (Appendix B, Start)")
        if refans == "null":
            return "it answers null where every value of the unknown bound gives one answer (Appendix B, Start, End)"
    else:
        if size and wider is None:
            return ('it counts past the 32 bits of an Integer, or takes a point size of its own: "overflow and underflow '
                    'will result in null" (Appendix B, Arithmetic Operators, Width, Size)')
        if error:
            return "it does not evaluate this phrase over a Long (its own error)"
        if "properly include" in expr and refans == "null":
            return "it does not implement ProperContains or ProperIn and answers null to `properly includes` of a point"
        if wider and re.search(r"214748364\d", refans):
            return ("it takes the 32-bit Integer extreme for a closed null of a Long, a Decimal or a Quantity, whose "
                    'maximum is another (Appendix B, Maximum: "For Long, maximum returns the maximum signed 64-bit long")')
        if wider and "~" not in expr:
            return ("it does not read this closed null of a Long, a Decimal or a Quantity interval as the extreme of its "
                    "type (Appendix B, Start, End, Maximum)")
        if "~" in expr:
            return "its equivalence compares the null as written, not the starting and the ending points (Appendix B, Equivalent)"
        if "expand" in expr:
            return None
        if refans == "null":
            return "it answers null where the closed null gives both points (Appendix B, Start, End)"
        return ("it keeps the null unread and answers from the written bound, or returns bounds that hold other points "
                "(Appendix B, Start, End)")
    return None


def verdicts(path):
    defs = definitions()
    typed = engine_answers(path.replace("divergences", "answers"))
    lines, counts, left, named = [], {}, [], {}
    for line in open(path, encoding="utf-8").read().split("\n"):
        if not line or line.startswith("#"):
            lines.append(line)
            continue
        name, ref, _, _, _, refans, engans = line.split("\t")
        expr, who = defs[name], REFNAME[ref]
        state, want, reason = judge(expr, typed[name])
        said = refans.replace("\\n", " ").replace("\\t", " ")[:80]
        row = None
        if state == "unmodeled" or expr in ("Interval[1, null].high", "Interval[1, null].highClosed") \
                or expr.startswith(("ToString(Interval", "end of (convert Interval[2,null] to Interval<Quantity")):
            got = unmodeled_verdict(expr, ref, refans)
            if got:
                cls, expected, why = got
                row = cls, engans if expected is None else expected, why
        elif state == "agrees" and expr in ("end of (Interval[1, null] as Interval<Long>)",
                                            "Interval[1, 5] as Interval<Long>"):
            row = "deliberate", engans, (f'the reference refuses at translation a cast this engine answers at run time: "If '
                                         f'the argument is not of the specified type at run-time the result is null" (Appendix '
                                         f'B, As), design 10; decided in plan 039, rows named in {ROWS}')
        elif state == "agrees":
            at_utc = engans.startswith("DateTime") and engans.endswith("Z") and refans.startswith(engans[:-1])
            if at_utc:
                why = ("the same DateTime printed otherwise" if refans.endswith("+00:00") else
                       'the extreme DateTime at UTC, as the text allows: "implementations may choose to represent the maximum '
                       'DateTime value using a constant offset such as UTC" (Appendix B, Maximum)')
                row = "deliberate", engans, f"{why}; decided in plan 039, rows named in {ROWS}"
            elif isinstance(want, (Iv, list)) and not refans.startswith("error:") and matches(want, refans, pinned=True):
                row = "deliberate", engans, (f"the same intervals written otherwise: their starting and ending points are the "
                                             f"same, and this engine keeps a null bound as written (design 9); decided in plan 039, rows "
                                             f"named in {ROWS}")
            elif why := why_wrong(expr, ref, refans, want):
                row = "reference defect", engans, why
        else:
            row = "own defect", pin(want), reason
        if row is None:
            left.append((name, ref, expr, refans[:60], engans[:60]))
            lines.append(line)
            continue
        cls, expected, why = row
        if cls == "deliberate":
            named.setdefault(name, expr)
            evidence = f"deliberate: {why}; {RULE}"
        else:
            evidence = f"{cls}: {who} answers {said} to `{expr}`, and the expected answer is {expected}: {why}; {RULE}"
        counts[ref, cls] = counts.get((ref, cls), 0) + 1
        lines.append("\t".join([name, ref, cls, expected, evidence, refans, engans]))
    open(path, "w", encoding="utf-8").write("\n".join(lines))
    with open(ROWS, "w", encoding="utf-8") as out:
        out.write("# 039. Filas deliberadas del área `closednull`\n\nEscrito por `scripts/closednull-area.py --verdicts`. "
                  "Cada fila se decidió en `docs/plans/039-numeric-null-end-of-type.md`.\n\n")
        for name in sorted(named, key=lambda n: int(n[1:])):
            out.write(f"- {name}: `{named[name]}`\n")
    for k in sorted(counts):
        print(*k, counts[k], file=sys.stderr)
    print("left:", len(left), file=sys.stderr)
    for row in left:
        print("  ", *row, sep=" | ", file=sys.stderr)


def corpus():
    print("library Differential version '1.0'")
    print("using FHIR version '4.0.1'")
    print("include FHIRHelpers version '4.0.1'")
    print("""// Generated by scripts/closednull-area.py: the cases of
// docs/plans/039-numeric-null-end-of-type.md, where a closed null bound is the
// minimum or the maximum of the point type.""")
    print(HEADER)
    for name, expr in definitions().items():
        print(f"define {name}: {expr}")


if __name__ == "__main__":
    if "--verdicts" in sys.argv:
        verdicts(sys.argv[sys.argv.index("--verdicts") + 1])
    elif "--check" in sys.argv:
        sys.exit(1 if check(sys.argv[sys.argv.index("--check") + 1]) else 0)
    else:
        corpus()
