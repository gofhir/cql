library QuantitySteps version '1.0'

// The cases the ELM of the Java translator 5.8.0 is read back for
// (engine_quantity_step_test.go, TestQuantityStepFromTheReferenceELM): the width of an
// interval with an open boundary, and the ones the ELM reader does not take yet. No
// Quantity: the reader does not take the numeric value the translator writes for one.
define W1: width of Interval[1.0, 4.0)
define W3: width of Interval(1L, 4L)
define W4: width of Interval[-1L, 9223372036854775807L]
define W5: width of Interval[1, 4)
define S1: Size(Interval[1.0, 4.0))
define S2: Size(Interval[1, 4])
define X1: width of Interval(1, 4.0]
// The overflow of the type, next to its neighbours: the Integer one is the static type's,
// which the imported ELM does not keep (backlog 4), and Size imports as null (backlog 4).
define O1: width of Interval[-1, 2147483647]
define O2: width of Interval[-1, 2147483646]
define O3: Size(Interval[0L, 9223372036854775807L])
define O4: Size(Interval[0L, 9223372036854775806L])
