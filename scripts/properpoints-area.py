#!/usr/bin/env python3
# Writes testdata/snapshots/properpoints.cql, the area of plan 038
# (docs/plans/038-properly-includes-a-point.md), to standard output.
#
# Usage: python3 scripts/properpoints-area.py > testdata/snapshots/properpoints.cql
#        python3 scripts/properpoints-area.py --check testdata/snapshots/properpoints.answers.tsv
#            the answers of this engine held to the oracle
#        python3 scripts/properpoints-area.py --verdicts testdata/snapshots/properpoints.divergences.tsv
#            the classification of the divergences with the references
#
# The oracle is pure Python and shares nothing with the engine but the text of CQL
# 1.5.3 and the reading the plan records. It enumerates the points of an interval:
# every value a row writes, the two steps around it and the ends of the type, in the
# type the point and the bounds share. An unknown bound or point is each value it may
# be, and an answer they do not agree on is null. `properly includes` a point is
# `contains` and an interval of more than one point (Appendix B, Properly Includes).
#
# Each case is asked three ways: the phrase with the point, `contains` with it, and,
# where the two ask the same, the phrase with the unit interval [p, p], which both
# reference engines answer. A row is built from its parts, so nothing here reads CQL.
import calendar
import datetime as dt
import sys

SPEC = "https://cql.hl7.org/N1A/09-b-cqlreference.html"
SCALE = 10**8  # a Decimal is a count of its steps

U = "(years between @2012 and @2014)"  # 1 or 2
NUMERIC = ("Integer", "Long", "Decimal", "Quantity")


# ------------------------------------------------------------------------- values


def number(text, scale):
    """A numeric literal in steps of the common type: 1 for Integer, 1e-8 for Decimal."""
    text = text.removesuffix(" 'cm'").removesuffix("L")
    whole, _, frac = text.removeprefix("-").partition(".")
    value = int(whole) * scale + (int(frac.ljust(8, "0")) if frac else 0)
    return -value if text.startswith("-") else value


def temporal(kind, text):
    """The values a temporal literal may be: one where it is written to its full
    precision, each of its days, or its first and last instants, otherwise."""
    body = text[1:].removesuffix("Z")
    if kind == "Date":
        parts = [int(x) for x in body.split("-")]
        if len(parts) == 3:
            return [dt.date(*parts).toordinal()]
        y, months = parts[0], [parts[1]] if len(parts) == 2 else range(1, 13)
        return [dt.date(y, m, d).toordinal() for m in months for d in range(1, calendar.monthrange(y, m)[1] + 1)]
    date, _, time = body.partition("T")
    day = dt.date(*map(int, date.split("-"))).toordinal() if date else 1
    fields = time.split(":")
    h = int(fields[0])
    m = int(fields[1]) if len(fields) > 1 else None
    s = fields[2] if len(fields) > 2 else None
    base = (day - 1) * 86400000 + h * 3600000
    if m is None:
        return [base]  # a bound written to the hour or the minute steps by it
    base += m * 60000
    if s is None:
        return [base]
    whole, _, frac = s.partition(".")
    return [base + int(whole) * 1000 + int(frac.ljust(3, "0") or 0)]


def step_of(kind, texts):
    """The successor's distance: by the precision the bound is written to."""
    if kind in NUMERIC or kind == "Date":
        return 1
    body = texts.removesuffix("Z").partition("T")[2]
    return 1 if "." in body else {0: 3600000, 1: 60000, 2: 1000}[body.count(":")]


def written_to(kind, text):
    """The precision a literal is written to; seconds and milliseconds are one."""
    if kind in NUMERIC:
        return "number"
    if kind == "Date":
        return ("year", "month", "day")[text.count("-")]
    return ("hour", "minute", "second")[text.partition("T")[2].count(":")]


FINENESS = {"year": 0, "month": 1, "day": 2, "hour": 3, "minute": 4, "second": 5}

LIMITS = {
    "Integer": (-2**31, 2**31 - 1),
    "Long": (-2**63, 2**63 - 1),
    "Decimal": (-(10**28 - 1), 10**28 - 1),
    "Quantity": (-(10**28 - 1), 10**28 - 1),
    "Date": (1, dt.date.max.toordinal()),
    "DateTime": (0, dt.date.max.toordinal() * 86400000 - 1),
    "Time": (0, 86400000 - 1),
}


