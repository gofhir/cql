# 029: `collapse` no pierde intervalos con un DateTime sin offset escrito

Backlog 1c54 (del 027, ronda 1). Rama `fix/funcs-evaluation-offset`. Empezado el 30-11-2026.

## Revisión previa (30-11-2026)

**Qué decía el 1c54.** Que `funcs` compara temporales sin el offset de la evaluación, y que una lista que mezcla un DateTime sin offset con uno en `Z` da un resultado que depende del orden; que arreglarlo exigía pasarle a `funcs` el marco de la evaluación (cambio de arquitectura).

**Qué se midió** (sondas en `scratchpad/r029`, Java 5.8.0 y cql-execution 3.3.2 a -03:00 y +05:30):

1. El caso del 1c54 (`{ (@2020-10-09T, @2020-10-10T], [@…T10Z, …T12Z], (@…T09Z, …T11Z) } per 12 months`) ya no depende del orden en main: las seis permutaciones dan lo mismo a los dos offsets. Lo cerró el orden total de la ronda 3 del 027.
2. **El defecto que queda es otro, y es más grave: `collapse` pierde intervalos.** Con un DateTime al que no se le escribió offset (`ToDateTime('2020-10-09T10:00:00')`, `DateTime(2020,10,9,10)`), a -03:00:
   - `collapse { [a, a], [@…T05:00:00Z, @…T09:00:00Z] }` da `{[a, a]}`: el intervalo en `Z` desaparece. Java da los dos.
   - `collapse { [a, a], [@…T05:00:00Z, @…T13:00:00Z] }` da `{[a, a]}`; Java da `{[05Z, 13Z]}` (a es 13Z).
   - En la probeta de 135 expresiones, 62 `collapse` difieren de Java (38 a -03:00, 24 a +05:30), todos por esta causa.
   - Una propiedad sobre 800 listas al azar (dos a cuatro intervalos, mezcla de `Z`, `+05:30`, `ToDateTime`, `DateTime(...)`, día, hora y minuto; `per` omitido, hora, minuto, día y 30 minutos) encuentra 14 listas donde un intervalo de la entrada queda, con certeza, fuera de todo intervalo del resultado.
3. **Las demás operaciones no tienen el defecto.** `union`, `intersect`, `except`, `meets`, `overlaps`, `before`, `after`, `includes`, `included in`, `starts`, `ends`, `overlaps before` y `meets after` sobre los mismos valores coinciden con Java en los dos offsets. `<` y `=` también.
4. **Causa** (corregida en la ronda 1, hallazgo 7, con instrumentación de Codex). El valor sin offset escrito lleva el de la evaluación como offset por defecto (`cqltypes.WithDefaultOffset`: el literal, `ToDateTime`, el constructor y los datos FHIR por `situate`). `collapse` **ordena** con `earliestOf` y `latestOf` (`funcs/interval_collapse.go`), que llaman a `lowboundaryOf` y `highboundaryOf`, las versiones internas que reconstruyen el valor sin ese offset; las exportadas, `LowBoundary` y `HighBoundary`, lo conservan con `carryDefaultOffset` (`funcs/math_ops.go`). La comparación del orden da error («one temporal value specifies a timezone offset and the other does not»), se toma como empate, y el orden queda mal: el intervalo que empieza antes va segundo. Las comparaciones del bucle de unión se deciden bien (`reaches=true`, sin error), y la unión escribe el bajo del primero en ese orden equivocado: el comienzo real se pierde. Truncar a hora o minuto, el sucesor, el predecesor y la suma conservan el offset por defecto; truncar al día lo suelta, por la regla de #180.
   - Prototipo de una línea en cada función (usar las exportadas): los 62 `collapse` con `ToDateTime` pasan a coincidir con Java salvo 6 filas de `DateTime(2020,10,9,10)` a precisión de hora frente a segundos, donde el motor une por la regla del `per` omitido del 027 (la precisión más gruesa) y Java no. Las pérdidas de la propiedad bajan de 14 a 3.
5. **Las 3 pérdidas que quedan** tienen un DateTime más grueso que la hora sin offset (`@2020-10-10T`). Desde #180 ese valor se compara como está escrito, sin offset (no recibe el de la evaluación), y `earliestOf` lo completa a milisegundos sin offset: la comparación con un valor con offset da error y vuelve a caer en la unión o en el «no es mayor». El evaluador, en cambio, compara esos dos valores a la precisión común: `@2020-10-10T > @2020-10-09T09:00:00Z` da true y `@2020-10-09T < @2020-10-09T20Z` da null.
6. **El marco hace falta, pero solo para ordenar** (ronda 1, hallazgo 1). Un valor más grueso que la hora sin offset no se puede ordenar de forma transitiva frente a valores con offset con comparaciones de a pares: A=`[@2020-10-10T, @2020-10-10T]`, B=`[@2020-10-10T02:00+05:30, …T03:00+05:30]` y C=`[@2020-10-09T21:00Z, …T23:00Z]` dan A<B, B<C y C<A comparando como está escrito, y `collapse … per minute` da 2 intervalos para ABC y 3 para CAB. Un orden total necesita un instante para cada valor, y la especificación dice cuál: «the timezone offset of the evaluation request timestamp is assumed». `funcs` ya recibe el marco de la evaluación en `DurationBetweenAt`, `DifferenceBetweenAt` y `CalculateAgeIn`; `collapse` sigue ese patrón. Las comparaciones que deciden la unión no cambian: siguen la regla de #180 (lo más grueso que la hora, como está escrito).
7. **Referencias.** Java da error (InvalidInterval) en 8 de las 16 listas que pierden datos: su chequeo de intervalos trata como inválido un par de límites que no puede ordenar (el defecto del 027, no publicado por decisión del usuario). cql-execution lee `ToDateTime` sin offset como UTC (ya registrado como defecto de la referencia, D590 de `intervalbounds`, D1672 de `durationrange`), así que no sirve de árbitro en estas filas. La regla de oro, que ningún intervalo de la entrada se pierda, sale de la especificación y no de una referencia.
8. **`gofhir/server`** no implementa `collapse`: usa esta librería. Nada que tomar.
9. **`expand`** tiene, a +05:30, una dependencia del orden propia: `expand { [a, a2], [05Z, 13Z] } per hour` y la lista al revés anclan en 04:30Z y en 05Z. El prototipo no la toca: es la causa que el 026 mandó al backlog («un intervalo cuyos límites tienen offsets distintos», r026c D29). Queda fuera (backlog 1c55).

