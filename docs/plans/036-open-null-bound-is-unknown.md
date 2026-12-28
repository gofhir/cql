# 036. Un límite null abierto es desconocido en la pertenencia y la inclusión

Backlog 1c69, y del G3j la parte de `includes`. Rama `fix/contains-open-null-high`, desde 1fd9c77. Elegido por el usuario el 27-12-2026.

## El defecto

`Interval[1, null) contains 100` da true. El motor lee el null abierto como «sin límite».

Con datos reales aparece en un `Period` de FHIR sin inicio: `FHIRHelpers.ToInterval` lo convierte en `Interval(null, fin]`, y `X during Encounter.period` da true cuando no se sabe. Un `Period` sin fin no cambia: `ToInterval` lo cierra (`[inicio, null]`), que es el máximo.

## La especificación (CQL 1.5.3, N1A, leída el 27-12-2026)

- **Author's Guide, Interval Values:** «If a boundary point is null and the boundary is exclusive, the boundary is considered unknown, and represents an uncertainty between the boundary and the minimum or maximum value for the point type of the interval. In this case, operations involving that point may return null». Su ejemplo es `Interval[3, null) contains 5`: «This expression results in null».
- **ELM, Interval:** el alto null abierto es «an uncertainty from the low boundary (inclusive) to the maximum value for the point type», y el bajo, «from the minimum value for the point type to the high boundary (inclusive)».
- **Language Semantics, Interval Operators:** los null abiertos se tratan como incertidumbres, `Uncertainty(interval.low, maximumValue)` y `Uncertainty(minimumValue, interval.high)`.
- **Contains e In:** «If the given point is equal to the starting or ending point of the interval, or greater than the starting point and less than the ending point».
- **ELM, ProperIn con un punto:** «greater than the starting point, and less than the ending point of the interval, as determined by the Start and End operators».

## Revisión previa

Medido en 930 expresiones (`scratchpad/r036`), contra Java 5.8.0 y cql-execution 3.3.2:

| | expresiones | las dos referencias coinciden contra el motor | con el prototipo |
|---|---|---|---|
| un punto | 450 | 156 | 56 |
| un intervalo en otro, y `starts`, `ends`, `except`, `=` | 480 | 178 | 37 |

El prototipo cubre `Contains` e `Includes` sin precisión; lo que queda está en `properly`, en las frases con precisión y en lo que se deja fuera.

- **`gofhir/server`** (6edfa078, usa cql v1.23.1) no llama a `Contains` ni a `Includes`: solo lee los límites en `internal/cqlpushdown/date_filter.go`, para armar un filtro de fechas. No hay nada que tomar de ahí.
- **Impacto en lo existente**, con el prototipo: el volcado eCQM queda idéntico (3345 líneas). En los corpus cambian 8 respuestas de 3243 en `overlapsunion`, todas de `except`, y 0 en las otras 35 áreas.
- **Tests que fijaban la regla vieja:** `TestOpenBoundsNullBoundsKeepTheirRule` y siete casos de `TestOpenBoundsTypeLimits` (031, donde G3j quedó fuera a propósito), y `TestCoercionOnAwkwardData/no_start`.
- **`TestECQMCases` con el contenido eCQM ya falla en main** (`FHIR347/denomexcpt2-EXM347`), igual que con el prototipo. Bisección: lo cambió el 034 (c07b29c), que no corrió el volcado eCQM y no lo registró.
  - La medida pregunta `Interval[@2018-05-05T08:30:00, null) overlaps "Measurement Period"`: la condición no tiene `clinicalStatus` ni fin, así que `Prevalence Period` deja el fin abierto.
  - Antes del 034 daba true; ahora da null, como Java y cql-execution, por la misma regla de este plan. El caso cuenta con que el fin desconocido sea «sin límite».
  - El comportamiento es correcto y falta registrarlo: va a `knownMismatches` en este incremento, con su motivo.

