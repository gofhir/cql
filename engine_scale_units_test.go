package cql

import (
	"context"
	"testing"
)

// A logarithmic, tangent or square-root scale against another unit has no exact
// conversion, and a pair with none has no answer: null, as two units of another dimension have (CQL
// 1.5.3, Appendix B, Equal: "Attempting to operate on quantities with invalid
// units will result in a null"). It is never false: 2 B is 100. Equivalent
// answers false, as "implementations are not required to support unit
// conversion and so are allowed to return false for equivalence of quantities
// with different units".
func TestAScaleAgainstAnotherUnitHasNoAnswer(t *testing.T) {
	engine := NewEngine()
	for _, tt := range []struct{ expr, want string }{
		{"2 'B' = 100 '1'", "null"},
		{"100 '1' = 2 'B'", "null"},
		{"2 'B' != 100 '1'", "null"},
		{"2 'B' < 100 '1'", "null"},
		{"2 'B' >= 100 '1'", "null"},
		{"1 'B' = 10 'dB'", "null"},
		{"7 '[pH]' = 0.0000001 'mol/L'", "null"},
		{"0 '%[slope]' = 0 'rad'", "null"},
		{"3 '[m/s2/Hz^(1/2)]' = 9 'm2/s4/Hz'", "null"},
		{"{2 'B'} = {100 '1'}", "null"},
		{"Tuple{a: 2 'B'} = Tuple{a: 100 '1'}", "null"},
		{"Interval[1 'B', 2 'B'] = Interval[10 '1', 100 '1']", "null"},
		{"2 'B' ~ 100 '1'", "false"},
		// One scale, and units with an exact conversion, still compare.
		{"7 '[pH]' = 7.0 '[pH]'", "true"},
		{"7 '[pH]' < 8 '[pH]'", "true"},
		{"1 'Cel' = 274.15 'K'", "true"},
		{"1 'g' = 1000 'mg'", "true"},
	} {
		got, err := engine.EvaluateExpression(context.Background(), "library T version '1'\ndefine X: "+tt.expr+"\n", "X", nil, nil)
		if err != nil {
			t.Errorf("%s: %v", tt.expr, err)
			continue
		}
		text := "null"
		if got != nil {
			text = got.String()
		}
		if text != tt.want {
			t.Errorf("%s = %s, want %s", tt.expr, text, tt.want)
		}
	}
}
