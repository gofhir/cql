# The calendar, the clock and the decimals of the snapshot areas' oracles
# (scripts/expansions-area.py, scripts/collapses-area.py). Pure Python: shares
# nothing with the engine. A temporal is an ordinal at a precision (Julian day
# numbers for days), so the calendar is never walked by adding.
from fractions import Fraction

# ---------------------------------------------------------------------------
# Temporal values

DT_UNITS = ["year", "month", "day", "hour", "minute", "second", "millisecond"]
TIME_UNITS = ["hour", "minute", "second", "millisecond"]


def dim(y, m):
    if m == 2:
        return 29 if (y % 4 == 0 and y % 100 != 0) or y % 400 == 0 else 28
    return 30 if m in (4, 6, 9, 11) else 31


def jdn(y, m, d):
    a = (14 - m) // 12
    yy = y + 4800 - a
    mm = m + 12 * a - 3
    return d + (153 * mm + 2) // 5 + 365 * yy + yy // 4 - yy // 100 + yy // 400 - 32045


def from_jdn(j):
    a = j + 32044
    b = (4 * a + 3) // 146097
    c = a - 146097 * b // 4
    d = (4 * c + 3) // 1461
    e = c - 1461 * d // 4
    m = (5 * e + 2) // 153
    day = e - (153 * m + 2) // 5 + 1
    month = m + 3 - 12 * (m // 10)
    year = 100 * b + d - 4800 + m // 10
    return year, month, day


SCALE = [None, None, None, 24, 60, 60, 1000]  # sub-day steps for DateTime


class T:
    """A Date, a DateTime or a Time: kind, its fields to its precision, and the
    offset a DateTime writes ("" for none)."""

    def __init__(self, kind, fields, off=""):
        self.kind, self.f, self.off = kind, tuple(fields), off

    @property
    def units(self):
        return TIME_UNITS if self.kind == "Time" else DT_UNITS

    @property
    def prec(self):  # index of the finest unit it has
        return len(self.f) - 1

    def ordinal(self, p):
        """The ordinal of the value at precision p (p <= its own)."""
        f = self.f
        if self.kind == "Time":
            o = f[0]
            for i, s in zip(range(1, p + 1), (60, 60, 1000)):
                o = o * s + f[i]
            return o
        if p == 0:
            return f[0]
        if p == 1:
            return f[0] * 12 + f[1] - 1
        o = jdn(f[0], f[1], f[2])
        for i in range(3, p + 1):
            o = o * SCALE[i] + f[i]
        return o

    def at(self, p, o):
        """The value of the same kind and offset at precision p and ordinal o, or
        None out of the calendar or the clock."""
        if self.kind == "Time":
            fields = []
            for s in reversed((60, 60, 1000)[:p]):
                o, r = divmod(o, s)
                fields.append(r)
            if not 0 <= o <= 23:
                return None
            return T("Time", [o] + list(reversed(fields)), self.off)
        if p == 0:
            return T(self.kind, [o], self.off) if 1 <= o <= 9999 else None
        if p == 1:
            y, m = divmod(o, 12)
            return T(self.kind, [y, m + 1], self.off) if 1 <= y <= 9999 else None
        sub = []
        for i in range(p, 2, -1):
            o, r = divmod(o, SCALE[i])
            sub.append(r)
        y, m, d = from_jdn(o)
        if not 1 <= y <= 9999:
            return None
        return T(self.kind, [y, m, d] + list(reversed(sub)), self.off)

    def cql(self):
        f = self.f
        if self.kind == "Time":
            s = "@T%02d" % f[0]
            for i, v in enumerate(f[1:], 1):
                s += (":%02d" if i < 3 else ".%03d") % v
            return s
        s = "@%04d" % f[0]
        if len(f) > 1:
            s += "-%02d" % f[1]
        if len(f) > 2:
            s += "-%02d" % f[2]
        if self.kind == "DateTime":
            s += "T"
            if len(f) > 3:
                s += "%02d" % f[3]
                for i, v in enumerate(f[4:], 4):
                    s += (":%02d" if i < 6 else ".%03d") % v
            s += self.off
        return s

    def text(self):
        """The canonical text of the answer: as the engine writes it, with a
        DateTime coarser than the hour written with neither T nor offset."""
        f = self.f
        if self.kind == "Time":
            s = "%02d" % f[0]
            for i, v in enumerate(f[1:], 1):
                s += (":%02d" if i < 3 else ".%03d") % v
            return "Time " + s
        s = "%04d" % f[0]
        if len(f) > 1:
            s += "-%02d" % f[1]
        if len(f) > 2:
            s += "-%02d" % f[2]
        if self.kind == "DateTime" and len(f) > 3:
            s += "T%02d" % f[3]
            for i, v in enumerate(f[4:], 4):
                s += (":%02d" if i < 6 else ".%03d") % v
            s += self.off
        return self.kind + " " + s


def unit_index(kind, unit):
    return (TIME_UNITS if kind == "Time" else DT_UNITS).index(unit)


# ---------------------------------------------------------------------------
# Numbers


def dec_text(fr, scale):
    """A Fraction known to be a multiple of 10^-scale, written with that scale."""
    n = fr * 10 ** scale
    assert n.denominator == 1
    n = n.numerator
    sign = "-" if n < 0 else ""
    n = abs(n)
    if scale == 0:
        return f"{sign}{n}"
    s = str(n).rjust(scale + 1, "0")
    return f"{sign}{s[:-scale]}.{s[-scale:]}"


def trunc_to(fr, scale):
    """Truncated toward zero at scale (D1), as an integer count of 10^-scale."""
    n = fr * 10 ** scale
    q = abs(n.numerator) // n.denominator
    return q if n >= 0 else -q


EPS = Fraction(1, 10 ** 8)  # the step of a Decimal (CQL 1.5.3, Decimal: scale 8)
