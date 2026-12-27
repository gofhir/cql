# 034: `overlaps`, `union`, `intersect` y `collapse` por los puntos de inicio y fin (1c61)

## Revisión previa (26-12-2026)

**La especificación 1.5.3** (https://cql.hl7.org/N1A/09-b-cqlreference.html, Interval Operators):

- **Overlaps:** «The overlaps operator returns true if the first interval overlaps the second. More precisely, if the starting or ending point of either interval is in the other, or if the ending point of the first interval is greater than or equal to the starting point of the second interval, and the starting point of the first interval is less than or equal to the ending point of the second interval.» `overlaps before` agrega «and starts before it», y `overlaps after` agrega «and ends after it».
- **Union:** «the operator returns the interval that starts at the earliest starting point in either argument, and ends at the latest starting point in either argument». El segundo «starting» es una errata evidente por «ending», y así lo leen las dos referencias. «If the arguments do not overlap or meet, this operator returns null.»
- **Intersect:** el intervalo que define la porción superpuesta de los dos. «If the arguments do not overlap, this operator returns null.»
- **Collapse:** «adjacent intervals within a sorted list are merged if they either overlap or meet».
- **Start y End:** un límite abierto se mueve con el sucesor o el predecesor; un límite cerrado null es el mínimo o el máximo del tipo; un límite abierto null es desconocido.

**El estado:** el 031 pasó `includes`, `starts`, `ends` y `except` a Start/End, y el 032 hizo lo mismo con `meets`. Lo que queda con el borde escrito es esto:

- `types.Interval.Overlaps` (`types/interval.go:324`) compara los límites escritos y solo aplica el paso a Integer (`effectiveIntLow`/`effectiveIntHigh`). Lo usan `overlaps`, `overlaps before/after` (`funcs/timing_advanced.go`), `union`, `except` y el modo `collapseMeets` de `collapse`.
- `union` (`funcs/interval.go:70`) decide el contacto con `intervalEndMeetsStart`, que exige igualdad cuando los dos límites son abiertos y usa el sucesor del borde escrito. Además, elige el bajo y el alto comparando los límites escritos.
- `intersect` (`funcs/interval.go:123`) elige el bajo y el alto comparando los límites escritos y no comprueba la superposición.

**Sondas** (85 expresiones en `scratchpad/r034`, `table.tsv`: Java 5.8.0, cql-execution 3.3.2 y el motor, a -03:00):

| Expresión | Motor | Java | cql-execution |
| --- | --- | --- | --- |
| `Interval[1, 5) union Interval(4, 10]` | null | [1, 10] | [1, 10] |
| `Interval(1, 10] union Interval[1, 5]` | (1, 10] (pierde el 1) | [1, 10] | [1, 10] |
| `Interval[5, 10) union Interval[1, 10]` | [1, 10) (pierde el 10) | [1, 10] | [1, 10] |
| `Interval[1, 2147483647) union Interval(2147483646, 2147483647]` | null | [1, 2147483647] | [1, 2147483647] |
| `Interval[@T10:00:00.000, @T10:29:59.999] union Interval[@T10:30:00, @T11:00:00]` | une | null | null |
| `Interval[1.0, 2.0) overlaps Interval(1.99999999, 3.0]` | true | false | false |
| `Interval[@T10:00, @T10:30) overlaps Interval[@T10:29:30, @T11:00:00]` | true | null | null |
| `Interval(null, 5] overlaps Interval[1, 3]` | true | null | null |
| `Interval[1.0, 3.0) overlaps after Interval[1.0, 2.99999999]` | true | false | false |
| `Interval[1.0, 2.0) intersect Interval(1.99999999, 3.0]` | (1.99999999, 2.0) (vacío) | null | null |

En Integer, `overlaps` coincide gracias al ajuste de `effectiveInt*`. El `collapse` sin `per` sobre números coincide en todas las sondas. Por ejemplo, `collapse { Interval[1, 4), Interval[5, 10] }` no une, como Java; cql-execution sí une, y ahí el defecto es suyo. El `collapse` temporal usa el `per` por defecto del 026/027 y queda fuera.

**Dueño:** este repo. `gofhir/server` no implementa estos operadores: los consume de aquí.

## Alcance

1. **`Interval.Overlaps` por Start y End, con tres valores.** El **cruce** decide: `End(a) >= Start(b)` y `Start(a) <= End(b)`, con el `and` de tres valores, de modo que un false decide false.
   - Solo si el cruce es desconocido entra el **testigo**: si el Start o el End de uno está con certeza en el otro, la respuesta es true; si no, queda desconocida (ronda 1, hallazgo 1; ronda 2, hallazgo 1).
   - Así, `Interval(null, 5] overlaps Interval[4, 6]` da true por el testigo 5, como cql-execution (Java da null).
   - `Interval(null, 5] overlaps Interval[10, 12]` da false por el cruce, como las dos referencias, y `except` sigue devolviendo el primero.
   - `Interval(null, 5] overlaps Interval[1, 3]` sigue desconocido.
   - **El camino con precisión** (`overlaps day of`, `eval/interval_precision.go:211`) usa la misma regla, con las comparaciones a la precisión pedida. Los dos esperados de `engine_interval_precision_test.go:47-48` pasan de null a true, como cql-execution; Java da null (ronda 2, hallazgo 4).
   - Un punto se lee como en `meets` (032): `meetingPoint`, con el paso de la precisión escrita, el null cerrado como extremo del tipo (`closedNullPoint`) y el null abierto como desconocido.
   - Una comparación indecidible es desconocida. Un false decide false aunque la otra mitad del `and` sea desconocida.
   - Un paso que sale del rango del tipo da un punto desconocido.
   - Alcanza a `overlaps`, `except` y al modo `collapseMeets` de `collapse`. Se quitan `effectiveIntLow`/`effectiveIntHigh` si quedan sin uso.
2. **`overlaps before` y `overlaps after`:** `overlaps` y además `Start(a) < Start(b)` (before) o `End(a) > End(b)` (after), con los mismos puntos y tres valores. Se prueba una inclusión en la que las dos direcciones son true, y un `overlaps` desconocido en que una dirección false decide false.
3. **`union`:**
   - Hay unión si se superponen o se tocan en cualquiera de los dos órdenes: `overlaps(a, b) or meets(a, b) or meets(b, a)`, con el `or` de tres valores (hallazgo 3). Así, `a union b` y `b union a` dan lo mismo aunque `meets` no sea simétrico con precisiones mezcladas (D3).
   - Si da false o desconocido, el resultado es null. Se retiran los diferidos `millisDeferredUnion` de `engine_millis_test.go`.
   - El bajo es el del intervalo con el menor Start y el alto el del que tiene el mayor End, con su límite escrito (**D1**).
4. **`intersect`:**
   - Si `overlaps` da false, el resultado es null.
   - Si da true, el bajo es el del mayor Start y el alto el del menor End, con su límite escrito. Un límite desconocido se conserva como null.
   - Si da desconocido, el resultado es null.
   - Los cinco casos de conformidad `TestIntersectNull*` (`CqlIntervalOperatorsTest.xml:949-972`, `Interval[1, 10] intersect Interval[5, null)` = `Interval[5, null)`) son criterio de aceptación (hallazgo 2). Con el testigo, ahí `overlaps` es true.
5. **`except`:** el null cerrado de `b` es el extremo del tipo, no «sin límite». `Interval[1, 10] except Interval[null, 5]` da `[6, 10]`, como Java; hoy da null. Los guardas de `funcs/interval.go:268` y `:284` leen puntos (hallazgo 9).
6. **`collapse`:**
   - El modo `collapseMeets` une si `overlaps` o `meets` en cualquiera de los dos órdenes da true, y `intervalEndMeetsStart` se borra. Un resultado desconocido no une: la lista no puede llevar un null de respuesta.
   - En todos los modos, un alto null **abierto** es desconocido y no une por sí solo: `collapse { Interval[1.0, null), Interval[10.0, 12.0] }` da los dos, como las dos referencias. Hoy da uno. Un null **cerrado** sigue siendo sin límite (hallazgo 5).
   - El alto mayor se elige por End.
   - **El alcance conocido** se lleva aparte del alto (ronda 2, hallazgo 3): es el mayor End conocido del grupo, o su Start si ninguno es conocido.
     - Un intervalo cuyo Start no pasa ese alcance se une aunque el alto sea null abierto.
     - Por eso `collapse { Interval[1.0, 10.0], Interval[2.0, null), Interval[8.0, 12.0] }` da `{[1.0, null)}`, y con `[11.0, 12.0]` como tercero da dos. Java da los tres separados y cql-execution da dos (`[1, null]` y el tercero).
     - Contra el alcance conocido también se prueba `meets` (ronda 3, hallazgo 1). Con `[10.00000001, 12.0]` como tercero da `{[1.0, null)}`, y con `[10.00000002, 12.0]` da dos.
     - Se mantienen los tests existentes de `engine_collapse_per_test.go:202-203`.
7. **El traductor de ELM** escribe `OverlapsBefore`/`OverlapsAfter` y `MeetsBefore`/`MeetsAfter` (`elm/translator.go:666`), y no `Overlaps`/`Meets`. Absorbe 1c62 (hallazgo 8). Se agrega un test de ida y vuelta AST → ELM → evaluación para las cuatro formas direccionales, en que la forma sin dirección es true y la direccional false. Se reactiva la fila diferida de `meets after` en `engine_millis_test.go:1004` (ronda 2, hallazgo 7).

**D1 (para aprobar): la forma del resultado de `union` e `intersect`.**
- **Propuesta:** el límite escrito del intervalo que gana, como cql-execution y como el motor hoy. `Interval(1, 5) union Interval(4, 10)` da `(1, 10)` y Java da `[2, 9]`, que es el mismo intervalo.
- **Empates de puntos, en el bajo y en el alto:** primero gana el límite cerrado. Si empatan también en eso, gana la precisión más fina, abiertos o cerrados, y entre cantidades la unidad más granular, según el 008 (ronda 2, hallazgo 2; ronda 3, hallazgo 2). Se prueba `successor of end of` y `predecessor of start of` del resultado en los dos órdenes.
- **Un null cerrado es un candidato conocido:** el extremo del tipo, que gana sobre un null abierto desconocido. `Interval[1, null] union Interval[2, null)` da `[1, null]`, y lo mismo pasa en el bajo (ronda 3, hallazgo 3).
  - `[@T10:00:00, @T10:30:00] union [@T10:00:00, @T10:30:00.000]` da `[10:00:00, 10:30:00.000]` en los dos órdenes. El sucesor de su End es el mismo.
  - Java toma el segundo operando y cql-execution el primero, así que con cada uno hay un orden que difiere: diferencia deliberada.
- **Si dos candidatos conocidos no se pueden ordenar,** el resultado es null (ronda 2, hallazgo 5). Un límite desconocido, el null abierto, no es un candidato, y se conserva según D2 y el punto 4. Por ejemplo, `Interval[@2020-01, @2020-03] intersect Interval[@2020-01-10, @2020-03]` tiene Starts indecidibles: hoy da null, y las dos referencias dan `[2020-01, 2020-03]`. `union` da hoy un error, y ahí Java y cql-execution difieren entre sí. Es diferencia deliberada, de la familia de 1c40. Como `=` no puede certificar null contra un intervalo, el oráculo separa las diferencias de forma (que `=` certifica) de las de valor, y estas se clasifican fila por fila. Se prueban los dos órdenes de `TestIntersectNull`.
- **Alternativa:** normalizar a `[Start, End]` cerrado, como Java.

**D2 (para aprobar): `union` con un null abierto.**
- **Propuesta:** el null se conserva. `Interval[1, 5) union Interval(4, null)` da `[1, null)`, como cql-execution; Java da null.
- **Defecto previo:** `Contains` trata un alto null abierto como sin límite, así que `Interval[1, null) contains 100` da true y debería ser desconocido (hallazgo 4). Va al backlog (1c69), fuera de este incremento.
- **Alternativa:** null entero, como Java.

**D3 (para aprobar): `meets` no es simétrico con precisiones mezcladas** (efecto del 032, hallazgo 3).
- `Interval[@T10:00:00.000, @T10:29:59.999] meets Interval[@T10:30:00, @T11:00:00]` da false.
- Con los operandos al revés da true: el sucesor de 10:29:59.999 es 10:30:00.000, y el predecesor de 10:30:00 es 10:29:59.
- **Propuesta:** `union` y `collapse` usan los dos órdenes, y `meets` se queda como lo dejó el 032 (al backlog como 1c68).
- Por D3, `[@T10:00:00.000, @T10:29:59.999] union [@T10:30:00, @T11:00:00]` une en los dos órdenes: da `[10:00:00.000, 11:00:00]`, como cql-execution en uno de ellos. Java y cql-execution dan null en el otro, y es diferencia deliberada.
- **Alternativa:** hacer `meets` simétrico en este incremento.

## Tests y datos

- **Tests escritos a mano** (`engine_overlaps_union_test.go`), con la sección citada. Los esperados salen de la especificación o de las referencias, y van por AST y por ELM.
  - Las filas de la tabla de arriba.
  - Integer, Long, Decimal, Quantity (misma unidad y unidades convertibles), Date, DateTime y Time.
  - Precisiones mezcladas (segundos y milisegundos, minuto y segundo), los cuatro tipos de límite, el null cerrado y el abierto, y el borde del tipo.
- **Un área de snapshot nueva, `overlapsunion`,** generada por un script (`scripts/overlapsunion-area.py`):
  - cientos de filas, que cruzan los operadores `overlaps`, `overlaps before`, `overlaps after`, `union`, `intersect`, `except` y `collapse` sin `per`;
  - los tipos y las formas de límite;
  - un oráculo propio por Start/End en Python para los tipos numéricos y Date.
- **Oráculo:** un segundo oráculo enumera los puntos de rangos finitos de Integer y de Decimal a escala 1e-8 cerca de los límites. Cruza Integer con Decimal, unidades convertibles (`g`/`mg`) y unidades incompatibles (hallazgo 10).
- **Controles:** las variantes con precisión (`overlaps day of`, `eval/interval_precision.go`, también con offsets fraccionarios), el Period de FHIR convertido, la lista null, el elemento null y la lista de un elemento.
- **Clasificación:** cada divergencia con Java y cql-execution se clasifica con evidencia. `=` reconoce solo las diferencias de forma entre dos intervalos. Las diferencias de valor, como un null contra un intervalo, se comprueban fila por fila (ronda 3, hallazgo 4).
- **Un fixture de ELM de Java** (`testdata/overlapsunion`) para los mismos casos.
- **Mutaciones** (`scripts/mutations/034-overlaps-union.sh`), por lo menos:
  - volver al límite escrito en `Overlaps`;
  - quitar el paso;
  - leer el null abierto como no acotado;
  - el `or` ansioso;
  - el empate de `union` hacia el abierto;
  - `intersect` sin la comprobación;
  - `collapse` con la prueba vieja;
  - los operandos invertidos;
  - `false and unknown` leído como desconocido;
  - la dirección no estricta;
  - el empate del alto;
  - la promoción después del paso;
  - el alto null abierto leído como sin límite en `collapse`;
  - el traductor sin dirección.
- **Diferencial main contra rama** sobre todas las áreas: cada fila movida se explica. En especial `mixeddates.cql:67-84`, `openboundsoffset.cql:64` y `limits.cql:90`.
- **Testigos:** los tests fallan con el código de main y los controles pasan.

## Criterio de salida

- Las filas de la tabla de arriba dan lo que dan las dos referencias, o lo que fijan D1, D2 y D3. La unión por D3 es la esperada en los dos órdenes (ronda 2, hallazgo 6).
- `overlaps`, `union` e `intersect` son coherentes con `meets` y con `includes` en el área.
- Todas las mutaciones se atrapan.
- `make check` en verde.

## Excepciones a la regla 5 y dependencias

Ninguna.

## Rama

`fix/overlaps-union-by-start-and-end`, desde `main` después del merge de #190.

## Ronda adversarial 1 (Codex, 26-12-2026)

10 hallazgos, 6 altos y 4 medios, verificados con 19 sondas nuevas (D86-D104 en `scratchpad/r034`) y leyendo el código.

1. **Alto, aceptado.** El testigo de un extremo compartido. `Interval(null, 5] overlaps Interval[4, 6]` da true en cql-execution; Java da null. El texto lo permite («the starting or ending point of either interval is in the other»).
2. **Alto, aceptado.** `intersect` y los cinco `TestIntersectNull*`. Hoy pasan, y la compuerta del plan los habría roto.
3. **Alto, aceptado.** `union` dependía del orden de los operandos.
   - Confirmado: `[10:30:00, 11:00:00] meets [10:00:00.000, 10:29:59.999]` da true, y al revés false.
   - `union` usa los dos órdenes, y la asimetría de `meets` va a D3.
4. **Alto, aceptado en parte.** El `Contains` con un alto null abierto es un defecto previo (`Interval[1, null) contains 100` da true) y va al backlog (1c69). D2 se mantiene como propuesta.
5. **Alto, aceptado.** `collapse { Interval[1.0, null), Interval[10.0, 12.0] }` da uno, y las dos referencias dan dos.
6. **Alto, rechazado por estar fuera de alcance.** El intervalo inválido es 1c66, y los extremos según el tipo son 1c65. Java da error en `Interval(1, 2) overlaps Interval[0, 3]`.
7. **Medio, aceptado.** Los empates en los dos límites y los candidatos que no se pueden ordenar (en D1).
8. **Medio, aceptado.** El traductor pierde también la dirección de `overlaps before/after`. Entra junto con 1c62.
9. **Medio, aceptado.** `Interval[1, 10] except Interval[null, 5]` da null, Java da `[6, 10]` y cql-execution `(5, 10]`. Entra `except` con el null cerrado, más controles de Period.
10. **Medio, aceptado.** El oráculo por enumeración y las mutaciones nuevas. Las sondas quedan en el scratchpad, y la evidencia final es el área del repo.

## Ronda adversarial 2 (Codex, 26-12-2026): no convergió

4 altos y 3 medios, verificados con las sondas D105-D112 y leyendo los tests. Todos aceptados:

1. **Alto.** Un testigo desconocido ocultaba un cruce false: `Interval(null, 5] overlaps Interval[10, 12]` es false en las dos referencias. Ahora el cruce decide y el testigo solo entra si el cruce es desconocido.
2. **Alto.** El empate de dos altos cerrados de precisión distinta dependía del orden: Java toma el segundo y cql-execution el primero (D111/D112). Ahora gana el de precisión más fina.
3. **Alto.** `collapse` perdía el alcance conocido detrás de un alto null abierto. Se lleva un alcance conocido aparte (D109/D110).
4. **Alto.** El camino con precisión usa la misma regla. Los dos esperados de `engine_interval_precision_test.go:47-48` pasan a true (cql-execution true, Java null).
5. **Medio.** Un límite desconocido no es un candidato, y el oráculo separa las diferencias de forma de las de valor.
6. **Medio.** El criterio de salida admite D3.
7. **Medio.** Se reactiva la fila diferida de `meets after` del ELM, y hay ida y vuelta para las cuatro formas.

## Ronda adversarial 3 (Codex, 26-12-2026): no convergió

Quedan 3 altos y 1 medio. Mi lectura es que los cuatro son correctos y se corrigen con reglas cortas:

1. **Alto.** `collapse` pierde la adyacencia con el alcance conocido: `[10.00000001, 12.0]` es el sucesor de 10.0. La propuesta es probar también `meets` contra el alcance conocido, con un caso `{[1.0, null)}` y un control `10.00000002` que conserve dos.
2. **Alto.** Quedan dos empates sin regla, y en ambos el sucesor del resultado cambia según cuál se elija.
   - Altos abiertos de precisión distinta: `@T10:30:01)` y `@T10:30:00.001)`.
   - Cantidades equivalentes en unidades distintas: `1 'g'` y `1000 'mg'`.

   La propuesta es que, con puntos iguales, gane primero el cerrado y después la precisión más fina, abierto o no. Entre cantidades gana la unidad más granular, según el 008. Se prueba `successor of end of` en los dos órdenes.
3. **Alto.** `Interval[1, null] union Interval[2, null)` no puede perder el máximo cierto del null cerrado. La propuesta es que el null cerrado (el extremo) sea un candidato conocido y gane sobre el desconocido, tanto en el bajo como en el alto.
4. **Medio.** La clasificación por `=` se limita a las diferencias de forma, y las de valor se comprueban fila por fila.

El 26-12 el usuario decidió incorporar los cuatro sin abrir una cuarta ronda. Ya están en el alcance.

## Aprobación

El usuario aprobó el plan el 26-12-2026:

- **D1:** el límite escrito del intervalo que gana; si dos candidatos conocidos no se pueden ordenar, null.
- **D2:** se conserva el null abierto.
- **D3:** `union` y `collapse` prueban `meets` en los dos órdenes, y `meets` queda como lo dejó el 032 (1c68).

La rama `fix/overlaps-union-by-start-and-end` sale de `main` en 6f1de6c, después del merge de #190.

## Code review (Codex)

- **Ronda 1 (26-12-2026):** 3 altos, 6 medios y 1 bajo. Los verifiqué con sondas del motor en la rama y los acepto todos:
  1. **Alto.** Integer y Decimal mezclados se mueven antes de la promoción. `Interval[1,5) overlaps Interval[4.5,4.8]` da false, y `[5,6] union [1.0,4.0]` une por encima de un hueco (D714, que tenía un veredicto equivocado).
  2. **Alto.** `collapse` depende del orden cuando hay alcances iguales en unidades distintas.
  3. **Alto.** `collapse` toma un bajo desconocido como contacto, y el bajo que queda depende del orden.
  4. **Medio.** Un extremo escrito explícitamente no cuenta como el null cerrado: `[1L, max Long] union [2L, null)` pierde el máximo.
  5. **Medio.** El empate de unidades convierte el 1 absoluto, y con temperaturas el offset lo desvía. Se compara por escala.
  6. **Medio.** El chequeo del oráculo sale con 0 aunque haya desacuerdos, y le faltan grillas.
  7. **Medio.** El esperado de D2149 se tomaba de la referencia, y había una palabra en español en un mensaje.
  8. **Medio.** Sobrevive la mutación de una sola dirección de `meets` en `collapse`.
  9. **Medio.** Se quitó el método exportado `types.Interval.Overlaps`. `gofhir/server` no lo usa, pero es API pública, así que se restaura.
  10. **Bajo.** La fila U8 del fixture de ELM fija el defecto del importador. Pasa a diferida, con su esperado semántico.

  Sonnet corrigió los diez, y yo verifiqué lo siguiente el 26-12:
  - los tests de los paquetes tocados, en verde;
  - `034-overlaps-union.sh`: 45 de 45 atrapadas (206 s, 0,51 GB), después de que yo redirigiera una mutación que quedó sin aplicar;
  - una muestra de las filas nuevas de defecto de cql-execution, bien clasificadas: los aumentos vienen de las grillas Decimal nuevas, donde cql-execution usa float.

  El área tiene ahora 2664 filas de oráculo y 636 de enumeración, sin desacuerdos. Java tiene 459 deliberadas y 156 defectos de la referencia; cql-execution tiene 191 deliberadas, 400 defectos de la referencia y 11 propios.

  Antes de la ronda 2 corrí los demás scripts de mutaciones (001-033; 4353 s, 1,2 GB): 849 atrapadas, 1 sobrevivió y 6 no se aplicaron, porque el texto cambió con 034. Las reapunté en 027, 029 y 032:
  - «a tie in value does not go to the closed high» (027) sale. El alto ahora se elige por su punto final, así que el empate es `[.., 5]` contra `[.., 6)`, y lo cubre «collapse keeps the open high on a tie of the ends» de 034.
  - La fila de veredicto propio de 032 pasa a `overlapsunion`, porque `millis` ya no tiene defectos propios: 034 cerró D1023.

  Con eso, 027, 029 y 032 dan 80 de 80 atrapadas (208 s, 0,54 GB).
- **Ronda 2 (26-12-2026): no convergió.** Codex trabajó sobre la copia `/private/tmp/claude-501/cql034r`. Confirmó las diez correcciones de la ronda 1 y que las mutaciones de 034, 027, 029 y 032 se atrapan todas. Dejó 3 altos, 7 medios y 1 bajo. Los verifiqué con sondas D2001-D2012 contra la rama y contra main (`scratchpad/r034/in/r2.cql`).

  Acepto 9:
  1. **Alto.** El método exportado `types.Interval.Overlaps` no promueve Integer a Decimal: `[1,5)` contra `[4.5,4.8]` da `(false, nil)`, y el operador da true.
  2. **Alto.** `collapse` de Integer toma un bajo null abierto como contacto: `{(null,4], (null,9]}` da uno; Decimal ya da dos (D2004 contra D2005).
  3. **Alto.** `collapse` solo compara contra el último grupo. `{(null,4.0], (null,9.0], [8.0,10.0]}` da tres, cuando lo esperado son dos, porque 9 está en `[8,10]` (D2008; main daba uno). Con unidades incomparables, `mg, s, mg` da tres y `mg, mg, s` da dos (D2009 y D2010; esto ya pasaba en main).
  4. **Medio.** `collapse` no toma el extremo escrito como null cerrado: `{[1L, max Long], [2L, null)}` pierde el máximo (D2006). `union` ya lo hace (ronda 1, n.º 4).
  5. **Medio.** Para Quantity, el extremo escrito depende de la unidad. Por eso `[1 mg, max Decimal mg] union [2 g, null)` debe conservar el null abierto (D2007).
  6. **Medio.** `meets before` no promueve: `[1.0,4.0] meets before [5,6]` da true, y `meets` da false (D2002 contra D2003). Es una asimetría nueva.
  7. **Medio.** El oráculo Python pierde el máximo Long escrito, da uno o dos según el orden en la permutación g/mg, y la enumeración no cubre filas de unidades convertibles o incompatibles.
  8. **Medio.** `--check` no detecta que un límite cambie de tipo, de Decimal a Integer (D714).
  9. **Medio.** D2847: cql-execution responde 213 '[degF]' porque su `successor` avanza de a 1. No es una elección de unidad: es un defecto de la referencia.

  Rechazo 2:
  - **plainQuantity.** `Interval[1.2, 4.0] union Interval[2 '1', 3 '1']` da un Decimal y debería dar Quantity, pero main da lo mismo (D2001), y es la conversión implícita de Decimal a Quantity. Va al backlog como 1c70.
  - **Comentario en inglés.** La convención del repo es comentar en inglés; el encargo que le di a Codex decía mal «en español».

  Sonnet corrigió los 9 hallazgos, cada uno con un test que fallaba primero. `collapse` ahora reagrupa por pares hasta un punto fijo (`regroup`) cuando hay un bajo null abierto o Quantity en más de una unidad. El área creció a 3269 definiciones.
  - **Clases, Java:** 463 deliberadas y 198 defectos de la referencia.
  - **Clases, cql-execution:** 216 deliberadas, 448 defectos de la referencia y 11 propios.

  Lo que verifiqué yo el 26-12:
  - las sondas D2002-D2012 dan lo esperado;
  - `--check` da 0 desacuerdos (2948 filas de oráculo, 914 de enumeración y 36 completaciones);
  - las mutaciones 008, 031, 033 y 034 dan 133 de 133 (2018 s, 0,52 GB);
  - Sonnet corrió las de 027, 029 y 032: 28, 13 y 39 atrapadas.
- **Ronda 3 (26-12-2026): no convergió.** Codex confirmó las correcciones 1-6, 8 y 9 de la ronda 2; la 7 quedó a medias (la permutación g/mg). Dejó 3 altos y 7 medios. Los verifiqué contra la rama y main con las sondas D3001-D3013 (`scratchpad/r034/in/r3*.cql`):
  1. **Alto, regresión de la ronda 2.** `regroup` supone que el primer grupo empieza antes. `collapse {[100,101] mg, [2,3] s, [1,2] mg} per 1 'mg'` da `[1, 101] mg` y tapa un hueco de 98 mg; en el orden inverso da tres (D3001 contra D3002).
  2. **Alto.** `regroup` pierde el alcance conocido del grupo. `collapse {(null,9.0], [7.0,null), [7.0,10.0]}` da dos; main daba `(null, null)` (D3003).
  3. **Alto, regresión.** `(null,4.0] overlaps (null,4.0]` da null; main da true, y `contains 4.0` da true (D3004).
  4. **Medio, regresión de la ronda 2.** El máximo de Quantity es el Decimal máximo con unidad '1'. `[1 '1', max] union [2 '1', null)` pierde el máximo escrito (D3005).
  5. **Medio.** `collapse {(null,4L], [minimum Long,5L]}` pierde el mínimo; `union` lo conserva (D3006 contra D3007).
  6. **Medio, ya pasaba en main.** `collapse` per day de `[@2019-12-01,@2020-01-15]`, `[@2020-01,@2020-01]` y `[@2020-01-10,@2020-01-12]` deja tres, aunque el primero contiene al tercero (D3008). La condición de `regroup` no cubre las precisiones mezcladas.
  7. **Medio.** `regroup` es cuadrático. Medí 2000 singletons más un bajo null abierto (D3013): 0,31 s, contra 0,07 s sin el null (D3012). Con 4000, 1,08 s.
  8. **Medio, informado por Codex y sin verificar por mí.** El `collapse` del oráculo Python da uno en D3105 y dos en D3106, y cambiar D3105 a null pasa `--check`.
  9. **Medio, informado por Codex y sin verificar por mí.** El diagnóstico de «paso de a 1» de D3131 no comprueba el incremento.

  Por la regla de tres rondas, me detengo y consulto al usuario.

  **Decisión del usuario (26-12-2026): acotar `collapse`, sin cuarta ronda.**
  - Se quita `regroup`.
  - `collapse` con un bajo null abierto en listas de tres o más, o con unidades incomparables, deja de afirmarse en este incremento. Va al backlog como 1c71, con las sondas D2008, D2009, D3001-D3003, D3008 y D3013. Un bajo null abierto sigue sin ser contacto (ronda 2, n.º 2).
  - Se corrigen los hallazgos 3, 4 y 5 de la ronda 3, y los del oráculo (8 y 9) después de verificarlos.
  - Se cierra con `make check`.

  Sonnet hizo la pasada final. Escribió las correcciones antes que los tests. Como compensación, verifiqué con las sondas que los tests fallan con el código de la ronda 2:
  - B1 falla en el test a mano y en `TestIntervalOverlapsMethod`.
  - B2 y B3 dan false con el código de la ronda 2 y true en la rama.

  Los hallazgos 8 y 9 del oráculo:
  - **8: no se reproduce.** Esas filas quedaron diferidas, y cambiar cualquiera de las 2911 filas afirmadas a `null`, a `true` o a `List[]` hace fallar `--check`.
  - **9: real.** El diagnóstico de «paso de a 1» ahora exige una diferencia exacta de `1 - 1e-8`.

  Resultados:
  - **Área:** 3243 definiciones y 0 desacuerdos.
  - **Clases, Java:** 472 deliberadas y 166 defectos de la referencia.
  - **Clases, cql-execution:** 217 deliberadas, 420 defectos de la referencia y 11 propios.
  - **Mutaciones 034:** 59 de 59 atrapadas.
  - **Diferencial main contra rama, fuera del área:** las mismas 54 filas ya explicadas (collapses 9, millis 6, mixeddates 8, openbounds 24 y openboundsoffset 6).

  **Backlog 1c71:** `collapse` con un bajo null abierto entre tres o más intervalos, con Quantity de unidades incomparables, o con precisiones mezcladas. Las sondas son D2008-D2010, D3001-D3003, D3008 y D3013, en `scratchpad/r034/in/r2.cql` y `r3*.cql`.

## Cierre (26-12-2026)

- **`make check`:** fmt, lint (0 issues), tests y zonas en verde. Las mutaciones se cortaron dos veces: la primera, el sistema detuvo el proceso por falta de memoria; la segunda, terminó la sesión. Las retomé desde el script donde se cortaron:
  - 001-007 pasaron dentro de `make check`;
  - 008-034 pasaron en una corrida aparte (3719 s, 0,56 GB);
  - 031 falló en su línea base y se corrigió (abajo): 44 de 44.
- **Lo que hizo fallar a 031:**
  - En la pasada final, `except` pasó a leer sus puntos con `intervalPoints` (punto 5 del plan: el null cerrado es el extremo). Las cuatro mutaciones de 031 sobre `except` buscaban `StartPoints`/`EndPoints`, y se reapuntaron con la misma intención.
  - El texto de cuatro veredictos de `openbounds` y `openboundsoffset` (D1623, D1760, D1789 y D576) estaba escrito a mano. Se reemplazó por el que produce `openbounds-area.py --verdicts`. La clase sigue igual: deliberada.
- **Diferencial main contra rama:** fuera del área se mueven 54 filas, todas explicadas: collapses 9, millis 6, mixeddates 8, openbounds 24 y openboundsoffset 6.
- **Área `overlapsunion`:**
  - 3243 definiciones;
  - `--check` sin desacuerdos;
  - Java: 472 deliberadas y 166 defectos de la referencia;
  - cql-execution: 217 deliberadas, 420 defectos de la referencia y 11 propios.
- **Code review:** no convergió en la ronda 3. Por decisión del usuario se acotó `collapse` y no hubo cuarta ronda.
- **Backlog nuevo:**
  - 1c70: `union` entre Decimal y Quantity da Decimal;
  - 1c71: `collapse` con un bajo null abierto entre tres o más intervalos, con unidades incomparables o con precisiones mezcladas.
- **Siguen en el backlog:** 1c63 y 1c65-1c69.