def unit(kind, value, precision):
    """The point of a precision a value falls in."""
    if precision is None:
        return value
    if kind == "Date":
        d = dt.date.fromordinal(value)
        return {"year": (d.year,), "month": (d.year, d.month), "day": (d.year, d.month, d.day)}[precision]
    if precision == "day":
        return value // 86400000
    return value // {"hour": 3600000, "minute": 60000, "second": 1000}[precision]


# ------------------------------------------------------------------------- oracle


def agreed(values):
    got = set(values)
    return got.pop() if len(got) == 1 else None


def and3(a, b):
    return False if False in (a, b) else None if None in (a, b) else True


class Case:
    """An interval, a point and the precision of the phrase. A bound is None for a
    null, U for the uncertainty, or a literal."""

    def __init__(self, kind, low, high, closure, point, precision=None):
        self.kind, self.low, self.high, self.closure = kind, low, high, closure
        self.point, self.precision = point, precision
        # What the oracle models: the bounds are written to one precision, a Date
        # one to the day, and only the point of a Date may be written to less. Any
        # other mix is unknown in ways it does not enumerate, and is refused. The Go
        # test TestProperlyIncludesAPointIsItsDefinition asks those.
        bounds = {written_to(kind, t) for t in (low, high) if t not in (None, U)}
        if kind == "Date" and bounds - {"day"} or kind != "Date" and \
                len(bounds | {written_to(kind, t) for t in (point,) if t != U}) > 1:
            raise ValueError(f"not modeled: {low}, {high}, {point}")
        # One offset, or none: the offset of the evaluation is not modeled.
        if kind == "DateTime" and len({t.endswith("Z") for t in (low, high, point) if t not in (None, U)}) > 1:
            raise ValueError(f"not modeled: an offset in one of {low}, {high}, {point}")
        # At a precision finer than a value is written to, the comparison is unknown
        # where the fields it has are the same (Same Or After), whatever its values
        # give. The two readings differ only where a bound is the first or the last
        # point of the partial value.
        if precision and point != U and FINENESS[precision] > FINENESS[written_to(kind, point)]:
            of_point = self.values(point)
            edges = {unit(kind, of_point[0], precision), unit(kind, of_point[-1], precision)}
            if kind != "Date" or any(unit(kind, v, precision) in edges
                                     for t in (low, high) if t not in (None, U) for v in self.values(t)):
                raise ValueError(f"not modeled: {precision} of {point} in {low}, {high}")
        # An interval that ends before it starts is an error, not an answer.
        ends = [self.start_and_end(*c) for c in self.completions()]
        if all(None not in e and e[0] > e[1] and self.has_points(e) for e in ends):
            raise ValueError(f"not an interval: {self.interval()}")

    def interval(self):
        def bound(t):
            return "null" if t is None else t
        return f"Interval{self.closure[0]}{bound(self.low)}, {bound(self.high)}{self.closure[1]}"

    def common(self):
        """The type the point and the bounds share, and its scale."""
        texts = [t for t in (self.low, self.high, self.point) if t not in (None, U)]
        if self.kind in ("Integer", "Long") and any("." in t for t in texts):
            return "Decimal", SCALE
        return self.kind, SCALE if self.kind in ("Decimal", "Quantity") else 1

    def values(self, text):
        kind, scale = self.common()
        if text == U:
            return [1 * scale, 2 * scale]
        if kind in NUMERIC:
            return [number(text, scale)]
        return temporal(kind, text)

    def completions(self):
        """The pairs of written values the interval may have: (low, high), each as
        written, None for a closed null, and "?" for an open one."""
        def side(text, closed):
            if text is None:
                return [None] if closed else ["?"]
            return self.values(text)
        return [(lo, hi) for lo in side(self.low, self.closure[0] == "[") for hi in side(self.high, self.closure[1] == "]")]

    def representatives(self):
        kind, _ = self.common()
        lo, hi = LIMITS[kind]
        out = {lo, lo + 1, hi - 1, hi}
        for text in (self.low, self.high, self.point):
            if text is None:
                continue
            steps = {1} if text == U else {step_of(kind, text), 1}
            for v in self.values(text):
                out.update(v + k * s for s in steps for k in (-2, -1, 0, 1, 2))
        return sorted(v for v in out if lo <= v <= hi)

    def start_and_end(self, low, high):
        """The starting and the ending point of a completion, None where unknown."""
        kind, scale = self.common()
        least, most = LIMITS[kind]
        low_step = step_of(kind, self.low) if self.low not in (None, U) else scale if self.low == U and kind == "Integer" else 1
        high_step = step_of(kind, self.high) if self.high not in (None, U) else 1
        start = None if low == "?" else least if low is None else low + (0 if self.closure[0] == "[" else low_step)
        end = None if high == "?" else most if high is None else high - (0 if self.closure[1] == "]" else high_step)
        return start, end

    def has_points(self, ends):
        """Whether both bounds have the successor or the predecessor they need."""
        least, most = LIMITS[self.common()[0]]
        return ends[0] <= most and ends[1] >= least

    def evaluate(self):
        """contains, and whether the interval holds more than one point."""
        kind, _ = self.common()
        least, most = LIMITS[kind]
        reps = self.representatives()
        points = self.values(self.point)
        held, larger = [], []
        for low, high in self.completions():
            start, end = self.start_and_end(low, high)
            if low != "?" and start > most:
                # An open bound with no successor: the interval has no starting point,
                # and only the other half can decide.
                larger += [True, False]
                held += [False] + [end is None or unit(kind, p, self.precision) <= unit(kind, end, self.precision) for p in points]
                continue
            if high != "?" and end < least:
                # Nor has it an ending point where the bound has no predecessor.
                larger += [True, False]
                held += [False] + [start is None or unit(kind, p, self.precision) >= unit(kind, start, self.precision) for p in points]
                continue
            # An unknown bound is between the other one and the end of the type.
            starts = [start] if start is not None else [r for r in reps if r <= (most if end is None else end)]
            ends = {r: [end] if end is not None else [e for e in reps if e >= r] for r in starts}
            for s in starts:
                for e in ends[s]:
                    inside = [r for r in reps if s <= r <= e]
                    larger.append(len({unit(kind, r, self.precision) for r in inside}) > 1)
                    for p in points:
                        if self.precision is None:
                            held.append(s <= p <= e)
                            continue
                        # At a precision a point is strictly past an open bound as
                        # written (plan 025), and at or past any other.
                        at = unit(kind, p, self.precision)
                        above = at > unit(kind, low, self.precision) if low not in (None, "?") and self.closure[0] == "(" \
                            else at >= unit(kind, s, self.precision)
                        below = at < unit(kind, high, self.precision) if high not in (None, "?") and self.closure[1] == ")" \
                            else at <= unit(kind, e, self.precision)
                        held.append(above and below)
        return agreed(held), agreed(larger)

    def same_as_unit(self):
        """Whether `properly includes [p, p]` asks what the phrase with p asks. An
        interval with an uncertain bound is not compared with another one."""
        kind, _ = self.common()
        open_known = (self.closure[0] == "(" and self.low is not None) or (self.closure[1] == ")" and self.high is not None)
        return kind == self.kind and U not in (self.low, self.high, self.point) and len(self.values(self.point)) == 1 and not (self.precision and open_known)


