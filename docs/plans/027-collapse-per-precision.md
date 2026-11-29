# 027: `collapse … per` a la precisión de `per`

Rama `fix/collapse-per-precision`. Backlog: 1c51 (M2 del 024; `expand` lo cerró el 026, #183). Empezó el 17-11-2026.

## Revisión previa

**Especificación.** CQL 1.5.3, *Collapse* (https://cql.hl7.org/N1A/09-b-cqlreference.html#collapse):
- «sets of Date-, DateTime-, or Time-based intervals that are only defined to a particular precision will calculate meets and overlaps at that precision … unless the collapse precision is overridden with the per argument»;
- «The per argument determines the precision at which the collapse is computed»;
- «the per argument … partitions the value-space for the operation into units of size 'per', and the intervals will be collapsed aligning with those partitions. Note that the 'per' partitions start from the starting boundary of the first input interval, ordered»;
- «If the per argument is null, a per value will be constructed based on the coarsest precision of the boundaries of the intervals in the input set»;
- el pseudocódigo es informativo y no es consistente: compara `w1 < start of i[n]`, una cantidad de trozos contra un punto.

**El motor hoy** (`funcs/interval_set.go`, `collapseReaches`, #109): dos intervalos se juntan si se superponen, si se tocan, o si `sucesor(high) + per >= low`, a la precisión propia de cada límite. No trunca nada. Con eso:
- `per 1` sobre Integer no es lo mismo que omitir `per`, y la especificación dice que `per` omitido es una unidad de la precisión: `collapse { [1,3], [5,9] }` da dos intervalos y `… per 1` da uno;
- un límite más preciso que `per` no se lee a la precisión de `per`: `{ [10:00Z, 10:30Z], [11:59Z, 15:00Z] } per hour` da dos intervalos, y Java y cql-execution dan uno (r027b D30; también r027 D13, D27 Time y D43 sin offset).

**gofhir/server** (congelado) no implementa `collapse`: usa esta librería.

**Sondas** (`scratchpad/r027`, 44 casos, y `r027b`, 105 casos a -03:00; Java 5.4.0 y cql-execution 3.3.2). En r027b, 76 coinciden en las tres, en 26 las referencias no coinciden entre sí, y en 3 las dos referencias coinciden contra el motor. Modelos que explican cada referencia, medidos fila a fila:
- **cql-execution:** junta si la duración entera entre `high` y el `low` siguiente, en la unidad de `per`, es `<= per`. Integer: `low - high <= per`. Las horas cuentan horas enteras: `10:30` → `12:01` es 1 hora, y junta con `per hour`.
- **Java:** depende del tipo y del camino:
  - con una cantidad de 1 (`per 1`, `per day`, `per hour`), salvo Integer: se superponen o se tocan a esa precisión. `10:30` junta con `11:59` y no con `12:00`; `[01, 03]` y `[05, …] per day` quedan separados (r027b D59);
  - Integer, y Date con varios días (`per 2 days`): `sucesor(high) + per >= low`, como el motor;
  - DateTime con `per 2 hours`: `high + per > low`, estricto;
  - Date con `per month` o `per week`: solo junta si se superponen a esa precisión; un DateTime con `per month` usa aritmética. Date y DateTime se contradicen.
- **Decimal:** las tres coinciden en `low <= high + per`, sin truncar (`[1.0, 3.0], [4.5, 9.0] per 1` queda en dos).

## Plan (propuesta)

1. **`per` omitido es una unidad de la precisión más gruesa de la lista.** Hoy el evaluador pasa `per` nulo y no infiere nada: `{ [@…T10Z, @…T11Z], [@…T12:30Z, @…T13:00Z] }` queda en dos intervalos (r027 D16; Java igual), y a la hora se tocan (cql-execution junta). Cambian `mixeddates` D124 y D1219, que hay que revisar. Para Integer es 1, y `per 1` da lo mismo que omitirlo.
2. **Los temporales se comparan a la precisión de `per`.** Cada límite se lee con `start of`/`end of` a su propia precisión, y después se trunca a la precisión de `per`, en sus propios dígitos y con su offset, como en el 026. Una semana es 7 días.
3. **Dos intervalos se juntan cuando `low' <= high' + per`**, con `low'` y `high'` truncados: con `per` de una unidad, eso es superponerse o tocarse a esa precisión, que es lo que dice la especificación. Para Integer y Decimal no se trunca, y la regla es `low <= high + per` (Decimal: las tres referencias; Integer: cql-execution).
4. **Un límite menos preciso que `per`:** decisión D3.
5. **La respuesta es la unión de lo que cubren los intervalos que se juntan**, con los límites originales y no los truncados. Las referencias escriben esa unión de maneras distintas (cql-execution da `[1, 7)` donde la cobertura cierra en 7, r027 D34; Java escribe `(1.0, 7.0)` como `[1.00000001, 6.99999999]`, D36), así que se comparan por cobertura y cierre, no por texto. Construcción:
   - el bajo es el del primero en orden; ante un empate de valor, gana el cerrado;
   - el alto es el mayor; ante un empate de valor, gana el cerrado. Hoy `{ [1, 5), [2, 5] }` da `[1, 5)` (medido);
   - un alto nulo (cerrado o abierto) es el mayor: hoy `{ [1, 5], [2, null] }` da `[1, 5]` y pierde el nulo (medido);
   - la contención, las cadenas de tres o más y las permutaciones de la entrada dan la misma unión.
6. **Cantidades de varias unidades** (`per 2 hours`, `per 3 days`): decisión D1.

**Regresiones previstas** (inventario de la ronda adversarial; cada una se revisa y se anota al implementar):
- con D2 (a): `collapse { [1,3], [5,9] } per 1` pasa de uno a dos intervalos, y `{ [1,3], [6,9] } per 2` también. `{ [1,3], [5,7] } per 3`, el caso de #109, sigue dando `[1,7]`;
- tests: `TestCollapsePerMergesWhatIsWithinAStep` (límites abiertos con `per 2`, cadenas, orden inverso), `TestALongBoundIsAnIntegerBound`, la fila mensual de `TestTheStepOfACollapseFollowsTheArithmeticItIsMadeOf` y el caso inicial del calendario;
- snapshots: `units` D27, `limits` D84, `mixeddates` D124 y D1219.

### Decisiones para el usuario

- **D1. La lectura de `per`.** Con una unidad (`per day`, `per hour`) las dos opciones coinciden en los temporales. Difieren en los números y en `per` de varias unidades.
  - (a) **Aritmética sobre los límites truncados:** `low' <= high' + per` (regla 3).
  - (b) **Trozos anclados**, como dice la prosa de la especificación («partitions start from the starting boundary of the first input interval»): ancla `A` = inicio truncado del primer intervalo en orden; cada intervalo ocupa los trozos `k = floor((límite − A) / per)` de su inicio y de su fin; dos intervalos se juntan si sus trozos se superponen o son contiguos (`k_bajo' <= k_alto + 1`). El pseudocódigo, que redondea el inicio hacia arriba y el fin hacia abajo, es otra variante: un intervalo más corto que `per` queda vacío, y el pseudocódigo compara trozos contra puntos.
  - **Evidencia:** (b) contradice a las tres implementaciones en Decimal. `{ [1.0, 3.0], [4.5, 9.0] } per 1` queda en dos en las tres (r027b D17), y (b) junta, porque 3.0 y 4.5 caen en trozos contiguos; también D24 y D25 con `per 2`. En Integer con `per 2` y `per 3`, (b) coincide a veces con Java y a veces con cql-execution. Ninguna referencia ancla.
  - **Recomendado: (a).** Sigue a las tres en Decimal y a cql-execution en Integer, y con una unidad es la letra de «meets and overlaps at that precision». El ancla del 026 (D2) era para producir trozos; acá solo se pregunta si dos intervalos se juntan.
- **D2. Integer con `per`.** (a) `low <= high + per`, como Decimal y cql-execution, para que `per 1` sea lo mismo que omitirlo. (b) Mantener #109: `sucesor(high) + per >= low`, como Java. Recomendado: (a).
- **D3. Un límite menos preciso que `per`** (`[@2020-01, @2020-03], [@2020-04-15, …] per day`). `start of`/`end of` solo mueven un límite abierto; no completan los dígitos de uno cerrado.
  - (a) **Se deja como está escrito:** la comparación con `+ per` se hace con la incertidumbre que tiene, y si no decide, no se juntan. Es lo que hace hoy el motor: r027 D31 da `{[2020-01, 2020-03], [2020-04-15, 2020-05-01]}` en las tres.
  - (b) **Se completan los dígitos:** el alto `@2020-03` se lee como `@2020-03-31` y el bajo `@2020-03` como `@2020-03-01`. Así, `[…, @2020-03]` y `[@2020-04-01, …] per day` se juntan.
  - Recomendado: (a), sin cambio. Se agregan casos como `@2020-03` frente a `@2020-03-15`, donde las dos lecturas difieren.

### Fuera de alcance

- Límites con offsets distintos (como en el 026).
- Quantity en unidades distintas.

## Tests y datos

- Tests a mano con valores esperados de la especificación y de las sondas donde coinciden las referencias, a dos offsets de evaluación. Incluyen:
  - la unión: empates, contención, altos nulos cerrados y abiertos, cadenas de tres y permutaciones;
  - los extremos: `@T23 + 2 hours` (la hora da la vuelta), el año 9999 con un paso que sale del calendario pero alcanza al siguiente intervalo, Long cerca del máximo, pasos enormes, offsets equivalentes y unidades Quantity convertibles;
  - casos que separan las lecturas: aritmética, duración entera y trozos anclados.
- Área nueva `collapses`, con un oráculo independiente (`scripts/collapses-area.py`) que reusa la aritmética de calendario del oráculo del 026. Cubre Integer, Decimal, Quantity, Date, DateTime (Z, +05:30, sin offset), Time, `per` omitido, de una unidad y de varias, semanas, meses, abiertos y cerrados, y listas desordenadas.
- Divergencias clasificadas con `--verdicts`, con modelos de cada referencia, verificados fila a fila contra la respuesta completa (límites y cierres), no contra la cantidad de intervalos.
- Las sondas se guardan en el repo como entradas reproducibles (`testdata/collapses/probes.cql`).
- Mutaciones en `scripts/mutations/027-collapse-per.sh`.
- Diferencial contra main en los nueve corpus y volcado eCQM.

## Criterio de salida

- El motor coincide con el oráculo en toda el área, y ninguna divergencia queda sin clasificar.
- `per 1` sobre un Integer da lo mismo que omitirlo; `per hour` lee los minutos a la hora.
- `expand` no cambia; la diferencial cambia solo en las filas que nombra el plan; eCQM idéntico.
- Mutaciones atrapadas; `make check` en verde.

## Ronda adversarial 1 (Codex, 17-11-2026)

| # | Severidad | Hallazgo | Resolución |
|---|---|---|---|
| 1 | alta | D1 no desarrollaba la lectura de trozos anclados, y la recomendación se apoyaba en la uniformidad. | **Aceptado.** D1 define (b) con fórmula y la variante del pseudocódigo. La recomendación se apoya en evidencia: (b) contradice a las tres en Decimal (r027b D17, D24, D25). |
| 2 | alta | El modelo de Java contradecía D59 (`per day` no junta un hueco de un día). | **Aceptado.** Corregido: con una cantidad de 1, Java se superpone o se toca a esa precisión, salvo en Integer. |
| 3 | alta | `per` omitido con precisiones mezcladas no está fuera de alcance: el evaluador pasa `per` nulo y no infiere (r027 D16). | **Aceptado**, medido en el motor. Entra en la regla 1, con `mixeddates` D124 y D1219. |
| 4 | media | D3 no estaba definida: `start of`/`end of` no completan dígitos. | **Aceptado.** D3 reescrita con (a) y (b) explícitas y casos que las separan. |
| 5 | alta | No es cierto que las referencias conserven los límites (r027 D34, D36). | **Aceptado.** La regla 5 dice unión por cobertura y cierre, y se compara así. |
| 6 | alta | Faltan reglas de la unión: `{[1,5), [2,5]}` da `[1,5)`, y un alto nulo se pierde. | **Aceptado**, medido: los dos son defectos de hoy. Entran en la regla 5. |
| 7 | alta | El inventario de regresiones estaba incompleto. | **Aceptado.** Lista completa en «Regresiones previstas». |
| 8 | media | Faltan extremos (medianoche, 9999, Long, pasos enormes, offsets, Quantity). | **Aceptado**, en «Tests y datos». |
| 9 | media | La matriz solo cuenta intervalos: riesgo de oráculo confirmatorio. | **Aceptado.** Los veredictos se verifican contra la respuesta completa, y las sondas quedan en el repo. |

## Aprobación del usuario (17-11-2026)

Plan aprobado con **D1 (a)**, aritmética sobre los límites truncados (`low' <= high' + per`); **D2 (a)**, en Integer `low <= high + per`, así que `per 1` da lo mismo que omitirlo; y **D3 (a)**, un límite menos preciso que `per` se deja como está escrito.

## Aclaraciones (paso 7, 17-11-2026)

- **Un alto que no se puede ordenar:** si los dos altos tienen precisiones distintas y la comparación no decide, queda el del intervalo que va primero. Pasa en `mixeddates` D124 y D1219, `{ [@2020-03-01, @2020-03-01], [@2020-03-01T10:00:00.000, …] }`. Con `per` inferido al día, la regla 1 los junta, y el motor da `[2020-03-01, 2020-03-01]`; antes daba dos intervalos.
- **Un bajo que no se puede ordenar** (`@2021-02` frente a `@2021-02-05`): el orden es total (ronda 1 del review, hallazgo 3; ronda 2, hallazgo 1). Primero va el primer instante que puede ser el comienzo del intervalo (un bajo abierto es su sucesor); después, un bajo cerrado antes que uno abierto; y después, el menos preciso. La unión escribe el bajo del primero en ese orden.
- **Un límite menos preciso que `per`** (D3, ronda 1 del review, hallazgo 2): `high + per` se suma como lo suma CQL. La cantidad se convierte a la precisión del límite, truncando: `@2020 + 12 months` da `2021`, y `@T09 + 120 minutes` da `@T11`. La comparación con el bajo se decide como en CQL, y si queda indecidida no junta. La especificación no dice cuántos meses es un día, y el motor suma `per` en días sobre un mes como lo hace su Add. El oráculo declina esas filas, y su veredicto cita esta aclaración.
- **Un `per` 0 explícito** (hallazgo 4) es `low' <= high'`, y solo junta lo que se solapa. No es un `per` omitido.
- **`Long` se escribe como Integer en las respuestas**, porque en tiempo de ejecución comparten valor (1c38).

## Validación (paso 7, 17-11-2026)

El área `collapses` (`scripts/collapses-area.py`, 579 definiciones; 659 desde la ronda 1) coincide con su oráculo en todas las filas que el oráculo responde (`TestTheCollapsesAreTheirOracle`). Las divergencias con las dos referencias se clasifican con `python3 -I scripts/collapses-area.py --verdicts testdata/snapshots/collapses.divergences.tsv`. El detalle está en ese archivo.

Filas deliberadas por motivo, reclasificadas desde cero el 17-11, después de la ronda 1, sobre el área de 659 filas:

- **Los mismos intervalos, escritos de otra forma** (un límite abierto como el cerrado contiguo, o el offset de otra manera): D14 D16 D22 D24 D35 D41 D42 D55 D81 D83 D86 D94 D95 D122 D123 D135 D137 D140 D142 D143 D145 D148 D150 D152 D157 D163 D165 D168 D175 D182 D183 D185 D190 D243 D245 D246 D249 D250 D251 D252 D253 D254 D255 D256 D257 D258 D259 D260 D261 D263 D266 D267 D268 D269 D270 D271 D272 D273 D274 D275 D276 D277 D278 D279 D280 D281 D283 D284 D285 D286 D287 D288 D290 D291 D292 D293 D294 D295 D296 D297 D298 D299 D301 D302 D303 D304 D305 D306 D307 D308 D309 D310 D311 D313 D314 D315 D317 D319 D321 D323 D328 D329 D330 D334 D337 D338 D339 D340 D341 D342 D343 D345 D347 D350 D353 D354 D355 D356 D357 D359 D362 D364 D365 D367 D369 D374 D375 D376 D377 D379 D381 D383 D384 D385 D386 D387 D390 D392 D393 D394 D396 D398 D400 D402 D404 D407 D409 D410 D411 D412 D415 D416 D417 D418 D419 D420 D421 D422 D424 D425 D426 D427 D428 D431 D432 D433 D434 D435 D436 D437 D438 D440 D441 D442 D443 D444 D445 D446 D447 D448 D449 D450 D451 D453 D455 D456 D457 D458 D526 D527 D528 D530 D531 D532 D533 D534 D535 D537 D538 D540 D544 D547 D549 D552 D553 D554 D555 D556 D557 D558 D559 D560 D561 D562 D571 D579 D583 D630 D642 D674 D685 D690.
- **Un alto nulo cerrado escrito como el mayor Integer** (Java): D120 D121 D124 D125.
- **Otra regla de alcance** (D1, D2: `low' <= high' + per`): D25 D28 D33 D36 D44 D51 D52 D87 D92 D93 D96 D98 D141 D146 D151 D156 D166 D171 D176 D181 D191 D196 D201 D208 D212 D213 D217 D219 D220 D224 D229 D237 D241 D244 D253 D261 D265 D277 D282 D284 D288 D289 D290 D295 D296 D300 D302 D304 D307 D308 D312 D313 D331 D332 D338 D344 D346 D349 D361 D368 D369 D372 D373 D374 D380 D385 D397 D401 D405 D413 D414 D421 D429 D430 D439 D440 D444 D445 D452 D457 D469 D476 D486 D492 D499 D505 D506 D509 D513 D514 D515 D516 D517 D518 D520 D521 D522 D523 D527 D531 D534 D539 D543 D548 D553 D560 D581 D582 D592 D594 D595 D599 D601 D607 D610 D611 D613 D617 D618 D619 D620 D621 D624 D625 D626 D628 D631 D632 D635 D636 D637 D645 D646 D648 D650 D651 D652 D653 D654 D655 D657 D658 D661 D678 D714.
- **Otro orden, o un límite cuyo orden no se decide** (aclaraciones: orden total; queda el límite del primero): D207 D282 D346 D366 D406 D414 D430 D529 D536 D546 D550 D551 D580 D581 D588 D602 D612 D615 D619 D621 D622 D639 D645 D653 D655 D675.
- **`per` en días sobre un límite al mes o más grueso** (aclaraciones: la especificación no dice cuántos meses es un día): D563 D564 D568 D573 D574 D575 D577.
- **`per` no inferido de todos los límites de la lista** (regla 1): D219 D255 D292 D352 D363 D529 D536 D541 D542 D545 D546 D550 D551.
- **`mixeddates` D124 y D1219.** Con `per` inferido al día (regla 1), Java no los junta, y cql-execution escribe como alto el más preciso; el motor conserva el del primer intervalo (aclaración del 17-11).

Comparaciones del 17-11-2026:

- **Diferencial contra `main`** (arithmetic, codes, codesets, fhir, fhirmembership, integer, membership, scope, types): las nueve áreas, idénticas.
- **Volcado eCQM:** las 3345 filas, idénticas entre `main` y la rama.
- **Snapshots:** fuera de `collapses`, solo se movieron `mixeddates` D124 y D1219, que ya están explicadas arriba.
- **Suite completa** (`go test ./...`): en verde.

## Mutaciones (paso 7, 17-11-2026)

`sh scripts/mutations/027-collapse-per.sh`: las 21 mutaciones quedan detectadas. En la primera corrida sobrevivieron cuatro:

- **«Una comparación indecidida junta».** Ningún test tenía un bajo cuyo orden con el alto anterior no se decide. Se agregaron dos filas a `TestCollapseLeavesALessPreciseBoundAsWritten`.
- **«per se infiere del primer intervalo».** La detecta el área, no el test a mano.
- **Dos mutantes equivalentes, fuera del script:**
  - Un `per` omitido sobre Integers leído como «meets»: per 1 es su ausencia (D2).
  - Cortar un límite menos preciso que `per`: `truncateTemporal` lo rechaza, así que la guarda solo evita la llamada.

## Code review (paso 8)

Excepción: Codex no tiene cuota hasta el 19-11-2026 a las 14:10. El usuario decidió el 17-11 que revise un Opus independiente, uno nuevo por ronda y sin el razonamiento del orquestador, como el 02-11. La ronda 1 se lanzó el 17-11 sobre la copia `/private/tmp/claude-501/r027-review1`.

### Ronda 1 (Opus independiente, 17-11-2026): no converge

Verifiqué cada hallazgo con sondas en la copia de la ronda.

1. **Alta, confirmado.** Uno de los dos mutantes que el script daba por equivalentes no lo era. «Cortar un límite menos preciso que `per`» cambia el resultado para un Time y para un DateTime a la hora, porque ahí `truncateTemporal` completa los dígitos que faltan. Ningún test cubría D3 para esos tipos.
   - Agregué filas a `TestCollapseLeavesALessPreciseBoundAsWritten`, y la mutación ahora es real.
2. **Media, confirmado.** El oráculo leía D3 como rangos («todo valor posible alcanza»), y el motor lo lee con la aritmética de CQL: «converting the time-based quantity to the most precise value specified in first argument (truncating any resulting decimal portion)», Add, CQL 1.5.3. El área no tenía filas donde las dos lecturas difirieran.
   - El motor sigue el plan (D1: `low' <= high' + per` evaluado como en CQL). El que se corrigió fue el oráculo: `cql_reaches` convierte `per` truncando, y declina la conversión de días a meses, que la especificación no fija.
   - Se agregaron 80 filas: listas de dos y tres intervalos de precisiones mixtas, en cualquier orden, con `per` de 12 meses, 24 horas, 60 y 120 minutos, 31 días y 0.
3. **Media, confirmado.** El orden de los bajos no era transitivo cuando la comparación no se decidía, y el resultado dependía del orden de la lista.
   - Ahora el orden es total: primero el primer instante, después cerrado antes que abierto, y después el menos preciso (aclaraciones). Lo cubre `TestCollapseDoesNotDependOnTheOrderOfTheList`.
   - La fila de `TestCollapseLeavesALessPreciseBoundAsWritten` con `[@2020-03, @2020-04]` cambió a un intervalo. Con el orden total, `2020-03-01 <= 2020-04` queda decidido al mes.
4. **Baja, confirmado.** `per 0 days` se comportaba como un `per` omitido. Ahora un 0 explícito es un paso nulo (`TestCollapsePerOfZero`).
5. **Baja, confirmado.**
   - Las etiquetas de los bajos indecididos ya no dicen «declinado». Esas filas ahora las responde el oráculo, que declina solo un `per` en días sobre un mes.
   - D122 y D123 de Java dejan aparte dos intervalos que se solapan. `--verdicts` ahora detecta ese caso como defecto de la referencia.
6. **Baja, confirmado.** `TestCollapsePerOfOneUnitIsItsAbsence` comparaba las filas Date contra la respuesta del propio motor. Ahora tiene los esperados escritos.

**Hallazgo del orquestador, al corregir el 3:** `funcs.compareVals` no conoce el offset de la evaluación, que maneja `eval` (planes 024 y 025). Por eso una lista que mezcla un DateTime sin offset con uno en `Z` todavía depende del orden. Lo mostró la sonda con las seis permutaciones de `{ (@2020-10-09T, @2020-10-10T], [@…T10Z, …T12Z], (@…T09Z, …T11Z) } per 12 months`.
- Ya pasaba antes de la 027, y afecta a todas las comparaciones de `IntervalCollapse`.
- Arreglarlo exige pasarle a `funcs` el marco de la evaluación, que es un cambio de arquitectura. Va al backlog como **1c54**.
- El bloque nuevo del área escribe sus DateTimes sin offset.

Mutaciones después de la ronda 1: las 25 quedan detectadas. La de «los bajos se ordenan como están escritos» pidió una fila con un bajo abierto al mes.

### Ronda 2 (Opus independiente, 17-11-2026): no converge

Las correcciones 1, 2, 4, 5 y 6 de la ronda 1 se sostienen, y las 25 mutaciones quedan detectadas también en la copia del revisor. Dos hallazgos, los dos verificados:

1. **Media, confirmado** (sonda en la copia de la ronda). El orden usaba el bajo tal como está escrito. Con un bajo abierto más grueso, el intervalo quedaba primero aunque su comienzo es la unidad siguiente, y se tragaba a los que caen dentro de esa unidad.
   - `collapse { Interval(@2021-01, @2021-02], Interval[@2021-01-10, @2021-01-12], Interval[@2021-01-20, @2021-01-22] } per day` daba `{Interval(2021-01, 2021-02]}`, y enero desaparecía.
   - La fila `x, y` que agregué en la ronda 1 asentaba ese defecto.
   - **Corrección:** el orden es el de los comienzos, con el bajo abierto leído como su sucesor, en el motor y en el oráculo. Cambian 12 filas del área (D94 D96 D582 D583 D593 D614 D634 D636 D641 D646 D648 D651), las mismas que midió el revisor.
2. **Baja, confirmado.** La regla de `--verdicts` para abierto o cerrado no miraba de qué lado está la razón. Ninguna fila estaba mal etiquetada, pero un error del motor se habría archivado como defecto de la referencia.
   - **Corrección:** ahora exige que el límite del motor, con su apertura, sea un límite de algún intervalo de la lista.

Después de la ronda 2 (17-11-2026):

- Veredictos reclasificados desde cero, y ninguna fila sin explicar. `--verdicts` ahora lee un límite abierto como el cerrado contiguo cuando compara (D614 de cql-execution).
- La suite está en verde, y la diferencial y el eCQM siguen idénticos.
- Mutaciones: las 26 quedan detectadas. «Un bajo abierto se ordena por su valor» es nueva. «Los bajos se ordenan como están escritos» pidió la fila `(@2021-01, @2021-02]` frente a `[@2021-02-10, …]`.
- Antes de la ronda 3 se corre `make check` completo.
- `make check` del 17-11 (3234 s): fmt, lint, los tests con `-race`, las zonas horarias y las mutaciones 001 a 025 pasaron. La 026 falló porque su mutación «per is inferred from the finest bound» ya no encontraba su anclaje: el código pasó a `coarsestTemporalUnit`. Con el anclaje corregido, la 026 detecta las 24 mutaciones, y la 027, las 26.

### Ronda 3 (Opus independiente, 17-11-2026)

Lanzada sobre `/private/tmp/claude-501/r027-review3`. Es la última: si no converge, se consulta al usuario.

**Resultado: no converge.** Las correcciones de la ronda 2 se sostienen: la permutación aleatoria de 3000 listas con bajos de meses distintos no depende del orden, los veredictos se reproducen sin diferencias y las 26 mutaciones quedan detectadas.

Queda un hallazgo **medio, confirmado** con sonda: con dos bajos idénticos (mismo valor, apertura y precisión), el orden cae al de la lista escrita, y el resultado cambia.

- `collapse { Interval[@2021-02-10, @2021-03), Interval[@2021-02-10, @2021-02-15] } per day` da dos intervalos, que se solapan.
- La misma lista invertida da `{Interval[2021-02-10, 2021-03)}`.
- `{ [@2021-01, @2021-02-21), [@2021-01, @2021-02] } per day` da `[2021-01, 2021-02-21)` o `[2021-01, 2021-02]` según el orden.

Causa: el primer intervalo tiene un alto más grueso que `per` (`2021-03)` termina en `2021-02`). El bajo del segundo, `2021-02-10`, queda indecidido contra ese alcance (D3), y no se junta aunque los dos bajos sean el mismo.

Se alcanzó el tope de tres rondas. El incremento queda detenido hasta que el usuario decida.

### Decisión del usuario (19-11-2026): corregir el hallazgo de la ronda 3 y cerrar sin cuarta ronda

Es la opción 1, la misma que en el 025 y el 026. La corrección tiene dos partes:

- **Orden total sobre el intervalo entero.** Los criterios del bajo siguen igual. Si empatan, va primero:
  - un alto nulo;
  - después, el intervalo cuyo fin puede llegar más lejos (el último instante del alto, o de su predecesor si es abierto);
  - después, un alto cerrado antes que uno abierto;
  - y después, el alto menos preciso.

  Así la unión conserva el alto que más cubre.
- **Un intervalo cuyo comienzo es idéntico al de la unión** (mismo valor y misma precisión) siempre se junta, porque se solapan con seguridad.

Lo cubren las filas `e1/e2`, `f1/f2` y `g1/g2` de `TestCollapseDoesNotDependOnTheOrderOfTheList`, en los dos órdenes. El área suma 51 filas de comienzos empatados (D660 a D710), y el oráculo aplica la misma regla.

Validación después de la corrección (19-11-2026):

- **Área `collapses`:** 714 filas. El bloque de comienzos empatados genera solo altos cuyo orden con el bajo está decidido. Las referencias se regeneraron, y el motor coincide con el oráculo.
- **Veredictos:** reclasificados desde cero, y ninguna fila sin explicar. La regla de orden indecidido compara también la forma cerrada contigua de un límite abierto (D675).
- **Mutaciones:** las 29 de la 027 quedan detectadas. Son nuevas «on a tie of the start, the end that reaches less comes first», «the order of the list decides» y «an interval that starts where the union starts does not always merge».
- **Comparaciones:** la suite completa está en verde, y la diferencial y el eCQM siguen idénticos. Fuera de `collapses`, solo se movieron `mixeddates` D124 y D1219.

**Defecto de una referencia, para reportar con la aprobación del usuario:** Java rechaza intervalos cuyos límites tienen precisiones distintas aunque su orden esté decidido. `Interval[@T05:45, @T06)` da «Invalid Interval - the ending boundary (@T06) must be greater than or equal to the starting boundary (@T05:45)», y `T06 > T05:45` se decide a la hora (CQL 1.5.3, comparación a la precisión común). Se ve en D667, D669 y D671 de `collapses`. Antes de abrir el issue hay que reproducirlo en la última versión del engine.

## Cierre (19-11-2026)

`make check` del 19-11 en verde (salida 0, 3284 s; log `scratchpad/r027/check.log`): fmt, lint, los tests con `-race`, las zonas horarias y las mutaciones 001 a 027. Ningún mutante sobrevivió y todos los anclajes aplicaron. El 027 queda cerrado. Quedan pendientes el backlog 1c54 y el posible defecto de Java, que se reporta solo con la aprobación del usuario y después de reproducirlo en el último engine.
