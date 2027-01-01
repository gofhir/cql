# Changelog

## [1.24.0](https://github.com/gofhir/cql/compare/v1.23.3...v1.24.0) (2027-01-01)


### Features

* keep an empty String in a Code or Concept field apart from null ([#158](https://github.com/gofhir/cql/issues/158)) ([8a6d2f9](https://github.com/gofhir/cql/commit/8a6d2f9186e37f5ed064cc604a4979cd6556e38f))


### Bug Fixes

* a truncated division with a Decimal operand is a Decimal ([#148](https://github.com/gofhir/cql/issues/148)) ([871e6ee](https://github.com/gofhir/cql/commit/871e6ee60568b44e57a735c797fefbc62afcf718))
* adopt fhirpath v1.16.7 and keep comparing a DateTime coarser than the hour as written ([#180](https://github.com/gofhir/cql/issues/180)) ([13974e2](https://github.com/gofhir/cql/commit/13974e2a8ac0c024d8e0889241cedce461cae80c))
* an include is the library it asked for, once, in the model it was written for ([#146](https://github.com/gofhir/cql/issues/146)) ([461acd6](https://github.com/gofhir/cql/commit/461acd62f158d9473d590b4f06b338170c5c2db0))
* answer an uncertainty by every value it could be, where it stands as a point ([#172](https://github.com/gofhir/cql/issues/172)) ([bd997db](https://github.com/gofhir/cql/commit/bd997dbf96e87bc27dcaab88cbb7d91c19d60f3b))
* answer in, contains and the inclusions with a null as the specification says ([#160](https://github.com/gofhir/cql/issues/160)) ([bc0bc79](https://github.com/gofhir/cql/commit/bc0bc795b1a3b15cc1ee4d8f82aefffe9465e13f))
* answer null for a duration, a difference or an age that does not fit an Integer ([#176](https://github.com/gofhir/cql/issues/176)) ([274bdf1](https://github.com/gofhir/cql/commit/274bdf1d12f3e7ee76eb1cdd7015ab5067ff3ee4))
* answer null where the specification does, at the edge of a type and where a result cannot be represented ([#169](https://github.com/gofhir/cql/issues/169)) ([a623d74](https://github.com/gofhir/cql/commit/a623d745abcf6d5cae33a2181a3327f752080740))
* apply the starts, ends, start and end words of every timing phrase and read before and after by the starting and ending points ([#195](https://github.com/gofhir/cql/issues/195)) ([ebb748a](https://github.com/gofhir/cql/commit/ebb748adcdb479c4f7a4c1048cda637915cab631))
* bound a Decimal literal by its digits of value, as cql-tests reads it ([#167](https://github.com/gofhir/cql/issues/167)) ([2dc918f](https://github.com/gofhir/cql/commit/2dc918ff852b9a5d3b5291aa65fe02af70485479))
* collapse at the precision of per and merge what lies within one step ([#184](https://github.com/gofhir/cql/issues/184)) ([0fc09ed](https://github.com/gofhir/cql/commit/0fc09ed07c2c99ee43b20e029b07a789f2aceeaa))
* compare an hour cut in two by an offset as its span, and resolve the offset window in in, includes and during ([#182](https://github.com/gofhir/cql/issues/182)) ([186d4f7](https://github.com/gofhir/cql/commit/186d4f7ed490ab4435d2d70c8853e517c9c611c7))
* compare Codes by CQL equality in the operations that hold values ([#159](https://github.com/gofhir/cql/issues/159)) ([a01570d](https://github.com/gofhir/cql/commit/a01570d07432a0d44d6c324138df2a4af1e934a0))
* compare includes, starts, ends and except by the starting and ending points of the intervals ([#188](https://github.com/gofhir/cql/issues/188)) ([e6946c4](https://github.com/gofhir/cql/commit/e6946c4f9836841c48f1b0a64ca758fdb2482827))
* compare seconds and milliseconds as one decimal precision and read meets by its starting and ending points ([#189](https://github.com/gofhir/cql/issues/189)) ([e662695](https://github.com/gofhir/cql/commit/e662695f1ff0b0dc974080e78ec2f41130a36b9e))
* compare two values of the model by their elements ([#199](https://github.com/gofhir/cql/issues/199)) ([b3d78d3](https://github.com/gofhir/cql/commit/b3d78d351c74e0d0912b206a2116090fdaa9a95f))
* convert a Date next to a DateTime to a DateTime, where the reference translator does ([#179](https://github.com/gofhir/cql/issues/179)) ([995bf95](https://github.com/gofhir/cql/commit/995bf95eb01b02406bd334a8360a3fa83dd93a72))
* count the boundaries a difference crosses, by Sundays for weeks, and answer an uncertainty where an operand is coarser than the precision ([#174](https://github.com/gofhir/cql/issues/174)) ([515b960](https://github.com/gofhir/cql/commit/515b960f27e16ceccb9eb564775b297c96b875b4))
* count years and months between by whole calendar periods, and measure ages by the same count ([#171](https://github.com/gofhir/cql/issues/171)) ([1614601](https://github.com/gofhir/cql/commit/1614601f618e3c59dc35f566b9d2e741f692fb0a))
* decide the overload of the inclusions through the FHIR model ([#161](https://github.com/gofhir/cql/issues/161)) ([32f8aef](https://github.com/gofhir/cql/commit/32f8aeffecf86d0a63683b4b9942312022203be1))
* hold an included library to its semantic phase, and check the include graph ([#147](https://github.com/gofhir/cql/issues/147)) ([ed8f1d1](https://github.com/gofhir/cql/commit/ed8f1d14e58c9280217ef2ba3c9a5719735ad207))
* measure a duration over the whole calendar, from the first instant of the year 1 to 9999 ([#175](https://github.com/gofhir/cql/issues/175)) ([226fe0b](https://github.com/gofhir/cql/commit/226fe0bff6bf586594458e7c0cda5a5118a6bff6))
* measure an age as the duration it is, in the seven units, and read the translator's ELM for it ([#173](https://github.com/gofhir/cql/issues/173)) ([372b228](https://github.com/gofhir/cql/commit/372b228de6a8967f4ec703eb3f9fff5a1542bb55))
* measure the duration and the difference of an interval between its start and its end ([#178](https://github.com/gofhir/cql/issues/178)) ([de94f74](https://github.com/gofhir/cql/commit/de94f74678e056933fde30989600a3e8ed7006c3))
* order and cut expand's partitions by instant when offsets differ by a fraction of an hour ([#187](https://github.com/gofhir/cql/issues/187)) ([2ad118a](https://github.com/gofhir/cql/commit/2ad118ae55a315926fbc54abe5f4e9ac97029c01))
* order collapse by the instant the evaluation offset gives a DateTime that writes none ([#186](https://github.com/gofhir/cql/issues/186)) ([acff106](https://github.com/gofhir/cql/commit/acff10669d6875f54228bef0e8fc7d8bc0328aeb))
* properly include a point wherever the interval contains it and holds more than it ([#196](https://github.com/gofhir/cql/issues/196)) ([8c6a613](https://github.com/gofhir/cql/commit/8c6a6138ed93d45fb120e0558066d523c722e635))
* read a closed null bound as the minimum or maximum of its point type ([#197](https://github.com/gofhir/cql/issues/197)) ([5b69cb8](https://github.com/gofhir/cql/commit/5b69cb8d94976b8057e83bfbc3ecd19586d5746a))
* read a string as a Decimal by the engine's grammar, and move to shopspring/decimal v1.6.0 ([#165](https://github.com/gofhir/cql/issues/165)) ([dd35249](https://github.com/gofhir/cql/commit/dd35249a9136a7d9c42b9bb0f3ee85ee006473ce))
* read a string as a Quantity by the specification's format, and validate its unit against UCUM ([#166](https://github.com/gofhir/cql/issues/166)) ([3a2f48e](https://github.com/gofhir/cql/commit/3a2f48e8c16c78b98cd663abea37540e3fbcc7a1))
* read an open null bound as unknown in contains, includes and except ([#194](https://github.com/gofhir/cql/issues/194)) ([2264b14](https://github.com/gofhir/cql/commit/2264b14c3ba27a142eec0f675ca5f6be9957cffa))
* read overlaps, union, intersect, except and collapse by the starting and ending points of the intervals ([#191](https://github.com/gofhir/cql/issues/191)) ([c07b29c](https://github.com/gofhir/cql/commit/c07b29ce6c4e5bae4efe1b611fc07f3b86c9712f))
* read ToDate and ToRatio as the specification does, and evaluate a Ratio literal as a Ratio ([#170](https://github.com/gofhir/cql/issues/170)) ([e1a83e0](https://github.com/gofhir/cql/commit/e1a83e002ae63d1db809ca890257e19783424b6f))
* read two DateTimes with different offsets in the evaluation's offset at the hour and finer ([#181](https://github.com/gofhir/cql/issues/181)) ([c56e141](https://github.com/gofhir/cql/commit/c56e14186fed3ee7e850a63c498c7a0ede90d513))
* report a canceled or expired evaluation, and stop the loops that outlast it ([#144](https://github.com/gofhir/cql/issues/144)) ([6ec1f99](https://github.com/gofhir/cql/commit/6ec1f992b39a760e772fcdf0debcbb067b11bf80))
* step every Quantity by 1e-8 and compute width and Size as End minus Start over open bounds ([#190](https://github.com/gofhir/cql/issues/190)) ([6f1de6c](https://github.com/gofhir/cql/commit/6f1de6c8ddf6e27476377511e2f4c67058866ac0))
* truncate expand's boundaries to the precision of per and contribute only whole partitions ([#183](https://github.com/gofhir/cql/issues/183)) ([6b9ca15](https://github.com/gofhir/cql/commit/6b9ca15c7e6ebd32d96da6a8fa4e2ba32cbcb67b))

## [1.23.3](https://github.com/gofhir/cql/compare/v1.23.2...v1.23.3) (2026-10-18)


### Bug Fixes

* **eval:** a definition evaluates in its library's scope, not its caller's ([#137](https://github.com/gofhir/cql/issues/137)) ([c3dbd21](https://github.com/gofhir/cql/commit/c3dbd2169bb6c0eb184bf026c8a4d8cec6fb2567))
* **eval:** a number operator over a choice's other branch is null ([#142](https://github.com/gofhir/cql/issues/142)) ([281dfb1](https://github.com/gofhir/cql/commit/281dfb1be06500cc86eb60337987ae8f2092cea3))
* **eval:** an Integer or Long result past its type is null ([#135](https://github.com/gofhir/cql/issues/135)) ([dd9ff22](https://github.com/gofhir/cql/commit/dd9ff22cb7f16a3ebac6ed0defc8e92e00af4387))
* **eval:** every value is of type Any, and is, as and cast read a type alike ([#139](https://github.com/gofhir/cql/issues/139)) ([7b5fff0](https://github.com/gofhir/cql/commit/7b5fff0f92d7d86a09ca06a5e387b45eeefb7556))

## [1.23.2](https://github.com/gofhir/cql/compare/v1.23.1...v1.23.2) (2026-10-17)


### Bug Fixes

* **eval:** a comparison coarser than the hour reads the days as written ([#130](https://github.com/gofhir/cql/issues/130)) ([b76f3f0](https://github.com/gofhir/cql/commit/b76f3f09d7c62a3f3285ee806f6955bfd6bdd810))
* **eval:** a Decimal result is brought to the scale of 8, as the reference engine brings it ([#134](https://github.com/gofhir/cql/issues/134)) ([995ba35](https://github.com/gofhir/cql/commit/995ba3539b6c6726a3a0df871e5d7abad7412192))
* **eval:** a name applied to a list is read off each entry ([#129](https://github.com/gofhir/cql/issues/129)) ([342fa48](https://github.com/gofhir/cql/commit/342fa48796ed4e3b3d860ca483f435ef4d7c5f39))
* **eval:** a return clause is distinct unless it says all ([#123](https://github.com/gofhir/cql/issues/123)) ([448033c](https://github.com/gofhir/cql/commit/448033c4544dd0e9e0c4993e0a2240d4de2907fe))
* **eval:** a set operation is the list one or the interval one by its static type ([#128](https://github.com/gofhir/cql/issues/128)) ([499a919](https://github.com/gofhir/cql/commit/499a9194c8558cccdbcb377dab9b216df99e2ffd))
* **eval:** an aggregate reduces the rows the query kept, distinct by equality ([#125](https://github.com/gofhir/cql/issues/125)) ([49daf79](https://github.com/gofhir/cql/commit/49daf79fa14fb5df5f7b767cbb1a55f4947506e4))
* **eval:** an expand past its size fails instead of stopping short ([#124](https://github.com/gofhir/cql/issues/124)) ([f6235b0](https://github.com/gofhir/cql/commit/f6235b0c7dd9be7f6434af914e32a7adf44cb074))
* **eval:** interval phrases at a precision compare their endpoints at it ([#131](https://github.com/gofhir/cql/issues/131)) ([5aea7e7](https://github.com/gofhir/cql/commit/5aea7e7380441dcf2b1f28a9297ebd29540f4097))
* **eval:** the parts of a list, an if or a case reach their common numeric type ([#132](https://github.com/gofhir/cql/issues/132)) ([64f7dd9](https://github.com/gofhir/cql/commit/64f7dd97f076d0ffaccb80a00a302fb1972e1cc4))
* **eval:** union and except have set semantics, and a null list operand is an empty list ([#127](https://github.com/gofhir/cql/issues/127)) ([ecae3e4](https://github.com/gofhir/cql/commit/ecae3e4d1d7f731079edc6f6418aac76bd65ca3f))
* update fhirpath to v1.14.1, and state the minimum and maximum DateTime at UTC ([#121](https://github.com/gofhir/cql/issues/121)) ([07fc774](https://github.com/gofhir/cql/commit/07fc774c391c70e7e746ef800179d6d74cbca795))


### Performance Improvements

* **engine:** parse the built-in FHIRHelpers once per process, not per Engine ([#118](https://github.com/gofhir/cql/issues/118)) ([582030b](https://github.com/gofhir/cql/commit/582030b3f48b3d7a72e10fabfa26d7c265c08476))

## [1.23.1](https://github.com/gofhir/cql/compare/v1.23.0...v1.23.1) (2026-09-15)


### Bug Fixes

* **funcs:** an age is right on the anniversary, for leap-year births too ([#115](https://github.com/gofhir/cql/issues/115)) ([c5ed55a](https://github.com/gofhir/cql/commit/c5ed55a0e7b3b9fb1a27c97d17023fb813ad8456))

  An age compared day-of-year numbers, which run one ahead in a leap year after the
  29th of February — so the anniversary read as not yet reached: someone born
  2000-06-01 was 18 on 2019-06-01, the day they turned 19. That is everyone born
  between the 1st of March and the 31st of December of a leap year, on their
  birthday.

  What it reaches in published CQL is narrower, and was measured: of the 25 uses of
  `AgeInYearsAt` across the 19 published measures, 21 measure against the start of
  the measurement period, which every one of them puts on the 1st of January — the
  reference can only be an anniversary for someone born in January, before the leap
  day, so those answers are unchanged. The three that measure against a clinical
  date — an encounter's period, a test's effective time — do change, and a
  threshold like `>= 18` turns on them.

## [1.23.0](https://github.com/gofhir/cql/compare/v1.22.1...v1.23.0) (2026-09-13)


### Features

* **eval:** ages measure to the reference they are given, and AgeInWeeksAt and AgeInDaysAt exist ([#113](https://github.com/gofhir/cql/issues/113)) ([a7dff3a](https://github.com/gofhir/cql/commit/a7dff3a0b34496592aab3c3af5e2f5907c8257c7))

  Three ways an age reached the machine's clock instead of the evaluation's
  timestamp are closed, and one answer that was wrong with an explicit argument:
  `CalculateAgeInYears(bd)` measured against the real calendar, seven years off the
  `Today()` beside it; `CalculateAgeInYears(bd, null)` did the same; and
  `CalculateAgeInWeeks(bd, @2010-01-15)` ignored the date it was given and answered
  the age today. A reference given as null is now null. `AgeInWeeksAt` and
  `AgeInDaysAt`, which CQL defines and this engine implemented but never
  registered, now exist.

  **Removed from the `funcs` package**, none of them called anywhere and each
  offering a worse answer than the path the engine takes: `AgeInYears`,
  `AgeInMonths`, `AgeInWeeks`, `AgeInDays`, `Now`, `Today`, `TimeOfDay` (all seven
  were the only way to read the machine's clock — use the `…At` variants, which
  take the instant), `AsType` (compares a type name, with none of the narrowing
  `as` performs) and `IntervalExpand` (use `IntervalExpandPoints` or
  `IntervalExpandIntervals`). Nothing in the engine or its one consumer imports
  them.

## [1.22.1](https://github.com/gofhir/cql/compare/v1.22.0...v1.22.1) (2026-09-13)


### Bug Fixes

* **funcs:** one implementation of the next value, so dates touch like integers ([#111](https://github.com/gofhir/cql/issues/111)) ([ddc0852](https://github.com/gofhir/cql/commit/ddc0852810d9130ae0c9958c8b2b9b09a4e6b4c5))

  There were two implementations of "the next value" and one did not know Date, so
  two consecutive days did not touch while two consecutive integers did. Answers
  that change, all of them over intervals of Date: `meets`, `meets before` and
  `meets after` were false and are true; `union` of two touching intervals was null
  and is the union; `collapse` leaves one interval where it left two; and `except`
  writes its new boundary closed where it wrote it open, which is the same interval
  written the way the integer spelling writes it. DateTime and Time are untouched,
  and the one collapse in the 19 published measures — over DateTime — answers
  exactly as before.

## [1.22.0](https://github.com/gofhir/cql/compare/v1.21.4...v1.22.0) (2026-09-13)


### Features

* **funcs:** collapse merges what is within a step, instead of ignoring the step ([#109](https://github.com/gofhir/cql/issues/109)) ([1c3f231](https://github.com/gofhir/cql/commit/1c3f23143af1ba4212b51082da47b54472e8ab30))

  `collapse … per` was accepted and then ignored: every step answered what writing
  no step answers. Two intervals now merge when the high bound of one, moved up by
  the step, reaches the low bound of the next — `collapse {Interval[1, 3],
  Interval[5, 7]} per 1` is one interval where it was two. Collapse without a step
  is unchanged, and every collapse case in the conformance corpus still passes.
  One reading for all seven point types, with open bounds, wrapping Time
  arithmetic and the ends of the calendar accounted for.

## [1.21.4](https://github.com/gofhir/cql/compare/v1.21.3...v1.21.4) (2026-09-13)


### Bug Fixes

* **sema:** report a step of the wrong type instead of expanding by one ([#107](https://github.com/gofhir/cql/issues/107)) ([d126f13](https://github.com/gofhir/cql/commit/d126f137402a5aa1d74456143622508b7554b66c))

  A `per` whose type the evaluator does not recognize was read as *no step given*,
  so `expand {Interval[1, 10]} per 'abc'` expanded by one and said nothing, and
  `per {2}` expanded by one rather than by two. Those are reported now. Every
  spelling CQL allows still compiles: a number, a decimal, a quantity, the temporal
  keywords, a parameter, a define, a FHIR choice element, and a call whose type
  this phase cannot see.

## [1.21.3](https://github.com/gofhir/cql/compare/v1.21.2...v1.21.3) (2026-09-12)


### Bug Fixes

* **funcs:** a negative step expands nothing, in all four paths ([#105](https://github.com/gofhir/cql/issues/105)) ([d4efaf5](https://github.com/gofhir/cql/commit/d4efaf533b441a88042c6c89192eff474853da59))

  A negative `per` had four different answers, two of which produced ten thousand
  values lying outside the interval asked about — the decimal path counted down to
  -10000 and the temporal one reported intervals whose high bound preceded their
  low. All four now answer the empty list. A zero step is unchanged: it still means
  the unit step of the point type.

## [1.21.2](https://github.com/gofhir/cql/compare/v1.21.1...v1.21.2) (2026-09-12)


### Bug Fixes

* **funcs:** expand an interval of quantities instead of expanding nothing ([#102](https://github.com/gofhir/cql/issues/102)) ([71d7ea3](https://github.com/gofhir/cql/commit/71d7ea3a0b81028994e89014cb5f48a238be80c0))

  `expand` over an interval of quantities returned the empty list for every
  spelling — with the step in the interval's unit, with a bare step, with no step,
  and in both overloads — while the same shape in integers expanded. It now
  expands, reading a bare step in the interval's own unit and converting a step
  written in another scale of the same dimension. A step in another dimension, and
  a calendar duration against its UCUM code, still give the empty list, which is
  the answer every other operator gives over those pairs.

## [1.21.1](https://github.com/gofhir/cql/compare/v1.21.0...v1.21.1) (2026-09-12)


### Bug Fixes

* **funcs:** width is the subtraction it is defined as, units and all ([#100](https://github.com/gofhir/cql/issues/100)) ([d282137](https://github.com/gofhir/cql/commit/d282137cbddc4cd28813762a591e5cf83cfacfd2))

  `width of` and `Size` subtracted the two magnitudes and kept the low bound's
  unit, so an interval written in two scales of one dimension came out scaled by
  the ratio between them — and negative whenever the high bound's unit was the
  larger. Answers that change: `width of Interval[100 'cm', 2 'm']` was `-98 'cm'`
  and is `1 'm'`; `Interval[1 'cm', 1 's']` was `0 'cm'` and is null; and
  `Interval[1, 2.5]` was null and is `1.5`. Integer intervals are unchanged.

## [1.21.0](https://github.com/gofhir/cql/compare/v1.20.9...v1.21.0) (2026-09-11)


### Features

* **eval:** a bare number is a quantity of the default unit everywhere, not just in arithmetic ([#98](https://github.com/gofhir/cql/issues/98)) ([7c3bc78](https://github.com/gofhir/cql/commit/7c3bc78bbc4397f168d115babd7dfcbffb058b20))

  Comparison, equality, membership, `distinct`, `IndexOf`, `Min`, `Max`, sorting
  and the interval operators now read a bare number against a quantity as a
  quantity of the default unit `'1'`, which arithmetic already did. Answers that
  change: `150 = 150 '1'` was false, `distinct {150, 150 '1'}` kept both, and
  `(Obs.value as FHIR.Quantity) = 150` — the spelling the reference translator
  emits — was false. A different dimension is null rather than an error.

### Bug Fixes

* **types:** `overlaps` adjusts an open integer boundary only when both sides are integers ([#98](https://github.com/gofhir/cql/issues/98)) ([7c3bc78](https://github.com/gofhir/cql/commit/7c3bc78bbc4397f168d115babd7dfcbffb058b20))

  `overlaps` was not symmetric where one interval had integer bounds and the
  other did not: `Interval[100, 200] overlaps Interval[150 '1', 250 '1']` said
  false while the same pair the other way round said true. Unreachable before the
  change above, which is why it ships with it.

## [1.20.9](https://github.com/gofhir/cql/compare/v1.20.8...v1.20.9) (2026-09-11)


### Bug Fixes

* **sema:** `between` promotes its operand and bounds to the type they share ([#95](https://github.com/gofhir/cql/issues/95)) ([ebc0591](https://github.com/gofhir/cql/commit/ebc05918bf89af4aa1ba897ab93123607ae4e4a7))

## [1.20.8](https://github.com/gofhir/cql/compare/v1.20.7...v1.20.8) (2026-09-09)


### Bug Fixes

* **eval:** an included library is judged by its own plan ([#92](https://github.com/gofhir/cql/issues/92)) ([3362fa5](https://github.com/gofhir/cql/commit/3362fa59de95605307c19cf7173bbc2bcd221853))
* **sema:** `between` names a branch of a choice element like the comparisons it is made of ([#94](https://github.com/gofhir/cql/issues/94)) ([06c42ba](https://github.com/gofhir/cql/commit/06c42ba3fa4dcdf2879056419a40fa7aff81dbf7))

## [1.20.7](https://github.com/gofhir/cql/compare/v1.20.6...v1.20.7) (2026-09-08)


### Bug Fixes

* **eval:** `within ... of` reads the range it states ([#88](https://github.com/gofhir/cql/issues/88)) ([7aa6316](https://github.com/gofhir/cql/commit/7aa6316d32e10f911f576dc4ea0b4b40b164cd39))
* **eval:** a comparison asks about one branch of a choice element ([#91](https://github.com/gofhir/cql/issues/91)) ([e3cf3d2](https://github.com/gofhir/cql/commit/e3cf3d2c2f99a53466cb6ed1477b465de2ef5c8b))

## [1.20.6](https://github.com/gofhir/cql/compare/v1.20.5...v1.20.6) (2026-09-07)


### Bug Fixes

* **eval:** `same as` over two intervals is the equality CQL says it is ([#85](https://github.com/gofhir/cql/issues/85)) ([c129490](https://github.com/gofhir/cql/commit/c129490a355ef0aebe8073901de991b37aeb5bb9))
* **eval:** arithmetic over quantities of different dimensions is null ([#87](https://github.com/gofhir/cql/issues/87)) ([44da73d](https://github.com/gofhir/cql/commit/44da73d835cd7b126f9752ad34edbb26e92e7c84))

## [1.20.5](https://github.com/gofhir/cql/compare/v1.20.4...v1.20.5) (2026-09-07)


### Bug Fixes

* **eval:** two quantities of different dimensions cannot be compared ([#82](https://github.com/gofhir/cql/issues/82)) ([2bcd397](https://github.com/gofhir/cql/commit/2bcd3970301a5090325866fa86b769b360a4241d))
* **eval:** an interval or timing operation over values that cannot be compared answers null rather than failing ([#84](https://github.com/gofhir/cql/issues/84)) ([51bb77e](https://github.com/gofhir/cql/commit/51bb77e7af563a5a4d209a33359483013e43a2fa))

## [1.20.4](https://github.com/gofhir/cql/compare/v1.20.3...v1.20.4) (2026-09-06)


### Bug Fixes

* **eval:** a choice element reaching a comparison is converted ([#80](https://github.com/gofhir/cql/issues/80)) ([7a74e71](https://github.com/gofhir/cql/commit/7a74e71dcbdf57c8b01f1b2e4a599609f0770dad))
* **eval:** a sort key names the same elements a member access does ([#77](https://github.com/gofhir/cql/issues/77)) ([3178dac](https://github.com/gofhir/cql/commit/3178dac9faf59613ebe91a4077a4dcedc8828a14))

## [1.20.3](https://github.com/gofhir/cql/compare/v1.20.2...v1.20.3) (2026-09-05)


### Bug Fixes

* **compiler:** a delimited name is the same name, in a qualified call and in a valueset's code systems ([#72](https://github.com/gofhir/cql/issues/72)) ([ddcc4ee](https://github.com/gofhir/cql/commit/ddcc4ee35e3ffc76ef913dc958bb8ecceef1c432))
* **eval:** a timing phrase honours the quantity offset it states ([#74](https://github.com/gofhir/cql/issues/74)) ([6aef520](https://github.com/gofhir/cql/commit/6aef520fc6846e272f6b2d23e02c38b7d6124e20))

## [1.20.2](https://github.com/gofhir/cql/compare/v1.20.1...v1.20.2) (2026-09-02)


### Bug Fixes

* **eval:** a stated precision is the comparison, not a fallback ([#70](https://github.com/gofhir/cql/issues/70)) ([4cd8915](https://github.com/gofhir/cql/commit/4cd8915966225e8f483fa4e1c8eb95d3495adae3))

## [1.20.1](https://github.com/gofhir/cql/compare/v1.20.0...v1.20.1) (2026-09-02)


### Bug Fixes

* **eval:** a stated precision reaches every spelling, and a refined boundary gets a frame ([#68](https://github.com/gofhir/cql/issues/68)) ([5ec3b1e](https://github.com/gofhir/cql/commit/5ec3b1ec87404292ecbbc9d7223e6d3ca2b10e2f))

## [1.20.0](https://github.com/gofhir/cql/compare/v1.19.0...v1.20.0) (2026-09-01)


### Features

* a DateTime assumes the request's offset wherever it comes from, and the engine moves to fhirpath v1.9.1 ([#66](https://github.com/gofhir/cql/issues/66)) ([5055d9d](https://github.com/gofhir/cql/commit/5055d9d0590f7813b0f664dd6172ed6e875beed1))

## [1.19.0](https://github.com/gofhir/cql/compare/v1.18.2...v1.19.0) (2026-08-28)


### Features

* **eval:** assume the evaluation request's offset where CQL says to ([#64](https://github.com/gofhir/cql/issues/64)) ([929d76a](https://github.com/gofhir/cql/commit/929d76ad458117fadbab69baeaf3b80b97f1d79e))


### Bug Fixes

* **funcs:** the duration operators and offset extraction consult the default ([#63](https://github.com/gofhir/cql/issues/63)) ([018d609](https://github.com/gofhir/cql/commit/018d609b893bc87de5b4234701685e0464f7df77))

## [1.18.2](https://github.com/gofhir/cql/compare/v1.18.1...v1.18.2) (2026-08-27)


### Bug Fixes

* **eval:** a query's return clause keeps its nulls ([#61](https://github.com/gofhir/cql/issues/61)) ([79c7581](https://github.com/gofhir/cql/commit/79c75819f5f6df081e240bfdc5436f7a746acb63))

## [1.18.1](https://github.com/gofhir/cql/compare/v1.18.0...v1.18.1) (2026-08-24)


### Bug Fixes

* **eval:** GeometricMean over quantities, and Date = DateTime ([#58](https://github.com/gofhir/cql/issues/58)) ([8923897](https://github.com/gofhir/cql/commit/8923897040adbd2847ecd6b1343d411dbb5f9927))
* **eval:** recognize an offset mismatch however upstream reports it ([#59](https://github.com/gofhir/cql/issues/59)) ([62a53ba](https://github.com/gofhir/cql/commit/62a53bac330d50349ebcd41029bb5f83cd987a9b))

## [1.18.0](https://github.com/gofhir/cql/compare/v1.17.0...v1.18.0) (2026-08-22)


### Features

* **eval:** tell a value we could not pin down apart from an interval ([#53](https://github.com/gofhir/cql/issues/53)) ([9310a0b](https://github.com/gofhir/cql/commit/9310a0bf2afe080f32b2e4c89defbef2d8206c0e))


### Bug Fixes

* **eval:** read a FHIR dateTime as a DateTime, not as its JSON text ([#51](https://github.com/gofhir/cql/issues/51)) ([6271e21](https://github.com/gofhir/cql/commit/6271e214c008f5983445fe6943f88b9a3c8e5d62))
* **eval:** the timing operators read instants too ([#55](https://github.com/gofhir/cql/issues/55)) ([ac51e2b](https://github.com/gofhir/cql/commit/ac51e2b69cd0874f5f1fc02c6c28b74bf1e648a8))
* **types:** a timezone that was not written is not a precision that is missing ([#54](https://github.com/gofhir/cql/issues/54)) ([d30e181](https://github.com/gofhir/cql/commit/d30e1814914cfe65d20ceb3d3c698bf788ad29f1))

## [1.17.0](https://github.com/gofhir/cql/compare/v1.16.0...v1.17.0) (2026-08-18)


### Features

* **sema:** warn that a concrete choice name is not portable ([#49](https://github.com/gofhir/cql/issues/49)) ([ac43126](https://github.com/gofhir/cql/commit/ac431260f6135b33243f5fc0665e8a6c8390026b))

## [1.16.0](https://github.com/gofhir/cql/compare/v1.15.2...v1.16.0) (2026-08-18)


### Features

* **referenceharness:** fold the reference automatically, and probe 32 definitions ([#47](https://github.com/gofhir/cql/issues/47)) ([ee4b952](https://github.com/gofhir/cql/commit/ee4b9524e74b4f0cdc276739f3f6fd04acc3161f))

## [1.15.2](https://github.com/gofhir/cql/compare/v1.15.1...v1.15.2) (2026-08-18)


### Bug Fixes

* **types:** decide interval equality by Start and End ([#45](https://github.com/gofhir/cql/issues/45)) ([ffea8a1](https://github.com/gofhir/cql/commit/ffea8a16dd7c5303dfdb403279de7ba69cd97b11))

## [1.15.1](https://github.com/gofhir/cql/compare/v1.15.0...v1.15.1) (2026-08-18)


### Bug Fixes

* **sema:** spell a qualified type name one way ([#43](https://github.com/gofhir/cql/issues/43)) ([20aae0e](https://github.com/gofhir/cql/commit/20aae0e7c906c493c0cfe4d53ced95b63fdc2d70))

## [1.15.0](https://github.com/gofhir/cql/compare/v1.14.1...v1.15.0) (2026-08-18)


### Features

* **engine:** make the published measures check out, and validate by default ([#41](https://github.com/gofhir/cql/issues/41)) ([d62d959](https://github.com/gofhir/cql/commit/d62d9597d3c9159f4485ff16f73207a06f55de20))

## [1.14.1](https://github.com/gofhir/cql/compare/v1.14.0...v1.14.1) (2026-08-17)


### Bug Fixes

* **compiler:** unquote delimited type names, and stop validating by default ([#39](https://github.com/gofhir/cql/issues/39)) ([e1876cc](https://github.com/gofhir/cql/commit/e1876ccdc012f089162d8c802d78ff112d4b7f01))

## [1.14.0](https://github.com/gofhir/cql/compare/v1.13.2...v1.14.0) (2026-08-17)


### Features

* **engine:** refuse to evaluate a library whose meaning does not check out ([#37](https://github.com/gofhir/cql/issues/37)) ([99692cf](https://github.com/gofhir/cql/commit/99692cf3734d39b24f4b3ad643e549e929405b39))

## [1.13.2](https://github.com/gofhir/cql/compare/v1.13.1...v1.13.2) (2026-08-17)


### Bug Fixes

* **sema:** stop reporting included libraries and choice elements as mistakes ([#35](https://github.com/gofhir/cql/issues/35)) ([b77ceb0](https://github.com/gofhir/cql/commit/b77ceb0eec311d56261a49d3b83822b4726d22d5))

## [1.13.1](https://github.com/gofhir/cql/compare/v1.13.0...v1.13.1) (2026-08-16)


### Bug Fixes

* **eval:** teach the aggregates what a Quantity is ([#33](https://github.com/gofhir/cql/issues/33)) ([cba41a1](https://github.com/gofhir/cql/commit/cba41a11fffb618d75ea61961eee4d51202c4400))

## [1.13.0](https://github.com/gofhir/cql/compare/v1.12.0...v1.13.0) (2026-08-16)


### Features

* **compiler:** push a query's date filter down to the retrieve it reads from ([#31](https://github.com/gofhir/cql/issues/31)) ([b9803e3](https://github.com/gofhir/cql/commit/b9803e3af75ce309847fa39252086c9e9bcc7a12))
* **eval:** say which subject a retrieve means, and stop when it cannot ([#30](https://github.com/gofhir/cql/issues/30)) ([c24342c](https://github.com/gofhir/cql/commit/c24342c188a29dd20e2ec046c6ab6dcaecf5496f))

## [1.12.0](https://github.com/gofhir/cql/compare/v1.11.0...v1.12.0) (2026-08-15)


### Features

* **eval:** apply the conversions the semantic phase decided on, instead of deciding again ([#28](https://github.com/gofhir/cql/issues/28)) ([aea0f45](https://github.com/gofhir/cql/commit/aea0f4514f63006bcbc57a70a5ad2608db9a4508))

## [1.11.0](https://github.com/gofhir/cql/compare/v1.10.0...v1.11.0) (2026-08-15)


### Features

* **sema:** work out what every expression is before anything is evaluated ([#26](https://github.com/gofhir/cql/issues/26)) ([c2b9cc5](https://github.com/gofhir/cql/commit/c2b9cc55f97ee6555dadbe7acf23b8dfc192de67))

## [1.10.0](https://github.com/gofhir/cql/compare/v1.9.0...v1.10.0) (2026-08-13)


### Features

* **ast:** record where each expression came from, and diff against the reference ([#24](https://github.com/gofhir/cql/issues/24)) ([c5f0a6e](https://github.com/gofhir/cql/commit/c5f0a6edb1311bd5b7dd987b9348e9e475d036f2))

## [1.9.0](https://github.com/gofhir/cql/compare/v1.8.0...v1.9.0) (2026-08-13)


### Features

* **engine:** reusable parsed libraries, an injectable clock, and provenance ([#23](https://github.com/gofhir/cql/issues/23)) ([73ea8eb](https://github.com/gofhir/cql/commit/73ea8eb42c66d16ac2873a4eae20e35082dd040c))
* **eval:** convert FHIR values where an operator needs a system type ([#21](https://github.com/gofhir/cql/issues/21)) ([4093b93](https://github.com/gofhir/cql/commit/4093b93b97373a4a8932f1e40e603a14070377ab))

## [1.8.0](https://github.com/gofhir/cql/compare/v1.7.0...v1.8.0) (2026-08-13)


### Features

* **model:** carry the official FHIR ModelInfo, and consult it ([#19](https://github.com/gofhir/cql/issues/19)) ([e90b4ef](https://github.com/gofhir/cql/commit/e90b4ef1150794061bc916a6274ffba17031f0f4))

## [1.7.0](https://github.com/gofhir/cql/compare/v1.6.0...v1.7.0) (2026-08-13)


### Features

* **eval:** adopt the official FHIRHelpers, and make it work ([#17](https://github.com/gofhir/cql/issues/17)) ([7cf47cb](https://github.com/gofhir/cql/commit/7cf47cbc3f85622193286a5af21d3c51e0884696))

## [1.6.0](https://github.com/gofhir/cql/compare/v1.5.1...v1.6.0) (2026-08-12)


### Features

* **eval:** align operator semantics with the current conformance suite ([#12](https://github.com/gofhir/cql/issues/12)) ([6b1d01f](https://github.com/gofhir/cql/commit/6b1d01fcce1ccf3c61c52868350332ef04809cfe))


### Bug Fixes

* **compiler:** decide keywords from the token stream, not the node text ([#15](https://github.com/gofhir/cql/issues/15)) ([cfdc840](https://github.com/gofhir/cql/commit/cfdc8407b84f95189b7d44121a859b2dbd57663b))
* **eval:** enforce the limits the engine already advertised ([#16](https://github.com/gofhir/cql/issues/16)) ([19c90df](https://github.com/gofhir/cql/commit/19c90df343bc215241b08bfa5e2ce81146f04af0))

## [1.5.1](https://github.com/gofhir/cql/compare/v1.5.0...v1.5.1) (2026-08-10)


### Bug Fixes

* **eval:** answer null consistently when temporal precision leaves a comparison unknown ([#11](https://github.com/gofhir/cql/issues/11)) ([426e0be](https://github.com/gofhir/cql/commit/426e0be51c055015d37ef072b92db13b7eab5a42))
* **funcs:** honor UCUM duration units in temporal arithmetic ([#9](https://github.com/gofhir/cql/issues/9)) ([20cebc6](https://github.com/gofhir/cql/commit/20cebc63a3dedfed428f73705f0cea975eb9166a))

## [1.5.0](https://github.com/gofhir/cql/compare/v1.4.0...v1.5.0) (2026-04-15)


### Features

* add DateTime/Date/Time and Quantity arithmetic support ([f06ce74](https://github.com/gofhir/cql/commit/f06ce74fa7366e8de177f990625b3c1db89ef015))
* add LibraryResolver option and include resolution ([c54aa56](https://github.com/gofhir/cql/commit/c54aa567d57e348d29b2f2df93ef0d606a302d23))
* add math functions (Round, Floor, Ceiling, Truncate, Ln, Log, Exp, Power, Precision, HighBoundary, LowBoundary) ([d2462af](https://github.com/gofhir/cql/commit/d2462af8e62cfea7a5f8659502e5662af6c48a74))
* add missing string, conversion, and quantity comparison functions ([3dd07ae](https://github.com/gofhir/cql/commit/3dd07ae73dd4cb6b9f74f88239cd9442e17f0b5c))
* built-in FHIRHelpers stub with passthrough functions ([742c3bc](https://github.com/gofhir/cql/commit/742c3bc5c61e965fd9344bef33972f7ffd19fe5f))
* **conformance:** add cql-tests runner with baseline results (791/1731 = 45.7%) ([957cf3f](https://github.com/gofhir/cql/commit/957cf3f99cbb7d6a1a5d72c3765d576ff5de81b6))
* **conformance:** add output parser for CQL test expected values ([1a41a09](https://github.com/gofhir/cql/commit/1a41a0967b4d9c4ad180a7aedcf9352400dc4d68))
* **conformance:** add test runner for cqframework/cql-tests ([9ec8c60](https://github.com/gofhir/cql/commit/9ec8c606deb1527784ad098dbb33c7f3323845e9))
* **conformance:** add XML model structs for cql-tests format ([cd8bc7e](https://github.com/gofhir/cql/commit/cd8bc7ee717e876b0bbb3e41a65329c08bfbc865))
* **cql:** add AnyInValueSet and AnyInCodeSystem operators ([6953a03](https://github.com/gofhir/cql/commit/6953a039123ce594774dee4a70874fd4658e72d1))
* **cql:** add ConvertQuantity/CanConvertQuantity with pluggable QuantityConverter interface ([c193241](https://github.com/gofhir/cql/commit/c19324164a9fb2c400b0c4cd6c1d97dd8223659f))
* **cql:** add ConvertsTo* predicates (Decimal, Long, Quantity, Date, DateTime, Time, Ratio) ([a978590](https://github.com/gofhir/cql/commit/a978590f294a70a6b8f640f6c67ed833f18b12fb))
* **cql:** add ConvertsToBoolean, ConvertsToString, ConvertsToInteger predicates ([56a439f](https://github.com/gofhir/cql/commit/56a439fda28f662366d694e4d30baf3f3403b8de))
* **cql:** add ExpandValueSet operator with optional ValueSetExpander interface ([cbbab8b](https://github.com/gofhir/cql/commit/cbbab8b46e49191b01037917e031d379956af82c))
* **cql:** add LibraryLoader for cross-library include resolution with recursion guard ([08b8d36](https://github.com/gofhir/cql/commit/08b8d36156a0b8a64ace9714999263bfcfd9e46f))
* **cql:** add SubList and SplitOnMatches operators ([31a599f](https://github.com/gofhir/cql/commit/31a599fae863787330de48d4b0cf8f874c0b48ea))
* **cql:** add Subsumes/SubsumedBy with optional SubsumesChecker interface ([a609423](https://github.com/gofhir/cql/commit/a6094237a87fd5951bda00bd8004355c45929353))
* **cql:** add ToLong and Children operators ([1e98532](https://github.com/gofhir/cql/commit/1e98532c3c8da2af4db6cdc9601ff58f28a004d4))
* **engine:** add WithQuantityConverter option for UCUM unit conversions ([31e3393](https://github.com/gofhir/cql/commit/31e33930dac6fe367915cbc1a1e3b7084c45c7e7))
* FHIRHelpers compliance — library resolver, value[x] resolution, FHIR primitive wrapping ([e491b02](https://github.com/gofhir/cql/commit/e491b020afa1d5db48b71c4ad15afe03d7145a65))
* implement precision-aware temporal comparisons and fix DateTime operations ([7b735db](https://github.com/gofhir/cql/commit/7b735dbf92efe6a3be9e627e65e8d8a5f36a902e))
* initial commit — CQL engine for FHIR R4 ([5a5f8d7](https://github.com/gofhir/cql/commit/5a5f8d713507b558ed5f7349a5518a822cdb5917))
* library-qualified function dispatch for included libraries ([b20b6ac](https://github.com/gofhir/cql/commit/b20b6acd49bbcf12b599a780c904b826ee2349f9))
* support function overloads in evaluator ([3318d60](https://github.com/gofhir/cql/commit/3318d60d81195e48f44bc8645302b866be3c52f1))
* type-aware overload resolution for function dispatch ([21fdd69](https://github.com/gofhir/cql/commit/21fdd6971cdcaedb71ecdde50c10c628486f7cde))
* value[x] choice type resolution in member access ([f779c76](https://github.com/gofhir/cql/commit/f779c76b82dd7c90e865f703de5cd68f9df4b107))


### Bug Fixes

* **ci:** use golangci-lint-action v7 for golangci-lint v2 config ([d9749bf](https://github.com/gofhir/cql/commit/d9749bfb8ad13e143a998bf18ae91901d28413f7))
* resolve final conformance gaps (multi-source queries, time precision, output parser) ([cd6d4f2](https://github.com/gofhir/cql/commit/cd6d4f26257c9e979bd6ffc48e2d3bd10be0acd9))
* resolve final conformance gaps (time expand, null intervals, string concat, validation) ([be58ab4](https://github.com/gofhir/cql/commit/be58ab4bc6d36ae83bfd6cedd16b61c585de35c5))
* resolve remaining conformance failures (Long literals, null intervals, ambiguous comparisons) ([b9f7104](https://github.com/gofhir/cql/commit/b9f710414d5b7beb05090f851ef040263861d9e9))
* resolve remaining conformance gaps (expand, list ops, string concat, edge cases) ([fb090a5](https://github.com/gofhir/cql/commit/fb090a54dc5b37922fd15fe11b7f5d180de55483))
* resolve source/operands dispatch and fix remaining conformance failures ([2809754](https://github.com/gofhir/cql/commit/2809754594108e17dc55780a1aec401690e3d4db))

## [1.4.0](https://github.com/gofhir/cql/compare/v1.3.0...v1.4.0) (2026-04-15)


### Features

* **engine:** add WithQuantityConverter option for UCUM unit conversions ([31e3393](https://github.com/gofhir/cql/commit/31e33930dac6fe367915cbc1a1e3b7084c45c7e7))

## [1.3.0](https://github.com/gofhir/cql/compare/v1.2.0...v1.3.0) (2026-04-15)


### Features

* **cql:** add AnyInValueSet and AnyInCodeSystem operators ([6953a03](https://github.com/gofhir/cql/commit/6953a039123ce594774dee4a70874fd4658e72d1))
* **cql:** add ConvertQuantity/CanConvertQuantity with pluggable QuantityConverter interface ([c193241](https://github.com/gofhir/cql/commit/c19324164a9fb2c400b0c4cd6c1d97dd8223659f))
* **cql:** add ConvertsTo* predicates (Decimal, Long, Quantity, Date, DateTime, Time, Ratio) ([a978590](https://github.com/gofhir/cql/commit/a978590f294a70a6b8f640f6c67ed833f18b12fb))
* **cql:** add ConvertsToBoolean, ConvertsToString, ConvertsToInteger predicates ([56a439f](https://github.com/gofhir/cql/commit/56a439fda28f662366d694e4d30baf3f3403b8de))
* **cql:** add ExpandValueSet operator with optional ValueSetExpander interface ([cbbab8b](https://github.com/gofhir/cql/commit/cbbab8b46e49191b01037917e031d379956af82c))
* **cql:** add LibraryLoader for cross-library include resolution with recursion guard ([08b8d36](https://github.com/gofhir/cql/commit/08b8d36156a0b8a64ace9714999263bfcfd9e46f))
* **cql:** add SubList and SplitOnMatches operators ([31a599f](https://github.com/gofhir/cql/commit/31a599fae863787330de48d4b0cf8f874c0b48ea))
* **cql:** add Subsumes/SubsumedBy with optional SubsumesChecker interface ([a609423](https://github.com/gofhir/cql/commit/a6094237a87fd5951bda00bd8004355c45929353))
* **cql:** add ToLong and Children operators ([1e98532](https://github.com/gofhir/cql/commit/1e98532c3c8da2af4db6cdc9601ff58f28a004d4))

## 1.3.0 (2026-04-14)

### Features

* add 10 `ConvertsTo*` safe conversion predicates (Boolean, String, Integer, Decimal, Long, Quantity, Date, DateTime, Time, Ratio)
* add `AnyInValueSet` and `AnyInCodeSystem` terminology operators
* add `Subsumes`/`SubsumedBy` with optional `SubsumesChecker` interface
* add `ExpandValueSet` operator with optional `ValueSetExpander` interface
* add `ToLong` and `Children` operators
* add `SubList` and `SplitOnMatches` operators
* add `ConvertQuantity`/`CanConvertQuantity` with pluggable `QuantityConverter` interface
* add `LibraryLoader` interface for cross-library include resolution with recursion guard

### Refactoring

* consolidate evalIncludedFunction into evalUserFunction

## [1.2.0](https://github.com/gofhir/cql/compare/v1.1.0...v1.2.0) (2026-04-12)


### Features

* add LibraryResolver option and include resolution ([c54aa56](https://github.com/gofhir/cql/commit/c54aa567d57e348d29b2f2df93ef0d606a302d23))
* built-in FHIRHelpers stub with passthrough functions ([742c3bc](https://github.com/gofhir/cql/commit/742c3bc5c61e965fd9344bef33972f7ffd19fe5f))
* FHIRHelpers compliance — library resolver, value[x] resolution, FHIR primitive wrapping ([e491b02](https://github.com/gofhir/cql/commit/e491b020afa1d5db48b71c4ad15afe03d7145a65))
* library-qualified function dispatch for included libraries ([b20b6ac](https://github.com/gofhir/cql/commit/b20b6acd49bbcf12b599a780c904b826ee2349f9))
* support function overloads in evaluator ([3318d60](https://github.com/gofhir/cql/commit/3318d60d81195e48f44bc8645302b866be3c52f1))
* type-aware overload resolution for function dispatch ([21fdd69](https://github.com/gofhir/cql/commit/21fdd6971cdcaedb71ecdde50c10c628486f7cde))
* value[x] choice type resolution in member access ([f779c76](https://github.com/gofhir/cql/commit/f779c76b82dd7c90e865f703de5cd68f9df4b107))

## [1.1.0](https://github.com/gofhir/cql/compare/v1.0.0...v1.1.0) (2026-04-05)


### Features

* add DateTime/Date/Time and Quantity arithmetic support ([f06ce74](https://github.com/gofhir/cql/commit/f06ce74fa7366e8de177f990625b3c1db89ef015))
* add math functions (Round, Floor, Ceiling, Truncate, Ln, Log, Exp, Power, Precision, HighBoundary, LowBoundary) ([d2462af](https://github.com/gofhir/cql/commit/d2462af8e62cfea7a5f8659502e5662af6c48a74))
* add missing string, conversion, and quantity comparison functions ([3dd07ae](https://github.com/gofhir/cql/commit/3dd07ae73dd4cb6b9f74f88239cd9442e17f0b5c))
* **conformance:** add cql-tests runner with baseline results (791/1731 = 45.7%) ([957cf3f](https://github.com/gofhir/cql/commit/957cf3f99cbb7d6a1a5d72c3765d576ff5de81b6))
* **conformance:** add output parser for CQL test expected values ([1a41a09](https://github.com/gofhir/cql/commit/1a41a0967b4d9c4ad180a7aedcf9352400dc4d68))
* **conformance:** add test runner for cqframework/cql-tests ([9ec8c60](https://github.com/gofhir/cql/commit/9ec8c606deb1527784ad098dbb33c7f3323845e9))
* **conformance:** add XML model structs for cql-tests format ([cd8bc7e](https://github.com/gofhir/cql/commit/cd8bc7ee717e876b0bbb3e41a65329c08bfbc865))
* implement precision-aware temporal comparisons and fix DateTime operations ([7b735db](https://github.com/gofhir/cql/commit/7b735dbf92efe6a3be9e627e65e8d8a5f36a902e))


### Bug Fixes

* resolve final conformance gaps (multi-source queries, time precision, output parser) ([cd6d4f2](https://github.com/gofhir/cql/commit/cd6d4f26257c9e979bd6ffc48e2d3bd10be0acd9))
* resolve final conformance gaps (time expand, null intervals, string concat, validation) ([be58ab4](https://github.com/gofhir/cql/commit/be58ab4bc6d36ae83bfd6cedd16b61c585de35c5))
* resolve remaining conformance failures (Long literals, null intervals, ambiguous comparisons) ([b9f7104](https://github.com/gofhir/cql/commit/b9f710414d5b7beb05090f851ef040263861d9e9))
* resolve remaining conformance gaps (expand, list ops, string concat, edge cases) ([fb090a5](https://github.com/gofhir/cql/commit/fb090a54dc5b37922fd15fe11b7f5d180de55483))
* resolve source/operands dispatch and fix remaining conformance failures ([2809754](https://github.com/gofhir/cql/commit/2809754594108e17dc55780a1aec401690e3d4db))

## 1.0.0 (2026-03-18)


### Features

* initial commit — CQL engine for FHIR R4 ([5a5f8d7](https://github.com/gofhir/cql/commit/5a5f8d713507b558ed5f7349a5518a822cdb5917))


### Bug Fixes

* **ci:** use golangci-lint-action v7 for golangci-lint v2 config ([d9749bf](https://github.com/gofhir/cql/commit/d9749bfb8ad13e143a998bf18ae91901d28413f7))