def text(case, form):
    of = f"{case.precision} of " if case.precision else ""
    iv, p = case.interval(), case.point
    if form == "point":
        return f"{iv} properly includes {of}{p}"
    if form == "contains":
        return f"{iv} contains {of}{p}"
    if form == "unit":
        return f"{iv} properly includes {of}Interval[{p}, {p}]"
    return f"{p} properly included in {of}{iv}"


def oracle(case, form):
    contained, larger = case.evaluate()
    return contained if form == "contains" else and3(contained, larger)


def strict(case):
    """The reading of the Java engine: after the starting point and before the
    ending one, each unknown where its bound is."""
    kind, _ = case.common()
    least, most = LIMITS[kind]
    (low, high) = case.completions()[0]
    if U in (case.low, case.high, case.point):
        return None
    start = None if low == "?" else least if low is None else low + (0 if case.closure[0] == "[" else step_of(kind, case.low))
    end = None if high == "?" else most if high is None else high - (0 if case.closure[1] == "]" else step_of(kind, case.high))
    if start is not None and start > most:
        start = None
    if end is not None and end < least:
        end = None
    points = [unit(kind, p, case.precision) for p in case.values(case.point)]
    after = None if start is None else agreed(p > unit(kind, start, case.precision) for p in points)
    before = None if end is None else agreed(p < unit(kind, end, case.precision) for p in points)
    return and3(after, before)


