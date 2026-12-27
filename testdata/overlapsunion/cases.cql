library OverlapsUnionCases version '1.0'

// The ELM the Java translator 5.8.0 writes for the cases of
// docs/plans/034-overlaps-and-union-by-start-and-end.md, read back by the importer: the
// four directional forms of meets and overlaps keep their direction (OverlapsBefore,
// OverlapsAfter, MeetsBefore, MeetsAfter), and union, intersect and except read the
// starting and the ending points. Regenerate with sh scripts/references.sh write.

define U1: Interval[1, 5) union Interval(4, 10]
define U2: Interval(1, 10] union Interval[1, 5]
define U3: Interval[5, 10) union Interval[1, 10]
define U4: Interval[1, 2147483647) union Interval(2147483646, 2147483647]
define U5: Interval[1.0, 2.0) union Interval(1.99999999, 3.0]
define U6: Interval[1, 4) union Interval[5, 10]
define U7: Interval[1, 5) union Interval(4, null]
define U8: Interval[@T10:00:00, @T10:30:00] union Interval[@T10:30:00.001, @T11:00:00.000]
define O1: Interval[1.0, 2.0) overlaps Interval(1.99999999, 3.0]
define O2: Interval[1.0, 2.0) overlaps Interval[1.99999999, 3.0]
define O3: Interval(null, 5] overlaps Interval[10, 12]
define O4: Interval[1, 5) overlaps Interval(4, 10]
define B1: Interval[0, 4] overlaps before Interval[1, 4]
define B2: Interval[0, 4] overlaps after Interval[1, 4]
define B3: Interval[1.0, 3.0) overlaps after Interval[1.0, 2.99999999]
define B4: Interval(1.0, 3.0] overlaps after Interval[1.0, 2.99999999]
define M1: Interval[1, 5] meets Interval[6, 10]
define M2: Interval[1, 5] meets before Interval[6, 10]
define M3: Interval[1, 5] meets after Interval[6, 10]
define M4: Interval[6, 10] meets after Interval[1, 5]
define X1: Interval[1.0, 2.0) intersect Interval(1.99999999, 3.0]
define X2: Interval[1, 10] intersect Interval[5, null)
define X3: Interval[1, 10] intersect Interval[5, 20]
define E1: Interval[1.0, 2.0) except Interval(1.99999999, 3.0]
define E2: Interval[1, 10] except Interval[5, 20]
define C1: collapse { Interval[1.0, null), Interval[10.0, 12.0] }
define C2: collapse { Interval[1, 5), Interval(4, 10] }
define C3: collapse { Interval[1, 4), Interval[5, 10] }
