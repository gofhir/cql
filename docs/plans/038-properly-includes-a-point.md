# 038. `properly includes` un punto

Backlog 1c52. Rama `fix/properly-includes-point`, desde ebb748a.

## Problema

`Interval[1, 5] properly includes 1` da false. El motor pide que el punto sea distinto de los dos extremos, y el texto solo excluye el intervalo unitario de ese punto. Además `Interval(0, 2) properly includes 1` da true, y es falso con cualquier lectura: ese intervalo solo contiene el 1.

## Estándar (CQL 1.5.3, https://cql.hl7.org/N1A/, leído el 28-12-2026)

- Appendix B, Properly Includes: «this operator returns true if the interval contains (i.e. includes) the point, and the interval is not a unit interval containing only the point». Properly Included In lo repite para el punto.
- «This operator uses the semantics described in the Start and End operators to determine interval boundaries.»
- «If precision is specified and the point type is a Date, DateTime, or Time type, comparisons used in the operation are performed at the specified precision.»
- ELM, ProperContains y ProperIn, dice otra cosa: «greater than the starting point of the interval, and less than the ending point».
- cql-tests zanjó la diferencia por Appendix B (issue 152, PR 159): `TimeProperContainsStart` y `TimeProperInStart` dan true. El issue 214, abierto, pide lo mismo para los dos casos de `second of`.

## Referencias, ejecutadas (155 sondas; Java 5.8.0 y cql-execution 3.3.2)

- **Java** sigue a ELM. Está reportado como defecto (clinical_quality_language 1854, abierto).
- **cql-execution** da null siempre: no implementa ProperContains ni ProperIn.
- **La misma pregunta con el intervalo `[p, p]`** (`Interval[1, 5] properly includes Interval[1, 1]`) la responden las dos, y coinciden con la lectura de Appendix B con límites cerrados, con precisión y sin ella. Es el oráculo ejecutado para esos casos. **No sirve** con un límite abierto y precisión, con un punto Decimal en un intervalo de Integer, ni con un punto parcial (ronda 1, hallazgos 1 a 3).

## Diseño

`properly includes` un punto = lo contiene **y** el inicio del intervalo es distinto de su fin, con `and` de tres valores y a la precisión de la frase.

1. **Contiene** es la respuesta de `contains` para el mismo punto y la misma precisión: `membershipAtPrecision`, `Interval.Contains` o `uncertainWithin` sin `properly`. Así las dos frases no se pueden contradecir.
2. **No es unitario** se pregunta aparte (`holdsMoreThanOnePoint`): Start < End del intervalo, a la precisión de la frase. Antes se llevan los límites al tipo común con el punto, porque el paso de un límite abierto depende del tipo: `Interval(0, 2)` contiene 0.5 y no es unitario entre Decimales. Un null cerrado temporal es el extremo del tipo. Un null abierto deja la respuesta desconocida, salvo que ni siquiera el extremo del tipo dé más de un punto: `Interval[@T23:15, null) properly includes hour of @T23:15` es false. Con un límite incierto se responde para cada valor extremo de la incertidumbre, y es null si no coinciden, y un Decimal junto a una Quantity se compara como Quantity de unidad 1.
3. Las dos partes se unen con `and` de tres valores. Un intervalo unitario da false aunque no se sepa si contiene el punto; con el punto null la respuesta es null.
4. Las incertidumbres usan la misma definición en `uncertainContained`. `properly between` no cambia: es `>` y `<`.
5. **ELM propio de `properly between`**: `translateBetween` lo escribe como `And(Greater, Less)`, igual que Java. Hoy escribe `ProperIncludedIn`, y con este cambio la ida y vuelta de `1 properly between 1 and 5` pasaría de false a true.
6. `properlyContainsPointAtPrecision` se elimina. `funcs` necesita exportar la promoción de los límites con un punto: una función nueva, sin cambiar las que hay.
7. El ELM importado recibe la misma respuesta cuando el punto es `start of` o `end of`. Con otro punto, `ProperContains` y `ProperIn` siguen dando null, como hoy (1c75).

| Expresión | main | 038 |
|---|---|---|
| `Interval[1, 5] properly includes 1` (y 5) | false | true |
| `Interval(0, 2) properly includes 1` | true | false |
| `Interval(0, 2) properly includes 0.5` | true | true |
| `Interval[1, 1] properly includes 1` | false | false |
| `Interval[@2020-01-03, @2020-01-03] properly includes @2020-01` | null | false |
| `Interval(@T12:00:00.000, @T12:00:02.000] properly includes second of @T12:00:00.000` | false | false, como `contains` |
| `Interval[1, null) properly includes 1` | false | null |
| `Interval[5, 9] starts properly during Interval[5, 9]` | false | true |
| `Interval[@2020-01-01T10, @2020-01-02T20] properly includes day of @2020-01-01T09` | false | true |
| `Interval[@2020-01-01T10, @2020-01-01T20] properly includes day of @2020-01-01T12` | false | false (un solo día) |
| `(years between @2012 and @2014) properly included in Interval[1, 5]` | null | true |