# --------------------------------------------------------------------------- cases

# type: before, low, mid, high, after, and the neighbors of low.
TYPES = {
    "Integer": ("0", "1", "3", "5", "6", "0", "2"),
    "Long": ("0L", "1L", "3L", "5L", "6L", "0L", "2L"),
    "Decimal": ("0.0", "1.0", "3.0", "5.0", "6.0", "0.99999999", "1.00000001"),
    "Quantity": ("0 'cm'", "1 'cm'", "3 'cm'", "5 'cm'", "6 'cm'", "0.99999999 'cm'", "1.00000001 'cm'"),
    "Date": ("@2019-12-31", "@2020-01-01", "@2020-01-03", "@2020-01-05", "@2020-01-06", "@2019-12-31", "@2020-01-02"),
    "DateTime": ("@2020-01-01T09:00:00.000Z", "@2020-01-01T10:00:00.000Z", "@2020-01-01T12:00:00.000Z",
                 "@2020-01-01T14:00:00.000Z", "@2020-01-01T15:00:00.000Z", "@2020-01-01T09:59:59.999Z", "@2020-01-01T10:00:00.001Z"),
    "Time": ("@T09:00:00.000", "@T10:00:00.000", "@T12:00:00.000", "@T14:00:00.000", "@T15:00:00.000",
             "@T09:59:59.999", "@T10:00:00.001"),
}


