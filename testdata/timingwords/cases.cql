library TimingWords version '1.0'

define D0: Interval[4, 9] includes start Interval[5, 20]
define D1: Interval[4, 9] includes end Interval[5, 20]
define D2: Interval[4, 9] properly includes start Interval[5, 20]
define D3: Interval[5, 9] properly includes start Interval[5, 20]
define D4: Interval[1, 20] starts during Interval[1, 9]
define D5: Interval[1, 20] ends during Interval[1, 9]
define D6: Interval[4, 20] starts properly during Interval[4, 9]
define D7: Interval[5, 20] starts properly during Interval[4, 9]
define D8: Interval[4, 9] starts during {5}
define D9: Interval[1, 3] before end Interval[2, 9]
define D10: Interval[10, 12] after start Interval[1, 20]
define D11: Interval[1, 3] on or before end Interval[2, 9]
define D12: Interval[1, 3] ends before Interval[2, 9]
define D13: Interval[10, 12] starts after end Interval[1, 9]
define D14: Interval[1, 5) before Interval[5, 9]
define D15: Interval[4, 9] properly includes start Interval[4, 20]
define D16: Interval[4, 4] properly includes start Interval[4, 9]
define D17: Interval(0, 2) properly includes start Interval[1, 9]
define D18: Interval[4, 9] starts properly during Interval[4, 9]
define D19: 1 properly between 1 and 5
define D20: 2 properly between 1 and 5
