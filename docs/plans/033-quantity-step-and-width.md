# 033: el paso de una Quantity (1c60) y `width` de un intervalo continuo (1c64)

## Revisión previa (25-12-2026)

**La especificación 1.5.3** (https://cql.hl7.org/N1A/09-b-cqlreference.html):

- **Successor y Predecessor:** «For Quantity values, the successor is equivalent to adding 1 if the quantity is an integer, and the minimum precision value for the Decimal type if the quantity is a decimal. The units are unchanged.» Predecessor usa el mismo texto, con «subtracting».
- **El tipo Quantity** tiene un valor Decimal y una unidad (Minimum y Maximum: «the minimum representable decimal value with a default unit (1)»). El literal `4 'mg'` también es una Quantity de valor Decimal. Ningún tipo de Quantity tiene un valor entero, así que «if the quantity is an integer» no se puede leer por tipo.
- **Width:** «The result of this operator is equivalent to invoking: (end of argument – start of argument).» Ejemplos: `width of Interval[3, 7]` da 4, y `width of Interval[0, null)` da null.

**La suite oficial** (`conformance/testdata/CqlArithmeticFunctionsTest.xml:806-810`): `PredecessorOf1QCM`, `predecessor of 1.0 'cm'`, espera `0.99999999'cm'` (versión 1.0 a 1.5.3). Ningún test usa una Quantity escrita sin punto decimal. Los tests de `width` (`CqlIntervalOperatorsTest.xml:2111-2137`) usan solo límites cerrados.

**Las implementaciones** (sondas en `scratchpad/r033`: 50 del sucesor en `table.tsv` y 26 de `width` en `tablew.tsv`; Java 5.8.0, cql-execution 3.3.2 y el motor, a -03:00):

- **El motor y Java** suman siempre 1e-8 a una Quantity: `4 'mg'`, `4.0 'mg'`, `ToQuantity(4)`, `2 'mg' * 2`, `4 days`. Coinciden en `start of`, `end of`, `contains`, `meets`, `=`, `collapse`, `except` y `during` de intervalos de Quantity.
- **cql-execution** decide con `Number.isInteger` sobre el número de JavaScript (`lib/util/math.js:120-138`). Ese número no distingue `4` de `4.0`, así que da `successor of 4.0` = 5 también con un Decimal. Además, `predecessor of 1.0 'cm'` da `0 'cm'`, contra el test oficial. La 3.3.3, la última, tiene el mismo `math.js`.
- **`width` de un intervalo Decimal o Quantity con un límite abierto:** el motor resta los límites escritos.

  | Expresión | Motor | Java | cql-execution |
  | --- | --- | --- | --- |
  | `width of Interval[1.0, 4.0)` | 3 | 2.99999999 | 2 |
  | `width of Interval(1.0, 4.0)` | 3 | 2.99999998 | 1 |
  | `width of Interval(1.0, 1.00000002)` | 0.00000002 | 0.00000000 | 0.99999999 |
  | `width of Interval[1 'mg', 4 'mg')` | 3 'mg' | 2.99999999 | 2 |
  | `width of Interval[100 'cm', 2 'm')` | 100 'cm' | 0.99999999 | error |

  Con Integer y Long el motor ya aplica el paso: `width of Interval[1, 4)` da 2.
- **`width` con un límite cerrado null:** el motor da null. Por el texto, Start y End toman el extremo del tipo. `width of Interval[0, null]` da 2147483647 en Java y en cql-execution. Para `width of Interval[null, 5]`, Java da la vuelta en 32 bits (-2147483643) y cql-execution da 2147483653; los dos pasan el rango de Integer.
- **El código:**
  - `types.Successor` y `types.Predecessor` (`types/successor.go`) suman `decimalStep` a una Quantity.
  - `funcs.IntervalWidth` (`funcs/interval_set.go:30`) aplica el paso solo a Integer y resta los límites escritos en el resto.

**Dueño:** este repo. El problema de cql-execution es suyo: se reporta con evidencia y no se rodea.

**Decisiones del usuario (25-12-2026):**
- **D1.** Se mantiene el paso de 1e-8 para toda Quantity, como Java y el test oficial. «Integer» no tiene lectura por tipo. Leerlo por valor entero contradice `PredecessorOf1QCM`, y leerlo por la escala escrita no lo sigue ninguna referencia y se pierde con la aritmética. La ambigüedad va al borrador para HL7. El defecto de cql-execution se redacta como issue y no se publica.
- **D2.** `width` (1c64) entra en el 033.

## Alcance

1. **Sucesor y predecesor de una Quantity:** sin cambio de semántica. Se fija con tests que citan el texto y `PredecessorOf1QCM`, y el comentario de `types/successor.go` explica la lectura (D1).
2. **`width` = End − Start** para Decimal y Quantity con un límite abierto (`funcs.IntervalWidth` y el evaluador):
   - un límite abierto se mueve hacia adentro con `types.Successor` o `types.Predecessor` antes de restar, también en Decimal y Quantity, y con un límite Integer promovido (`width of Interval(1, 4.0]` da 2.99999999 por AST y por ELM);
   - un límite null (abierto o cerrado) sigue dando null, como hoy (ver «Fuera»);
   - si la resta pasa el rango del tipo estático del punto, da null, como la aritmética (#135, plan 013). Hoy `width of Interval[-1, 2147483647]` da 2147483648 y `width of Interval[-1L, 9223372036854775807L]` da la vuelta. El rango lo decide el evaluador con el tipo estático, como `stepWithinItsType`, porque en ejecución un Long no se distingue de un Integer (D4c);
   - la unidad del resultado es la de la resta de Quantity. Los tests comparan con `=` contra el valor de Java (`width of Interval[100 'cm', 2 'm')` = `0.99999999 'm'`);
   - la forma de función `Width(I)` da lo mismo que `width of I`.
2b. **`Size` (1.5.3)** = (End − Start) + point-size, con point-size = `successor of minimum T - minimum T`: 1 para Integer y Long, 1e-8 para Decimal y Quantity.
   - Hoy suma 1 solo a Integer, y da bien `Size(Interval[1.0, 4.0))` = 3 solo porque `width` está mal. Si se arregla `width` sin `Size`, `Size` se rompe.
   - Los límites mezclados se promueven antes: `Size(Interval[1, 4.0])` da 3.00000001 (hoy da 3).
   - La suma del point-size pasa por el mismo control de rango: hoy `Size(Interval[0, 2147483647])` da 2147483648, y debe dar null.
   - **D3 (para aprobar): la unidad del point-size de una Quantity.** Leído al pie de la letra, `minimum Quantity` tiene unidad `'1'`, y `0.00000001 '1'` no se puede sumar a una longitud. Propuesta: 1e-8 en la unidad del resultado de `width`. Así, `Size(Interval[100 'cm', 2 'm'])` da `100.00000001 'cm'`, que es lo que ya espera `units` D25. Java da `1.00000001 'm'`, que suma el paso en metros, y cql-execution da error con unidades distintas. Queda como diferencia deliberada, y va al borrador para HL7 junto con el punto de «integer».
   - Cierra `units` D25 (1c22).
2c. **Los tipos de `sema`:** `Width(I)` es de tipo `Quantity` fijo y `Size(I)` de tipo `Integer` fijo (`sema/systemfuncs.go:188` y `:294`). Los dos pasan a ser del tipo de punto del intervalo, como `width of`.
3. **El borrador para HL7** (`docs/hl7-cql-clarification.md`) suma un punto: qué es una Quantity «integer» en Successor y Predecessor.
4. **El issue para cql-execution**, redactado en el plan y sin publicar: `Number.isInteger` iguala `4.0` con `4`, y `predecessor of 1.0 'cm'` falla `PredecessorOf1QCM`.

## Fuera

- **`width` y `Size` con un límite cerrado null.** Por el texto, Start y End toman el extremo del tipo. Pero el motor da null en `end of Interval[0, null]`, un defecto previo (G3i), y el extremo depende de que el tipo sea Integer o Long, cosa que en ejecución no se distingue. Va con Start y End en su propio incremento (1c65).
- **El camino del ELM importado pierde el tipo estático** (ronda 2). `elm.Import` no conserva el tipo del resultado, así que no hay control de rango de 32 bits por ese camino. Además, el ELM del repo no promueve `Interval(1, 4.0]`, y los nodos `Size` y `ToDecimal` del traductor de Java se leen como un null. Es un defecto previo y general: pasa con toda la aritmética, y está en el backlog 4 y en la raíz de #135. Por ELM, los tests cubren las filas sin desborde ni límites mezclados; las demás quedan como defecto conocido, con un test que lo documenta.
- **Un intervalo que queda invertido después de los pasos** (`Interval(1.0, 1.00000001)`): por el Author's Guide (Interval Values), es inválido y debería dar error al construirse, y hoy se construye. Los tests no lo usan; va al backlog (1c66).
- `width` de intervalos temporales (el texto no lo define, y el traductor lo rechaza).
- Un intervalo todo null (1c63).
- La lectura de la escala de un Decimal en `expand` (1c53).

## Tests y datos

1. **Tests a mano** (`engine_quantity_step_test.go`), con valores del texto. Cada fila cita la sección, y Java da lo mismo salvo las marcadas:
   - sucesor y predecesor de `4 'mg'`, `4.0 'mg'`, `0 'mg'`, `-3 'mg'`, `4 days`, `ToQuantity(4)`, `2 'mg' * 2` y `1.0 'cm'`. Todas suman o restan 1e-8;
   - `start of`, `end of`, `=` y `meets` de intervalos de Quantity escritos sin punto decimal;
   - `width` con límites abiertos en Decimal, Quantity (misma unidad y unidades distintas) e Integer mezclado con Decimal;
   - `width` y `Size` con límites abiertos en Decimal y Quantity, en las dos formas (`width of I` y `Width(I)`);
   - el desborde: `width of Interval[-1, 2147483647]` y `width of Interval[-1L, 9223372036854775807L]` dan null, y sus vecinos representables dan su valor;
   - controles: con un límite null, `width` sigue dando null.
   - `Size(Interval(1, 4.0])` = 3.0, testigo de que se promueve antes del paso;
   - D3 en los dos órdenes de los límites: `Size(Interval[100 'cm', 2 'm'])` y `Size(Interval[2 'm', 300 'cm'])`;
   - **los tipos de `sema`:** un test afirma el tipo inferido de `Width(I)`, `Size(I)` y `width of I` con I de Integer, Long, Decimal y Quantity, llamando directo a `sema.Check`;
   - **una expectativa propia por camino** (AST, ELM del repo y ELM del traductor de Java, este último desde `internal/referenceharness` si está disponible en los tests, o como fila del área). El desborde de 64 bits (`Size(Interval[0L, 9223372036854775807L])` y `width of Interval[-1L, 9223372036854775807L]`) da null por todos los caminos. Las filas que dependen del tipo estático (desborde de Integer y límites mezclados) se afirman por AST, y por ELM quedan como defecto conocido con su propia expectativa.
   - controles: límites cerrados, Integer y Long, que ya dan lo correcto.
   Se corren por AST y por ELM importado.
2. **Área `quantitysteps`** en `testdata/snapshots` (-03:00), con varios cientos de definiciones enumeradas. El producto de los tipos de punto (Integer, Long, Decimal con distintas escalas, Quantity con unidad igual, distinta y `'1'`), las cuatro combinaciones de límites, los null y los operadores `successor`, `predecessor`, `start of`, `end of`, `width` y `=`. Lleva las respuestas de Java y cql-execution (`scripts/references.sh write`) y cada divergencia clasificada. Se verifica con `git diff --stat` que solo cambia el área nueva.
3. **Mutaciones** (`scripts/mutations/033-quantity-step.sh`), en una copia:
   - `width` vuelve a restar los límites escritos en Decimal;
   - lo mismo en Quantity, por separado;
   - el paso de Quantity suma 1 cuando el valor es entero;
   - el desborde de Integer no da null;
   - el de Long no da null;
   - `Size` vuelve a sumar 1 solo a Integer;
   - `Size` no suma el point-size;
   - la suma del point-size de `Size` no controla el rango;
   - `sema` vuelve a fijar el tipo de `Width` a Quantity;
   - `sema` vuelve a fijar el tipo de `Size` a Integer (aparte);
   - `Size` deja de promover los límites mezclados antes del paso (sola).
   Cada una tiene que hacer fallar un test a mano y el área.
4. **Diferencial:** todas las áreas de `testdata/snapshots`, con el motor del 032 (5a17ca3) contra la rama. Solo deben moverse filas de `width` y `Size`, incluida `units` D25. El área se registra en `scripts/references.sh` y `engine_snapshot_test.go`.
5. **El test que se reemplaza:** `engine_default_unit_test.go:386-396`.

## Ronda adversarial 1 (Codex, 25-12-2026)

Cinco altos y dos medios. Cada uno se verificó con el motor (`scratchpad/r033/in/v1.cql`):

1. **Alto: un límite cerrado null necesita el tipo de punto.** `end of Interval[0, null]` da null, y `closedNullPoint` del 032 usa el extremo de Long también para Integer. **Confirmado; se rechaza incluirlo.** El cerrado null sale del alcance (ver «Fuera», 1c65): exige saber si el tipo es Integer o Long, que en ejecución no se distingue, y arreglar antes Start y End.
2. **Alto: el desborde.** `width of Interval[-1, 2147483647]` da 2147483648, y el caso Long da la vuelta. **Confirmado y aceptado:** null por el tipo estático, y una mutación.
3. **Alto: promoción y despacho.** `start of Interval(1, 4.0]` da 1.00000001 por AST; según Codex, da 2 por ELM. `Width(I)` y `width of I` se despachan aparte. **Aceptado:** testigos por AST, por el ELM del repo y por el ELM del traductor de Java, y las dos formas.
4. **Alto: `Size` es de 1.5.3.** **Confirmado** en el texto. `Size(Interval[1.0, 4.0))` da 3 solo porque `width` está mal. **Aceptado:** `Size` entra (alcance 2b).
5. **Alto: el ancho negativo no tiene oráculo.** `Interval(1.0, 1.00000001)` se construye sin error, y el Author's Guide lo invalida. **Aceptado:** sale del alcance (1c66), y los tests no lo usan.
6. **Medio: el test que fija lo contrario.** `engine_default_unit_test.go:386-396` exige que el ancho abierto sea igual al cerrado. **Confirmado; se reemplaza.** Las unidades se comparan con `=` contra el valor de Java: Java da `0.99999999 'm'` y `0.9999999999 'm'`.
7. **Medio: compuertas de evidencia.**
   - Solo los testigos de defecto deben fallar con main; el resto son controles.
   - Mutaciones separadas para Decimal y para Quantity.
   - Registrar el área en `scripts/references.sh` y `engine_snapshot_test.go`.
   - La diferencial se hace contra el commit del 032 (5a17ca3).
   - El issue dice 3.3.2.

   **Aceptado.**

## Ronda adversarial 2 (Codex, 25-12-2026)

Tres altos y un medio. Las afirmaciones baratas se verificaron con el motor (`scratchpad/r033/in/v2.cql`):

1. **Alto: el ELM importado pierde el tipo.** El desborde no da null por ese camino, el ELM del repo no promueve los límites mezclados, y `Size` y `ToDecimal` de Java se leen como null. Además, `sema` fija `Width` a Quantity y `Size` a Integer: **confirmado** en `sema/systemfuncs.go`. **Se acepta el arreglo de `sema`** (alcance 2c). **Se rechaza el del importador:** es un defecto previo y general de toda la aritmética, del backlog 4. Va a «Fuera», con un test que lo documenta.
2. **Alto: la unidad del point-size de una Quantity.** **Aceptado** como decisión D3, para que la apruebe el usuario (alcance 2b).
3. **Alto: el desborde de `Size`.** `Size(Interval[0, 2147483647])` da 2147483648: **confirmado y aceptado**. Lleva una mutación propia.
4. **Medio: el área no ve `Size`.** **Aceptado:**
   - `Size` entra en el área, con testigos de límites cerrados de Decimal y de límites mezclados;
   - se actualizan `engine_default_unit_test.go:324` y `:426-427`;
   - `units` D25 puede moverse.

Codex da por justificado dejar fuera el null cerrado y el intervalo invertido.

## Ronda adversarial 3 (Codex, 25-12-2026): no convergió

Quedan un alto y dos medios. Todos piden reforzar tests y criterio, no cambiar la semántica:

1. **Alto: el criterio de salida contradice lo que se dejó fuera del ELM.** Hace falta una expectativa propia para cada camino: AST, ELM del repo y ELM de Java. El desborde de 64 bits no necesita distinguir Integer de Long: `9223372036854775807L + 1L` ya da null por ELM. Por eso `Size(Interval[0L, 9223372036854775807L])` y su par de `width` deben dar null también por ELM.
2. **Medio: los tipos de `sema` no se ven en los snapshots.** Las instantáneas guardan el tipo del valor en ejecución. Propuesta: afirmar el tipo inferido directamente y mutar `Size` aparte de `Width`.
3. **Medio: el testigo de promoción no prueba que se promueva antes del paso.** Propuesta: agregar `Size(Interval(1, 4.0])` = 3.0 y una mutación que quite solo la promoción.

Informativo: D3 es coherente, porque `width` da `100 'cm'` en los dos órdenes de los límites. Se fijan los dos órdenes en los tests.

**Decisión del usuario (25-12-2026):** incorporar los tres sin una cuarta ronda. El usuario aprueba el plan y D3. Los cambios quedan en «Tests y datos», «Mutaciones» y «Criterio de salida».

## Aprobación

Plan aprobado por el usuario el 25-12-2026, con D3 y los hallazgos de la ronda 3 incorporados.

## Criterio de salida

- Los tests a mano pasan con la expectativa de cada camino (AST, ELM del repo, ELM de Java). Los testigos de `width`, `Size` y el desborde fallan con el código del 032, y los controles pasan.
- El área `quantitysteps` no tiene divergencias sin explicar.
- Las mutaciones de 033 quedan atrapadas, y las de 001 a 032 siguen en 0 SURVIVED.
- `make check` en verde.

## Excepciones a la regla 5 y dependencias

Ninguna excepción y ninguna dependencia nueva.

## Rama

`fix/quantity-step-and-width`, desde `fix/seconds-against-milliseconds` (PR #189, sin merge): el 033 usa `closedNullPoint` del 032. Se rebasa sobre main cuando se mergee el #189.

## Issue para cql-execution (borrador, sin publicar)

**Title:** `successor`/`predecessor` treat a Decimal with a zero fractional part as an Integer

`MathUtil.successor` and `predecessor` (`lib/util/math.js`, 3.3.3) branch on `Number.isInteger(val)`. A JavaScript number does not keep the scale of a CQL Decimal, so the Decimal `4.0` takes the Integer step:

| Expression | cql-execution 3.3.3 | CQL 1.5.3 |
| --- | --- | --- |
| `successor of 4.0` | 5 | 4.00000001 |
| `predecessor of 1.0 'cm'` | 0 'cm' | 0.99999999 'cm' (cql-tests `PredecessorOf1QCM`) |
| `end of Interval[1 'mg', 4 'mg')` | 3 'mg' | 3.99999999 'mg' |
| `width of Interval[1.0, 4.0)` | 2 | 2.99999999 |

CQL 1.5.3, Successor: "For Decimal, successor is equivalent to adding the minimum precision value for the Decimal type, or 10-08." Measured with 3.3.2; `lib/util/math.js` is identical in 3.3.3. The fix needs the static type of the operand (the ELM `resultTypeName`, or the type of the Literal), not the runtime value.

## Divergencias deliberadas (área `quantitysteps`)

- **D3** (el point-size de una Quantity en la unidad del ancho; Java lo suma en metros y da otro valor): D138, D599, D603, D609 (y `units` D25).
- **Unidad del resultado** (Java da la misma cantidad en la unidad menos granular; la unidad más granular la decidió el usuario en `docs/plans/008-fhirpath-1-16.md`): D56, D57, D58, D59, D139, D140, D141, D595, D607, D608, D613, D617, D618, D619, D623, D624, D625, D629, D630, D631, D635, D636, D637, D641, D642, D643, D647, D648, D649, D653, D654, D655.

## Code review (Codex, 25-12-2026)

- **Ronda 1:** 2 altos y 3 medios, verificados con sondas.
  - Aceptados:
    - el paso que pasa el rango de Decimal da null en `width` y `Size`;
    - un fixture de ELM de Java (`testdata/quantitysteps`);
    - un clasificador de D3 exacto;
    - D134 pasa a defecto propio (1c66).
  - Rechazado por ser previo y general: el condicional que se salta la certeza de Integer. `(if true then 2147483647 else 0) + 1` también da 2147483648 (backlog 1c67).
- **Ronda 2:** 4 medios, confirmados leyendo el código y aceptados:
  - D3 exige una unidad de longitud;
  - el veredicto de límites incompatibles se limita a esas expresiones;
  - se quitan las filas con un literal fuera del rango de Decimal (con Decimal no hay testigo válido de ese desborde);
  - filas de rango O1-O4 en el fixture de ELM de Java.
- **Ronda 3: convergió.** Quedan 2 bajos del clasificador, sin efecto en el área registrada:
  - solo `cm`/`m` se reconocen como unidades convertibles;
  - la comparación de D3 a 60 dígitos.

  El área (818 filas), los veredictos y el fixture se regeneran idénticos. Las mutaciones atrapan 27 de 27.

## Cierre (25-12-2026)

`make check` verde: fmt, lint y tests en la tercera corrida, y las mutaciones de los scripts 013 a 033 en una corrida aparte sobre el mismo código. Antes de quedar en verde se corrigió lo siguiente:

- **Lint** (4 hallazgos): `appendCombine` y `typeAssertChain` de gocritic, y la ortografía (`metres`, `neighbours`). La mutación de la promoción en `033-quantity-step.sh` se redirigió al `switch` nuevo.
- **Mutación del 008** que esperaba un defecto propio en `units` como la respuesta del motor. Apuntaba a D25, que con D3 pasó a diferencia deliberada, así que ahora apunta a D56.
- **Mutación del 013** «start of an Integer not certain». Reemplazaba el case de start/end por `case ast.OpWidthOf:`, que el 033 agregó, y dejaba un case duplicado que no compilaba. Ahora anula el retorno de ese case.

Las tres correcciones están verificadas: cada script atrapa todas sus mutaciones. Las salidas están en `scratchpad/r033` (`makecheck3.txt` y `mutrest.txt`).

Pendientes:

- El issue de cql-execution y los puntos 6 y 7 para HL7, que no se publican sin el visto bueno del usuario.
- El backlog 1c61-1c63 y 1c65-1c67.
- La rama está apilada sobre el PR #189: hay que hacer rebase después de su merge.