**Tomar:** `AndOfComparisons` y `UndecidableComparison` (031), que ya convierten una comparación indecidible en null y dejan ganar al false. **Mejorar:** `Contains` y las dos mitades de `Includes`. **Descartar:** cortar en la primera comparación indecidible, que hoy hace `Contains`.

## La regla

Un null abierto no es un valor, es un tramo: el fin de `Interval[a, null)` está entre su inicio y el máximo, y el inicio de `Interval(null, b]` está entre el mínimo y su fin. Cada comparación con él es true o false solo si lo es en todo el tramo; si no, es null. Las dos comparaciones se combinan con el And de tres valores.

| Expresión | Hoy | Queda | Por qué |
|---|---|---|---|
| `Interval[1, null) contains 100` | true | null | el fin puede estar antes |
| `Interval[1, null) contains 1` | true | true | el fin nunca es menor que el inicio |
| `Interval(1, null) contains 2` | true | true | el inicio es 2 (Java también; cql-execution da null) |
| `Interval[1, null) contains 0` | false | false | el inicio lo descarta |
| `Interval[1, null] contains 100` | true | true | null cerrado: el máximo |
| `Interval[1, null) includes Interval[2, 3]` | true | null | |
| `Interval[1, 5] includes Interval[1, null)` | false | null | el fin puede ser 5 o menos |
| `Interval[1, 5] includes Interval[6, null)` | false | false | |
| `Interval[1, null) includes Interval[1, null)` | true | null | dos fines desconocidos |
| `Interval[1, null] includes Interval[1, null)` | true | true | nada pasa del máximo |
| `Interval[5, 5] properly includes Interval[5, null)` | false | false | con fin 5 son iguales, y con otro no lo incluye |
| `Interval[5, null) properly includes Interval[5, 5]` | true | null | incluye, pero pueden ser iguales |
| `Interval(null, 5] starts during Interval[1, 9]` | false | null | el inicio es desconocido |
| `(months between @2020-01 and @2020-04-10) in Interval[1, null)` | true | null | una incertidumbre es un punto |

**Lectura elegida para `Interval(1, null) contains 2`.** El texto pone el fin entre el límite bajo «(inclusive)» y el máximo. Leído con el límite escrito, el fin podría ser 1 y el resultado sería null (cql-execution). Pero `(1, 1]` no es un intervalo válido, y un intervalo no vacío que empieza en 2 contiene el 2. Queda true, como hoy y como Java. Lo mismo del otro lado: `Interval(null, 1) contains 0` es true.

## Alcance

1. **`types.Interval.Contains`:** cada mitad por separado, con la regla, y `AndOfComparisons`. Alcanza a `in`, `contains`, `during`, `included in`, `includes` de un punto, `starts during` y `ends during`.
2. **`types.Interval.Includes`:** `includesLow` e `includesHigh` con la regla, para el exterior, el interior o los dos.
3. **`properly`:**
   - Con un punto, **la mitad del límite conocido no cambia**. Hoy excluye un límite escrito cerrado y no el primer punto de uno abierto: `Interval(1, 5] properly includes 2` da true, y Java false. Elegir entre el apéndice B («is not a unit interval containing only the point») y ELM («greater than the starting point») es el 1c52, que sigue en el backlog.
   - La mitad del null abierto pasa a ser «el punto está antes de un fin desconocido», que es null salvo que el punto quede antes del inicio. Así, `Interval(1, null) properly includes 2` da null, como las dos referencias, e `Interval[1, null) properly includes 1` sigue en false, por el And.
   - Con un intervalo, «es mayor» pasa a ser una comparación de tres valores entre inicios y fines, y deja de usar `!a.Equal(b)` (`IntervalProperlyIncludes`). `Equal` no cambia.