## Decisiones para el usuario

- **D1. `properly includes second of`.** Recomendado: la misma regla. `TimeProperContainsPrecisionFalse` y `TimeProperInPrecisionFalse`, que hoy pasan, fallarían hasta que se resuelva el issue 214. A favor: el texto 1.5.3, `includes second of` (true en los dos motores y en el nuestro), y las dos referencias con `[p, p]`. Con el punto, Java da false por su defecto 1854 y cql-execution no responde. En contra: contradice dos tests oficiales vigentes, y la corrección aún no está confirmada por el editor.
- **D2. Suite oficial.** Recomendado: no actualizarla aquí. La copia f724ee4 todavía espera false en `TimeProperContainsFalse` y `TimeProperInFalse`; los cuatro casos se registran en `upstreamContradictions` (`conformance_test.go`), que cita el texto y comprueba que sigan fallando, con los issues 152 y 214. Pasar a 57b8666 cambia los 16 archivos y suma unas 40 diferencias de otros temas (Round, div, ToChars, Unicode, Ratio): es un incremento aparte (1c95).

## Límite

El motor no lee un null numérico como el extremo de su tipo (1c65), y en ese extremo la respuesta empeora respecto de main:

- `Interval[2147483647, null] properly includes 2147483647` pasa de false a true, y es false.
- `Interval[2147483647, null) properly includes 2147483647` pasa de false a null, y es false.

## Fuera de alcance

- `Interval[null as Date, null as Date]`: pierde el tipo al construirse, y `contains` también da false. Ya es así en main; va con 1c65.
- `Interval[0, 2] between 1 and 5`: Appendix B lo define como `during`, y nuestro CQL lo rechaza: 1c97.
- Por ELM propio, `properly includes` un punto que no es `start of` ni `end of` se escribe `ProperIncludes`, y las frases `within` pierden la cantidad: 1c75 y 1c85.
- `Interval[@9999-12-31, null] properly includes Interval[@9999-12-31, @9999-12-31]` da true en main y Java da false: 1c96.
- Las listas, que ya siguen el texto.
- `Interval[@T12:00:00.001, …] properly includes @T12:00:00` (cql-tests 160; segundos y milisegundos, plan 032).

## Tests

1. Tabla a mano por tipo de punto (Integer, Long, Decimal, Quantity, Date, DateTime, Time): inicio, fin, interior y exterior; los dos cierres; intervalo unitario escrito de cuatro formas; null abierto y cerrado; las cuatro escrituras (`properly includes`, `properly included in`, `properly during`, `starts`/`ends`).
2. Con precisión: el mismo día, meses, `second of`, offsets distintos.
3. Propiedad: la respuesta nunca es true si `contains` no lo es, y, con un punto que no es null, es false en todo intervalo unitario.
4. Área nueva `properpoints` en `testdata/snapshots`: la frase con el punto, con `[p, p]` y con `contains`, respondida por Java y cql-execution. Oráculo por enumeración en Python, independiente del motor: enumera los puntos del intervalo en el tipo común. Incluye límites inciertos abiertos por cada lado, puntos Decimal en intervalos Integer, límites abiertos con precisión y puntos parciales.
5. Incertidumbres; ELM propio y de Java, con la respuesta y con el nombre del nodo; `properly between` de ida y vuelta (`TestTranslate_BetweenExpression_Properly` cambia).
6. Tests que fijan la lectura anterior y cambian: `TestPhrasesAtAPrecisionWhereTheReferencesDisagree`, `TestEveryPhraseWithAPrecisionReadsTheHourInTheEvaluationOffset`, `TestIntervalOperatorsAgreeWithTheComparisonsTheyRestOn`, `TestAPointAgainstAnIntervalAgreesWithTheComparisonsItRestsOn`, `TestMillisByHand`, `TestOpenNullByHand`, `TestTheOperatorsOfAnUncertaintyByHand`, `TestTimingWordsAreTheirEquivalence` y `TestTimingWordsFromTheReferenceELM`. Cada fila se revisa contra el texto; no se regenera en bloque.
7. Mutaciones: volver a la desigualdad estricta en cada extremo, quitar la parte unitaria, medirla sin la precisión o sin promover, preguntar por `[p, p]` en vez del punto, no sustituir el extremo, dar por desconocido todo null abierto, responder con un solo valor de un límite incierto, volver a `ProperIncludedIn` en `properly between`, tomar un null abierto como conocido, y la incertidumbre por el camino estricto.

