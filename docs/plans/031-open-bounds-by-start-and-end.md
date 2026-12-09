# 031: `includes`, `included in`, `during`, `starts` y `ends` comparan el inicio y el fin de cada intervalo, no sus límites escritos

Incremento 031 de gofhir/cql. Sale del backlog 1c57 (029, ronda 3 del review). Rama `fix/included-in-coarse-open-low`, desde main `acff106`.

## Revisión previa (07-12-2026)

**Especificación.** CQL 1.5.3, Appendix B (https://cql.hl7.org/N1A/09-b-cqlreference.html):
- *Includes*: "if the starting point of the first interval is less than or equal to the starting point of the second interval, and the ending point of the first interval is greater than or equal to the ending point of the second interval. [...] This operator uses the semantics described in the Start and End operators to determine interval boundaries."
- *Properly Includes*: lo mismo, "and they are not the same interval".
- *Included In*, *Properly Included In* y `during`: los mismos operadores con los argumentos al revés.
- *Starts*: "if the starting point of the first is equal to the starting point of the second interval and the ending point of the first interval is less than or equal to the ending point of the second interval. This operator uses the semantics described in the Start and End operators".
- *Ends*: "if the starting point of the first interval is greater than or equal to the starting point of the second, and the ending point of the first interval is equal to the ending point of the second", con la misma remisión.
- *Except*: "if the second argument is properly contained within the first and does not start or end it, this operator returns null".
- *Start*: el de un límite abierto es su sucesor; *End*, el predecesor.

**`gofhir/server`.** No implementa CQL; usa esta librería.

**Sondas.** Están en `scratchpad/r031`. Se corrieron en el motor (main acff106), en Java 5.8.0 y en cql-execution 3.3.2, a -03:00 y a +05:30.
- `in/probe031.cql`: 89 expresiones. Veinte pares de intervalo interior y exterior, de Integer, Decimal, Date, DateTime (a la hora y al segundo, mezclados, a +05:30) y Time, con `included in`, `includes` y `during`, más `included in hour/minute/second of`.
- `b2/`: 127 expresiones con `=`, `~`, `properly`, `starts`, `ends`, `overlaps`, `union`, `intersect`, `except`, `meets`, `collapse`, `width`, `before` y `same or after`.
- `b3/`: 21 expresiones con `properly`, límites null y límites del tipo.

Tablas en `table.tsv`, `b2/table.tsv` y `b3/table.tsv`.

**Hallazgos.**
1. **`includes`, `included in` y `during` sin precisión dan false con un límite abierto del intervalo interior** cuyo sucesor o predecesor es el límite del exterior. Pasa en todos los tipos de punto.
   - `Interval(4, 9] included in Interval[5, 9]`: el motor da false; Java y cql-execution dan true.
   - Lo mismo con `Interval[5, 10)`, `Interval(4.0, 9.0]` contra `[4.00000001, 9.0]`, `Interval(@2020-01-04, …]`, `Interval(@…T04Z, …]`, `Interval(@T04, …]` y `Interval(@…T04:59:59Z, …]`.
   - Las dos referencias coinciden contra el motor en 33 expresiones a cada offset.
2. **El caso del 1c57 es el mismo defecto, con precisiones mezcladas.**
   - `Interval(@…T04Z, @…T09:00:00Z] included in Interval[@…T05Z, @…T09:00:00Z]`: el inicio del interior es 05Z a la hora e iguala al exterior, así que da true. El motor da false; las referencias, true.
   - Contra `Interval[@…T05:00:00Z, …]`, el inicio 05Z a la hora frente a 05:00:00Z no se decide, y las dos referencias dan null. El motor da false.
3. **`properly includes`, `properly included in` y `properly during` heredan el defecto.** `Interval[5, 9] properly includes Interval(4, 8]` da false, y las referencias dan true.
4. **`starts` y `ends` comparan los límites escritos.** `Interval(4, 9] starts Interval[5, 12]` da false.
   - Java da true, lo que dice la especificación.
   - cql-execution da false: compara los límites escritos, igual que el motor. Es un defecto de esa referencia.
5. **`except` devuelve un intervalo vacío en vez de null.** `Interval(4, 9] except Interval[5, 9]` da `(4, 4]`, y las dos referencias dan null. Pasa porque `except` pregunta antes por `Includes`.
6. **Lo que ya funciona:**
   - Las variantes con precisión (`included in hour of`), porque `intervalIncludesAtPrecision` compara `effectiveStart`/`effectiveEnd` (plan 025).
   - `=`, `overlaps`, `meets`, `before`, `same or after`, `union`, `intersect` y `collapse` coinciden con las referencias en las sondas.
   - `~` coincide con Java (true); cql-execution da false.

**Causa.**
- `types.Interval.Includes` llama a `containsBound`, que compara el límite escrito del interior con el del exterior. Solo considera el límite abierto cuando son iguales. Un límite abierto menor que el cerrado del exterior, pero cuyo sucesor lo iguala, da false.
- `funcs.Starts` y `funcs.Ends` comparan `Low` y `High` como están escritos, sin mirar si son abiertos.

## Alcance

1. **`Includes` sin precisión compara puntos.** Con los dos límites no null, compara el inicio del exterior con el inicio del interior, y el fin del interior con el fin del exterior. Los inicios y fines son los de Start y End: el sucesor del límite abierto bajo y el predecesor del alto, a la precisión del límite.
   - Cubre `includes`, `included in`, `during`, sus formas `properly` y el `except` que pregunta por `Includes`.
   - Un límite null conserva la regla actual (ver Fuera).
   - Si el sucesor o el predecesor no existe en el límite del tipo, `Start` y `End` fallan (una decisión anterior) y se conserva la comparación actual. Es una no conformidad conocida y queda documentada: CQL 1.5.3, Successor, dice "If the argument is already the maximum value for the type, a null is returned". Solo se alcanza donde el sucesor falla de verdad: Long en su máximo, y Time, Date y DateTime al final de su rango con precisiones mezcladas, como `Interval(@T23, @T23:59]`. El sucesor de un Integer no falla en 2^31 (`types/successor.go` controla el rango de 64 bits; el de Integer se controla en `eval/integer_range.go`). Para un intervalo válido de Integer no se llega, porque un bajo abierto en el máximo deja el intervalo vacío y se rechaza al construirlo. Se documenta, y los tests y la mutación del respaldo usan los casos alcanzables (ronda 2, hallazgo 4).
2. **`Starts` y `Ends` sin precisión comparan inicio y fin de la misma forma.**
3. **Cada comparación se evalúa por separado, y los resultados se combinan con el And de tres valores** (CQL 1.5.3, And): una indecidible y otra false dan false. Hoy `Includes`, `Starts` y `Ends` cortan en la primera comparación indecidible y dan null (ronda 1, hallazgo 1). Se aplica a `includes`, `included in`, `during`, `properly`, `starts` y `ends`.
4. **`except` decide con el inicio y el fin, y arma lo que queda a partir de ellos.** El nuevo límite de lo que queda sale del límite del sustraendo y respeta si ese límite era abierto o cerrado. Hoy `Interval[1, 9] except Interval[1, 8)` da `[9, 9]` y `Interval[1, 9] except Interval(2, 9]` da `[1, 1]`; las dos referencias dan `[8, 9]` y `[1, 2]`. `Interval[1.0, 9.0] except Interval[1.0, 8.0)` da `[8.00000001, 9.0]`, y Java da `[8.0, 9.0]` (`b5`, ronda 2, hallazgo 1). Además de eso: Las comparaciones de `IntervalExcept` (`funcs/interval.go`) que eligen qué parte queda usan el inicio y el fin, no los límites escritos. `Interval(4, 9] except Interval[5, 8]` da `[9, 9]`, como en Java; el motor da null (ronda 1, hallazgo 4).
5. **Caminos que cambian y se testean:**
   - llamadores directos de `Interval.Includes`: `IntervalIncludes` e `IntervalExcept` en `funcs/interval.go`, `IntervalProperlyIncludes` en `funcs/interval_set.go`, y en `eval/evaluator.go` el `within`/`occurs within` de intervalo, `TimingIncludes` y `TimingIncludedIn`;
   - indirectos: `IntervalIncludedIn`, `During` y `TimingWithin`;
   - `starts`/`ends` con precisión ya dan lo mismo que Java (`b4` D16, D17) y se fijan con tests de regresión.
6. **El resultado indecidible sigue siendo null.** Con precisiones mezcladas, comparar 05Z a la hora con 05:00:00Z queda indecidible: `UndecidableComparison` da null, igual que hoy en las comparaciones de límites.

## Fuera

- **Un límite abierto en null** (G3j: "un límite abierto en null da false y no null").
  - `Interval[5, 9] includes Interval(null, 9]` da false en el motor y null en Java 5.8.0 y en cql-execution (`b3` D10 y D12). G3j decía "Java también", pero eso era con 3.26.0.
  - Se actualiza G3j en el backlog y queda para su propio incremento.
- Las variantes con precisión, que ya están bien.
- `~` entre intervalos equivalentes (cql-execution da false).
- `properly includes` de un punto (1c52).
- **Un límite cerrado en null** (G3i). `Interval[-2147483648, 9] includes Interval[null, 9]` da false, y Java 5.8.0 y cql-execution dan true (`b4` D9). Se actualiza G3i.
- **Segundos contra milisegundos** (nuevo 1c59).
  - CQL 1.5.3, DateTime: "seconds and milliseconds are combined and represented as a Decimal for the purposes of comparison [...] When milliseconds are null, they are combined as .0". Según eso, `@T00:00:00 = @T00:00:00.000` da true.
  - El motor y Java dan null. cql-execution da true en `=` y null en `<` (`b4` D4, D5, D18, D19, D22).
  - El defecto es del comparador, no de este incremento. El área no genera esas mezclas.
- **El paso del sucesor de una Quantity** (nuevo 1c60).
  - CQL 1.5.3, Successor: "adding 1 if the quantity is an integer, and the minimum precision value for the Decimal type if the quantity is a decimal".
  - El motor suma siempre 10^-8, igual que Java (`b4`: D11 false, D12 true). cql-execution suma 1 a `4 'mg'`.
  - Hay que decidir qué es una Quantity entera. Este incremento no cambia el sucesor.
- El marco de evaluación en `Starts`/`Ends`: usan `compareVals` y no `CompareTemporal` con el marco. No se toca; solo cambia qué punto se compara.

## Tests y datos

**Tests a mano.** Van en `engine_open_bounds_test.go`, cada uno con la cita de la especificación (Includes, Starts, Ends, Except, Start, End):
- los hallazgos 1 a 5, en los dos órdenes de los operadores simétricos;
- el 1c57 exacto;
- los límites del tipo, `Interval(4, 2147483647)` y `Interval(-2147483648, 9]`;
- un exterior abierto contra un interior cerrado.

**Área nueva de snapshot `openbounds`.** La genera `scripts/openbounds-area.py`, con un oráculo independiente: un modelo de puntos que no usa el motor. Son cientos de filas:
- **Tipos:**
  - Integer, Long (con sus extremos) y Decimal, con el sucesor de 10^-8.
  - Quantity con unidad: valores enteros y decimales, y unidades compatibles distintas (`g` y `mg`). El área solo genera filas en que sumar 1 o 10^-8 al límite abierto da la misma respuesta, así que el oráculo no adopta ningún paso. Las filas en que el paso decide son tests a mano que fijan el comportamiento actual como pérdida conocida del 1c60, no como esperado normativo (ronda 2, hallazgo 3).
  - Date al año, mes y día.
  - DateTime a la hora, minuto, segundo y milisegundo, con offsets Z, -03:00, +05:30 y +14:00, y sin offset.
  - Time.
- **Combinaciones:** cada apertura de cada límite, en los dos intervalos; límites a un paso, iguales, a dos pasos y cruzados.
- **Operadores:** `includes`, `included in`, `during`, `properly includes`, `properly included in`, `starts`, `ends` y `except`.
- **Precisiones mezcladas:** el modelo compara campo a campo hasta la precisión común, después de llevar los dos valores al mismo offset, y da null si son iguales hasta ahí. Las de DateTime se limitan a offsets de horas enteras.
- **Offsets fraccionarios**, a la misma precisión y también a la hora:
  - El oráculo sigue la regla del 025: una hora cortada por media hora es un lapso, y dos lapsos que se solapan no se ordenan (null).
  - Java compara instantes y da true en `Interval(@…T09+05:30, …] included in Interval[@…T05Z, …]` (`b4` D10). Esas filas se clasifican como deliberadas por el plan 025.
- **DateTime sin offset:** literal y parámetro, a -03:00 y a +05:30, incluidos los que cruzan la medianoche al llevarlos al offset.
- **Sin mezclas de segundos con milisegundos** (1c59).
- **Un extremo indecidible con el otro false, true o null**, en `includes`, `starts`, `ends` y `properly`.
- **`except` parcial por cada extremo**, con el límite abierto en el sustraendo y en el minuendo.
- El área se evalúa a -03:00, y un bloque a +05:30 con el mecanismo `offsets=` de `scripts/references.sh`.

**Tests a mano, además:**
- `within`/`occurs within` de intervalo, con el esperado sacado de la especificación (Within), porque ninguna referencia las traduce;
- `starts`/`ends` con precisión;
- los extremos de Integer y Long;
- `@T23` abierto.

**Tablas de comparación.** Se generan desde el JSON tipado: las listas y los intervalos se comparan como valores, y un error se distingue de un null. Un intervalo se compara por su inicio y su fin (Start/End), no por su forma escrita: `[9, 9]` y `(8, 9]` de Integer son el mismo, también dentro de una lista. El clasificador marca esas filas como deliberadas, del tipo «el mismo intervalo, escrito de otra forma», y una mutación con un extremo de verdad distinto prueba que se detecta (ronda 2, hallazgo 2). La tabla de las sondas del paso 1 confundía una lista con null (ronda 1, hallazgo 8). Que las dos referencias discrepen entre sí no prueba nada: la clasificación cita la especificación.

**Referencias.** Java 5.8.0 y cql-execution. Cada divergencia se clasifica con su evidencia; ninguna queda sin explicar. Las de `starts`/`ends` en cql-execution se clasifican como defecto de la referencia, con la evaluación directa de una sonda.

**Diferencial contra main.** Todas las áreas existentes y el volcado eCQM. Cada fila que cambie se lista y se clasifica: arreglo con evidencia de las referencias, o regresión.

**Mutaciones** (`scripts/mutations/031-open-bounds.sh`):
- volver a la comparación de los límites escritos;
- normalizar solo el bajo o solo el alto;
- no normalizar el exterior;
- `Starts` o `Ends` sin normalizar;
- quitar el respaldo del límite del tipo;
- un indecidible que dé false;
- volver a cortar en la primera comparación indecidible (`Includes`, `Starts`, `Ends`);
- cada comparación de `except` con el límite escrito;
- `except` que corre un paso un límite que ya excluía (`[1, 9] except [1, 8)`, `[1, 9] except (2, 9]`);
- la comparación de intervalos del clasificador por su forma escrita;
- el paso de Long o de Decimal equivocado;
- en el oráculo: los lapsos del 025, el offset de la evaluación para un DateTime sin offset, y la lectura del JSON tipado (lista, intervalo, error);
- mutaciones del oráculo y del área.

Además, todas las mutaciones anteriores (`make check`).

## Criterio de salida

1. Tests a mano y área `openbounds`: ninguna fila en que Java y cql-execution coincidan contra el motor, salvo las clasificadas con evidencia.
2. Diferencial contra main: sin regresiones; cada cambio, explicado.
3. Las mutaciones del 031 se detectan todas, y las demás siguen detectándose.
4. `make check` en verde.

## Excepciones a la regla 5 y dependencias

Ninguna excepción y ninguna dependencia nueva.

## Ronda adversarial

### Ronda 1 (Codex, 07-12-2026)

Codex dejó 8 hallazgos, con su evidencia en `/private/tmp/claude-501/r031-plan/review031-evidence.txt`. Cada uno se verificó contra Java 5.8.0, cql-execution y la especificación con 27 sondas (`scratchpad/r031/b4`).

1. **Alto, aceptado.** Cada comparación se evalúa por separado, y se combinan con el And de tres valores.
   - Ejemplo: `Interval[@2020, @2022] starts Interval[@2020-01, @2021]`. El fin 2022 ≤ 2021 es false, así que el resultado es false (Java da false), aunque la comparación de inicios no se decida. El motor da null.
   - Alcance 3.
2. **Alto, aceptado en parte.** La especificación combina segundos y milisegundos como un Decimal.
   - El motor y Java dan null en `@T00:00:00 = @T00:00:00.000` y en `<`; cql-execution también da null en `<`. Es un defecto previo del comparador.
   - Va al backlog como 1c59. El área no genera esas mezclas, así que el oráculo no codifica ese defecto.
3. **Alto, aceptado en parte.**
   - El null cerrado es G3i y queda fuera. Las referencias ahora dan true (`b4` D9), y se anota en G3i.
   - El respaldo en el límite del tipo queda como no conformidad documentada, con el texto de Successor de 1.5.3, un test de desborde real y una mutación (alcance 1).
   - Sacar el respaldo cambiaría `Start`/`End`, que fallan a propósito en el límite (decisión anterior). Ese es otro frente.
4. **Alto, aceptado.** `except` decide con el inicio y el fin (alcance 4).
   - `Interval(4, 9] except Interval[5, 8]` da `[9, 9]` en Java y null en el motor.
   - `Interval(4.0, 9.0] except Interval[4.00000001, 8.0]` da `[8.00000001, 9.0]` en Java.
5. **Medio, aceptado.**
   - Los caminos que cambian quedan listados en el alcance 5.
   - Ninguna referencia traduce `within` ni `occurs within` de intervalo; sus tests salen de la especificación.
   - `starts`/`ends` con precisión ya dan lo mismo que Java (D16, D17); se fijan con tests de regresión.
6. **Medio, aceptado.**
   - Long tiene el mismo defecto: `Interval[4L, 9L] includes Interval(3L, 9L]` da false en el motor y true en Java.
   - Quantity también: `Interval(4 'mg', 9 'mg'] included in Interval[4.00000001 'mg', 9 'mg']` da false en el motor y true en las dos referencias.
   - El área incluye Long y Quantity. El paso del sucesor de una Quantity entera va al 1c60.
7. **Medio, aceptado.**
   - Los offsets fraccionarios siguen la política del 025.
   - Los DateTime sin offset se prueban como literal y como parámetro. Un parámetro sin offset da false en el motor y true en las referencias: es el mismo defecto (D21, evaluado con su parámetro).
8. **Medio, aceptado.** Las tablas se generan desde el JSON tipado.

### Ronda 2 (Codex, 07-12-2026)

Codex dejó 1 hallazgo alto y 3 medios; no convergió. Su evidencia está en `/private/tmp/claude-501/r031-plan/review031-round2-evidence.txt`. Los cuatro se verificaron y se aceptan.

1. **Alto, aceptado.** `except` arma mal lo que queda cuando el sustraendo tiene un límite abierto.
   - `Interval[1, 9] except Interval[1, 8)` da `[9, 9]`, y Java y cql-execution dan `[8, 9]`.
   - `Interval[1, 9] except Interval(2, 9]` da `[1, 1]`, y las dos referencias dan `[1, 2]`.
   - Con Date pasa lo mismo, y con Decimal el motor da `[8.00000001, 9.0]` donde Java da `[8.0, 9.0]` (`scratchpad/r031/b5`).
   - Cambia el alcance 4.
2. **Medio, aceptado.** Comparación semántica de intervalos en el clasificador, con su mutación.
3. **Medio, aceptado.** La Quantity del área se limita a filas donde el paso no decide; las demás quedan como pérdida conocida del 1c60.
4. **Medio, aceptado.** El respaldo del límite del tipo solo se alcanza en Long, Time, Date y DateTime. El límite de Integer no lo controla el sucesor. Queda documentado, y los tests usan casos alcanzables.

### Ronda 3 (Codex, 07-12-2026): convergió

Codex revisó que los cuatro cambios de la ronda 2 estén en el plan y se sostengan, en particular la regla de `except` para los dos extremos, con límites abiertos y cerrados, con precisiones mezcladas y con el null cuando el sustraendo queda propiamente adentro. Respondió «converged», sin hallazgos de severidad media o mayor.

## Aprobación del usuario

Aprobado el 07-12-2026, sin cambios.


## Implementación (07-12-2026)

Lo hecho, en el orden del plan.

- **Código.** `types/interval.go`: `Includes` compara el punto de inicio y el de fin (`includesLow`, `includesHigh`) y combina los dos con `AndOfComparisons` (el false gana al null); `StartPoints` y `EndPoints` dan los puntos, o los límites escritos donde el sucesor o el predecesor no existe (el no-conformidad documentada). `funcs/timing_advanced.go`: `starts` y `ends` por esos puntos. `funcs/interval.go`: `except` compara los puntos del sustraendo y toma el límite abierto sin avanzarlo.
- **Pruebas a mano** (`engine_open_bounds_test.go`, 11 pruebas con cita de la especificación). Sobre el código sin tocar fallaron 10 de las 11 (unas 260 líneas); la que pasa son las filas del límite del tipo, que ya daban lo escrito. Con el cambio pasan las 11.
- **Áreas con oráculo independiente** (`scripts/openbounds-area.py`, semilla 31): `openbounds` (1582 filas, offset -03:00) y `openboundsoffset` (569 filas, +05:30). Integer, Long, Decimal, Quantity, Date, DateTime (con y sin offset, parámetros) y Time. `TestTheOpenBoundsAreTheirOracle` las compara con el motor: coinciden todas.
- **Referencias.** `scripts/references.sh write` (dos corridas idénticas). Divergencias: `openbounds` 203 (45 de Java deliberadas; 44 de cql-execution deliberadas y 114 defectos suyos) y `openboundsoffset` 186 (61 + 2 de Java y 101 + 22 de cql-execution). Ninguna sin explicar (`--verdicts`). Las deliberadas son: el mismo intervalo escrito de otro modo (se compara por Start/End, no por la forma), la hora cortada por un offset fraccionario (plan 025) y el par con offsets distintos leído en el offset de la evaluación (plan 024). Los defectos de cql-execution: Long como double, Long sin sucesor, inclusión y `except` de Long equivocados aun con límites cerrados (medido con cql-execution 3.3.2: `Interval[9L, 21L] includes Interval[10L, 20L]` da false), Decimal y Quantity enteros con paso 1, `starts`/`ends`/`includes` por los límites escritos y null de precisiones distintas que el coarser ordena. Java: `InvalidInterval` y `UndefinedResult` en precisiones mezcladas, y en dos filas de `openboundsoffset` una respuesta que lee los límites escritos.
- **Diferencial contra main** (todos los `*.answers.tsv` y el volcado eCQM). El volcado eCQM queda idéntico (3345 líneas). Cambian cinco filas y todas son correcciones: `limits` D83 (`except` del mayor Decimal: ahora `[max, max]`, como Java; el defecto propio pasa a defecto de cql-execution) y `mixeddates` D29, D31, D1124 y D1126 (un intervalo DateTime contra un punto Date o DateTime: de null a false por el And de tres valores; las referencias rechazan la expresión y siguen siendo defecto propio de sema, plan 019). Ninguna regresión.
- **Mutaciones.** `scripts/mutations/031-open-bounds.sh`: 32 mutaciones, las 32 detectadas (30 del motor, del oráculo y del área, más 2 del clasificador de veredictos). Para cerrar tres supervivientes se agregaron filas a mano (`starts` por el fin, el límite del tipo con un solo lado sin sucesor, `except` por el fin). Se repitieron 023, 024, 025, 026, 027 y 029: todas detectadas; la 024 tenía un ancla de `references.sh` que este plan cambió y se actualizó.
- **Comprobaciones.** `go test -count=1 ./...` verde (49 s, 810 MB de RSS máximo en toda la suite). Lo agregado por este plan (pruebas a mano, oráculo, las dos áreas contra instantáneas y contra referencias) tarda 4 s con 207 MB de RSS. `golangci-lint` v2.15.0 sin hallazgos y `gofmt -l` vacío.

Desviaciones del plan:

- Las áreas excluyen las filas con segundos junto a milisegundos (DateTime y Time): son el backlog 1c59 y ni el motor ni Java las leen por la precisión de CQL; no se generan para no inventar un veredicto.
- Los pasos de Quantity entero (1c60) quedan caracterizados, no corregidos, y las áreas solo traen filas donde el paso 1 y el 1e-8 coinciden.
- `except` con límites null (G3i/G3j) sigue como estaba.
- Las filas deliberadas citan este plan, que las nombra abajo; el veredicto cita además el 024 y el 025 por su número, sin ruta, porque son ellos los que decidieron la regla.

Filas de `openbounds` que este plan nombra:

D47, D171, D213, D261, D279, D281, D317, D349, D370, D382, D396, D415, D561, D578, D593, D597, D617, D637, D651, D665, D676, D760, D807, D811, D815, D869, D873, D881, D893, D1270, D1331, D1332, D1406, D1408, D1412, D1420, D1421, D1427, D1433, D1457, D1458, D1459, D1462, D1481, D1482, D1483, D1490, D1494, D1496, D1497, D1498, D1499, D1501, D1502, D1554, D1583, D1584, D1588, D1599, D1603, D1604, D1606, D1608, D1610, D1613, D1614, D1620, D1621, D1623, D1624, D1626, D1631, D1646, D1648, D1650, D1652, D1656, D1668, D1670, D1671, D1678, D1682, D1683, D1684, D1690, D1699, D1703, D1705, D1706, D1711, D1716, D1725, D1727, D1733, D1734, D1736, D1741, D1742, D1748, D1751, D1759, D1760, D1766, D1767, D1771, D1772, D1773, D1777, D1788, D1789, D1791, D1796, D1798, D1801, D1802, D1805, D1806, D1814, D1815, D1816, D1818, D1819, D1827, D1858, D1862, D1870, D1872, D1880, D1891, D1895, D1903, D1910, D1928, D1930, D1934, D1941, D1945, D1966, D1973, D1976, D1990, D2011, D2016, D2020, D2024, D2033, D2041, D2043, D2048, D2049, D2055, D2059, D2062, D2066, D2076, D2080, D2088, D2092, D2094, D2098, D2102, D2113, D2127, D2131, D2135, D2150, D2154, D2162, D2166, D2174, D2178, D2182, D2199, D2213, D2217, D2222.

Filas de `openboundsoffset` que este plan nombra:

D31, D35, D36, D37, D40, D84, D188, D189, D202, D203, D204, D206, D207, D211, D212, D213, D216, D235, D237, D238, D239, D240, D241, D242, D243, D248, D249, D250, D251, D252, D253, D254, D255, D256, D261, D262, D264, D266, D267, D268, D269, D271, D272, D278, D280, D281, D282, D283, D285, D290, D291, D293, D305, D306, D307, D308, D309, D404, D463, D508, D509, D510, D511, D542, D574, D575, D576, D577, D581, D586, D593, D598, D607, D611, D615, D617, D619, D621, D622, D626, D629, D631, D637, D638, D642, D646, D651, D659, D667, D669, D677, D681, D683, D688, D690, D695, D699, D703, D707, D712, D719, D723, D726, D740, D755, D758, D762, D772, D776, D780, D788, D793, D803, D810, D812, D817, D825, D828, D830, D842, D843.


## Code review

### Ronda 1 (Codex, 07-12-2026)

Copia en `/private/tmp/claude-501/r031-review`. Antes de la ronda: tests nuevos verdes, 10 de 12 fallan con el código de main, veredictos reproducidos (0 sin explicar) y 32 de 32 mutaciones del 031 atrapadas. Cada hallazgo verificado por mí:

1. **Alto, confirmado.** `Interval[@2021-01-01, @2025] except Interval(@2020, @2026]` da `error: temporal values are specified to different precisions` (main da null). Comparar `@2021` (sucesor de `@2020`) con `@2021-01-01` es indecidible y debe dar null (CQL 1.5.3, Less Or Equal). El generador del área excluye `except` con precisiones mezcladas, por eso no se vio. Se corrige, y el área agrega esas filas.
2. **Medio, confirmado.** La regla `overlapping` del clasificador (`scripts/openbounds-area.py`, `verdict`) explica sin mirar la respuesta de la referencia: con `error: injected unrelated failure` en D1408, `--verdicts` sigue con 0 sin explicar. Además, D1524 tiene cuatro offsets +14:00 iguales y se explica como «una hora cortada por media hora». La causa real es la precisión: el inicio de `(@…T22+14:00, …]` es la hora 23 contra `T23:00`, que es indecidible. Se corrige así: cada regla valida la respuesta de la referencia contra su modelo, y la de media hora exige offsets que corten la hora.
3. **Medio, confirmado.** Sobreviven tres mutaciones:
   - el respaldo de `EndPoints` con los operandos invertidos (testigo: `Interval[@0001, @0002] starts Interval[@0001, @0001-01)` = false);
   - febrero siempre de 28 días en el oráculo (el área no tiene ninguna fila de fin de febrero);
   - la igualdad de intervalos del clasificador que responde siempre true.

   Se agregan el testigo, filas de fin de febrero en año bisiesto y no bisiesto, y una autoprueba de la igualdad del clasificador. Las tres mutaciones entran a `031-open-bounds.sh`.
4. **Bajo, rechazado.** Pedía comentarios en español. Este repo los escribe en inglés por decisión del usuario, sin mezclar idiomas en un archivo; el encargo a Codex citó por error la convención genérica.

### Correcciones de la ronda 1

Solo los tres hallazgos confirmados; el 4 se rechazó. Sin commit.

1. **`except` con precisiones mezcladas (alto).** `funcs/interval.go`: una comparación indecidible (`UndecidableComparison`) al decidir la inclusión de `b` en `a`, el inicio o el fin da null, no el error; las otras comparaciones siguen igual. Pruebas a mano primero (`TestOpenBoundsExceptMixedPrecision`, 8 casos, y `TestOpenBoundsMixedPrecisionIsNeverAnError`, 12 operadores por 4 pares por 2 offsets): sobre el código sin corregir fallaban los dos (los 3 casos del encargo y el de hora contra minuto; el resto se agregó después para las dos ramas que la mutación mostró sin cubrir). `includes`, `included in`, `during`, `starts`, `ends`, `overlaps`, `meets` e `intersect` con precisiones mezcladas no daban error; `union` con límites abiertos de precisiones mezcladas sí, igual que en main, y queda fuera de este plan. El área agrega filas de `except` con precisiones mezcladas (generador propio con semilla 3101 al final, para que las filas anteriores no cambien de número: las 1582 y 569 de antes dan las mismas respuestas): `openbounds` pasa a 2223 filas y `openboundsoffset` a 848. Oráculo: `except_iv` ahora distingue null por indecidible de límite del tipo. Referencias regeneradas con `scripts/references.sh write` (dos corridas idénticas). El oráculo y el motor coinciden en todas.
   - Efecto en otras áreas: `mixeddates` D72, D73, D917 a D920, D1167 y D1168 pasan de error a null (el mismo mensaje de precisiones; `except` de DateTime contra Date promovido). Java lanza `UndefinedResult` o `InvalidInterval` y cql-execution da un intervalo: 9 divergencias nuevas, cerradas como defecto de la referencia en `mixeddates.divergences.tsv`; las 8 filas «own defect» de cql-execution que ese archivo tenía para ellas desaparecen (el motor ya coincide). El backlog 1c40 de `union` e `intersect` sigue.
2. **Clasificador (medio).** `scripts/openbounds-area.py`: cada regla valida la respuesta de la referencia contra lo que su explicación predice: `agrees` no explica jamás un error con un modelo de valores; la regla de la hora cortada exige que un offset no entero de horas corte una hora (`cut_by_offset`) y que el modelo de instantes dé la respuesta de la referencia; la de offsets distintos pasó a ser tres modelos (offset del operando izquierdo, del derecho, y `properly` por instantes) más dos de cql-execution medidos contra sus respuestas (+05:30 leído como +05:00, y como +04:30 en D201, D322, D324); la de Long de cql-execution pasó a modelos (Long ordenado por su texto, Long como double); la de «null de precisiones distintas» exige que el grueso ordene el par; Java en `except` con precisiones mezcladas, una regla por forma de respuesta. Autopruebas en cada `--verdicts`: la igualdad del clasificador y «una respuesta de error ajena no se explica» (dos filas por clase de explicación). Con `error: injected unrelated failure` en D1408 de Java ahora queda 1 sin explicar. `--verdicts` en las dos áreas: 0 sin explicar. Divergencias: `openbounds` 203 a 440 (Java: 136 deliberadas y 40 defectos; cql-execution: 125 y 139), `openboundsoffset` 186 a 303 (Java 102 y 11; cql-execution 115 y 75). Cambian de veredicto 50 filas ya existentes, todas de deliberada a defecto de la referencia: D1070 y D1168 de cql-execution (causa: precisión, no media hora), D1326, D1429, D1524 de cql-execution (compara los límites escritos; D1524 tiene cuatro offsets +14:00 iguales), D1497 de Java, y en `openboundsoffset` 44 filas (cql-execution lee el offset de la evaluación sin los minutos; D243, D509 y D510 de Java). Otras 73 cambian solo la evidencia. El plan nombra ahora las deliberadas que quedan: 176 de `openbounds` y 118 de `openboundsoffset` (listas arriba, regeneradas).
3. **Mutaciones sobrevivientes (medio).** (a) Testigo `Interval[@0001, @0002] starts Interval[@0001, @0001-01)` = false, más su espejo y el de `ends`, en `TestOpenBoundsStartsAndEnds`. (b) El área agrega filas de fin de febrero en 2020, 2000, 2019 y 1900 para Date y DateTime (`february_rows`). (c) Autoprueba de la igualdad del clasificador. `scripts/mutations/031-open-bounds.sh`: 42 mutaciones, las 42 detectadas (eran 32; entran las tres de este hallazgo, tres de `except` indecidible, una del oráculo de `except`, una del clasificador por cada regla tocada, y la de Long se rehízo porque la regla cambió). La mutación del clasificador que no miraba la respuesta del error y una de `except` indecidible sobrevivían en la primera corrida y se cerraron con dos casos a mano.
   - Comprobaciones: `go test -count=1 ./...` verde, `golangci-lint` v2.15.0 con 0 hallazgos y `gofmt -l` vacío. Diferencial contra main en las instantáneas existentes: solo cambian `limits` D83 y `mixeddates` D29, D31, D1124 y D1126 (ya contados en la implementación) y los 9 de `mixeddates` de arriba (error a null).

#### Verificación de las correcciones (07-12-2026)

- Las nueve filas de `mixeddates` que pasan de error a null (D72, D73, D917 a D920, D1167, D1168) son el mismo caso del hallazgo 1: un `except` entre Date y DateTime cuyos inicios no se pueden comparar. Se aceptan.
- D201, D322 y D324 de `openboundsoffset`: el modelo «+05:30 leído como +04:30» que dio la corrección no es una lectura medida de cql-execution. Sondeé cql-execution 3.3.2 a +05:30 (`scratchpad/r031/in/probe031.cql`):
  - `timezoneoffset from @2020-10-10T13:00` da 5, la misma pérdida de minutos que D36 de `fractionaloffset`;
  - a precisión de hora, ningún corrimiento simple explica todas sus respuestas.

  En las tres filas Java responde false, igual que el motor. Se reescribió la evidencia de `jsoffset2`: la clase se apoya en la pérdida de minutos medida, y el corrimiento de una hora queda declarado como un modelo ajustado a esas filas.

### Ronda 2 (Codex, 07-12-2026)

Antes de la ronda: mutaciones 023 a 031 todas atrapadas (031: 42 de 42) y `make check` en verde. Codex confirma que los hallazgos de la ronda 1 están corregidos. `except` sigue dando error con tipos que no se comparan (Integer contra String); las unidades que no convierten dan null por la guarda de `overlaps`, que ya existía. No encontró otros defectos nuevos.

1. **Medio, confirmado.** El clasificador aplicaba a Java modelos medidos en cql-execution. D509 de `openboundsoffset` (Java true, motor null) se explicaba con `jsoffset2`, que afirma que Java pierde los minutos del offset y responde como el motor; las dos cosas son falsas (D36 de `fractionaloffset`: Java da 5,5). La búsqueda de combinaciones tomaba la primera que coincidía (`rightoffset + jsoffset2`). **Corrección** (mía, acotada al hallazgo): `JS_ONLY = {longlex, double, jsoffset, jsoffset2, jsint, long, cut}` solo explica respuestas de cql-execution. Con eso solo cambia D509, que pasa a deliberada por la regla del plan 024 (`rightoffset + inclonly`); el plan ya la nombra. Ambas áreas quedan en 0 sin explicar. Nueva mutación «the classifier explains Java by a quirk of cql-execution»: 43 de 43 atrapadas.

Queda anotado, sin cambio: D201, D322 y D324 siguen con evidencia de modelo ajustado (`jsoffset2`), declarada como tal en su texto, y Java coincide con el motor en las tres.

### Ronda 3 (Codex, 07-12-2026): NO CONVERGIÓ

Antes de la ronda: mutaciones 023 a 031 todas atrapadas y `make check` en verde. Codex verificó que la corrección de la ronda 2 está bien, que D509 es consistente con Java y la regla del plan 024, y que el motor no tiene otros defectos.

1. **Medio, confirmado.** `written` (comparar por los límites escritos) solo se midió en cql-execution, y se sigue aplicando a Java. Si a D3 de `openbounds` (`Interval[11, 19) starts Interval(10, 20]`, Java true) se le inyecta una respuesta false en Java, queda explicada como «Java compara los límites escritos». Medido en la copia: con `written` en `JS_ONLY`, las dos áreas siguen en 0 sin explicar, y cinco filas de Java pasan de defecto de la referencia a deliberadas por las reglas de offset del plan 024: D1497 de `openbounds`, y D188, D189, D243 y D510 de `openboundsoffset`. El cambio es solo del clasificador, no del motor.

Tope de 3 rondas alcanzado: se consulta al usuario (07-12).

**Decisión del usuario (07-12-2026): corregir y cerrar sin cuarta ronda.** `written` se agregó a `JS_ONLY`. Las cinco filas de Java pasan a deliberadas, y D188, D189 y D510 se agregaron a la lista de filas que el plan nombra; las dos áreas quedan en 0 sin explicar. Con esto queda corregida la frase de «Implementación» que atribuía a Java, en dos filas de `openboundsoffset`, una respuesta que lee los límites escritos: esas respuestas las explican las reglas de offset del plan 024. Nueva mutación «the classifier explains Java by the bounds as written».

## Cierre (08-12-2026)

- Mutaciones 023 a 031, todas atrapadas (031: 44 de 44). `make check` en verde. Logs en `scratchpad/r031/verify4`.
- El review alcanzó el tope de 3 rondas; la tercera no convergió y se corrigió por decisión del usuario.
- Pendiente en el backlog: 1c59 (segundos contra milisegundos), 1c60 (sucesor de una Quantity entera), G3i/G3j (límites null), 1c40 (`union`/`intersect` con precisiones mezcladas) y el respaldo a los límites escritos en el límite del tipo (incumplimiento documentado).
- Sin commit ni PR hasta que el usuario lo pida.