def cases():
    out = []
    for kind, (before, low, mid, high, after, previous, following) in TYPES.items():
        for lo, hi, closure, points in (
            (low, high, "[]", (before, low, mid, high)),
            (low, high, "()", (low, mid, high)),
            (low, low, "[]", (low, mid)),
            (previous, following, "()", (low,)),
            (low, None, "[)", (before, low, high)),
            (None, high, "(]", (high, after)),
            (low, None, "[]", (low, high)),
            (None, high, "[]", (low, high)),
        ):
            out += [Case(kind, lo, hi, closure, p) for p in points]

    # A precision: days, months, hours and seconds, and open bounds at them.
    one_day = ("@2020-01-01T10:00:00.000Z", "@2020-01-01T20:00:00.000Z")
    two_days = ("@2020-01-01T10:00:00.000Z", "@2020-01-02T20:00:00.000Z")
    for lo, hi, p in (
        (*one_day, "@2020-01-01T12:00:00.000Z"), (*two_days, "@2020-01-01T09:00:00.000Z"),
        (*two_days, "@2020-01-02T23:00:00.000Z"), (*two_days, "@2020-01-03T10:00:00.000Z"),
    ):
        out.append(Case("DateTime", lo, hi, "[]", p, "day"))
    out.append(Case("DateTime", one_day[0], None, "[)", one_day[0], "day"))
    out.append(Case("DateTime", one_day[0], None, "[]", one_day[0], "day"))
    for lo, hi, p in (("@2020-01-01", "@2020-01-05", "@2020-01-20"), ("@2020-01-01", "@2020-02-05", "@2020-01-20"),
                      ("@2020-01-01", "@2020-02-05", "@2020-03-20")):
        out.append(Case("Date", lo, hi, "[]", p, "month"))
    out.append(Case("Date", "@2020-01-01", "@2020-01-05", "[]", "@2020-01-05", "day"))
    for lo, hi, closure, p, precision in (
        ("@T12:00:00.001", "@T21:59:59.999", "[]", "@T12:00:00", "second"),
        ("@T12:00:00.000", "@T12:00:00.900", "[]", "@T12:00:00.500", "second"),
        ("@T12:00:00.000", "@T12:00:02.000", "(]", "@T12:00:00.000", "second"),
        ("@T12:00:00.000", "@T12:00:02.000", "(]", "@T12:00:01.000", "second"),
        ("@T10:00:00.000", "@T12:00:00.000", "()", "@T11:00:00.000", "hour"),
        ("@T10:00:00.001", "@T11:59:59.999", "[]", "@T11:00:00.000", "hour"),
        ("@T10:00:00.000", "@T11:00:00.000", "()", "@T10:30:00.000", "hour"),
        ("@T10", "@T12", "()", "@T11", "hour"),
        ("@T23:15:00.000", None, "[)", "@T23:15:00.000", "hour"),
        ("@T22:15:00.000", None, "[)", "@T22:15:00.000", "hour"),
    ):
        out.append(Case("Time", lo, hi, closure, p, precision))

    # A Decimal point in an Integer interval.
    for lo, hi, closure, p in (
        ("0", "2", "()", "0.5"), ("0", "2", "()", "1"), ("1", "1", "[]", "1.0"), ("1", "5", "[]", "1.0"),
        ("1", "5", "[]", "5.0"), ("1", "5", "[]", "0.5"), ("1", "5", "()", "1.00000001"), ("1", "2", "[)", "1.5"),
    ):
        out.append(Case("Integer", lo, hi, closure, p))

    # An uncertain bound, open and closed, on each side, and an uncertain point.
    for lo, hi, closure, p in (
        (U, "3", "(]", "3"), ("0", U, "[)", "0"), (U, "5", "[]", "3"), (U, "5", "[]", "5"), (U, "5", "(]", "5"),
        (U, "2", "[]", "2"), (U, "2.5", "(]", "2.25"), (U, "2.0", "(]", "2.0"), (U, None, "[)", "5"),
    ):
        out.append(Case("Integer", lo, hi, closure, p))
    for lo, hi, closure in (("1", "5", "[]"), ("1", "1", "[]"), ("2", "5", "[]"), ("1", "2", "[]"),
                            ("0", "3", "()"), ("0", "2", "()")):
        out.append(Case("Integer", lo, hi, closure, U))

    # A partial point.
    for lo, hi, p, precision in (
        ("@2020-01-03", "@2020-01-03", "@2020-01", "day"), ("@2020-01-03", "@2020-01-03", "@2020-01", None),
        ("@2020-01-01", "@2020-01-05", "@2020-01", None), ("@2019-12-01", "@2020-02-01", "@2020-01", None),
        ("@2019-01-01", "@2021-01-01", "@2020", None), ("@2020-01-01", "@2020-01-05", "@2020-02", None),
    ):
        out.append(Case("Date", lo, hi, "[]", p, precision))

    # A bound to the minute steps by the minute, and negative numbers.
    out.append(Case("Time", "@T10:00", "@T10:02", "()", "@T10:01"))
    out.append(Case("Time", "@T10:00", "@T10:03", "()", "@T10:01"))
    out.append(Case("Time", "@T10:00", "@T10:01", "[)", "@T10:00"))
    out.append(Case("Decimal", "-1.5", "-0.5", "[]", "-1.0"))
    out.append(Case("Decimal", "-0.5", "0.5", "[]", "-0.5"))
    out.append(Case("Decimal", "-0.50000001", "-0.49999999", "()", "-0.5"))
    out.append(Case("Integer", "-3", "-1", "()", "-2"))

    # The edge of the type.
    out.append(Case("Date", "@9999-12-31", None, "(]", "@9999-12-31", "day"))
    out.append(Case("Integer", "2147483647", None, "[)", "2147483647"))
    out.append(Case("Integer", "2147483647", None, "[]", "2147483647"))
    out.append(Case("Date", "@9999-12-31", None, "[)", "@9999-12-31"))
    out.append(Case("Date", "@9999-12-30", None, "[)", "@9999-12-30"))
    out.append(Case("Date", "@9999-12-31", None, "[]", "@9999-12-31"))
    out.append(Case("Date", None, "@0001-01-01", "(]", "@0001-01-01"))
    out.append(Case("Date", None, "@0001-01-01", "[)", "@0001-01-01", "day"))

    # A bound to the second steps by the second.
    out.append(Case("Time", "@T10:00:00", "@T10:00:02", "()", "@T10:00:01"))
    out.append(Case("Time", "@T10:00:00", "@T10:00:03", "()", "@T10:00:01"))

    # A Decimal point in a Long interval.
    for lo, hi, closure, p in (("0L", "2L", "()", "0.5"), ("1L", "1L", "[]", "1.0"), ("1L", "5L", "[]", "5.0"), ("1L", "2L", "[)", "1.5")):
        out.append(Case("Long", lo, hi, closure, p))
    return out


