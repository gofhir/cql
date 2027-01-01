library modelvalues version '1.0'
using FHIR version '4.0.1'
include FHIRHelpers version '4.0.1'
context Patient
// Plan 041 (docs/plans/041-model-values-by-element.md, gofhir/cql#198): two values
// of the model are equal by their elements. On modelvalues-data.json.
// Pairs of FHIR.Quantity, converted by a cast: each operator and collection over each pair.
define D0: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) = (First([Observation] O where O.id = 'mg').value as FHIR.Quantity)
define D1: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'mg').value as FHIR.Quantity)
define D2: Count(distinct { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) })
define D3: (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) in { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }
define D4: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } union { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) })
define D5: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } except { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) })
define D6: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } intersect { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) })
define D7: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) }
define D8: IndexOf({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, (First([Observation] O where O.id = 'mg').value as FHIR.Quantity))
define D9: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = Tuple { q: (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) }
define D10: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) = (First([Observation] O where O.id = 'gram').value as FHIR.Quantity)
define D11: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'gram').value as FHIR.Quantity)
define D12: Count(distinct { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'gram').value as FHIR.Quantity) })
define D13: (First([Observation] O where O.id = 'gram').value as FHIR.Quantity) in { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }
define D14: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } union { (First([Observation] O where O.id = 'gram').value as FHIR.Quantity) })
define D15: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } except { (First([Observation] O where O.id = 'gram').value as FHIR.Quantity) })
define D16: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } intersect { (First([Observation] O where O.id = 'gram').value as FHIR.Quantity) })
define D17: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = { (First([Observation] O where O.id = 'gram').value as FHIR.Quantity) }
define D18: IndexOf({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, (First([Observation] O where O.id = 'gram').value as FHIR.Quantity))
define D19: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = Tuple { q: (First([Observation] O where O.id = 'gram').value as FHIR.Quantity) }
define D20: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) = (First([Observation] O where O.id = 'gd').value as FHIR.Quantity)
define D21: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'gd').value as FHIR.Quantity)
define D22: Count(distinct { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'gd').value as FHIR.Quantity) })
define D23: (First([Observation] O where O.id = 'gd').value as FHIR.Quantity) in { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }
define D24: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } union { (First([Observation] O where O.id = 'gd').value as FHIR.Quantity) })
define D25: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } except { (First([Observation] O where O.id = 'gd').value as FHIR.Quantity) })
define D26: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } intersect { (First([Observation] O where O.id = 'gd').value as FHIR.Quantity) })
define D27: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = { (First([Observation] O where O.id = 'gd').value as FHIR.Quantity) }
define D28: IndexOf({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, (First([Observation] O where O.id = 'gd').value as FHIR.Quantity))
define D29: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = Tuple { q: (First([Observation] O where O.id = 'gd').value as FHIR.Quantity) }
define D30: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) = (First([Observation] O where O.id = 'gu').value as FHIR.Quantity)
define D31: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'gu').value as FHIR.Quantity)
define D32: Count(distinct { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'gu').value as FHIR.Quantity) })
define D33: (First([Observation] O where O.id = 'gu').value as FHIR.Quantity) in { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }
define D34: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } union { (First([Observation] O where O.id = 'gu').value as FHIR.Quantity) })
define D35: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } except { (First([Observation] O where O.id = 'gu').value as FHIR.Quantity) })
define D36: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } intersect { (First([Observation] O where O.id = 'gu').value as FHIR.Quantity) })
define D37: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = { (First([Observation] O where O.id = 'gu').value as FHIR.Quantity) }
define D38: IndexOf({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, (First([Observation] O where O.id = 'gu').value as FHIR.Quantity))
define D39: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = Tuple { q: (First([Observation] O where O.id = 'gu').value as FHIR.Quantity) }
define D40: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) = (First([Observation] O where O.id = 'n').value as FHIR.Quantity)
define D41: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'n').value as FHIR.Quantity)
define D42: Count(distinct { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'n').value as FHIR.Quantity) })
define D43: (First([Observation] O where O.id = 'n').value as FHIR.Quantity) in { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }
define D44: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } union { (First([Observation] O where O.id = 'n').value as FHIR.Quantity) })
define D45: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } except { (First([Observation] O where O.id = 'n').value as FHIR.Quantity) })
define D46: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } intersect { (First([Observation] O where O.id = 'n').value as FHIR.Quantity) })
define D47: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = { (First([Observation] O where O.id = 'n').value as FHIR.Quantity) }
define D48: IndexOf({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, (First([Observation] O where O.id = 'n').value as FHIR.Quantity))
define D49: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = Tuple { q: (First([Observation] O where O.id = 'n').value as FHIR.Quantity) }
define D50: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) = (First([Observation] O where O.id = 'one').value as FHIR.Quantity)
define D51: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'one').value as FHIR.Quantity)
define D52: Count(distinct { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'one').value as FHIR.Quantity) })
define D53: (First([Observation] O where O.id = 'one').value as FHIR.Quantity) in { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }
define D54: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } union { (First([Observation] O where O.id = 'one').value as FHIR.Quantity) })
define D55: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } except { (First([Observation] O where O.id = 'one').value as FHIR.Quantity) })
define D56: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } intersect { (First([Observation] O where O.id = 'one').value as FHIR.Quantity) })
define D57: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = { (First([Observation] O where O.id = 'one').value as FHIR.Quantity) }
define D58: IndexOf({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, (First([Observation] O where O.id = 'one').value as FHIR.Quantity))
define D59: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = Tuple { q: (First([Observation] O where O.id = 'one').value as FHIR.Quantity) }
define D60: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) = (First([Observation] O where O.id = 'gid').value as FHIR.Quantity)
define D61: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'gid').value as FHIR.Quantity)
define D62: Count(distinct { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'gid').value as FHIR.Quantity) })
define D63: (First([Observation] O where O.id = 'gid').value as FHIR.Quantity) in { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }
define D64: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } union { (First([Observation] O where O.id = 'gid').value as FHIR.Quantity) })
define D65: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } except { (First([Observation] O where O.id = 'gid').value as FHIR.Quantity) })
define D66: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } intersect { (First([Observation] O where O.id = 'gid').value as FHIR.Quantity) })
define D67: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = { (First([Observation] O where O.id = 'gid').value as FHIR.Quantity) }
define D68: IndexOf({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, (First([Observation] O where O.id = 'gid').value as FHIR.Quantity))
define D69: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = Tuple { q: (First([Observation] O where O.id = 'gid').value as FHIR.Quantity) }
define D70: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) = (First([Observation] O where O.id = 'lt').value as FHIR.Quantity)
define D71: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'lt').value as FHIR.Quantity)
define D72: Count(distinct { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'lt').value as FHIR.Quantity) })
define D73: (First([Observation] O where O.id = 'lt').value as FHIR.Quantity) in { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }
define D74: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } union { (First([Observation] O where O.id = 'lt').value as FHIR.Quantity) })
define D75: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } except { (First([Observation] O where O.id = 'lt').value as FHIR.Quantity) })
define D76: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } intersect { (First([Observation] O where O.id = 'lt').value as FHIR.Quantity) })
define D77: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = { (First([Observation] O where O.id = 'lt').value as FHIR.Quantity) }
define D78: IndexOf({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, (First([Observation] O where O.id = 'lt').value as FHIR.Quantity))
define D79: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = Tuple { q: (First([Observation] O where O.id = 'lt').value as FHIR.Quantity) }
define D80: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) = (First([Observation] O where O.id = 'g2').value as FHIR.Quantity)
define D81: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'g2').value as FHIR.Quantity)
define D82: Count(distinct { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'g2').value as FHIR.Quantity) })
define D83: (First([Observation] O where O.id = 'g2').value as FHIR.Quantity) in { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }
define D84: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } union { (First([Observation] O where O.id = 'g2').value as FHIR.Quantity) })
define D85: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } except { (First([Observation] O where O.id = 'g2').value as FHIR.Quantity) })
define D86: Count({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } intersect { (First([Observation] O where O.id = 'g2').value as FHIR.Quantity) })
define D87: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = { (First([Observation] O where O.id = 'g2').value as FHIR.Quantity) }
define D88: IndexOf({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, (First([Observation] O where O.id = 'g2').value as FHIR.Quantity))
define D89: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } = Tuple { q: (First([Observation] O where O.id = 'g2').value as FHIR.Quantity) }
define D90: (First([Observation] O where O.id = 'n').value as FHIR.Quantity) = (First([Observation] O where O.id = 'one').value as FHIR.Quantity)
define D91: Count(distinct { (First([Observation] O where O.id = 'n').value as FHIR.Quantity), (First([Observation] O where O.id = 'one').value as FHIR.Quantity) })
define D92: Count([Observation] O where O.id in {'g','mg'} return O.value)
define D93: Count([Observation] O where O.id in {'g','mg'} return (O.value as FHIR.Quantity))
define D94: Count([Observation] O where O.id in {'g','mg'} return (O.value as System.Quantity))
define D95: Count([Observation] O where O.id in {'g','gram'} return O.value)
define D96: Count([Observation] O where O.id in {'g','g2'} return O.value)
define D97: Count(distinct { FHIR.Money { value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } }, FHIR.Money { value: FHIR.decimal { value: 30.00 }, currency: FHIR.CurrencyCode { value: 'USD' } } })
define D98: Count(distinct { FHIR.Money { id: 'a', value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } }, FHIR.Money { value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } } })
// The values as the model holds them, and FHIR.Money.
define D99: First([Observation] O where O.id = 'g').value = First([Observation] O where O.id = 'mg').value
define D100: First([Observation] O where O.id = 'g').value != First([Observation] O where O.id = 'mg').value
define D101: First([Observation] O where O.id = 'mg').value in { First([Observation] O where O.id = 'g').value }
define D102: case First([Observation] O where O.id = 'g').value when First([Observation] O where O.id = 'mg').value then 1 else 2 end
define D103: First([Observation] O where O.id = 'g').value = First([Observation] O where O.id = 'gram').value
define D104: First([Observation] O where O.id = 'g').value != First([Observation] O where O.id = 'gram').value
define D105: First([Observation] O where O.id = 'gram').value in { First([Observation] O where O.id = 'g').value }
define D106: case First([Observation] O where O.id = 'g').value when First([Observation] O where O.id = 'gram').value then 1 else 2 end
define D107: First([Observation] O where O.id = 'g').value = First([Observation] O where O.id = 'lt').value
define D108: First([Observation] O where O.id = 'g').value != First([Observation] O where O.id = 'lt').value
define D109: First([Observation] O where O.id = 'lt').value in { First([Observation] O where O.id = 'g').value }
define D110: case First([Observation] O where O.id = 'g').value when First([Observation] O where O.id = 'lt').value then 1 else 2 end
define D111: First([Observation] O where O.id = 'g').value = First([Observation] O where O.id = 'gid').value
define D112: First([Observation] O where O.id = 'g').value != First([Observation] O where O.id = 'gid').value
define D113: First([Observation] O where O.id = 'gid').value in { First([Observation] O where O.id = 'g').value }
define D114: case First([Observation] O where O.id = 'g').value when First([Observation] O where O.id = 'gid').value then 1 else 2 end
define D115: First([Observation] O where O.id = 'g').value = First([Observation] O where O.id = 'gd').value
define D116: First([Observation] O where O.id = 'g').value != First([Observation] O where O.id = 'gd').value
define D117: First([Observation] O where O.id = 'gd').value in { First([Observation] O where O.id = 'g').value }
define D118: case First([Observation] O where O.id = 'g').value when First([Observation] O where O.id = 'gd').value then 1 else 2 end
define D119: First([Observation] O where O.id = 'g').value = First([Observation] O where O.id = 'g2').value
define D120: First([Observation] O where O.id = 'g').value != First([Observation] O where O.id = 'g2').value
define D121: First([Observation] O where O.id = 'g2').value in { First([Observation] O where O.id = 'g').value }
define D122: case First([Observation] O where O.id = 'g').value when First([Observation] O where O.id = 'g2').value then 1 else 2 end
define D123: FHIR.Money { value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } } = FHIR.Money { value: FHIR.decimal { value: 30.00 }, currency: FHIR.CurrencyCode { value: 'USD' } }
define D124: FHIR.Money { id: 'a', value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } } = FHIR.Money { value: FHIR.decimal { value: 30.00 }, currency: FHIR.CurrencyCode { value: 'USD' } }
define D125: FHIR.Money { id: 'a', value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } } != FHIR.Money { value: FHIR.decimal { value: 30.00 }, currency: FHIR.CurrencyCode { value: 'USD' } }
define D126: case FHIR.Money { id: 'a', value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } } when FHIR.Money { value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } } then 1 else 2 end
define D127: FHIR.Money { id: 'a', value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } } in { FHIR.Money { value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } } }
define D128: Interval[FHIR.Money { id: 'a', value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } }, FHIR.Money { id: 'a', value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } }] = Interval[FHIR.Money { value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } }, FHIR.Money { value: FHIR.decimal { value: 30.0 }, currency: FHIR.CurrencyCode { value: 'USD' } }]
// Containers, ~, Mode, temporals, Patient.name with and without given: [null].
define D129: {(First([Observation] O where O.id = 'g').value as FHIR.Quantity)} ~ {(First([Observation] O where O.id = 'mg').value as FHIR.Quantity)}
define D130: Tuple { q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } ~ Tuple { q: (First([Observation] O where O.id = 'lt').value as FHIR.Quantity) }
define D131: Mode({(First([Observation] O where O.id = 'mg').value as FHIR.Quantity),(First([Observation] O where O.id = 'g').value as FHIR.Quantity),(First([Observation] O where O.id = 'gd').value as FHIR.Quantity)}).unit
define D132: @2020-01-01T10+05:30 < @2020-01-01T04:45Z
define D133: @2020-01-01T10+05:30 = @2020-01-01T04:45Z
define D134: {(First([Observation] O where O.id = 'g').value as FHIR.Quantity)} contains (First([Observation] O where O.id = 'gd').value as FHIR.Quantity)
define D135: {(First([Observation] O where O.id = 'g').value as FHIR.Quantity)} includes {(First([Observation] O where O.id = 'gd').value as FHIR.Quantity)}
define D136: Count(distinct {Tuple {q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity)}, Tuple {q: (First([Observation] O where O.id = 'gd').value as FHIR.Quantity)}})
define D137: FHIRHelpers.ToQuantity((First([Observation] O where O.id = 'lt').value as FHIR.Quantity))
define D138: ((First([Observation] O where O.id = 'g').value as FHIR.Quantity) ~ (First([Observation] O where O.id = 'lt').value as FHIR.Quantity))
define D139: point from Interval[(First([Observation] O where O.id = 'g').value as FHIR.Quantity),(First([Observation] O where O.id = 'lt').value as FHIR.Quantity)]
define D140: point from Interval[(First([Observation] O where O.id = 'g').value as FHIR.Quantity),(First([Observation] O where O.id = 'mg').value as FHIR.Quantity)]
define D141: (First([Observation] O where O.id = 'g')).referenceRange ~ (First([Observation] O where O.id = 'mg')).referenceRange
define D142: {(First([Observation] O where O.id = 'g')).effective} = {(First([Observation] O where O.id = 'mg')).effective}
define D143: (First([Observation] O where O.id = 'g')).effective.start = (First([Observation] O where O.id = 'mg')).effective.start
define D144: { (First([Observation] O where O.id = 'g')).referenceRange } ~ { (First([Observation] O where O.id = 'mg')).referenceRange }
define D145: [Observation] O return O.id sort asc
define D146: Code { code: 'x', display: 'a' } = Code { code: 'x', display: 'b' }
define D147: Count(distinct Take(Patient.name, 2))
define D148: Count(distinct Patient.name)
define D149: Count(distinct (Patient.name N return all Tuple { n: N }))
define D150: Count(distinct { Tuple {q: (First([Observation] O where O.id = 'g').value as FHIR.Quantity)}, Tuple {q: (First([Observation] O where O.id = 'mg').value as FHIR.Quantity)} })
define D151: 1 'm' ~ 102 'cm'
define D152: 1 'm' ~ 140 'cm'
define D153: 1.0 'm' ~ 102 'cm'
define D154: 1 'min' = 0.0166666666666667 'h'
define D155: 0.0166666666666667 'h' <= 1 'min'
define D156: 1 'h' = 0.0416666666666666666666666666666667 'd'
define D157: [Observation] O where O.id in {'g','lt'} return O.value sort asc
define D158: 1 'g' ~ 1499 'mg'
define D159: case (First([Observation] O where O.id = 'g').value as FHIR.Quantity) when (First([Observation] O where O.id = 'lt').value as FHIR.Quantity) then 1 else 2 end
define D160: case (First([Observation] O where O.id = 'g').value as FHIR.Quantity) when (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) then 1 else 2 end
define D161: case (First([Observation] O where O.id = 'g').value as FHIR.Quantity) when (First([Observation] O where O.id = 'g2').value as FHIR.Quantity) then 1 else 2 end
define D162: point from Interval[(First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'g2').value as FHIR.Quantity)]
define D163: Interval[(First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'g').value as FHIR.Quantity)] = Interval[(First([Observation] O where O.id = 'mg').value as FHIR.Quantity), (First([Observation] O where O.id = 'mg').value as FHIR.Quantity)]
define D164: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } != { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) }
define D165: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } !~ { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) }
define D166: Count(flatten { { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) } })
define D167: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } included in { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) }
define D168: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) } includes { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) }
define D169: { (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'one').value as FHIR.Quantity) } properly includes { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) }
define D170: ({ (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) }) X aggregate distinct A starting 0: A + 1
define D171: Count(distinct { { (First([Observation] O where O.id = 'g').value as FHIR.Quantity) }, { (First([Observation] O where O.id = 'mg').value as FHIR.Quantity) } })
define D172: Count(distinct { Interval[(First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'g').value as FHIR.Quantity)], Interval[(First([Observation] O where O.id = 'mg').value as FHIR.Quantity), (First([Observation] O where O.id = 'mg').value as FHIR.Quantity)] })
define D173: Count(distinct { (First([Observation] O where O.id = 'lt').value as FHIR.Quantity), (First([Observation] O where O.id = 'g').value as FHIR.Quantity), (First([Observation] O where O.id = 'mg').value as FHIR.Quantity), (First([Observation] O where O.id = 'gd').value as FHIR.Quantity) })
// Quantities inside an array, compared with ~.
define D174: { First(First([Device] D where D.id = 'lt').property) } ~ { Last(First([Device] D where D.id = 'lt').property) }
define D175: First(First([Device] D where D.id = 'lt').property) ~ Last(First([Device] D where D.id = 'lt').property)
define D176: { First(First([Device] D where D.id = 'lt').property) } = { Last(First([Device] D where D.id = 'lt').property) }
define D177: Count(distinct First([Device] D where D.id = 'lt').property)
define D178: { First(First([Device] D where D.id = 'mg').property) } ~ { Last(First([Device] D where D.id = 'mg').property) }
define D179: First(First([Device] D where D.id = 'mg').property) ~ Last(First([Device] D where D.id = 'mg').property)
define D180: { First(First([Device] D where D.id = 'mg').property) } = { Last(First([Device] D where D.id = 'mg').property) }
define D181: Count(distinct First([Device] D where D.id = 'mg').property)
define D182: { First(First([Device] D where D.id = 'same').property) } ~ { Last(First([Device] D where D.id = 'same').property) }
define D183: First(First([Device] D where D.id = 'same').property) ~ Last(First([Device] D where D.id = 'same').property)
define D184: { First(First([Device] D where D.id = 'same').property) } = { Last(First([Device] D where D.id = 'same').property) }
define D185: Count(distinct First([Device] D where D.id = 'same').property)
define D186: 1 '1' < 1 'B'
define D187: 1 'B' < 1 '1'
define D188: 7 '[pH]' < 1 'mol/L'
define D189: 1 'mol/L' < 7 '[pH]'
define D190: Max({ 7 '[pH]', 1 'mol/L' })
define D191: Max({ 1 '1', 1 'B' })
define D192: 7 '[pH]' = 1 'mol/L'
define D193: 2 'B' = 100 '1'
define D194: 2 'B' != 100 '1'
define D195: 7 '[pH]' = 0.0000001 'mol/L'
define D196: 1 'B' = 10 'dB'
define D197: { 2 'B' } = { 100 '1' }
define D198: Tuple { a: 2 'B' } = Tuple { a: 100 '1' }
define D199: 100 '1' in { 2 'B' }
define D200: Count(distinct { 2 'B', 100 '1' })
define D201: 2 'B' ~ 100 '1'
define D202: 7 '[pH]' = 7.0 '[pH]'
define D203: 1 week = 604799999.99999999 milliseconds
define D204: 1 week <= 604799999.99999999 milliseconds
define D205: 1 week = 604800000 milliseconds
define D206: 0 '%[slope]' = 0 'rad'
define D207: 3 '[m/s2/Hz^(1/2)]' = 9 'm2/s4/Hz'
define D208: 0 'Ym' < 0.00000001 'ym'