## Criterio de salida

- Todas las filas de la tabla, y el oráculo sin diferencias fuera de 1c65.
- En los corpus existentes solo se mueven filas de `properly` con un punto: medido en el prototipo, 113 (76 `timingwords`, 33 `opennull`, 4 `millis`). Las 98 divergencias `1c52` de `timingwords` y las 4 de `opennull` se reclasifican.
- eCQM idéntico a main (medido en el prototipo; ese contenido no usa `properly`).
- `make check` y `scripts/references.sh check` en verde.

Sin dependencias nuevas.

## Ronda adversarial 1 (Codex, 28-12-2026): no converge

Todos se verificaron ejecutando. El diseño corregido se midió en un prototipo: mueve las mismas 113 filas y el eCQM es idéntico.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 alto | Con un límite abierto y precisión, `[p, p]` admite un punto que `contains` excluye | Aceptado: diseño 1 |
| 2 alto | Un intervalo unitario con un punto parcial da null y es false | Aceptado: diseño 2 y 3 |
| 3 alto | `Interval(0, 2) properly includes 0.5` pasaba de true a false | Aceptado: promoción en el diseño 2 |
| 4 alto | `properly between` cambia de respuesta por ELM propio | Aceptado: diseño 5. La parte de `within` es previa: 1c85 |
| 5 medio | `Interval[null as Date, null as Date]` da false | Previo, también en `contains`: con 1c65 |
| 6 medio | El plan decía que todo ELM importado respondía igual | Aceptado: diseño 7 y tests del nombre del nodo. Lo demás es 1c75 |
| 7 medio | Evidencia de D1 y D2 incompleta | Aceptado: `upstreamContradictions` y sondas nuevas |

## Ronda adversarial 2 (Codex, 28-12-2026): no converge

Verificados ejecutando. El diseño corregido mueve las mismas 113 filas y el eCQM es idéntico.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 alto | `Interval(U, 3] properly includes 3`, con U = 1 o 2, daba true y es null | Aceptado: diseño 2 |
| 2 alto | Por ELM, un límite Decimal junto a uno Quantity daba null y es true | Aceptado: diseño 2 |
| 3 alto | `Interval[0, 2] properly between 1 and 5` por ELM pasa de false a null | Rechazado: nuestro CQL la rechaza y Java también da error. `between` sin `properly` sí es válida: 1c97 |
| 4 medio | `Interval[@T23:15, null) properly includes hour of @T23:15` daba null y es false | Aceptado: diseño 2. Las referencias dan null |
| 5 medio | `Interval(@T10, @T12) properly includes hour of @T11` debería ser false, porque `contains hour of` solo admite las 11 | Rechazado para límites con milisegundos (`@T10:00:00.000`, `@T12:00:00.000`): el texto fija los límites con Start y End, que van de las 10 a las 11, y con `[p, p]` Java y cql-execution dan true. Con `@T10` y `@T12` el paso es de una hora, el intervalo solo tiene las 11 y la respuesta es false, como en main |
| 6 bajo | La propiedad no exceptuaba el punto null | Aceptado |

## Ronda adversarial 3 (Codex, 28-12-2026), la última: no converge

**Decisión del usuario (28-12-2026):** plan aprobado con D1 y D2 como se recomiendan, el límite de 1c65 y sin cuarta ronda.

Reproducidos en main y en el prototipo. Con las dos correcciones, las 162 sondas anteriores no cambian, los corpus mueven las mismas 113 filas y el eCQM es idéntico.

| # | Hallazgo | Resolución propuesta |
|---|---|---|
| 1 alto | `Interval(U, 2.5] properly includes 2.25`, con U = 1 o 2, pasaba de true a null | Corregido y medido: diseño 2, un valor a la vez |
| 2 alto | `Interval[2147483647, null) properly includes 2147483647` pasa de false a null | Límite: es 1c65, el incremento siguiente |
| 3 medio | Con un punto Date y un límite `maximum DateTime`, por ELM, daba null y es false | Corregido y medido: el extremo se toma del tipo del otro límite |
| 4 medio | `Interval[U, 5 '1'] properly includes 3.0` da null y es true | Previo: main da null, también en `contains`. Backlog 1c98 |
| 5 medio | Por ELM, `1 properly between 2 and null` da false y es null | Previo: main da false. El nodo propuesto es el mismo que escribe Java. Backlog 1c98 |
| 6 bajo | El rechazo 5 de la ronda 2 no decía la precisión | Aceptado: aclarado |

## Implementación (28-12-2026)