4. **Con precisión** (`contains day of`, `during day of`, `properly includes day of`): ya dan null donde no se sabe, pero también donde sí se sabe. `Interval[@2020-01-10T10:00Z, null) contains day of @2020-01-10T10:00Z` da null y pasa a true, como en las dos referencias. La regla es la misma, comparando a la precisión.
5. **`except`:** pregunta por `Includes`, así que `Interval(null, 8] except Interval[8, 8]` pasa de `(null, 7]` a null (ver D2).
6. **Una incertidumbre como punto** (`uncertainWithin`, plan 016): hoy omite el límite null. Aplica la misma regla.
7. **`starts during` y `ends during`** con el extremo desconocido (null abierto) dan null; hoy el punto nil llega a `Contains`, que da false. El null cerrado sigue como está (G3i).
8. **Efectos por usar el mismo código, todos queridos:**
   - `within` con un intervalo: `Interval[@2020-01-02, null) within 1 day of @2020-01-02` pasa de false a null. El traductor de referencia no acepta esa frase.
   - `between` con precisiones mezcladas: `@2020-01 between @2020-01-10 and @2019` pasa de null a false, porque el límite alto ya lo descarta. Las dos referencias dan false.
9. **Importar ELM (del 1c75):** `In` y `Contains` conservan su `precision`. Sin esto, `contains day of` por ELM acierta hoy por casualidad y pasaría a null (ronda 3).
10. **`starts` y `ends properly during` (1c76):** «properly» llega a la comparación del punto, con y sin precisión. `Interval[5, 6] starts properly during Interval[5, 9]` pasa de true a false, como Java. Sin esto, la regla del punto 4 daría un true falso. La mitad conocida de `properly` es la misma del punto 3.
11. **El error interno** «límite desconocido» se reconoce en `UndecidableComparison`, y no en `AmbiguousTemporalComparison`: reintentar a otra precisión no lo resuelve.

## Decisiones (aprobadas por el usuario el 28-12-2026)

**D1. Incluir también un intervalo dentro de otro (recomendado).** La alternativa es solo el punto, que es lo que dice el 1c69. Si se deja afuera, `start of X during Y` daría null y `X during Y` daría true con los mismos datos.

**D2. `except` da null cuando no se sabe si queda algo (recomendado).** En `Interval(null, 8] except Interval[8, 8]`, si el inicio es 8 no queda nada. Java da null en las ocho filas del corpus, y cql-execution en siete. La alternativa es conservar `(null, 7]`, que hoy está registrado como defecto de las referencias.

## Fuera

- **Los dos límites null** (`5 in Interval(null, null)`, caso `TestIntegerInUnknownIntervalNull`): el motor evalúa el intervalo entero como null antes de llegar a la pertenencia, porque el valor no guarda el tipo del punto, y `in` sobre un intervalo null da false. Es el 1c63. Sigue en `knownFailures`.
- **El null cerrado del interior** contra un límite conocido (G3i, 1c65): `Interval[-2147483648, 9] includes Interval[null, 9]`.
- **`starts`, `ends` y `=`** con null abierto: `Interval[1, null) = Interval[1, null)` da true y las referencias dan null. Va al backlog (1c73), porque `=` de intervalos lo usan las listas, `distinct` y las tuplas.
- **`between` con un límite null:** `0 between 1 and null` da null y las referencias dan false. No es un intervalo; va al backlog (1c74).

- **El tipo en el extremo** (1c65): `Interval[2147483647, 2147483647] includes Interval[2147483647, null)` es true para Integer y null para Long, y en ejecución los dos son el mismo valor. Queda null, que no afirma nada falso; cql-execution da true.
- **`ProperContains` y `ProperIn` en el importador de ELM**, que se importan como null (`elm/importer.go`): es el resto del 1c75, un defecto previo.
- **El punto en el extremo del tipo:** `Interval[@2020-01-01, null) properly includes @9999-12-31` podría ser false, y queda null, como las referencias (1c65).

## API pública

`types.Interval.Contains` e `Includes` pasan a devolver un error indecidible donde devolvían un bool. La firma no cambia, y quien llama ya tiene que tratar ese error por las precisiones y las unidades (`cqltypes.UndecidableComparison`). `funcs.IntervalContains` e `IntervalIncludes` dan null. Va en el CHANGELOG.

`types.Interval.ProperlyIncludes` es un método nuevo que el plan aprobado no mencionaba. Lo pide el punto 3: el tamaño de tres valores necesita los extremos de `types`, que no son públicos.

