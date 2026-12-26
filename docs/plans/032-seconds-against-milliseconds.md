# 032: segundos contra milisegundos (1c59): una sola precisión decimal en las comparaciones sin precisión

## Revisión previa (10-12-2026)

**La especificación 1.5.3:**

- **Author's Guide, «Comparing Dates and Times»** (https://cql.hl7.org/N1A/02-authorsguide.html): «Date and time comparisons are performed by comparing the values at each precision, beginning with years, and proceeding to the finest precision specified in either input, with seconds and milliseconds treated as a single precision using a Decimal.» Sobre los operadores con precisión: «If no precision is specified, these operators are synonyms for the symbolic comparison operators, and the comparisons are performed in the same way (...with seconds and milliseconds treated as a single precision using a decimal). If a precision is specified, the comparison is performed beginning with years and proceeding to the specified level of precision.»
- **Definición de DateTime y de Time:** «seconds and milliseconds are combined and represented as a Decimal for the purposes of comparison [...] When milliseconds are null, they are combined as .0.»
- **Equal, Less, Less Or Equal, Greater y Greater Or Equal (Appendix B):** «for the purposes of comparison, seconds and milliseconds are combined as a single precision using a decimal».
- **Equivalent:** «With the exception of null behavior and the semantics for specific types defined below, equivalence is the same as equality.» Ninguna regla propia para DateTime y Time.

**La suite oficial contradice al texto** (cql-tests, `conformance/testdata/CqlIntervalOperatorsTest.xml`). Tres tests sin precisión esperan null:
- `TimeProperContainsNull` (:1778-1781): `Interval[@T12:00:00.001, @T21:59:59.999] properly includes @T12:00:00`. Por el texto es false.
- `TimeProperInNull` (:1811-1814): `@T12:00:00 properly included in Interval[@T12:00:00.001, @T21:59:59.999]`. Por el texto es false.
- `DateTimeIncludedInNull` (:931-934): `Interval [@2017-09-01T00:00:00, @2017-09-01T00:00:00] included in Interval [@2017-09-01T00:00:00.000, @2017-12-30T23:59:59.999]`. Por el texto es true.

Sus controles con precisión explícita sí concuerdan con el texto y no cambian:
- `millisecond of` da null: :941-944, :1793-1796, :1826-1829;
- `second of` da true o false: :936-939, :1783-1791, :1816-1824.

**Las implementaciones** (sonda de 63 expresiones, `scratchpad/r032`, a -03:00):
- **El motor y Java 5.8.0** tratan el milisegundo como precisión propia, como los tres tests. `@T10:30:00 = @T10:30:00.000`, `@T10:30:00 < @T10:30:00.500`, los intervalos y `same as` sin precisión dan null.
- **cql-execution 3.3.2** sigue el texto en `=` y `!=`, pero da null en `<`, `<=`, `>` y `>=`.