# What the oracle does not model, and must refuse rather than answer.
REFUSED = (
    ("Time", "@T10", "@T11", "[]", "@T10", "minute"),
    ("Date", "@2020-01-01", "@2020-01-31", "[]", "@2020-01", "day"),
    ("Date", "@2020-01-01", "@2020-12-31", "[]", "@2020", "month"),
    ("Date", "@2020-01", "@2020-01", "[]", "@2020-01"),
    ("DateTime", "@2020-01-01T10:00:00Z", "@2020-01-01T11:00:00Z", "[]", "@2020-01-01T10:30:00"),
    ("Time", "@T10:00", "@T10:01", "[]", "@T10:00:30"),
    ("Integer", "5", "1", "[]", "3"),
    ("Integer", "1", "2", "()", "1"),
)


def accepted():
    """The cases of REFUSED the oracle takes."""
    out = []
    for args in REFUSED:
        try:
            out.append(text(Case(*args), "point"))
        except ValueError:
            pass
    return out


def rows():
    out, seen = [], set()
    for i, case in enumerate(cases()):
        forms = ["point", "contains"]
        if case.same_as_unit():
            forms.append("unit")
        if i % 7 == 0:
            forms.append("included")
        for form in forms:
            expr = text(case, form)
            if expr not in seen:
                seen.add(expr)
                out.append((expr, case, form))
    return out


def definitions():
    return {f"D{i + 1}": row for i, row in enumerate(rows())}


# ------------------------------------------------------------------------ checking

REASONS = {
    "1c65": "a numeric closed null is not read as the end of its type, which needs the static type of the point",
    "1c65 open": "an open null past the last or the first value of a numeric type can only be that value, and is read as unknown, "
                 "which needs the static type of the point",
    "1c96 open": "an open null past the last or the first date of the calendar can only be that date, and the phrase over two "
                 "intervals reads it as unknown",
    "1c99": "`contains` at a precision compares a point with an open bound as written, and answers false where the bound "
            "has no successor, or no predecessor, and the interval no starting or no ending point",
    "1c96": "two intervals at the last date of the calendar, one of them ending in a closed null, are told apart",
}


def known_defect(case, form, want, got):
    """The backlog entry that explains an answer of the engine the oracle does not
    give. Each names the one answer the defect gives."""
    past = case.low == "@9999-12-31" and case.closure[0] == "(" or case.high == "@0001-01-01" and case.closure[1] == ")"
    if case.precision and past and want is None and got is False:
        return "1c99"
    at_the_edge = case.low in ("2147483647", "@9999-12-31", "@T23:15:00.000") or case.high == "@0001-01-01"
    if not at_the_edge or want is not False:
        return None
    # An open null past the edge of the type has one value only, which a numeric
    # point, and the phrase over two intervals, do not read.
    if got is None and (case.kind == "Integer" or form == "unit") and case.closure in ("[)", "(]"):
        return "1c65 open" if case.kind == "Integer" else "1c96 open"
    if got is True and case.closure == "[]":
        return "1c65" if case.kind == "Integer" else "1c96" if form == "unit" else None
    return None


def show(v):
    return "null" if v is None else "Boolean true" if v else "Boolean false"


def engine_answers(path):
    out = {}
    for line in open(path, encoding="utf-8"):
        n, _, a = line.rstrip("\n").partition("\t")
        out[n] = a
    return out


def answered(t):
    return {"null": None, "Boolean true": True, "Boolean false": False, "true": True, "false": False}.get(t, t)


def check(path):
    answers = engine_answers(path)
    good, bad, known = 0, 0, {}
    for expr in accepted():
        bad += 1
        print(f"not modeled and not refused: {expr}")
    for name, (expr, case, form) in definitions().items():
        want, got = oracle(case, form), answered(answers[name])
        if got is want:
            good += 1
            continue
        d = known_defect(case, form, want, got)
        if d:
            known[d] = known.get(d, 0) + 1
        else:
            bad += 1
            print(f"{name}: {expr}: engine {answers[name]}, oracle {show(want)}")
    print(f"checked {len(definitions())} rows: {good} agree, known defects {dict(sorted(known.items()))}, {bad} disagreements")
    return bad