## Tests

1. **Tabla a mano** (`engine_open_null_test.go`), con la cita de la especificación, a -03:00 y +05:30: los siete tipos de punto y String (sin sucesor), los dos lados en espejo, abierto y cerrado, cada frase, con y sin precisión, unidades convertibles e incompatibles, y los límites del tipo donde el sucesor no existe. Con precisión, un punto anterior por hora pero del mismo día, y uno que cambia de día por el offset.
2. **Oráculo por enumeración, independiente del motor.** Sobre Integer, en un dominio de 0 a 9 con límites escritos de 3 a 6:
   - cada null abierto se reemplaza por un **extremo efectivo incluido**, de todos los del dominio (con el paréntesis conservado, el máximo nunca entraría), y se descartan los intervalos vacíos o invertidos, que el Author's Guide (Interval Values) invalida;
   - con dos null abiertos, uno por intervalo, se enumera el producto. `Interval[3, null] properly includes Interval[3, null)` tiene que dar null, y su espejo también;
   - cada intervalo completo es un conjunto de puntos, y la pregunta se responde con operaciones de conjuntos, sin Start, End ni comparar límites;
   - todas true da true, todas false da false, y la mezcla da null.
   - `properly includes` de un punto no entra: como conjuntos, `(3, null)` y `[4, null)` son iguales, y la lectura actual los distingue. Va en la tabla a mano.
   - Truncar el dominio es válido porque los límites escritos dejan al menos tres valores a cada lado. Los extremos reales del tipo no los cubre: van en la tabla a mano. La lectura elegida para `(1, null)` es un supuesto del oráculo, no algo que demuestre.
3. **Área nueva del corpus, `opennull`** (`scripts/opennull-area.py`), con las expresiones de las sondas, las respuestas de las dos referencias y cada divergencia con su regla.
4. **`except`, por casos separados:** disjuntos (`Interval(5, null) except Interval[5, 5]` conserva el izquierdo), cubierto del todo, posible vacío (null) y partido en dos (null).
5. **Rutas transitivas:** una incertidumbre como punto; `starts during` y `ends during`; `between` y `within`, con los cambios del punto 8 y, aparte, con límites conocidos en comparaciones que se pueden decidir, que no cambian; y controles de lista, `distinct`, `sort`, `union`, `intersect` y `collapse`, que tampoco.
6. **FHIR:** un `Period` sin inicio, sin fin y vacío; un `Range` parcial, que `ToInterval` cierra por los dos lados y no cambia; y un valor choice con rama Quantity y Range.
7. **Metamórficos:** `contains` contra `in`; `includes` contra `included in`; un punto `p` contra `Interval[p, p]`, solo sin `properly` y sin precisión (con precisión, el repo fija dos convenciones distintas, `engine_hour_spread_test.go`).
8. **ELM:** ida y vuelta de `In`, `Contains`, `Includes` e `IncludedIn`; `In` y `Contains`, también con precisión.
9. **Rendimiento:** un benchmark de `Contains` e `Includes` con límites conocidos, antes y después. No deben asignar más memoria.
10. **Mutaciones** (`scripts/mutations/036-open-null.sh`): null abierto como sin límite (cada lado), null abierto como siempre desconocido (perder el true en el inicio), perder el false del And, confundir abierto con cerrado, `properly` sin la comparación de tamaño, la regla con precisión, la de la incertidumbre, la de `starts during`, «properly» ignorado en `starts` y `ends during`, la precisión perdida al importar ELM, y no reconocer el error.

## Criterio de salida