**El motor** separa el milisegundo a propósito (`types/temporal_compare.go`, desde #9), y su comentario afirma que «CQL keeps millisecond separate». En la familia de `same as`, `temporalCompareSet` (`eval/evaluator.go`, cerca de :8133) da null cuando no hay precisión explícita y las precisiones máximas difieren.

**Experimento** (`scratchpad/r032/exp`): quitar el paso del milisegundo de `CompareTemporal` arregla 35 filas de la sonda y no mueve ningún snapshot. Rompe los tres tests oficiales, `TestLiteralsAssumeTheRequestOffset` (:159) y `TestCompareTemporal_MillisecondIsItsOwnPrecision`. La familia de `same as` sigue en null.

**Dueño:** este repo. `fhirpath` ya combina los dos (FHIRPath), y el paso que los separa es del motor. ADR 001: la semántica sale de la especificación 1.5.3, y un test de la suite que la contradice va a `upstreamContradictions`.

**Decisión del usuario (10-12-2026):** primero eligió reportar sin cambiar el motor, con el diagnóstico equivocado de que la especificación se contradecía. Corregido por la ronda adversarial 1, eligió **seguir la especificación**.

## Alcance

1. **Comparaciones sin precisión:** segundos y milisegundos son una sola precisión decimal, y el milisegundo ausente es .0.
   - `CompareTemporal` (`types/temporal_compare.go`) ya no da `ErrPrecisionMismatch` cuando las dos precisiones son segundo o milisegundo.
   - Alcanza a `=`, `!=`, `<`, `<=`, `>`, `>=`, `between`, los intervalos (`includes`, `included in`, `during`, `properly`, `meets`, `overlaps`, `starts`, `ends`, la igualdad de intervalos), la igualdad y la pertenencia de listas, `distinct`, `Max`, `Min` y el orden.
   - La familia de `same as` sin precisión (`same as`, `same or before`, `same or after`, `before`, `after`) se trata igual, en `temporalCompareSet`.
2. **Con precisión explícita** no cambia: `second of` trunca al segundo, y `millisecond of` contra un valor sin milisegundos sigue en null, como los controles de la suite.
3. **Lo que no cambia:** `~` (ya da true y false según la igualdad) y las precisiones distintas del segundo y el milisegundo (`@T10:30 = @T10:30:00.000` sigue en null).
4. **Conformidad:** los tres tests van a `upstreamContradictions` con la demostración (cita del Author's Guide y respuesta por el texto). Se redacta un issue para cqframework/cql-tests, en el plan; no se publica sin el visto bueno del usuario.
5. **Comentarios y tests del motor** citan el Author's Guide:
   - se reescribe `TestCompareTemporal_MillisecondIsItsOwnPrecision`;
   - en `TestLiteralsAssumeTheRequestOffset` (:159), `@2020-01-01T10:00:00Z = @2020-01-01T10:00:00.0` pasa a true.

## Fuera

- **Duraciones y diferencias en milisegundos.** El punto 2 del borrador a HL7 sigue abierto: «precisions above milliseconds» no decide la unidad milisegundo.
- **Precisiones explícitas distintas del segundo y el milisegundo.**

## Tests y datos

1. **Tests a mano** (`engine_millis_test.go`), cada uno con su cita, a -03:00 y +05:30:
   - Time y DateTime, con y sin offset;
   - `=`, `!=`, `<`, `<=`, `>`, `>=`, `~`, `!~`, `between`, `same as`, `same or before`, `same or after`, `before` y `after`, con y sin precisión (`second`, `millisecond`);
   - intervalos: `includes`, `included in`, `properly`, `meets`, `overlaps` e igualdad de intervalos;
   - listas: `=`, `in`, `distinct`, `Max`, `Min` y `sort`;
   - igualdad anidada (una tupla con un DateTime);
   - constructores `Time()` y `DateTime()`;
   - las tres expresiones oficiales y sus controles;
   - **el sucesor y el predecesor conservan la precisión escrita** (`types/successor.go:55`):
     - un límite abierto al segundo contra otro al milisegundo;
     - `meets`;
     - `expand` con `per` y sin `per`;
     - controles con `second of` y `millisecond of` explícitos;
   - **listas largas:** `distinct` y `union`, `intersect` y `except` de listas, cortas y de más de 32 elementos (caminos indexados, `eval/evaluator.go:2387, 1992, 2063`), con cardinalidad y valores retenidos esperados, tuplas anidadas y DateTimes iguales por offset;
   - **por ELM importado** y no solo por CQL, en casos representativos;
   - **frases con cantidad y offsets:** la promoción de Date, los offsets fraccionarios, `within` y las frases exactas y «or less» (`eval/evaluator.go:6749`), con controles al segundo y al milisegundo;
   - **`sort`, `Min` y `Max`,** que usan `Compare` directo (`eval/evaluator.go:6037, 8415`): en las dos permutaciones de entrada, con testigos que cambian y testigos que no cambian.

   Los valores esperados salen del texto citado, no de correr el motor.
2. **Área `millis`** en `testdata/snapshots` (-03:00): las filas exactas de los tests a mano, enumeradas en el corpus, con las respuestas de Java y cql-execution (`scripts/references.sh write`). Se verifica con `git diff --stat` que solo cambie el área nueva.
3. **Veredictos por operador**, con la respuesta de la referencia:
   - Java da null donde el texto decide: defecto de la referencia, citando el Author's Guide;
   - cql-execution da null en `<` y los demás donde el texto decide: defecto de la referencia;
   - una fila sin derivación queda como defecto propio diferido, sin patrón.
4. **Mutaciones** (`scripts/mutations/032-millis.sh`), cada una con el test que tiene que fallar:
   - volver a separar el milisegundo en `CompareTemporal`: los tests a mano, el área `millis` y la conformidad (las tres entradas pasan a «passes now»);
   - lo mismo en `temporalCompareSet`;
   - combinar también con `millisecond of` explícito: los controles de la suite;
   - leer el milisegundo ausente como .999;
   - una respuesta de una referencia cambiada en `millis.java.json`;
   - un veredicto cambiado de clase;
   - normalizar todo valor al segundo como si fuera al milisegundo (el sucesor y `expand` tienen que fallar);
   - el camino indexado de `distinct` y de las operaciones de conjunto, mutado por separado del pareado.
   - volver a separar segundo y milisegundo en `compareValues` (`eval/evaluator.go:6037`), el camino de `sort`, `Min` y `Max`: tienen que fallar sus tests a mano.
   - Que ningún snapshot existente se mueva no prueba cobertura: se hace un inventario de las filas del corpus que comparan segundo contra milisegundo.

## Criterio de salida

- Los casos de comportamiento corregido fallan en main y pasan con el cambio. Los controles de conservación (precisión explícita, D47 y otros que ya eran correctos) pasan antes y después.
- El comentario de `upstreamContradictions` se amplía a los casos que contradicen a la especificación (ADR 001).
- La conformidad pasa, con las tres entradas en `upstreamContradictions`.
- Los snapshots existentes no se mueven, o cada fila que se mueve se explica.
- El área `millis` queda sin divergencias sin explicar.
- Las mutaciones 023 a 032 quedan atrapadas.
- `make check` en verde.

## Ronda adversarial 1 (Codex, 10-12-2026)

1. **Alto, aceptado (verificado).** La contradicción estaba exagerada. El Author's Guide 1.5.3, «Comparing Dates and Times» (https://cql.hl7.org/N1A/02-authorsguide.html), la resuelve: «Date and time comparisons are performed by comparing the values at each precision, beginning with years, and proceeding to the finest precision specified in either input, with seconds and milliseconds treated as a single precision using a Decimal». Y sobre las precisiones: «If no precision is specified, these operators are synonyms for the symbolic comparison operators, and the comparisons are performed in the same way (...with seconds and milliseconds treated as a single precision using a decimal). If a precision is specified, the comparison is performed beginning with years and proceeding to the specified level of precision.» Equal, Less y los demás lo repiten. La especificación no se contradice: los tres tests oficiales (comparaciones de intervalo sin precisión) contradicen al texto.
2. **Alto, aceptado (verificado).** `docs/adr/001-semantica-cql-desde-su-especificacion.md` (Aceptado) dice que la semántica sale de la especificación 1.5.3, y que un caso en que la suite contradice a la especificación va a `upstreamContradictions` (`conformance/conformance_test.go`), donde tiene que seguir fallando. Congelar el motor detrás de los tests va contra el ADR. La decisión del usuario se tomó con el diagnóstico equivocado: se le vuelve a consultar.
3. **Medio, aceptado.** Faltan casos de control de la suite. `CqlIntervalOperatorsTest.xml` trae null con precisión `millisecond` explícita (:941-944, :1793-1796, :1826-1829) y casos con precisión `second` explícita (:1783-1791, :1816-1824). Se incluyen y se distinguen.
4. **Medio, aceptado.** La cobertura prometida excede a la sonda, y `distinct` estaba a la vez dentro y fuera. Se enumeran las filas exactas, con las tres expresiones oficiales, `!~`, `after`, `Min`, la equivalencia de intervalos y la igualdad anidada, o se difieren por escrito.
5. **Medio, aceptado.** `~` (Equivalent) tiene su propia semántica: no es una incoherencia con `=`. Cada veredicto se deriva por operador, con la respuesta de la referencia.
6. **Medio, aceptado.** Las mutaciones tienen que cubrir cada comparador, los snapshots, las respuestas de las referencias y la tabla del reporte. Pasar una clase a `unclassified` no falla hoy (`engine_oracle_test.go:354-355`). `scripts/references.sh write` reescribe todas las referencias: se verifica que solo cambie el área nueva.

## Ronda adversarial 2 (Codex, 10-12-2026)

Sin hallazgos sobre la lectura del Author's Guide, de Appendix B, de Equivalent ni de la familia de `same as`. Los cinco hallazgos se verificaron en el código y se aceptaron; están incorporados en «Tests y datos».

1. **Medio.** El sucesor y `expand` quedaban sin proteger.
2. **Medio.** Los caminos indexados de listas de más de 32 elementos.
3. **Medio.** El ELM importado y las frases con offsets.
4. **Medio.** `sort`, `Min` y `Max` no pasan por `CompareTemporal`. La mutación de reversión no los prueba, y D47 ya daba `.500`.
5. **Bajo.** El comentario de `upstreamContradictions` («cannot all hold at once») se amplía a los casos que contradicen a la especificación, como admite el ADR 001.

## Ronda adversarial 3 (Codex, 10-12-2026): no convergió por un hallazgo medio, corregido

La ronda 2 queda cubierta. Hallazgo medio, aceptado: ninguna mutación alteraba el comparador directo de `sort`, `Min` y `Max` (`compareValues`), y el criterio de salida pedía que fallaran en main también los controles que ya eran correctos. Se agregaron la mutación en `compareValues` y el criterio separado para correcciones y controles. Tope de 3 rondas: se presenta al usuario para aprobar.

**Aprobación:** aprobado por el usuario el 10-12-2026, sin cambios.

## Issue para cql-tests (borrador, sin publicar)

Pendiente del visto bueno del usuario; no se publica sin él. Repositorio: cqframework/cql-tests. Texto en inglés:

> **Title:** CqlIntervalOperatorsTest: three tests expect null where CQL 1.5.3 decides (seconds and milliseconds are one precision)
>
> `CqlIntervalOperatorsTest.xml` has three tests without a stated precision whose expected output is `null`:
>
> | Test | Expression | Expected | By the CQL 1.5.3 text |
> |---|---|---|---|
> | `TimeProperContainsNull` | `Interval[@T12:00:00.001, @T21:59:59.999] properly includes @T12:00:00` | `null` | `false` |
> | `TimeProperInNull` | `@T12:00:00 properly included in Interval[@T12:00:00.001, @T21:59:59.999]` | `null` | `false` |
> | `DateTimeIncludedInNull` | `Interval [@2017-09-01T00:00:00, @2017-09-01T00:00:00] included in Interval [@2017-09-01T00:00:00.000, @2017-12-30T23:59:59.999]` | `null` | `true` |
>
> The Author's Guide, "Comparing Dates and Times" (https://cql.hl7.org/N1A/02-authorsguide.html), says: "Date and time comparisons are performed by comparing the values at each precision, beginning with years, and proceeding to the finest precision specified in either input, with seconds and milliseconds treated as a single precision using a Decimal." About the operators that take a precision: "If no precision is specified, these operators are synonyms for the symbolic comparison operators, and the comparisons are performed in the same way (...with seconds and milliseconds treated as a single precision using a decimal)." Appendix B repeats it for Equal, Less, Less Or Equal, Greater and Greater Or Equal ("for the purposes of comparison, seconds and milliseconds are combined as a single precision using a decimal"), and the definition of DateTime and Time says "When milliseconds are null, they are combined as .0".
>
> So `@T12:00:00` is before `@T12:00:00.001` (the first two tests), and `@2017-09-01T00:00:00` equals `@2017-09-01T00:00:00.000` (the third): all three are decided, not unknown.
>
> The companion tests with a stated precision agree with the text and are not affected: `second of` answers true or false (`TimeProperContainsPrecisionTrue/False`, `TimeProperInPrecisionTrue/False`, `DateTimeIncludedInPrecisionTrue`) and `millisecond of` answers null (`...PrecisionNull`), because a value written to the second has no millisecond to compare at that precision.
>
> Reference engines (measured on the same expressions): the Java engine 5.8.0 answers null for the three, as the tests expect; cql-execution 3.3.2 treats `=` and `!=` as the text says but answers null for `<`, `<=`, `>` and `>=`. Request: change the three expected outputs to the values above, or state in the specification where the milliseconds are a precision of their own.

## Implementación (10-12-2026)

- **Código.** `types/temporal_compare.go`: `CompareTemporal` ya no devuelve `ErrPrecisionMismatch` cuando la precisión compartida llega al segundo (fptypes ya combina segundos y milisegundos como Decimal). `eval/evaluator.go`, `compareComponentsIn`: sin precisión declarada y con ambos operandos al segundo o más finos, los dos leen hasta el milisegundo (un milisegundo ausente es .0); con precisión declarada no cambia. `compareValues` (sort, Min, Max) ya combinaba: sus filas son controles.
- **Pruebas a mano** (`engine_millis_test.go`, `types/temporal_compare_test.go`). Con el código de producción de main (stash de los dos archivos): 483 expresiones corregidas fallan y 0 de 302 controles; ELM importado, 44 líneas de fallo (22 expresiones por 2 offsets); `types`, 8 de 8 casos corregidos fallan y 6 controles pasan. Con el cambio pasan todas.
- **Área `millis`**: 783 definiciones (instantáneas, `references.sh write` repetido: solo cambian `millis.java.json` y `millis.js.json`). Las demás áreas no se movieron; el cambio de 5 pruebas existentes que codificaban el null antiguo (evaluation_zone, membership_agrees, precision_consistency, timezone_comparison, ucum_duration) pasó esas filas al minuto contra milisegundo, que sigue siendo null.
- **Divergencias** (`millis.divergences.tsv`): 830. Java 510 (506 defecto de la referencia, 4 propio); cql-execution 320 (312 y 8). Ninguna sin clasificar.
- **Conformance.** `TimeProperContainsNull`, `TimeProperInNull` y `DateTimeIncludedInNull` pasan a `upstreamContradictions`; el comentario del manifiesto se amplió a casos que contradicen el texto.
- **Mutaciones.** `scripts/mutations/032-millis.sh`: 22, las 22 detectadas. Se repitieron 023 a 031: todas detectadas (028 omite lo que exige Docker o el inventario congelado, como antes).
- **Comprobaciones.** `go test -count=1 ./...` verde (31 s, 790 MB de RSS máximo), `golangci-lint` v2.15.0 con 0 hallazgos, `gofmt -l` vacío.

Desviaciones y pendientes:

- **`meets` con precisiones mezcladas** (defecto propio, fuera de este plan): el motor lee `meets before` como sucesor(fin) = inicio (fptypes Equal); el texto, fin = predecesor(inicio). Cuatro filas por tipo difieren (las `deferred` de las pruebas; 12 filas de divergencia como defecto propio con el valor del texto). A un frente aparte.
- **`within` por ELM importado** da otra respuesta que el compilado también en main (`@T10:00:00.400 within 100 milliseconds of @T10:00:00.500`: false importado, true compilado). Anterior a este plan; las filas `within` salieron de la prueba por ELM.
- Las filas de `expand` y `collapse` de DateTime son solo a mano (`handOnly`): las referencias imprimen el offset de otro modo; las de Time sí están en el área.
- El borrador del issue para cql-tests queda sin publicar.

## Ampliación: `meets` con precisiones mezcladas (paso 2 de nuevo, 10-12-2026)

**Por qué.** Al verificar el paso 7, `Interval[@T10:00:00, @T10:30:00] meets Interval[@T10:30:00.001, @T11:00:00]` da null en main y false en la rama, y el texto da true. El cambio de este plan convierte un null en una respuesta segura pero equivocada. Las otras tres filas `deferred` ya fallaban en main. El 10-12 el usuario decidió ampliar 032 en lugar de dejarlo para otro incremento.

**Texto** (Meets, https://cql.hl7.org/N1A/09-b-cqlreference.html#meets): «the ending point of the first interval is equal to the predecessor of the starting point of the second, or if the starting point of the first interval is equal to the successor of the ending point of the second». `meets before` es la primera mitad y `meets after` la segunda.

**Lo que responden las referencias** (área `millis`; motor de la rama | Java 5.8.0 | cql-execution 3.3.2):

| Definición | Motor | Java | JS | Texto |
|---|---|---|---|---|
| D429 `[10:30:01.000, 11:00:00] meets [10:00:00, 10:30:00]` | true | null | true | true (after: 10:30:01.000 = sucesor(10:30:00)) |
| D434 `[10:00:00, 10:30:00] meets [10:30:01.000, 11:00:00]` | true | null | false | false (before: 10:30:00 ≠ predecesor(10:30:01.000) = 10:30:00.999) |
| D436 `[10:00:00, 10:30:00] meets [10:30:00.001, 11:00:00]` | false | false | true | true (10:30:00 = 10:30:00.000) |
| D437 `[10:00:00.000, 10:30:00.000] meets [10:30:01, 11:00:00]` | false | false | true | true (predecesor(10:30:01) = 10:30:00) |

cql-execution aplica el texto literal. D429 y D434 son el mismo par en las dos direcciones, y la respuesta depende de la dirección.

**Regla.**
- `A meets before B` ⇔ Fin(A) = Predecesor(Inicio(B)).
- `A meets after B` ⇔ Inicio(A) = Sucesor(Fin(B)).
- `A meets B` es el `or` de las dos.
- Los puntos Inicio y Fin son los de 031: un límite abierto se cierra con sucesor o predecesor a la precisión del valor. La igualdad es la de CQL: segundos y milisegundos son una sola precisión decimal (este plan), y una precisión que falla da null. Por lo tanto `meets` da null donde la igualdad lo da (minuto contra milisegundo), en lugar del false de hoy.
- El caso de precisión declarada (`meets second of` y similares, `endpoints.meets` / `successorAt` en `eval/interval_precision.go`) no cambia. Sus filas son controles.

**Código.** `funcs.IntervalMeets`, `IntervalMeetsBefore` e `IntervalMeetsAfter` (`funcs/interval.go`, `funcs/interval_set.go`) comparan por los puntos y con dirección, en lugar de `intervalEndMeetsStart`. Las ramas de límites del mismo tipo que hoy resuelven bien no deben moverse (Integer, Decimal, Date, Quantity: ahí sucesor y predecesor son inversos).

**Fuera** (registrado para el backlog y el borrador a HL7):
- `union` de intervalos (`funcs/interval.go:78`) y `collapse` (`funcs/interval_collapse.go:290`) usan `intervalEndMeetsStart`. Con la regla literal, `A union B` y `B union A` darían respuestas distintas. Se dejan como están y se anotan.
- La asimetría de `meets` con precisiones mezcladas es un punto nuevo del borrador a HL7 (`docs/hl7-cql-clarification.md`). No se publica sin aprobación.

**Tests.**
- Las filas `deferred` se activan.
- Las filas D429 a D437, y sus espejos DateTime y con offset, en ambas direcciones. La asimetría queda fijada: D429 true y D434 false.
- Límites abiertos con precisiones mezcladas: `[.., 10:30:00)` contra `[10:30:00.000, ..]` y `(10:30:00, ..]`.
- Minuto contra milisegundo: null.
- Controles sin cambio: Integer, Decimal, Date, mismas precisiones, `meets second of` y `meets millisecond of`.
- La fila del test de ELM que hoy fija false (`... meets Interval[@T10:30:00.001, ...]`) pasa a true, y se agrega D434 por ELM.
- Las filas nuevas entran al área `millis`, con su veredicto por referencia.

**Mutaciones** (en `032-millis.sh`):
- sucesor en lugar de predecesor en `before`;
- quitar la dirección (un solo helper para las dos);
- comparar los límites en lugar de los puntos (sin cerrar el abierto);
- false en lugar de null cuando la igualdad es indecidible.

**Criterio de salida.**
- Las filas corregidas de `meets` fallan con el código de producción de main y pasan con el cambio.
- Los controles pasan antes y después.
- Ninguna fila de otra área se mueve, salvo las que el diferencial main contra rama liste y expliquen con el texto.
- `millis.divergences.tsv` queda sin `meets` como defecto propio.

### Ronda adversarial 1 de la ampliación (Codex, 10-12-2026)

Cinco hallazgos medios y ningún alto. Los cinco se reprodujeron con sondas en copias de la rama y de main (`scratchpad/r032/verify/probe2_test.go`). Los cinco se aceptan.

1. **La regla es correcta, pero el plan prometía de más.** Predecessor usa la precisión más baja especificada del operando. Que sucesor y predecesor sean inversos vale solo a igual precisión. Minuto contra milisegundo no es siempre null: `[10:00, 10:01] meets [11:00:00.000, 12:00:00.000]` da false porque la hora ya difiere (sonda: false en main y en la rama). **Cambio:** la garantía de no mover filas se limita a igual precisión. Las filas Date año/mes mezclados y minuto contra milisegundo se derivan del texto una por una, con casos decidibles (false) e indecidibles (null).
2. **`union` queda observable.** Para el par D436, `union` da null en los dos órdenes (sonda), mientras que con la regla `meets` da true en un orden. Union: «If the arguments do not overlap or meet, the result is null». **Cambio:** se agregan filas de `union` como testigos, en ambos órdenes, marcadas `deferred` con el valor del texto, y el defecto de `union` se registra aparte. `collapse` sin `per` toma la precisión más gruesa de los límites (Collapse, 1.5.3), y los temporales no pasan por `intervalEndMeetsStart` (`funcs/interval_collapse.go:72`, `:288`). Por eso no le afecta este cambio, y se justifica por eso y no por la asimetría.
3. **ELM importado con dirección.** `elm/translator.go:671` emite `Meets` sin dirección, así que `[10:00:00, 10:30:00] meets after [10:30:01, 11:00:00]` da false directo y true importado (sonda, igual en main). Arreglar el traductor queda fuera: es un defecto previo, se registra en el backlog y una fila lo documenta como `deferred`. **Cambio:** las pruebas por ELM arman nodos `Meets`, `MeetsBefore` y `MeetsAfter` a mano, con y sin `precision`, y los pasan por el importador (`elm/importer.go:634`).
4. **Límites null y lógica de tres valores.** `[10:00:00, 10:30:00] meets [10:30:01, null)` da true hoy (sonda), y una propagación ansiosa del null lo rompería. **Cambio:** el plan fija cada clase de límite:
   - null cerrado: el extremo de su tipo (Start y End, 1.5.3: «If the low boundary of the interval is closed and the low value is null, this operator returns the minimum value of the point type»), como hace `startOf`/`endOf` en `eval/interval_precision.go:105` para los tipos temporales (plan 024);
   - null abierto: desconocido (null), como `Interval.Start`/`End` en `types/interval.go:47`;
   - desborde del sucesor y del predecesor en los extremos del calendario.

   El `or` de `meets` es de tres valores: true `or` null da true. Cada clase lleva un testigo.
5. **Exposición más amplia.** Hay 392 filas `meets` fuera de `millis`: 358 con precisión declarada, 25 en `mixeddates`, 8 en `limits` y 1 en `suitegaps`. **Cambio:**
   - el criterio de salida exige el diferencial main contra rama sobre todas las áreas, y cada fila que se mueva queda explicada con el texto;
   - mutaciones nuevas: quitar el corte por `overlaps` (`funcs/interval.go:410`), propagar el null de forma ansiosa y tratar mal los dos límites abiertos.

### Ronda adversarial 2 de la ampliación (Codex, 10-12-2026)

Los cambios 1, 2, 3 y 5 resuelven sus hallazgos. Queda un medio, verificado contra el código y el texto: el cambio 4 tenía invertida la semántica de los límites null. Start/End (1.5.3) dicen que un null cerrado es el mínimo o el máximo del tipo y que un null abierto es desconocido. `startOf`/`endOf` (`eval/interval_precision.go:105`) ya lo hacen así. **Cambio:** se corrigieron los dos puntos del cambio 4. Las pruebas fijan el valor esperado de inicio y fin con null abierto y cerrado. Ejemplo derivado del texto: `[10:00:00, null) meets before [11:00:00, 12:00:00]` da null, porque el fin de A es desconocido; un máximo sustituido daría false.

### Ronda adversarial 3 de la ampliación (Codex, 10-12-2026): convergió

No quedó nada de severidad media o mayor. Codex confirmó la semántica de los límites null contra Start y End (1.5.3). El camino sin precisión (`funcs.IntervalMeets*`, `types.Interval.Start`/`End`) no sustituye hoy el extremo de un null cerrado. Por eso el cambio debe normalizar los límites temporales como `startOf`/`endOf` en los tres operadores `meets`, antes del paso con dirección y de la comparación. Integer, Decimal y Quantity conservan el null, como en el plan 024; esa deuda ya está registrada en el plan 031.

**Aprobación de la ampliación:** aprobada por el usuario el 10-12-2026, sin cambios.

### Implementación de la ampliación (10-12-2026)

- **Código.** `funcs.IntervalMeets`, `IntervalMeetsBefore` e `IntervalMeetsAfter` (`funcs/interval.go`, `funcs/interval_set.go`) leen los puntos de inicio y fin con dirección: before es Fin(A) = Predecesor(Inicio(B)), after es Inicio(A) = Sucesor(Fin(B)), y `meets` es el `or` de tres valores. El punto es el de Start y End (un límite abierto se mueve hacia adentro a la precisión que escribe; un null cerrado es el extremo del tipo temporal, un null abierto es desconocido; el paso fuera del tipo es null). La igualdad es la de `=` (`compareVals`): una comparación indecidible da null (minuto contra milisegundo con minutos iguales, unidades de otra dimensión). `intervalEndMeetsStart` queda solo para `union` y `collapse`. `ExtremeLike` y `TemporalExtreme` pasaron de `eval` a `types` para que `funcs` las lea; `eval/interval_precision.go` las delega y no cambia su comportamiento.
- **Pruebas** (`engine_millis_test.go`, solo con el texto como fuente de valores). `millisMeetsRows` da cada fila de tipo hora en Time, DateTime sin offset y DateTime con offset, en las dos direcciones; las filas `deferred` pasaron a filas normales; D429 es true y D434 es false; límites abiertos mezclados, incluidos los dos abiertos; minuto contra milisegundo decidible (false) e indecidible (null); Date año/mes mezclados; null cerrado y abierto de inicio y de fin; subdesborde y desborde; `true or null`; controles Integer, Decimal, Quantity, Date, mismas precisiones, `meets second of` y `meets millisecond of`; los `union` en los dos órdenes (`deferred`, tres filas de divergencia como defecto propio de cql-execution). `TestMillisMeetsNodesThroughImportedELM` arma los nodos `Meets`, `MeetsBefore` y `MeetsAfter` con y sin `precision` y los pasa por el importador (22 casos). En `TestMillisThroughImportedELM` la fila `.001` pasa a true, D434 por ELM a false, y la fila del traductor que pierde la dirección queda `deferred`.
- **Contra main.** Con el código de producción de main (`types/temporal_compare.go`, `eval/evaluator.go`, `funcs/interval.go`, `funcs/interval_set.go`): fallan 106 expresiones `meets` corregidas de las pruebas a mano (589 con las de 032), 8 de 22 casos de nodos y 50 líneas de fallo del ELM importado (25 filas por 2 offsets); 0 controles fallan. Con el cambio pasan todas. Las expresiones controles se midieron contra main, no se supusieron (`millisMeetsWrongOnMain`).
- **Área `millis`**: 1070 definiciones (783 antes). Solo cambiaron `millis.*` y `suitegaps.*` (ver abajo) con `references.sh write` (con un guion temporal de dos a cuatro áreas, que se borró: `nodes` necesita `fhirmembership` y `mixeddates`; el resto de las referencias salió idéntico). **Divergencias de `millis`: 920** (de 830): Java 575, todas defecto de la referencia; cql-execution 342 defecto de la referencia y 3 defecto propio (los `union` diferidos). Ninguna sin clasificar, y ninguna fila de `meets` queda como defecto propio fuera de esos `union`. Cada evidencia cita Meets, Start o End, Equal, Successor o Predecessor del texto y la derivación de la fila.
- **Diferencial main contra rama, todas las áreas.** Se movieron, fuera de `millis`: `suitegaps` D26 (`Interval(null, 5] meets after Interval[11, null)`, false a null: Start de un null abierto es desconocido, y es el caso `TestMeetsAfterNull` de la suite, que ahora pasa: sale de `knownFailures` y de `suitegaps.cql`, 38 a 37, y se regeneraron sus referencias) y `mixeddates` D850, D852, D854, D856, D858 y D860 (null a false: Date de año o mes contra DateTime al día o más fino; los puntos difieren ya en el año o el mes, Equal da false conocido y las dos mitades son false; antes, el corte por `Overlaps` daba null). Ninguna otra fila se movió. D854 y D860 de cql-execution dejaron de ser divergencia, porque ahora coincide.
- **Mutaciones.** `032-millis.sh`: 37 de 37 detectadas (22 antes y 15 nuevas: sucesor en lugar de predecesor en before; after leyendo el sucesor del inicio; un solo ayudante sin dirección; límite crudo de inicio y de fin en lugar del punto; false en lugar de null en lo indecidible; quitar el corte por superposición de `meets`; corte por superposición leído de los límites como se escriben; superposición indecidible leída como superposición; null ansioso; dos abiertos nunca se tocan; null cerrado desconocido; null abierto como extremo; paso fuera del tipo como error; `or` como `and`; más la de veredicto propio a defecto de la referencia). Se repitieron 023 a 031: todas detectadas (023: 19, 024: 32, 025: 31, 026: 24, 027: 29, 028: 2 que omite lo que exige Docker o el inventario congelado, 029: 13, 030: 19, 031: 44). `023-interval-start-end.sh` apuntaba a `eval/interval_precision.go` para dos mutaciones del extremo DateTime; ahora apunta a `types/temporal_extreme.go`.
- **Comprobaciones.** `go test -count=1 ./...` verde, 32,7 s y 766 MB de RSS máximo en la corrida final (las cuatro corridas completas de la sesión midieron entre 641 y 1159 MB, ruido del GC y del paralelismo); `golangci-lint` v2.15.0 con 0 hallazgos; `gofmt -l` vacío.

Desviaciones:

- **El corte por superposición** se queda solo en `meets` (como en main) y lee los puntos, no los límites escritos de `Interval.Overlaps`: `Interval[@T10:00:00, @T10:30:00) meets Interval(@T10:29:59, @T11:00:00]` se tocan (10:29:59 y 10:30:00) y `Overlaps` los daba superpuestos. Dos intervalos que comparten un punto no se tocan aunque el sucesor del extremo sea null (`Interval[@T22:00:00, @T23:59:59] meets Interval[@T23:59:59, @T23:59:59]` es false, fijado por la prueba existente de 013). Consecuencia, que el texto literal no da: `meets` es false donde `meets after` solo es null. `meets before` y `meets after` no cortan (como en main), por lo que `Interval['a', 'a'] meets before Interval['a', 'a']` sigue en true, el tipo sin sucesor leído por igualdad.
- **Las dos mitades del plan que no se tocaron**: `union` y `collapse` (siguen con `intervalEndMeetsStart`) y el traductor (`elm/translator.go:671` pierde la dirección). El segundo, por el ELM de otro traductor, sí se ejercita con nodos armados a mano.
- **Una prueba existente** (`engine_quantity_dimensions_test.go`) obligó a que la igualdad de los puntos use `compareVals` y no `Equal`, para dar null con unidades de otra dimensión, y otra (`TestMeetsAtTheEdgeOfAType`) a no cortar por superposición en `meets before`.

**Oráculo de 013 (11-12-2026).** `make check` dejó 2 mutaciones vivas en `scripts/mutations/013-null.sh`. Mutaban el borde de tipo de `intervalEndMeetsStart`, que `meets` ya no usa. Cambios:
- «a type without a successor read as one at the edge» ahora muta la guarda `HasSuccessor` de `meetsAt`.
- «meets read by equality at the edge» ahora muta el paso de `meetsAt` cuando el sucesor cae fuera del tipo. La detectan dos filas nuevas de `TestMeetsAtTheEdgeOfAType`: `meets after` en el último valor de Time y Date da null, porque el sucesor del máximo es null (plan 013).
- La rama del borde de `intervalEndMeetsStart`, que siguen usando `union` y `collapse`, queda sin mutación. Ambos preguntan antes por el solapamiento, y un fin en el último valor del tipo se solapa con cualquier inicio posible, así que la rama no se alcanza: es una mutación equivalente.

Resultado: 013 detecta 25 de 25.

### Ronda 1 del code review (11-12-2026)

Hallazgo confirmado (Codex): `IntervalMeets` conservaba el cortocircuito de solapamiento. CQL 1.5.3 Meets (https://cql.hl7.org/N1A/09-b-cqlreference.html#meets) define `meets` solo con la fórmula, sin excepción por solapamiento, así que `meets` es `meets before or meets after` en lógica de tres valores.

- `funcs/interval.go`: se quitan el cortocircuito, `intervalsShareAPoint` y `meetsOverlapAnswer`; `meets` es `threeValuedOr(before, after)`.
- Valores derivados del texto: `[22:00:00, 23:59:59] meets [23:59:59, 23:59:59]` es `false or null` = null para Time (23:59:59 no tiene sucesor) y false para DateTime (22:00:00 no es 2020-01-02T00:00:00); `[10:00:00, 11:00:00] meets [09:00:00, null]` es null (End(B) es el máximo del tipo y no tiene sucesor). Corregidos `engine_millis_test.go`, `engine_default_unit_test.go` (fila de 013, con su comentario).
- Instantáneas: se movieron solo 4 filas de `millis` (D853, D855, D930, D1015), de false a null; el resto de las áreas no se movió. Los ocho desacuerdos con Java y JS (false) se reclasifican como `reference defect` con la cita del texto. `sh scripts/references.sh write` completo: 80 archivos, 0 difieren (las referencias no dependen del motor).
- `scripts/mutations/032-millis.sh`: la mutación del cortocircuito pasa a defender el `or` simple (null leído como false; solo la primera mitad); se quitan las dos que apuntaban a código eliminado. 032-millis.sh: 36 atrapadas, 0 SURVIVED; 013-null.sh: 25 atrapadas, 0 SURVIVED. `go test ./...` verde.

### Ronda 2 del code review (11-12-2026)

Regresión confirmada (Codex): un null cerrado en un intervalo numérico daba null en `meets` donde main daba false (`Interval[null as Integer, 5] meets Interval[7, 10]`). Esto corrige la suposición de la ampliación de que los numéricos conservan null: `meetingPoint` resolvía el null cerrado con `ExtremeLike`, que solo conoce los tipos temporales.

- `funcs/interval.go`: nuevo `closedNullPoint`, solo en `meetingPoint`, da el extremo del tipo de la otra cota para Integer, Long y Decimal (Start y End, 1.5.3: el null cerrado es el mínimo o el máximo del tipo). Integer y Long son un mismo tipo de valor: se lee Integer mientras la otra cota cabe en 32 bits, y Long si no (residual: un Long con cotas dentro del rango Integer lee el extremo de un Integer; solo importa junto a un punto fuera de los Integer). `ExtremeLike` y `startOf`/`endOf` no cambian.
- Quantity: el texto 1.5.3 (Minimum/Maximum, https://cql.hl7.org/N1A/09-b-cqlreference.html#minimum) dice «the minimum representable decimal value with a default unit (1)». Esta ronda lo dejó como residual (null); la ronda 3 lo corrige (ver «Correcciones de la ronda 3»).
- Pruebas: `TestMeetsReadsAClosedNullBoundAsTheExtremeOfItsType` (las cuatro expresiones, ambas direcciones, control con null abierto). Valores derivados del texto; `Predecessor(minimum Integer)` queda fuera de la prueba porque el motor no distingue Integer de Long por valor (límite anterior de `ErrPastRange`).
- Mutación nueva en `032-millis.sh` (null numérico cerrado sin resolver) y la del null cerrado retargeteada: 37 atrapadas, 0 SURVIVED; 013-null.sh: 25 atrapadas, 0 SURVIVED. `go test ./...` verde; ninguna fila de ninguna área se movió, así que no hizo falta regenerar referencias.

### Ronda 3 del code review (Codex): no convergió

Quedan 2 medios en `closedNullPoint`, confirmados con sondas:
- `Interval[null as Long, 5L] meets after Interval[-2147483650L, -2147483649L]` da true. El texto da false y main daba null.
- `Interval[null as Quantity, 5 '1'] meets Interval[7 '1', 10 '1']` da null. El texto y main dan false.

El 25-12-2026 el usuario decidió corregir y cerrar sin una cuarta ronda:
- Integer y Long toman siempre el extremo de Long. Ningún Integer iguala el mínimo ni el máximo de Long, así que la respuesta para Integer no cambia.
- Quantity toma el Decimal extremo con unidad `1` (Minimum/Maximum, 1.5.3). Queda null solo si la unidad es incompatible.

### Correcciones de la ronda 3 (25-12-2026)

- **Long.** `closedNullPoint` (`funcs/interval.go`) toma siempre el extremo de Long (mínimo o máximo) para un límite cerrado null de valor entero. Antes elegía el de Integer o el de Long según la magnitud de la otra cota, así que `Interval[null as Long, 5L] meets after Interval[-2147483650L, -2147483649L]` daba true; el texto da false. Para un intervalo Integer la respuesta no cambia: ningún punto Integer, ni un paso de uno desde él, es igual al mínimo ni al máximo de Long.
- **Quantity.** El extremo es el Decimal extremo con unidad `1` (Minimum/Maximum, 1.5.3), comparado con la igualdad de `=`: false si las unidades son compatibles, null solo si no lo son. `Interval[null as Quantity, 5 '1'] meets Interval[7 '1', 10 '1']` es false; las filas con `'g'` siguen en null (la mitad `after`). Se retira el residual de Quantity de la ronda 2 (con `'1'`).
- **Pruebas** (`TestMeetsReadsAClosedNullBoundAsTheExtremeOfItsType`, valores del texto): la expresión de Long, su espejo con null alto, controles Integer, y Quantity `'1'` en las dos direcciones con null bajo y alto. Fallaban antes del arreglo (9 filas).
- **Mutaciones** (`032-millis.sh`): «Integer o Long por magnitud» y «extremo de Quantity desconocido». 032: 39 atrapadas, 0 SURVIVED; 013: 25 atrapadas, 0 SURVIVED.
- **Diferencial**: las pruebas de instantáneas pasan sin regenerar; ninguna fila de ninguna área se movió. `go test -count=1 ./...` verde; gofmt limpio.

## Cierre (25-12-2026)

- `make check` verde después de las correcciones de la ronda 3: rc=0, 0 SURVIVED (salida en el scratchpad de la sesión, `r032/verify2/makecheck3.txt`).
- La ronda 3 del code review no convergió; los dos medios se corrigieron por decisión del usuario, sin cuarta ronda.
- Queda en el backlog:
  - la asimetría de `union` y `collapse` con precisiones mezcladas;
  - el traductor de ELM, que pierde la dirección de `meets`;
  - el intervalo temporal todo null: `types.Interval` no guarda el tipo de punto.
- Sin publicar: el issue a cql-tests (borrador arriba).