- Código: `evalIntervalProperlyContainsPoint`, `holdsMoreThanOnePoint` y `startsBeforeItsEnd` en `eval/evaluator.go`; `uncertainContained`; `funcs.PromotedWithPoint`; `translateBetween` en `elm/translator.go`.
- Tests: `engine_properly_point_test.go`, área `properpoints` con su oráculo en `scripts/properpoints-area.py`, y `scripts/mutations/038-properly-includes-a-point.sh`.
- En los corpus existentes se mueven solo las 113 filas previstas. eCQM idéntico a main.
- Tres filas de `timingwords` (D2683, D2690, D2697) siguen en false, como en main, y por el texto son null: es `contains` a una precisión con un límite abierto sin sucesor. Backlog 1c99.

## Code review, ronda 1 (Codex, 28-12-2026): no converge

| # | Hallazgo | Resolución |
|---|---|---|
| 1 alto | `Interval[@2020-01-01T10+05:30, @2020-01-01T05Z) properly includes @2020-01-01T10+05:30` pasaba de null a false | Confirmado y corregido: inicio y fin se comparan con `CompareTemporal`, la comparación de `<`. La propiedad `TestProperlyIncludesAPointIsItsDefinition` cubre la clase, a -03:00 y +05:30 |
| 2 medio | Por ELM, `1 properly between 2 and (point from Interval[1, 4])` da false y no error | Rechazado: el nodo `And(Greater, Less)` es el aprobado y el que escribe Java, y `and` no evalúa el segundo operando si el primero es false; `1 > 2 and 1 < (point from Interval[1, 4])` ya da false en main. No se ejecutó en Java |
| 3 medio | El oráculo daba false en `Interval(@9999-12-31, null] properly includes day of @9999-12-31`, que es null | Aceptado: un límite abierto sin sucesor deja el inicio desconocido. El motor no cambia (1c99) |
| 4 medio | El oráculo leía mal los límites al minuto y los números negativos | Aceptado, con filas nuevas de las dos clases |
| 5 bajo | Evidencia y comentarios falsos, `FORMS` sin uso | Aceptado |
| Mutación | Leer la hora en UTC sobrevivía | Test a +05:30 y mutación nueva |

## Code review, ronda 2 (Codex, 29-12-2026): no converge

Ningún defecto en el motor; los de la ronda 1 quedaron resueltos. Los hallazgos son del oráculo y de la evidencia.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 medio | El oráculo avanzaba un milisegundo, y no un segundo, desde un límite escrito al segundo | Aceptado, con filas nuevas |
| 2 medio | El oráculo daba respuestas equivocadas con límites parciales o con un punto más preciso que ellos | Aceptado: ahora rechaza lo que no modela, y esos casos los cubren `TestProperlyIncludesAPointIsItsDefinition` y filas a mano |
| 3 medio | El oráculo tomaba como fin el día cero con `Interval[null, @0001-01-01)` | Aceptado. Las filas nuevas mostraron el 1c99 en ese extremo: `contains` da false y es null, igual que en main |
| 4 bajo | D564, D570 y D579 decían «null cerrado» y es abierto | Aceptado: texto propio, y el 1c96 lo recoge |

## Code review, ronda 3 (Codex, 29-12-2026), la última: no converge

Ningún defecto en el motor. Los cinco casos medios se reprodujeron: el oráculo acepta entradas que no modela y responde mal. Ninguna de las 588 filas que tenía el área está en esas clases con una respuesta equivocada. El usuario aprobó el 29-12 corregir lo pendiente y cerrar sin una cuarta ronda, así que estas correcciones no las revisó Codex.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 medio | El oráculo acepta y responde mal: una precisión más fina que los valores (`Interval[@T10, @T11] properly includes minute of @T10`), un punto parcial `day of` un mes, un DateTime sin offset junto a otros con offset, un punto Decimal en un intervalo Long y un intervalo invertido | Corregido: el oráculo las rechaza, `--check` falla si acepta alguna (lista `REFUSED`) y tres mutaciones lo prueban. Un punto parcial se acepta solo donde ningún límite toca su primer o último valor, que es donde las dos lecturas coinciden (D525, D526). Long con Decimal se modela, con 8 filas nuevas (D589 a D596) respondidas por las dos referencias |
| 2 bajo | D508: la evidencia dice que los dos valores de la incertidumbre discrepan, y con el valor 2 el intervalo es inválido | Corregido en D507, D508 y D509 |
| 3 bajo | `Interval(null, null) properly includes 1` da false y es null | Previo (main da false); ya fijado en el test como límite |
| 4 bajo | El comentario de `PromotedWithPoint` promete un tipo común que no hay entre Decimal y Quantity | Corregido |

Cierre, 29-12-2026: `make check` en verde. Una primera corrida falló porque una mutación de `036-open-null.sh` buscaba el texto que cambió la corrección de la ronda 1; se actualizó y el script detecta todas las suyas.