- Las sondas dan lo que fija la tabla, y cada divergencia que queda está clasificada con su regla.
- `TestECQMCases`, con el contenido eCQM, pasa con `FHIR347/denomexcpt2-EXM347` registrado en `knownMismatches` y su motivo.
- El oráculo por enumeración coincide en todos sus casos.
- En los corpus existentes solo cambian estas ocho filas de `overlapsunion`: D114, D141, D304, D455, D2097, D2259, D2816 y D2853. Cualquier otra detiene el incremento y se consulta.
- El volcado eCQM (`TestECQMDump`, con `cqframework/ecqm-content-r4` en 022b8b1) tiene 3345 líneas en 1fd9c77 y en la rama, y la diferencia es vacía. Se corre aparte de `make check`, que no lo necesita.
- Todas las mutaciones atrapadas, y `make check` en verde.

Sin dependencias nuevas y sin excepciones a la regla 5: la especificación decide cada caso.

## Ronda adversarial 1 (Codex, 28-12-2026): no convergió

Nueve hallazgos, verificados con 35 sondas más (`scratchpad/r036/p3`) y con el texto.

| # | sev. | hallazgo | resolución |
|---|---|---|---|
| 1 | alta | `properly includes` de un punto tiene dos lecturas en la 1.5.3 | Aceptado en parte: ya es el 1c52. Se conserva la lectura actual, se documenta, y el metamórfico punto/intervalo excluye `properly` |
| 2 | alta | `(1, null) contains 2` depende de cuándo se normaliza | Aceptado: la lectura elegida queda escrita, con su espejo |
| 3 | alta | El extremo de Integer y el de Long no se distinguen | Rechazado como alcance: es el 1c65. Queda null, que no afirma nada falso. Se agregan los casos de unidades, String y límites |
| 4 | alta | `uncertainWithin` omite el límite null, y `properly` usa `!a.Equal(b)` | Aceptado. La sonda da true, y las dos referencias null |
| 5 | alta | El importador de ELM pierde la precisión de `In` y `Contains` | Confirmado en el código, defecto previo: backlog 1c75. Los casos con precisión de este plan entran por CQL |
| 6 | media | `starts during` con un inicio desconocido llega como nil a `Contains` | Aceptado: la sonda da false, y las dos referencias null. Se agregan los controles |
| 7 | media | `except` necesita controles donde sí queda un intervalo | Aceptado |
| 8 | media | El oráculo presupone parte de la regla | Aceptado: conjuntos de puntos, producto para dos incógnitas, truncado justificado y supuesto declarado |
| 9 | media | Faltan controles de FHIR, y el cierre admite cualquier cambio | Aceptado: filas fijas en el criterio de salida, `Range` parcial y benchmark |

## Ronda adversarial 2 (Codex, 28-12-2026): no convergió

Seis hallazgos, verificados con 23 sondas (`scratchpad/r036/p4`). Codex comprobó por fuerza bruta que la composición de tres valores coincide con la enumeración en 1056 pares, con una y con dos incógnitas, en `includes` y `properly includes`.

| # | sev. | hallazgo | resolución |
|---|---|---|---|
| 1 | alta | El oráculo no enumeraba el máximo | Aceptado: extremos efectivos incluidos, con el contraejemplo y su espejo |
| 2 | alta | `properly` de un punto no compara siempre Start y End | Aceptado en parte: la mitad conocida no cambia (1c52), la desconocida da null. Texto corregido |
| 3 | media | `within` y `between` sí cambian | Aceptado: los cambios quedan escritos en el punto 8 |
| 4 | media | El metamórfico del punto falla con precisión | Aceptado |
| 5 | media | Falta `starts properly during` | Confirmado, defecto previo con límites conocidos: backlog 1c76 |
| 6 | media | El cierre eCQM puede pasar por omisión | Aceptado: revisión y líneas fijas |

## Ronda adversarial 3 (Codex, 28-12-2026): no convergió

Seis hallazgos (2 altos y 4 medios). Es la última ronda. El usuario aprobó las seis resoluciones el 28-12-2026, sin cuarta ronda, y ya están en el alcance y en los tests.