Especificación (CQL 1.5.3, https://cql.hl7.org/N1A/09-b-cqlreference.html):
- *Collapse*: «The collapse operator returns the unique set of intervals that completely covers the ranges present in the given list of intervals. In other words, adjacent intervals within a sorted list are merged if they either overlap or meet.» Un intervalo de la entrada que no queda cubierto por el resultado contradice «completely covers».
- *ToDateTime*: «If no timezone offset is supplied, the timezone offset of the evaluation request timestamp is assumed.»
- *DateTime*, Author's Guide, *Date and Time Literals* (N1A/02-authorsguide.html): el mismo supuesto para el literal.

## Decisión del usuario (30-11-2026): reducir el alcance

Después de la ronda 2, que no convergió (ver abajo), el usuario eligió reducir el alcance: solo el offset por defecto en `earliestOf` y `latestOf`. El orden de valores más gruesos que la hora sin offset y la unión con altos indecidibles pasan al backlog (1c56), con tests que documentan lo que el motor hace hoy. No hay cambio de interfaz ni D1: el diseño del 027 y la regla de #180 no cambian.

## Alcance

1. `earliestOf` y `latestOf` (`funcs/interval_collapse.go`) conservan el offset por defecto del valor: usan `LowBoundary` y `HighBoundary`, que ya lo llevan con `carryDefaultOffset`. Es todo el cambio de producción.
2. Con eso, un DateTime a precisión de hora o más fina sin offset escrito (`ToDateTime`, `DateTime(...)`, un `dateTime` de FHIR) se ordena por su instante, como el resto del motor lo compara.

## Fuera de alcance (backlog 1c56)

- Un DateTime más grueso que la hora sin offset frente a valores con offset: no tiene un orden transitivo comparando como está escrito (ronda 1, hallazgo 1; ronda 2, hallazgos 1 y 3).
- Una unión que se queda con un alto indecidido por precisión, y otra posterior que lo reemplaza: puede dejar sin cubrir parte de un intervalo (ronda 2, hallazgo 2).
- Dos límites con el mismo instante y distinta escritura (`Z` y `+14:00`) que empatan y dejan que el orden de la lista cambie la unión (ronda 2, hallazgo 3).
- La dependencia del orden de `expand` a offsets fraccionarios (1c55).
- El defecto de Java (no se publica, decisión del 29-11).

## Tests y datos

- **Tests a mano** (`engine_collapse_offset_test.go`) a -03:00 y +05:30, con esperados de la especificación (*Collapse*: «completely covers») y de Java 5.8.0 donde responde:
  - `ToDateTime('…')` y `DateTime(y, m, d, h[, mi])` sin offset junto a intervalos en `Z`, `-03:00` y `+05:30`, en los dos órdenes de la lista: unión, contención y separación por el offset (a -03:00 `ToDateTime('2020-10-09T10:00:00')` es 13Z; a +05:30, 04:30Z); con `per` omitido, `per hour` y `per minute`;
  - las seis permutaciones de listas de tres;
  - un `dateTime` de FHIR sin offset (datos del test de FHIR) junto a un literal en `Z`.
- **Propiedad con modelo independiente** (`TestCollapseMatchesAnInstantModel`), ronda 1, hallazgos 3 y 4, y ronda 2, hallazgo 4:
  - población válida por construcción, con semilla fija, al menos 1000 listas por offset de evaluación (-03:00 y +05:30), de dos a cuatro intervalos;
  - todos los límites a la **misma precisión** (segundos), escritos en `Z`, `-03:00`, `+05:30` o sin offset (`ToDateTime`); bajo <= alto como instantes; abiertos y cerrados;
  - `per` omitido, `per 1 second` o `per minute`;
  - el modelo, escrito en el test sin usar `funcs` ni `types` (ronda 3, hallazgo 1): toma el límite efectivo (un bajo abierto es su sucesor al segundo, un alto abierto su predecesor), lo trunca a `per` en el offset de cada valor, ordena por ese instante, une si `bajo' <= alto' + per` como instantes (D1 del 027), y la unión conserva los límites y cierres originales; el motor debe dar exactamente lo mismo, comparado por instante y cierre;
  - el contraejemplo de la ronda 3 (`{[10:00:00Z, 10:01:00Z], (10:02:00Z, 10:03:00Z]} per minute` da un intervalo; sin `per`, dos) va como test explícito;
  - un error, un null o una diferencia hacen fallar el test; se reportan aceptadas y rechazadas con su causa;
  - debe fallar con un motor que nunca une y con uno que lo une todo (mutaciones).
- **Tests que documentan lo que queda** (1c56), con el comportamiento después del cambio, la salida de main en un comentario y la referencia al backlog (incluido `probe029m` D11, que con el cambio pierde otra parte): el contraejemplo cíclico de la ronda 1 y los de la ronda 2 (marcos +14:00 y -12:00, la cadena de altos y el empate `Z`/`+14:00`).
- **Área `collapses`:** un bloque nuevo de filas con `ToDateTime` y `DateTime(...)` sin offset frente a límites con offset; el oráculo `scripts/collapses-area.py` aprende el offset por defecto (-03:00, el del área); referencias regeneradas (`make references`, con Docker); cada divergencia nueva se clasifica fila a fila con evidencia (Java por InvalidInterval cita su respuesta; cql-execution por la lectura UTC cita D590), y ninguna se clasifica sola como defecto de la referencia.
- Diferencial contra main en los nueve corpus y volcado eCQM: idénticos salvo las filas que nombra el plan.
- **Mutaciones** (`scripts/mutations/029-collapse-offset.sh`): `earliestOf` sin el offset; `latestOf` sin el offset; el modelo de la propiedad sustituido por uno que nunca une y por uno que lo une todo; un bloque del área sin el offset por defecto en el oráculo. Cada una debe fallar.

## Criterio de salida

- La propiedad: el motor coincide con el modelo en toda la población, a los dos offsets, sin errores ni nulls.
- La probeta de 135 expresiones: todo `collapse` con `ToDateTime` coincide con Java; las 6 filas de `DateTime(2020,10,9,10)` frente a segundos quedan clasificadas por la regla del `per` omitido del 027.
- El área `collapses` coincide con su oráculo, sin divergencias sin clasificar.
- Diferencial y eCQM idénticos salvo lo nombrado; mutaciones atrapadas; `make check` en verde.

Dependencias nuevas: ninguna. Excepciones a la regla 5: ninguna.

## Ronda adversarial 1 (Codex, 30-11-2026)

Evidencia de Codex en `/private/tmp/claude-501/r029-plan` (`replay_attack.py`, `audit-planned.txt`, `audit-baseline.txt`), verificada leyendo sus salidas instrumentadas.

| # | Sev. | Hallazgo | Resolución |
|---|---|---|---|
| 1 | alta | El orden con comparación como está escrito es cíclico (A<B, B<C, C<A) y cambia qué se une (ABC da 2, CAB da 3). | **Aceptado.** Clave de orden por instante con el marco de la evaluación (`IntervalCollapseAt`); test de leyes del orden y las seis permutaciones. |
| 2 | alta | «Un alcance indecidido no une» rompe la unión segura de comienzos idénticos del 027 (`TestCollapseDoesNotDependOnTheOrderOfTheList` falla). | **Aceptado.** Se separan unir, alto que queda y alcance guardado; se conserva la regla de comienzos idénticos. |
| 3 | alta | Cobertura más permutación no es oráculo: un motor que nunca une pasa (0 pérdidas), y un resultado que lo cubre todo también. | **Aceptado.** Modelo independiente sobre instantes para la población decidible; chequeo de cobertura de más; mutantes que nunca unen y que lo unen todo. |
| 4 | media | La sonda rechaza 613 de 800 listas en silencio y nunca falla. | **Aceptado.** Población válida por construcción; conteos con causa; error, null o violación fallan. |
| 5 | alta | D1 revierte sin decirlo la aclaración del 027 (alto del primero) y omite esa opción. | **Aceptado.** D1 reformulada: (a) mantener la política del 027, (b) aparte, (c) null; con las filas y tests afectados. |
| 6 | media | Actualizar solo el offset del oráculo deja evidencia contradictoria. | **Aceptado.** Se actualizan oráculo, registros y explicaciones; ninguna divergencia se clasifica sola. |
| 7 | media | El camino de la pérdida estaba mal descrito: el orden falla, la unión no. | **Aceptado.** Revisión previa, punto 4, corregido; mutaciones dirigidas al orden. |

## Ronda adversarial 2 (Codex, 30-11-2026): no converge

Evidencia en `/private/tmp/claude-501/r029-plan/audit-round2.txt` (prototipo de las reglas revisadas, `funcs/zz_round2_test.go` de la copia), verificada.

| # | Sev. | Hallazgo | Estado |
|---|---|---|---|
| 1 | alta | Ordenar por el marco y unir con comparaciones como está escrito (#180) se contradicen: con marco +14:00, `per minute`, `{[2020-10-10T, …], [2020-10-09T12:00Z, …T13:00Z]}` da solo el primero; a -12:00 también se pierde uno. | Confirmado. |
| 2 | alta | D1(a) no es segura en cadena: A absorbe a B y se queda con un alto indecidido; C reemplaza ese alto, y el resultado excluye con certeza nueve horas de B. | Confirmado. Retira la afirmación de seguridad de D1(a). |
| 3 | alta | Dos intervalos con la misma clave absoluta y escritura distinta (`Z` y `+14:00`) dejan que el orden de la lista cambie el resultado (ABCD da 1 intervalo, BACD da 2). | Confirmado. |
| 4 | media | La población «decidible» del modelo está mal definida: `09T10Z` frente a `09T10:00Z` son de precisión distinta. | Confirmado. |

**Diagnóstico del orquestador:** mezclar dos lecturas del tiempo dentro de `collapse` (instantes con el marco para ordenar, la regla de #180 para unir) no cierra; y una unión con un alto indecidido no se puede hacer segura en cadena. Las salidas posibles son una decisión de diseño del usuario antes de la ronda 3, que es la última.

## Ronda adversarial 3 (Codex, 30-11-2026, alcance reducido): no converge por un hallazgo medio del oráculo

Evidencia en `/private/tmp/claude-501/r029-plan/round3-fix-tests.txt` y `round3-more.log`, verificada.

1. **Media: el modelo de la propiedad está mal especificado para los límites abiertos con `per minute`.** Los instantes alineados al minuto dejan de estarlo después del sucesor o del predecesor. `{[10:00:00Z, 10:01:00Z], (10:02:00Z, 10:03:00Z]} per minute` da un intervalo: el sucesor de `10:02:00` es `10:02:01`, que trunca al minuto a `10:02`, y `10:01 + 1 minute = 10:02` lo alcanza (D1 del 027). El modelo del plan, sin truncar, da dos. Pasa igual con `ToDateTime` y con `+05:30`, a los dos offsets de evaluación. **Corrección propuesta:** el modelo aplica primero el sucesor o el predecesor, después trunca los límites efectivos a `per` en el offset de cada valor, y después compara instantes; la unión conserva los límites y cierres originales. El contraejemplo va como test explícito.
2. **Sin regresión dentro del alcance:** `go test ./... -run Collapse` pasa en main y con el cambio (incluido `TestTheCollapsesAreTheirOracle`). En 40.000 listas deterministas con límites cerrados a precisión de hora o más fina, no hay ninguna pérdida con el cambio, ni ninguna lista que main resolvía y el cambio rompe. Es evidencia acotada, no una prueba.
3. **Un caso del backlog empeora:** `probe029m` D11, que mezcla un `@2020-10-10T` sin offset con valores con offset, da en main `[09T13:00Z, 10T04:00Z]` a -03:00 y con el cambio `[2020-10-10, 10T04:00Z]`: pierde el comienzo (a +05:30, de `[04:30Z, 19:30Z]` a `[2020-10-10, 19:30Z]`). Es fuera del alcance (1c56), pero el cambio lo vuelve peor que main. Los tests del 1c56 registran las dos salidas.

Tope de 3 rondas alcanzado: se consulta al usuario.

## Aprobación del usuario (30-11-2026)

Después de la ronda 3 el usuario respondió «continua»: plan aprobado con la corrección del modelo (ronda 3, hallazgo 1) y con el caso D11 registrado en el 1c56. Implementa Sonnet.

## Implementación (pasos 5-7, 30-11-2026): detenida por un hallazgo

**Producción:** solo `funcs/interval_collapse.go`: `earliestOf` y `latestOf` usan `LowBoundary` y `HighBoundary`, con sus comentarios actualizados.

**Tests nuevos** (`engine_collapse_offset_test.go`; esperados de la especificación, de las respuestas de Java 5.8.0 y del modelo, no del motor):
- Fallan en main, pasan con el cambio: `TestCollapseKeepsEveryIntervalWithNoOffset` (72 filas de la probeta, a -03:00 y +05:30), `TestCollapseDoesNotDependOnTheOrderWithNoOffset`, `TestCollapseOrdersWrittenOffsetsNextToNoOffset`, `TestCollapseKeepsAFHIRDateTimeWithNoOffset`, `TestCollapseMatchesAnInstantModel` (en main difieren 631 de 1500 listas a cada offset; con el cambio, ninguna) y `TestCollapseWhatBacklog1c56Leaves` (en main solo falla `probe029m` D11).
- Pasa también en main: `TestCollapseCutsTheSuccessorOfAnOpenLowToPer` (el contraejemplo de la ronda 3 es corrección del modelo, no del motor).
- Seis filas de `DateTime(2020,10,9,10)` frente a segundos (D25, D26, D37, D38, D43, D44, solo a -03:00) difieren de Java; el test las espera por la regla del `per` omitido del 027 (`dateTimeAtTheHour`). A +05:30 coinciden con Java.
- La propiedad: 1500 listas por offset (3000 en total), semilla fija; 160 intervalos rechazados por vacíos; 810 listas unen algo y 690 no.
- Los casos del 1c56 dan lo mismo en main y con el cambio, salvo D11 (main `{Interval[2020-10-09T10:00:00, 2020-10-10T01:00:00]}`, ahora `{Interval[2020-10-10, 2020-10-10T01:00:00]}`).

**Validación:** `golangci-lint` v2.15.0 sin hallazgos; `gofmt` limpio; `go test ./funcs` en verde. Diferencial contra main (6dc57e0) en los nueve corpus: `compare` da el mismo informe en los nueve. Volcado eCQM: idéntico, 3345 líneas. `make references-write` (dos corridas idénticas, 72 archivos): solo cambian `collapses.java.json` y `collapses.js.json`.

**Área `collapses`:** 714 → 961 filas (D715-D961, 247 nuevas con `ToDateTime` y `DateTime(...)` sin offset junto a límites en `Z`; el oráculo aprendió el offset por defecto con la clase `Defaulted`). Las 247 filas nuevas coinciden con el oráculo.

**Hallazgo que detiene el paso 3: el cambio empeora dos filas que ya existían, D415 y D419.** Son listas de un DateTime sin offset a precisión de segundos (`@2021-07-04T21:44:34`) y otro al día sin offset (`@2021-07-06T`), con `per 2 days` y `per 3 days`. En main daban el resultado del oráculo (`{Interval[2021-07-04T21:44:34, 2021-07-08]}`); ahora dan `{Interval[2021-07-06, 2021-07-08]}`: el intervalo de segundos desaparece. Causa: ahora el valor de segundos lleva el offset por defecto y el del día no (por la regla de #180), `compareVals` da error, el orden los toma como empate y el más grueso queda primero: es la clase del 1c56 (ronda 3, punto 3), pero ocurre con dos valores sin offset, algo que el plan no preveía y que la ronda 3 no midió (sus 40.000 listas eran de límites cerrados a precisión de hora o más fina). `TestTheCollapsesAreTheirOracle` falla por D415 y D419, y `TestAnswersMatchTheReferences/collapses` por las 488 divergencias nuevas más estas dos (`changed`).

**Sin hacer, a la espera de decisión:**
- Divergencias del área (`collapses.divergences.tsv`): restauradas al estado de main. `--verdicts` clasifica las 488 filas nuevas (241 de Java, 247 de cql-execution), pero sin evidencia fiable: no lee `DateTime(...)` en las expresiones (114 filas de Java quedan como «escribe un límite que ningún intervalo tiene», con respuestas que son otra cosa), no modela que cql-execution lee un DateTime sin offset como UTC (D590 de `intervalbounds`, D1672 de `durationrange`), y deja D790 y D868 de cql-execution sin explicar. La salida automática está en `scratchpad/r029/impl/collapses.divergences.autoverdicts.tsv`.
- Mutaciones (`scripts/mutations/029-collapse-offset.sh`): con las de producción y del modelo, 5 de 5 atrapadas (`earliestOf` sin offset; el modelo que nunca une, el que lo une todo, el que no corta a `per`, el que lee un bajo abierto como cerrado). `latestOf` sin offset **sobrevive y es equivalente**: solo ordena intervalos que empiezan en el mismo instante, y la unión toma el alto mayor comparando los altos; 60.000 listas por offset con empates en el inicio dan lo mismo con y sin el offset. Se deja fuera del script, con su razón. Las dos mutaciones del oráculo no se corrieron: la línea base del script falla mientras D415 y D419 fallen.
- Suite completa, `make check`, mutaciones 027 y 029: no corridas.

## Corrección del paso 6 (orquestador, 30-11-2026): regresión D415 y D419

Sonnet se detuvo con evidencia. El cambio de 2 líneas rompía dos filas del área que en main coincidían con el oráculo: D415 (`collapse { [@2021-07-04T21:44:34, @2021-07-05T21:44:34], [@2021-07-06T, @2021-07-08T] } per 2 days`) y D419. Ninguno de los dos valores escribe offset. El de segundos recibe el offset por defecto (es un literal) y el de día no (#180). Antes los dos se completaban sin offset y se ordenaban; con el cambio, solo uno lo lleva, la comparación da error y el orden queda mal: se pierde el intervalo de segundos.

Corrección: el orden usa `compareInstants`. Compara los instantes completados con el offset por defecto y, si esa comparación da error, compara como antes del 029 (los dos completados sin offset). Así un par que main ordenaba nunca queda sin orden, y el par que main no ordenaba (un valor con offset y otro sin offset escrito) se ordena por su instante. Con esto D415 y D419 vuelven a coincidir con el oráculo. `probe029m` D11 deja de perder datos: main daba `[09T13Z, 10T04Z]` y perdía el tramo 09Z-12:30Z; ahora da `[09T09Z, 10T01:00]`.

## Cierre de los pasos 3-7 (30-11-2026)

**Divergencias del área (D715-D961: 239 divergencias nuevas de Java y 247 de cql-execution).** `--verdicts` se corrigió y ya no deja ninguna sin explicar; cada fila lleva su evidencia en `collapses.divergences.tsv`. Cambios del script `scripts/collapses-area.py`:
- Lee las respuestas crudas (`testdata/snapshots/collapses.{java,js}.json`, con el `instant` y la `precision` de cada límite) y no el texto: Java escribe un límite en `Z` sin la `Z` y cql-execution escribe offsets que Java no escribe, así que el texto engañaba (las 114 filas de Java «escribe un límite que ningún intervalo tiene» eran, en su mayoría, la misma unión escrita de otro modo).
- Una fila con un límite sin offset se clasifica por instantes. Defecto de la referencia: la respuesta deja separados dos intervalos que se solapan (Java 106, cql-execution 41), deja fuera un punto de un intervalo de la lista (cql-execution 16, Java 1: D777), escribe un intervalo con el bajo después del alto (cql-execution 24) o escribe un límite de la unión que ningún intervalo de la lista tiene (Java 13, comprobado contra los límites de la lista y sus vecinos a su precisión). Deliberada: los mismos intervalos escritos con otro offset o con un límite abierto como el cerrado contiguo (Java 91, cql-execution 68), o la misma cobertura con otra forma de decidir qué intervalos se unen (D1 y D2 del 027; Java 28, cql-execution 62). Totales de las filas nuevas: Java 119 deliberadas y 120 defectos; cql-execution 130 deliberadas y 117 defectos.
- cql-execution lee el `ToDateTime` de un String sin offset como UTC (D590 de `intervalbounds`, D1672 de `durationrange`); 36 filas son exactamente el oráculo con esos límites leídos en UTC, y se citan como defecto de la referencia con la frase de la especificación de `ToDateTime`.
- D790 de cql-execution es deliberada (`[05-03:00, 08Z]` es el instante `08Z`, y `(07Z, 08Z]` ya lo cubre: los mismos intervalos escritos con otro offset); D868 es un defecto (la respuesta deja fuera un punto de un intervalo de la lista, visto por instantes).
- Muestra revisada a mano contra el JSON crudo (una fila por clase, 12 clases, semilla fija): D767, D915, D952, D757, D835, D722, D928, D942, D883, D871, D777, D796; las clasificaciones coinciden con lo que dicen los instantes.

**Filas deliberadas nuevas** (el test exige que el plan las nombre). Java: D715 D717 D719 D725 D726 D731 D732 D733 D734 D735 D740 D742 D744 D746 D749 D751 D755 D756 D758 D759 D763 D764 D765 D767 D768 D770 D772 D773 D775 D778 D782 D784 D786 D787 D791 D794 D796 D797 D802 D803 D804 D806 D808 D811 D812 D813 D815 D816 D817 D818 D820 D821 D822 D823 D825 D827 D829 D830 D834 D835 D840 D847 D848 D849 D850 D851 D852 D856 D857 D861 D862 D863 D864 D865 D868 D871 D874 D876 D883 D884 D885 D886 D887 D891 D893 D895 D896 D897 D898 D899 D906 D907 D908 D909 D910 D911 D913 D914 D916 D920 D926 D927 D928 D929 D931 D935 D936 D937 D938 D939 D942 D943 D945 D946 D947 D954 D957 D958 D959. cql-execution: D717 D719 D720 D726 D728 D729 D730 D731 D732 D733 D734 D736 D738 D742 D744 D745 D747 D749 D750 D751 D752 D754 D755 D758 D761 D763 D764 D765 D766 D767 D768 D769 D770 D773 D775 D778 D780 D781 D782 D786 D787 D790 D791 D793 D794 D796 D797 D799 D802 D808 D809 D812 D816 D817 D819 D820 D822 D823 D825 D827 D828 D829 D834 D835 D836 D837 D839 D840 D843 D845 D848 D849 D850 D851 D856 D857 D858 D861 D862 D864 D866 D871 D872 D874 D875 D877 D879 D880 D881 D883 D886 D887 D888 D889 D891 D893 D895 D896 D897 D898 D900 D903 D906 D907 D908 D909 D910 D914 D917 D919 D920 D925 D926 D927 D930 D931 D932 D937 D938 D939 D940 D943 D945 D946 D949 D951 D953 D954 D957 D958.

**Validación final (30-11-2026, con `compareInstants` del orquestador):**
- `go test ./...` en verde; `golangci-lint` v2.15.0: 0 hallazgos; `gofmt -l`: limpio. `make check` no corrido (lo corre el orquestador).
- D11 del 1c56 (`probe029m`): a -03:00 `{Interval[2020-10-09T09:00:00Z, 2020-10-10T01:00:00]}` y a +05:30 `{Interval[2020-10-09T10:00:00, 2020-10-10T01:00:00]}`; main perdía el tramo 09Z-12:30Z. `TestCollapseWhatBacklog1c56Leaves` pasa.
- Mutaciones: `029-collapse-offset.sh` 8 de 8 atrapadas (incluye la del respaldo de `compareInstants`, `cmp * 0`; el `latestOf` sin offset sigue siendo equivalente y está documentado en el script); `027-collapse-per.sh` 29 atrapadas (el ancla del orden de los bajos se actualizó a `compareInstants`).
- Diferencial contra main en los nueve corpus: iguales, salvo el número de línea de un mensaje de error de `types` (`2:15` vs `889:15`), que main también da con el binario actual. Volcado eCQM: idéntico a main, 3345 líneas.
- Sin hacer: ninguna de las 488 divergencias queda sin clasificar; `docs/plans/README.md` sin tocar, sin commit.

## Code review, ronda 1 (Codex, 30-11-2026): no converge

Evidencia en `/private/tmp/claude-501/r029-review1` (`cases.log`, `latest-suite.log`).

1. **Alta, confirmado por el orquestador.** El cambio deja peor que main una lista. A -03:00, `collapse { [@2020-10-09T06:00:00Z, @2020-10-10T09:00:00+14:00], [@2020-10-11T08+14:00, @2020-10-12T03:00:00+14:00], [DateTime(2020,10,11,17), @2020-10-12T] } per 2 days`: main da `[09T06Z, 2020-10-12]` y el cambio da `[09T06Z, 12T03:00+14:00]`. Ese final es el 11 a las 13Z, y el tercer intervalo empieza a las 20Z: queda sin cubrir. El orden nuevo expone la política del 027 para altos indecidibles (queda el del primero).
   - Prototipo: si los altos no se ordenan como están escritos, gana el que puede llegar más lejos (`compareInstants` sobre `latestOf`, con el respaldo de main). Arregla el caso y cambia 5 filas del área `collapses` (D366, D459, D782, D807, D941), en todas hacia el alto de mayor alcance. Reemplaza la aclaración del 027. **Decisión del usuario.**
2. **Media.** El clasificador llama «deliberate» a D871 y D883 de cql-execution, donde la respuesta excluye un punto que la entrada tiene o incluye uno que excluye. La rama general de `collapses-area.py:995` infiere la explicación sin probarla. Pendiente de corregir: validar la inclusión de los extremos y dejar sin clasificar lo que no se prueba.
3. **Media.** La mutación de `latestOf` no es equivalente: a -03:00, `per minute`, `{[October 10, October 11], [09T05Z, 09T17Z], [ToDateTime('2020-10-09T02:00:00'), ToDateTime('2020-10-09T20:00:00')]}` la distingue. Pendiente: agregar el caso y restituir la mutación.

El `make check` del 30-11 (`scratchpad/r029/check1.log`) falló en la línea base de la mutación 001, porque el prototipo del orquestador estaba en el árbol cuando se copió el repo. Se repite.

### Decisión del usuario (01-12-2026)

Hallazgo 1: **gana el alto que puede llegar más lejos.** Si los altos no se ordenan como están escritos, la unión se queda con el de mayor último instante posible (`compareInstants` sobre `latestOf`, con el respaldo de main). Reemplaza la aclaración del 027 («queda el del intervalo que va primero»). Las filas D366, D459, D782, D807 y D941 de `collapses` cambian. Los hallazgos 2 y 3 se corrigen como se propuso.

## Correcciones de la ronda 1 del review (01-12-2026)

**Hallazgo 1 (altos indecidibles).** `greaterHigh` (`funcs/interval_collapse.go`): si `compareVals` de los dos altos da error, gana el que puede llegar más lejos, `compareInstants(endOfHigh(a), endOfHigh(b), latestOf, highboundaryOf) > 0`; un empate se queda con el primero. Reemplaza la aclaración del 027 (queda el del primero); el comentario lo explica.
- Tests nuevos (`engine_collapse_offset_test.go`): `TestCollapseTakesTheHighThatReachesFurther` (el caso de Codex a -03:00, en las seis permutaciones; esperado `{[2020-10-09T06:00:00Z, 2020-10-12]}`, derivado de la regla —el día 12 termina el 13 a las 02:59:59Z, después de las 13Z del segundo y de las 20Z que empieza el tercero— y comprobado por cobertura sobre instantes) y `TestCollapseTakesALaterHighThatReachesFurther` (alto del día indecidible frente a uno posterior que llega más lejos, a -03:00 y +05:30).
- `TestCollapseWhatBacklog1c56Leaves`: la línea del empate `Z`/`+14:00` (BACD) cambia su alto de `02:00+14:00` al día `2020-10-10`, que llega más lejos; comentario con la decisión. Los demás tests del 027 y del 029 no cambian.
- Snapshots: `-update-snapshots` cambia solo D366, D459, D782, D807 y D941 de `collapses`; los otros ocho corpus, intactos. El oráculo `scripts/collapses-area.py` calcula la regla por su cuenta (último instante de cada fin) y da esas cinco filas sin copiar la salida del motor; `TestTheCollapsesAreTheirOracle` pasa.
- Efecto en la mutación 027: dos mutantes del orden del empate de inicio (`el fin que llega menos primero`, `el orden de la lista decide`) pasaron a sobrevivir, porque con la regla nueva el orden de dos altos indecidibles ya no cambia el alto de la unión. Siguen siendo observables por el alcance (`reach`): se agregó a `TestCollapseDoesNotDependOnTheOrderOfTheList` el caso `[02-10, 2021-02]`, `[02-10, 02-15]`, `[02-16, 02-17]` per day (búsqueda en una copia: el mutante unía el tercero), y los 29 mutantes del 027 vuelven a ser atrapados.

**Hallazgo 2 (clasificador).** `--verdicts` valida ahora los extremos por instante antes de llamar «deliberada» a una fila: un extremo que la respuesta cierra donde ningún intervalo de la lista tiene ese instante, o que abre donde la lista lo cierra y ningún otro intervalo de la respuesta lo contiene, es defecto de la referencia con esa evidencia (para cql-execution se considera también la lista con el `ToDateTime` de un String en UTC). D871 y D883 de cql-execution pasan a defecto (D871 abre el alto en `07:30-03:00` que el segundo intervalo cierra; D883 cierra en `07:02-03:00` que el segundo abre). Otras 26 filas pasan de deliberada a defecto por la misma comprobación (Java: D740 D758 D778 D863 D885 D939; cql-execution: D728 D750 D751 D754 D755 D809 D812 D820 D822 D856 D864 D872 D875 D881 D906 D917 D930 D938, más D366). D918 y D955 (cql-execution) siguen siendo defecto por la lectura UTC, ahora con la salvedad de la regla de altos del 01-12. D459 de Java (que ahora difiere) se clasificó a mano como deliberada (`HAND` en el script; el plan la nombra). 0 sin explicar; el resto del clasificador no cambió. Revisión a mano contra `collapses.java.json` y `collapses.js.json`: D871, D883, D863, D740, D751, D728 (los instantes y cierres de la respuesta cruda coinciden con la evidencia). `TestAnswersMatchTheReferences/collapses`, `TestTheDivergencesAreConsistent` y `TestTheCollapsesAreTheirOracle` pasan. Total: Java 358 deliberadas y 301 defectos; cql-execution 351 y 254.

**Hallazgo 3 (`latestOf`).** No era equivalente. `TestCollapseOrdersTheEndsOfIntervalsThatStartTogether` (a -03:00, `per minute`, las seis permutaciones; esperado `{[2020-10-09T05:00:00Z, 2020-10-09T23:00:00Z], [2020-10-10, 2020-10-11]}`: el `ToDateTime` es 05Z-23Z, empieza donde el de `Z` y termina después) lo distingue. Se repuso la mutación y se quitó la nota de equivalencia; se agregó la de `greaterHigh` que devuelve `false` ante el error.

**Validación.** `go test -count=1 ./...` en verde; `golangci-lint` v2.15.0: 0 hallazgos; `gofmt -l`: limpio. Mutaciones: `029-collapse-offset.sh` 10 de 10 atrapadas; `027-collapse-per.sh` 29 de 29. Diferencial: los nueve `*.answers.tsv` iguales salvo las cinco filas de `collapses`. Volcado eCQM (3345 líneas): idéntico a main salvo la ruta de una línea `skipped`. `make check` (con `-race` y las zonas) lo corre el orquestador.

Medido por el orquestador (01-12): frente al TSV de la ronda 1, 27 filas pasan de «deliberate» a «reference defect», 1 fila nueva y 2 que desaparecen (filas que cambiaron con la regla del alto).

## Code review, ronda 2 (Codex, 01-12-2026): no converge

Hallazgos 1 a 3 de la ronda 1 cerrados (Codex los volvió a correr: el caso +14:00/día está arreglado; D871, D883, D740, D863, D751 y D728 verificados contra el JSON crudo; mutaciones 10/10 y 29/29).

1. **Alta.** Una cadena de uniones pierde cobertura frente a main. A -03:00, `collapse { [@2020-10-01T00:00:00Z, DateTime(2020,10,12,9,0,0)], [@2020-10-01T01:00:00Z, @2020-10-12T], [@2020-10-01T02:00:00Z, @2020-10-12T18:00:00-12:00] } per 2 days`: main termina en `2020-10-13T06:00:00Z` y el cambio en el día `2020-10-12`, en las seis permutaciones (evidencia en `/private/tmp/claude-501/r029-review2/chains.log`). El día sin offset no tiene instante. `compareInstants` cae al respaldo sin offset, que compara `12T23:59` con `12T18:00` como si estuvieran en el mismo offset, y elige el día.

**Diagnóstico del orquestador:** cada ajuste del orden o del alto en una lista con un DateTime más grueso que la hora sin offset rompe algún caso que main resolvía. Sin el offset de la evaluación no hay regla consistente para esos valores. Se consulta al usuario antes de la ronda 3, que es la última.

`make check` del estado anterior a la ronda 2 (01-12): verde, 3356 s, 768 mutaciones atrapadas, sin sobrevivientes ni anclajes sin aplicar (`scratchpad/r029/check2.log`).

### Decisión del usuario (01-12-2026): igual que main cuando hay un valor sin instante

Si alguna cota de la lista es un DateTime más grueso que la hora sin offset (escrito o por defecto), `collapse` se comporta exactamente como en main: el orden con `lowboundaryOf`/`highboundaryOf` y `greaterHigh` que, ante un error, conserva el alto del primero. En los demás casos, cada valor tiene un instante y rigen las reglas del 029 (orden por instante con respaldo, el alto que llega más lejos). Así, por construcción, ninguna lista queda peor que en main; las listas mixtas quedan en el 1c56 tal como están en main.

## Implementación de la decisión del 01-12 (igual que main cuando hay un valor sin instante)

**Código (`funcs/interval_collapse.go`).** `IntervalCollapse` decide una vez por llamada, sobre toda la lista, un `collapseOrder{legacy bool}`: es `legacy` si alguna cota (bajo o alto de cualquier intervalo) es un DateTime más grueso que la hora sin offset, ni escrito ni por defecto (`EffectiveOffset` no ok). Los comparadores pasan a ser métodos suyos: `lowLess`, `highLess`, `greaterHigh` y `compare` (sustituye a `compareInstants`; `earliestOf` y `latestOf` se fusionan en `complete(v, boundary)`).
- Lista `legacy`: el orden usa `lowboundaryOf`/`highboundaryOf` (sin offset) y `greaterHigh` conserva el alto del primero cuando `compareVals` da error: exactamente main.
- Lista sin ese valor: orden por instante (`LowBoundary`/`HighBoundary` con el offset de la evaluación, con el respaldo sin offset) y, ante altos indecidibles, gana el que llega más lejos (reglas del 029, sin cambio).
- El comentario de `collapseOrder` explica por qué: sin el offset de la evaluación el valor no tiene instante, y cada regla probada alrededor de él rompió un caso que main resolvía bien (rondas 1 y 2 del review).

**Tests (`engine_collapse_offset_test.go`, `engine_collapse_unplaced_test.go`).** Las respuestas de main salieron de un worktree de main (6dc57e0) y se registran como literales; la decisión las vuelve el contrato de esas listas.
- `TestCollapseKeepsMainsAnswerForTheChainOfRound2`: la cadena de la ronda 2, seis permutaciones y dos offsets, igual a main (`{Interval[2020-10-01T00:00:00Z, 2020-10-12T18:00:00-12:00]}`), y el fin comprobado por instantes (2020-10-13T06:00Z, el último de los tres altos).
- `TestCollapseTakesTheHighThatReachesFurther` (caso +14:00/día de la ronda 1): igual a main, que era correcto; cobertura por instantes sin cambio.
- `TestCollapseKeepsMainsAnswerForTheDayAmongHours`: la lista del hallazgo 3 con el día en lugar de horas, seis órdenes y dos offsets, con las respuestas de main (algunas pierden un intervalo; es el 1c56).
- `TestCollapseOrdersTheEndsOfIntervalsThatStartTogether` y `TestCollapseTakesTheHighThatReachesFurtherWithNoUnplacedValue` (nuevos): las reglas del 029 sobre listas sin valor sin instante (el segundo usa `@2020-10-10T10+05:30` contra `@2020-10-10T05Z`, que no se ordenan como están escritos).
- `TestCollapseWhatBacklog1c56Leaves`: la línea BACD y D11 pasan a la respuesta de main (D11: `{Interval[2020-10-09T10:00:00, 2020-10-10T01:00:00]}` en ambos offsets; a -03:00 no cubre el inicio del segundo intervalo, que el 1c56 deja).
- `TestCollapseWithAnUnplacedCoarseValueIsMains`: 300 listas por offset (-03:00 y +05:30; semilla 20261201; de 2 a 4 intervalos, una cota gruesa sin offset, per omitido, hora, minuto o 2 días) contra `testdata/collapses/unplaced-main.tsv`, las respuestas de main. Se regenera con `scripts/collapse-unplaced-main.sh [ref]`, que corre el mismo test en un worktree de main con `UNPLACED_MAIN_WRITE` y lo borra. Medido: 600 listas, 49 no evalúan (intervalo inválido, error igual en ambos).

**Snapshots y oráculo.** `go test -run TestAnswersMatchTheSnapshots . -update-snapshots`: **ninguna fila cambia** (las 961 respuestas de `collapses` y los otros ocho corpus quedan idénticos; ninguna lista del área mezcla un valor sin instante con valores que sí lo tienen de modo que 029 y main difieran). Contra main, las 80 filas que difieren no tienen ningún DateTime grueso sin offset (comprobado por patrón sobre la expresión). `scripts/collapses-area.py` modela la guarda por su cuenta: una lista con un DateTime más grueso que la hora sin offset conserva el alto del primero, y el oráculo declina la lista que además trae un valor sin offset a la hora o más fino (el área no tiene ninguna). `oracle.tsv` regenerado: idéntico; `--verdicts`: Java 359 deliberadas y 300 defectos, cql-execution 351 y 254, 0 sin explicar, `collapses.divergences.tsv` sin cambio. `TestTheCollapsesAreTheirOracle`, `TestAnswersMatchTheReferences` y `TestTheDivergencesAreConsistent` pasan.

**Mutaciones.** `029-collapse-offset.sh`: agregadas «la guarda se quita» y «la guarda siempre activa», y «una lista legacy toma el alto que llega más lejos»; reescritas las que nombraban `earliestOf`/`latestOf`/`compareInstants`. 13 de 13 atrapadas (la ronda 3 corrigió el conteo, que decía 14). `027-collapse-per.sh`: cuatro patrones actualizados a los métodos nuevos (ver resultado abajo).

**Validación.** Diferencial contra main (6dc57e0) por snapshots: sin filas nuevas que difieran; volcado eCQM (3345 líneas): idéntico a main. `gofmt -l` limpio; `golangci-lint` v2.15.0: 0 hallazgos. Resultados finales de `go test ./...` y de la mutación 027 abajo.

**Resultados finales (01-12).** `go test -count=1 ./...`: los 12 paquetes en verde. `027-collapse-per.sh`: 29 de 29 atrapadas. `029-collapse-offset.sh`: 13 de 13. `make check` (con `-race` y las zonas) lo corre el orquestador.

## Code review, ronda 3

Codex se quedó sin cuota (vuelve el 04-12 a las 10:04) y la ronda no corrió. El 01-12 el usuario eligió un revisor Opus independiente, como en el 028.

Ronda 3 (Opus independiente, 01-12-2026): **convergió**, sin hallazgos de severidad media o mayor. Evidencia en `/private/tmp/claude-501/r029-review3` (`zz_probe_test.go`, `out-*.tsv`, `cls2.py`; main en `mainwt/`, 6dc57e0).
- Listas con un DateTime más grueso que la hora sin offset: 5.709 de 12.000, a -12:00, -03:00, +05:30 y +14:00, cada una en tres órdenes. 0 diferencias con main.
- Las demás: 6.291 al azar más 12.000 armadas para empates. Main pierde un intervalo en 2.949 listas donde el cambio no pierde ninguno. El cambio quita la dependencia del orden en 1.323. Las 2 regresiones aparentes no son reales: una es `included in` con un bajo abierto más grueso que su alto, que da false en los dos árboles (va al backlog como 1c57); la otra es la misma respuesta escrita con otro offset, que da `=` true.
- `unplaced-main.tsv` se regenera igual byte a byte en main. `TestCollapseWithAnUnplacedCoarseValueIsMains` atrapa la guarda quitada y cuatro mutantes más. `029-collapse-offset.sh` atrapa todo.
- Hallazgos bajos, a corregir:
  1. el plan dice 14 mutaciones y son 13, y dos nombres todavía mencionan `earliestOf`/`latestOf`;
  2. faltan los comentarios de `newCollapseOrder` y `boundaryFn`, y el de `greaterHigh` cuenta la historia en vez de la regla;
  3. un intervalo grueso sin relación con el resto vuelve la lista al comportamiento de main, y con él la pérdida del 1c54 (se registra en el 1c56).

Bajos de la ronda 3 corregidos (01-12): los comentarios de `greaterHigh`, `newCollapseOrder` y `boundaryFn` dicen la regla; dos mutaciones renombradas (`lowLess`/`highLess`); conteo corregido a 13. `029-collapse-offset.sh`: 13 de 13 atrapadas (`scratchpad/r029/mut029-final.log`). El hallazgo 5 queda en el backlog 1c56 y `included in` con un bajo abierto grueso, como 1c57.

## Cierre (01-12-2026)

- `make check` verde sobre el árbol final: 3516 s, 771 mutaciones atrapadas, ninguna sobreviviente ni anclaje sin aplicar (`scratchpad/r029/check4.log`).
- Qué cambia: `collapse` ordena y elige el alto por el instante que el offset de la evaluación da a los DateTime sin offset escrito (`ToDateTime`, `DateTime(...)`, FHIR), y entre dos altos que no se ordenan como están escritos gana el que llega más lejos. Una lista con un DateTime más grueso que la hora sin offset se comporta exactamente como main.
- Evidencia: tests de `engine_collapse_offset_test.go` y `engine_collapse_unplaced_test.go` (600 listas iguales a main), bloque nuevo del área `collapses` con su oráculo, divergencias clasificadas con evidencia de extremos, mutaciones 029 (13/13) y 027 (29/29), eCQM igual a main.
- Review: ronda 1 y 2 (Codex) no convergieron y se resolvieron por decisiones del usuario del 01-12; ronda 3 (Opus independiente, Codex sin cuota) convergió.
- Pendiente: backlog 1c55, 1c56 y 1c57. Sin commit ni PR.