# -------------------------------------------------------------------- verdicts

REFNAME = {"java": "the Java engine", "js": "cql-execution"}
RULE = (f"`properly includes` a point is true where the interval contains it and is not the unit interval of it, the "
        f"bounds read by the Start and End operators (CQL 1.5.3, Appendix B, Contains, Start, End, Properly Includes, "
        f"{SPEC}; plan 038)")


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
        expr, case, form = defs[name]
        want, got = oracle(case, form), answered(typed[name])
        who = REFNAME[ref]
        said = refans.replace("\\n", " ").replace("\\t", " ")[:80]
        if got is want:
            cls, expected = "reference defect", engans
            if ref == "js" and form in ("point", "included") and refans == "null":
                why = ("cql-execution does not implement ProperContains or ProperIn and answers null to every "
                       "`properly includes` of a point")
            elif ref == "java" and form in ("point", "included") and answered(refans) is strict(case) is not want:
                why = ("it asks the point to differ from the starting and the ending points (cqframework/cql-tests "
                       "issue 152; cqframework/clinical_quality_language 1854)")
            elif ref == "java" and form in ("point", "included") and refans == "null" and strict(case) is False:
                why = ("it answers null for an interval with an unknown bound, or a point known in part, where the other "
                       "half already decides (Logical Operators, And)")
            elif case.low == U and any(None not in e and e[0] > e[1] for e in (case.start_and_end(*c) for c in case.completions())):
                why = ("one of the two values of the uncertainty, 1 and 2, gives an interval that ends before it starts, so "
                       "the answer is not known (CQL 1.5.3, Language Semantics, Uncertainty)")
            elif U in (case.low, case.high, case.point):
                why = ("the answer is the one every value of the uncertainty gives, 1 and 2, and null where they do not "
                       "agree (CQL 1.5.3, Language Semantics, Uncertainty)")
            elif form == "unit" and case.low is None or form == "unit" and case.high is None:
                why = "a closed null bound is the minimum or the maximum of the type (Start and End)"
            elif form == "unit" and case.evaluate() == (True, False):
                why = "the interval holds that point and no other, so the two intervals are the same one"
            elif form == "unit":
                why = "an open bound excludes its own value, so the interval does not include [p, p] there (Start and End)"
            elif case.precision and "(" in case.closure:
                why = "at a precision a point is strictly past an open bound as written (plan 025; Appendix B, In)"
            else:
                why = "the unit interval of a point properly includes no point, whatever precision the point is written to"
            evidence = f"reference defect: {who} answers {said} to `{expr}`, where the answer is {engans}: {why}; {RULE}"
        else:
            d = known_defect(case, form, want, got)
            if not d:
                left.append((name, ref, expr, refans[:60], engans[:60]))
                lines.append(line)
                continue
            cls, expected = "own defect", show(want).removeprefix("Boolean ")
            evidence = (f"own defect {d.split()[0]} (backlog, docs/plans/README.md): {REASONS[d]}; {RULE}; the expected answer to "
                        f"`{expr}` is {expected} and {who} answers {said}")
        key = (ref, cls)
        counts[key] = counts.get(key, 0) + 1
        lines.append("\t".join([name, ref, cls, expected, evidence, refans, engans]))
    open(path, "w", encoding="utf-8").write("\n".join(lines))
    for k in sorted(counts):
        print(*k, counts[k], file=sys.stderr)
    print("left:", len(left), file=sys.stderr)
    for row in left:
        print("  ", *row, sep=" | ", file=sys.stderr)


if __name__ == "__main__":
    if "--verdicts" in sys.argv:
        verdicts(sys.argv[sys.argv.index("--verdicts") + 1])
    elif "--check" in sys.argv:
        sys.exit(1 if check(sys.argv[sys.argv.index("--check") + 1]) else 0)
    else:
        print("library Differential version '1.0'")
        print("using FHIR version '4.0.1'")
        print("include FHIRHelpers version '4.0.1'")
        print("""// Generated by scripts/properpoints-area.py: the cases of
// docs/plans/038-properly-includes-a-point.md, where `properly includes` a point
// is `contains` and an interval of more than one point.""")
        for name, (expr, _, _) in definitions().items():
            print(f"define {name}: {expr}")