| # | sev. | hallazgo | resolución |
|---|---|---|---|
| 1 | alta | Por ELM, `contains day of` pierde la precisión: hoy acierta por casualidad y pasaría a null | Entra la parte del 1c75 que conserva la precisión de `In` y `Contains` al importar |
| 2 | alta | `starts properly during day of` ignora «properly», y pasaría de null a un true falso | Entra el 1c76: pasar «properly» a la comparación del punto, en `starts` y `ends` |
| 3 | media | El oráculo de conjuntos no puede distinguir `(3, null)` de `[4, null)` en `properly includes` de un punto | Esa sobrecarga sale del oráculo y va en la tabla a mano |
| 4 | media | `Interval[2147483647, null) includes` el mismo intervalo pasa de true a null | Se rechaza: hace falta el tipo estático (1c65). Null no afirma nada falso |
| 5 | media | `Interval[d, null) properly includes @9999-12-31` podría ser false | Se rechaza por lo mismo: en el extremo del tipo queda null, y se documenta |
| 6 | media | El test 5 pide que no cambien límites conocidos, y uno cambia bien | Aceptado: el control se limita a comparaciones que se pueden decidir |

## Implementación y validación (28-12-2026)

- Tests primero, y después el código (Sonnet). Antes del cambio fallaban los casos por corregir y pasaban los controles.
- Oráculo por enumeración: 6954 casos sobre 57 intervalos, todos coinciden.
- Área `opennull`: 979 filas, con su oráculo en `scripts/opennull-area.py --check` y cada divergencia clasificada (`--verdicts`; las deliberadas, en [036-open-null-rows.md](036-open-null-rows.md)).
- En los corpus se movieron las ocho filas previstas de `overlapsunion`, y ninguna otra.
- Volcado eCQM idéntico a 1fd9c77 (3345 líneas). `TestECQMCases` pasa, con `FHIR347/denomexcpt2-EXM347` registrado.
- Mutaciones: 036, 32 de 32 antes del code review y 45 de 45 después. Los scripts anteriores que tocan este código (005, 006, 013, 016, 024, 025, 031, 032 y 034), completos.
- Rendimiento con límites conocidos: la misma memoria en `Contains` y en `Includes`.

Defectos previos que salieron al clasificar, sin tocar: 1c77 y 1c78 en el backlog.

## Code review, ronda 1 (Codex, 28-12-2026): no convergió

Ocho hallazgos y tres observaciones de mutaciones, verificados con 23 sondas contra main, Java 5.8.0 y cql-execution 3.3.2 (`scratchpad/r036/cr1`).

| # | sev. | hallazgo | resolución |
|---|---|---|---|
| 1 | alta | `Interval[A, null) contains day of A` da true, y un fin escrito en otro offset puede caer en un día anterior | Rechazado: es la fila aprobada del punto 4, y las dos referencias dan true. **Supuesto declarado:** el fin desconocido no tiene un offset escrito, y se lee en el del límite conocido. El contraejemplo sale de que la 1.5.3 no normaliza los offsets a la precisión de día, también con límites conocidos |
| 2 | alta | `Interval(null, 5] starts during Interval[6, 9]` da null y podría ser false | Rechazado: es el punto 7. `Start` de un null abierto es null (ELM, Start: «if the low value of the interval is null, the result is null»), y las dos referencias dan null |
| 3 | alta | `starts properly during` se pierde al escribir ELM | Previo: el traductor pierde `starts` y `ends` también sin «properly». Backlog 1c79 |
| 4 | alta | `Interval[null, d] includes day of Interval(null, d]` da null | **Aceptado:** el tramo a la precisión no llevaba el extremo del tipo. Sin precisión ya daba true |
| 5 | media | `includes start X` ignora `start` | Previo, también con límites conocidos: backlog 1c80 |
| 6 | media | `Interval[1, 3] except Interval(null, 1]` da null, y siempre queda `[2, 3]` | Previo, y Java da null: backlog 1c81 |
| 7 | media | `Interval('b', null) includes 'b'` da true | Previo, también con límites conocidos: backlog 1c82 |
| 8 | media | Una incertidumbre en un intervalo de Quantity da null | Previo, también con límites conocidos: backlog 1c83 |
| m | — | `--check` acepta cualquier respuesta en una fila con defecto conocido; el error leído como temporal sobrevive; el comentario sobre `Contains` en las mutaciones es falso | **Aceptado:** cada defecto conocido fija su respuesta, y se agregan el test y la mutación |

## Code review, ronda 2 (Codex, 28-12-2026): no convergió

Codex comprobó 1488 respuestas con y sin precisión. Dos hallazgos, verificados con sondas (`scratchpad/r036/cr2`).

| # | sev. | hallazgo | resolución |
|---|---|---|---|
| 1 | alta | El extremo del tipo se fabricó como una fecha en UTC, y a la hora se compara con fechas concretas: true o false falsos en 0001-01-01 y 9999-12-31, con un offset de media hora | **Aceptado:** el extremo pasa a ser simbólico |
| 2 | alta | Vuelve el hallazgo 1 de la ronda 1, con evidencia nueva: con A = `@2020-01-10T01:00Z` y la evaluación a -03:00, `Interval[A, null) contains day of A` da true, y con el fin `@2020-01-09T22:30:00.000`, posterior a A, el motor da false | Confirmado. Contradice la regla «true solo si lo es en todo el tramo», pero la fila está aprobada y las dos referencias dan true: **D3: queda true**, con la evidencia de abajo |
| m | — | Tres mutaciones sobreviven | Aceptado: filas nuevas y anclas |

### Evidencia para D3 (28-12-2026)

- **Appendix B, Contains:** «returns true if the given point is equal to the starting or ending point of the interval, or greater than …», con las comparaciones a la precisión pedida. El punto es igual al inicio en su día, y eso basta: el fin no interviene.
- **Language Semantics, Uncertainty:** `A <= B` se define por los extremos, «when A.high <= B.low then true». El fin desconocido es `Uncertainty(interval.low, maximumValue)`, así que el punto se compara con el propio inicio, y da true. La especificación no define la incertidumbre probando los offsets en que pudo escribirse el valor.
- **Same Or Before:** los offsets se normalizan «only when the comparison precision is hours, minutes, seconds, or milliseconds». El 2.0.0 dice lo mismo. De ahí sale el contraejemplo.
- **Java** (código de main): `InEvaluator` devuelve true si el punto es el mismo que el inicio o el fin, antes de mirar lo demás. **cql-execution** da true (ejecutado). **google/cql** (leído, no ejecutado): da null con todo límite null abierto que el otro límite no descarte.
- Por el mismo texto, el false del motor con el fin concreto (`Interval[@2020-01-10T01:00Z, @2020-01-09T22:30-03:00] contains day of` su inicio) es dudoso; las dos referencias dan true en el caso equivalente de `cr1`. Es de main: backlog 1c84.

## Code review, ronda 3 (Codex, 28-12-2026): no convergió

Es la última. Codex comparó 117.912 respuestas por revisión: el falso true y el falso false de la ronda 2 quedaron corregidos a -03:00, +05:30 y +05:45, y las cuatro mutaciones que probó fueron detectadas. Un hallazgo medio (sondas en `scratchpad/r036/cr3`):

| # | sev. | hallazgo | resolución |
|---|---|---|---|
| 1 | media | En el último segundo (o año) del tipo, `Interval[@T23:59:59.997, null) includes second of` sí mismo da null, y todos los fines posibles dan true | Queda anotado como límite conocido, por decisión del usuario del 28-12-2026. Por el texto de Uncertainty («when A.high <= B.low then true») corresponde true. main, Java y cql-execution dan null, y null no afirma nada falso. Va con el 1c65 |

## Cierre (28-12-2026)

- `make check` completo pasó: lint, tests con `-race`, seis zonas horarias y 35 scripts con 1003 mutaciones detectadas y ninguna sobreviviente. 2105 s de reloj y 2,24 GB en el proceso más grande, con la máquina compartida.
- Con el código final, `TestECQMCases` pasa y el volcado eCQM es idéntico a 1fd9c77 (3345 líneas).
- Queda pendiente: el extremo del tipo (1c65), el resto del 1c75 y los defectos previos 1c77 a 1c84.
