# 037 · Las palabras `starts`, `ends`, `start` y `end` de una frase de tiempo, y `before`/`after` por `Start` y `End`

Backlog 1c80 y 1c79, y parte de 1c75. Rama `fix/timing-boundary-words` desde 2264b14.

## El estándar (CQL 1.5.3)

- **Language Semantics, Timing Phrases:** «The general approach for each timing phrase is to transform it to an equivalent representation in terms of either a direct comparison, or a comparison involving a duration calculation». `A starts before start B` es «equivalent to: start of A before start of B»; `A starts same day as start B`, «start of A same day as start of B». Lo mismo con cantidades y con `within`.
- **Author's Guide, tabla 2-R:** `same as`, `before`, `after` y `within…of` admiten las dos palabras; `during`, solo la inicial; `includes`, solo la final. «A yes in the Beginning Boundary column indicates that the operator can be preceded by starts or ends **if the left comparand is an interval**», y la final, «if the right comparand is an interval». Un punto se usa «without the boundary access modifiers».
- **Author's Guide:** «The occurs keyword is both optional and ignored by CQL».
- **Appendix B, Before y After (Intervals):** el punto se compara con «the start of the interval» o «the end of the interval», y «This operator uses the semantics described in the Start and End operators to determine interval boundaries».

No se encontró en el texto una equivalencia escrita para `includes start`: se deduce de la tabla 2-R, de la gramática y del enfoque general.

## Las referencias

- **Java, código leído** (`Cql2ElmVisitor.kt`): cada palabra envuelve su operando en `Start` o `End`. `includes start` se vuelve `Contains` y `starts during`, `In`.
- **Java 5.8.0 y cql-execution 3.3.2, ejecutados:** 164 frases en 1022 filas. En 78 filas las dos coinciden entre sí y contradicen al motor. cql-execution evalúa el ELM que produce Java, así que no es una segunda lectura de la gramática.

## Los defectos

1. **La palabra final se ignora** en `same … as`, `before`, `after` y `includes`: `builder.go` solo la lee en `within`. `Interval[4, 9] includes start Interval[5, 20]` da false y es true.
2. **`before`, `after`, `on or before` y `on or after` leen el límite escrito, no `Start` y `End`:**
   - punto contra intervalo: `@2020-01-05 before Interval(@2020-01-05, @2020-01-09)` da false y es true; `1 before Interval(1, 5]`, igual;
   - intervalo contra intervalo: `Interval[1, 5) before Interval[5, 9]` da false y es true.
3. **ELM pierde las dos palabras** (1c79), y el importador lee `ProperContains` y `ProperIn` como null (1c75).
4. **Las palabras se aceptan sobre un punto**: `@2020-01-05 starts before @2020-01-06` da true; Java da error de traducción.

## Diseño

- **`compiler/builder.go`:** `VisitTimingExpression` envuelve el operando izquierdo en `OpStartOf`/`OpEndOf` por la palabra inicial, y el derecho por la final. `occurs` se ignora. La palabra final se lee del último token de la frase, no de su texto.
- **`ast.TimingOp`:** se quitan `Boundary` y `RightBoundary`, y las ramas de `eval` que los leían. `gofhir/server`, único consumidor, no los usa (buscado en su código).
- **`funcs` y `eval`:** las cuatro comparaciones usan `Start` y `End`, con el null cerrado como extremo del tipo. Un `Start` sin sucesor (`Interval(@9999-12-31, null]`) da null, no un error, también con precisión, y lo mismo un paso fuera del tipo: un Decimal o una Quantity mayor que el máximo, y un Integer que sale de los 32 bits (`Interval(2147483647, null]`), salvo que el tipo estático del intervalo sea Long.
- **`compiler/pushdown.go`:** `start of E.period during X` filtra igual que `E.period during X`, porque un intervalo que empieza o termina en X se cruza con X. Sin esto, la consulta pierde el filtro que hoy tiene. `RetrieveRequest.DateRange` ya se define como lo mínimo que la búsqueda debe cubrir; el comentario dirá además que una fila cuenta si su elemento **se cruza** con el rango, que es lo que `overlaps` ya exige.
- **`eval`, retrieve:** solo un intervalo viaja como `DateRange`. Hoy `E.period during L`, con `L` una lista, envía la lista.
- **`sema/infer.go`:** `start of` acepta un choice con alguna rama intervalo, como `Observation.effective`. Java lo traduce sin error. Un valor de otra rama da null.
- **`included in` y `includes` con palabra** son `In` y `Contains`, el mismo nodo que `in` y `contains`, como hace Java; así CQL y ELM responden igual sin que el traductor adivine. La forma escrita a mano `(start of X) included in Y` no cambia. Con «properly», ELM escribe `ProperIn` y `ProperContains`, y el importador los lee cuando el contenido es un `Start` o un `End`; los demás siguen en null (resto de 1c75: una lista de listas pide distinguir elemento de lista). `pushdown.go` reconoce el nuevo nodo.

## Decisiones (aprobadas por el usuario el 28-12-2026, sin cuarta ronda adversarial)

- **D1. Rechazar las palabras sobre un punto**, con el mismo error que da hoy `start of` sobre un punto. Lo pide la tabla 2-R y lo hace Java. Rompe bibliotecas que hoy compilan; ninguna de las 19 eCQM. **Recomendado: rechazar.**
- **D2. Un null cerrado numérico responde null** en las frases con palabra, porque `end of Interval[2, null]` ya da null. Hoy el motor contesta sin comparar los extremos, y acierta o no según el caso:

  | expresión | hoy | correcto | con el 037 |
  |---|---|---|---|
  | `Interval[2, null] ends during Interval[1, 9]` | false | false | null |
  | `Interval[1, null] includes end Interval[2, null]` | true | true | null |
  | `Interval[2, null] ends during Interval[1, null]` | false | true | null |
  | `Interval[2, null] ends during {null as Integer}` | false | false | **true** |

  La última fila es una respuesta falsa nueva: `end of` da null, y la lista contiene un null. La forma escrita `end of Interval[2, null] in {null as Integer}` ya da true hoy. El arreglo es dar el máximo del tipo, que pide el tipo estático: 1c65. **Recomendado: aceptarlo como límite escrito, con un test que lo fije, y hacer el 1c65 como siguiente incremento.**

- **D3 (aprobada por el usuario el 28-12-2026, durante la verificación). `before`, `after` y sus formas con `on or` y `same or` entre dos puntos numéricos se contestan** (1c86 entra en el 037): cada punto se lee como el intervalo `[x, x]`.
  - Motivo: el plan decía que `Interval[1, 5] starts before start Interval[2, 9]` «sigue en null», y con la palabra al final no era así. `5 before start Interval[5, 9]` daba false, que es correcto, porque el motor ignoraba la palabra; con el 037 pasaba a null. Eran 68 filas de `timingwords`.
  - Estándar: Appendix B solo define esas sobrecargas entre puntos para Date, DateTime y Time. Timing Phrases reduce la frase a `start of A before start of B`, y Same Or Before (Intervals) dice «the point values are implicitly converted to an interval starting and ending on the given point value». Aplicarlo a dos puntos es una extensión; Java 5.8.0 y cql-execution 3.3.2 contestan igual (ejecutados).
  - Medido en una copia: cierra las 301 filas de 1c86 y ninguna otra área se mueve.

## Fuera de alcance

- ELM pierde la cantidad de `3 days or less before` y de `within 3 days of`: 1c85.
- `A starts within 3 days of start B` con B null da null, y el texto pide false («and B is not null»): ya era así, con palabras y sin ellas: 1c87.
- `Interval[1, null] before Interval[5, 9]` con números da null y es false: 1c65, ya era así.
- Las frases que las dos referencias rechazan y el motor contesta, como `same day as` entre un punto y un intervalo.
- **Conflicto del estándar:** Appendix B acepta en `properly includes` un punto igual al inicio («not a unit interval containing only the point»), y ELM ProperContains no («greater than the starting point»). El motor ya sigue a ELM, como Java. Queda anotado para HL7. *Corrección (28-12-2026, code review 1):* la suite oficial ya eligió el Appendix B (cql-tests 152 y 159); el motor lo cumple con un límite abierto y no con uno cerrado (1c52).

## Tests

1. **Unitarios, antes del código:** una fila por frase y palabra, con la equivalencia del estándar como valor esperado; límites abiertos de cada tipo en las cuatro comparaciones, para punto e intervalo; el último valor de cada tipo; los errores de D1; el choice de FHIR con Period y con dateTime.
2. **Propiedad metamórfica:** cada frase con palabras responde igual que su forma escrita con `start of` y `end of`, por CQL y por ELM. Las frases con cantidad, solo por CQL.
3. **ELM:** se comprueba el nombre del operador escrito, y se importan fixtures con ELM del traductor de Java, no propio.
4. **Consulta:** el proveedor recibe el filtro de fechas con `starts during` y `ends during`, y ninguno con `starts before`; las filas son las mismas con el filtro y sin él, con un proveedor que busca por cruce. Una lista a la derecha no viaja como rango.
5. **Área `timingwords`** (`testdata/snapshots`), generada por `scripts/timingwords-area.py`, con oráculo en Python y cada divergencia clasificada. Cubre las frases, los límites abiertos, cerrados y null, Integer, Long, Decimal, Quantity, Date, DateTime, Time, listas, incertidumbres y precisiones mixtas.
6. **Volcado eCQM** idéntico (3345 líneas) y `TestECQMCases`.
7. **Mutaciones** (`scripts/mutations/037-timing-words.sh`): palabra ignorada, `start` y `end` cambiados, `occurs` leído como `starts`, operandos cruzados, límite escrito en vez de `Start`/`End` en cada comparación, dirección cambiada, filtro de consulta quitado o aplicado a `starts before`, nombre de ELM, choice, error del sucesor sin atrapar en cada camino, Integer pasado de 32 bits aceptado, lista enviada como rango.

## Prototipo medido (28-12-2026)

- 1268 expresiones contra Java 5.8.0 y cql-execution 3.3.2. Donde las dos dan el mismo valor, quedan 16 distintas, todas null en el motor: cinco de 1c87 y once de 1c65. Hay otras 73 que las dos rechazan y el motor contesta.
- La suite completa pasa.
- Volcado eCQM idéntico, y `TestECQMCases` pasa.
- La consulta con `starts during` conserva su filtro, y el choice de FHIR responde como antes.
- Con cantidad, 23 filas siguen dando otra respuesta por ELM (1c85).

## Criterio de salida

- Ninguna fila sin clasificar en `timingwords`, y ninguna otra área movida salvo filas previstas y explicadas.
- Todas las mutaciones detectadas, eCQM idéntico y `make check` en verde.
- Sin dependencias nuevas.

## Ronda adversarial 1 (Codex, 28-12-2026): no convergió

| # | sev. | hallazgo | resolución |
|---|---|---|---|
| 1 | alta | `Observation.effective starts before X` pasaría a ser un error | **Aceptado:** `start of` acepta el choice |
| 2 | alta | `E.period starts during MP` pierde el filtro de la consulta | **Aceptado:** `pushdown.go` lee a través de `start of` |
| 3 | alta | ELM escribe `Includes` con un punto, y no importa `ProperContains` ni `ProperIn` | **Aceptado** |
| 4 | alta | D2 pasa un false correcto a null | **Aceptado:** D2 cambia. `start of Interval[null as Date, null as Date]` es 1c63, y las dos referencias también dan null |
| 5 | alta | Falta «and B is not null» en las frases con cantidad | Confirmado, pero previo, y el cambio no lo mueve: 1c87 |
| 6 | alta | `1 before Interval(1, 5]` da false | **Aceptado y ampliado:** también falla entre intervalos |
| 7 | media | El sucesor del último valor da un error | **Aceptado:** da null. El cambio de true a null con Date y DateTime mezclados a la hora sigue la equivalencia del estándar |
| 8 | media | Appendix B y ELM se contradicen en `properly` | **Aceptado:** registrado |

## Ronda adversarial 2 (Codex, 28-12-2026): no convergió

| # | sev. | hallazgo | resolución |
|---|---|---|---|
| 1 | alta | Con un proveedor que busca por contención, el filtro pierde filas | **Aceptado en parte:** el contrato pide cubrir el rango, y `overlaps` ya rompería a ese proveedor. Se aclara el comentario de `DateRange`. `gofhir/server` busca por cruce (leído: `translateInterval` y `dateElemMatch`) |
| 2 | alta | Una lista a la derecha viaja como rango de fechas | **Aceptado:** previo para `during`, y el cambio lo extendía |
| 3 | alta | `ProperContains` importado con una lista de listas da false | **Aceptado:** solo se importa con `Start` o `End`; el resto sigue en 1c75 |
| 4 | alta | El extremo de D2 da el máximo de Integer para un Long, y no usa la unidad por defecto | **Aceptado:** el extremo numérico sale del incremento |
| 5 | alta | `(end of Interval[2, null]) + 1` pasa del máximo | **Aceptado:** resuelto al salir D2 |
| 6 | alta | `2147483647 before Interval(2147483647, null]` da true; el sucesor con precisión da error | **Aceptado:** los dos dan null. `1.0 after Interval[2.0, null]` es 1c65 y ya era null |

## Ronda adversarial 3 (Codex, 28-12-2026): no convergió; se consulta al usuario

Los cinco hallazgos se confirmaron ejecutando main, el prototipo, Java y cql-execution. Las resoluciones están en el diseño, pero **no se han medido en el prototipo**.

| # | sev. | hallazgo | resolución propuesta |
|---|---|---|---|
| 1 | alta | La guarda de 32 bits no ve un parámetro Integer, y rechaza un intervalo Long escrito con un límite Integer | Decidir por el tipo estático del intervalo; sin tipo, null |
| 2 | alta | `(maximum Decimal) before Interval(maximum Decimal, null]` pasa de false a true | Un paso mayor que el máximo da null |
| 3 | alta | `Interval[2, null] ends during {null as Integer}` pasa de false a true | Límite escrito en D2: 1c65 |
| 4 | media | D2 decía «siempre false», y `includes end` acertaba con true | Texto de D2 corregido |
| 5 | alta | `starts during` una lista responde null por CQL y false por ELM | `starts during` se construye como `in`: false por las dos vías, como hoy y como las dos referencias |

## Implementación (28-12-2026)

- Hecho como dice «Diseño», con D1, D2, D3 y las resoluciones a–d. D3 se limita a números y cantidades y sin precisión: sin ese límite `'a' before 'b'`, `true before false` y `Concept before Concept` empezaban a contestar. `TimingOp.Boundary` y `RightBoundary` ya no existen.
- Pruebas: `engine_timing_words_test.go`, fallaban antes; área `timingwords` (2.697 filas, oráculo `scripts/timingwords-area.py`: 2.460 coinciden, 1c52 79, 1c65 111, 1c87 40, y 7 de la clase previa de abajo); `scripts/mutations/037-timing-words.sh`.
- `properly` con un punto: el oráculo lee Appendix B, *Properly Includes* (solo excluye el intervalo unitario del punto; cql-tests 152). Donde el motor pide que el punto difiera de un límite cerrado quedan filas 1c52; donde solo Java difiere, defecto de la referencia (clinical_quality_language 1854). No hay filas deliberadas.
- Contenedor de tipo choice (code review 2): no se elige una rama al compilar. Se acepta si alguna rama es, convertida, un intervalo o (sin precisión) una lista; al evaluar decide el valor, y lo que no es contenedor del elemento es null. `In` y `Contains` importados convierten un `FHIR.Period`; con `effectiveDateTime` por ELM siguen dando true (1c92).
- `start of` y `end of` siguen el tipo declarado, también sobre un operando de función, un alias o un `let`: cierra el caso que el plan 013 dejó documentado.
- El volcado eCQM es idéntico al de main.
- Se actualizaron las mutaciones de 024, 025, 032 y 036 cuyo texto de destino cambió.
- Medido en las referencias (resoluciones a–d): a) con un parámetro Integer `Interval(2147483647, null]`, Java da `TypeOverflow` y cql-execution un error; nosotros null. El caso Long da true en Java y falla en cql-execution. b) las dos dan error; nosotros null. c) `starts during {…}` e `includes end` coinciden con las dos.

Defectos previos vistos y no corregidos (para el backlog):

- `within` de un intervalo con un límite null abierto responde null sin mirar si el límite conocido ya decide.
- `same day as` contra un intervalo sin sucesor (`Interval(@9999-12-31, null]`) da error en vez de null.
- `start of` y `end of` siguen dando 2147483648 por ELM importado (sin tipo estático).

## Code review, ronda 1 (Codex, 28-12-2026): no convergió

Cada hallazgo se reprodujo en la rama, en 2264b14, en Java 5.8.0 y en cql-execution 3.3.2 (los que dependen de un proveedor, solo en la rama y por lectura).

| # | Hallazgo | Resolución |
|---|---|---|
| 1 alto | `let X: E.period where (start of E.period) in X`: el filtro de fechas evalúa un `X` externo y pierde filas. `E.period during X` ya lo hacía en main; el 037 lo extiende a `start of … in` | Aceptado: un rango que nombra un `let` de la consulta no viaja, en ninguna de las formas |
| 2 alto | `1 'cm' 3 'cm' or less before 100 'cm'` da true; main null, las referencias false | Aceptado: D3 no se aplica a una frase con cantidad. Con intervalos ya daba true en main: 1c89 |
| 3 medio | `P starts before 3000000000L`, con `P` Integer `Interval(2147483647, null]`: null → true, porque `start of P` da 2147483648 | Aceptado: `start of` y `end of` dan null cuando el tipo estático es Integer y el paso sale de él. Cierra el defecto previo anotado arriba |
| 4 medio | `Interval(1, 5] properly includes start Interval[2, 9]` da true; Java false (ELM ProperContains, «greater than the starting point») | **Rechazado**, tras aceptarlo primero. Appendix B, *Properly Includes*: «returns true if the interval contains (i.e. includes) the point, and the interval is not a unit interval containing only the point»: true es correcto. cql-tests lo confirmó el 08-12-2026 (issue 152, PR 159: `TimeProperContainsStart` pasa de false a true), y el false de Java está reportado como defecto (clinical_quality_language 1854). El motor sigue dando false con un límite **cerrado** igual al punto: es el 1c52, fuera de alcance por el plan 036 |
| 5 medio | `1.5 before Interval(1, 2.0]` por nuestro ELM da true; por CQL, false | Al backlog, 1c88: el traductor no escribe ninguna conversión numérica, y `start of Interval(1, 2.0]` ya daba 2 por ELM |
| 6 medio | `Interval[M, M] same day or after Interval(M, null]`, con M el último día: null; las dos referencias true | Aceptado: solo el extremo sin sucesor es desconocido |
| 7 medio | `start of P` con `P` de tipo `Choice<FHIR.Period, Interval<DateTime>>` se rechaza (ya en main; las referencias contestan), y `width of O.effective` deja de rechazarse al compilar | Aceptado: las dos |
| 8 medio | `X starts during O.effective` no compila; en main compilaba | Aceptado: la membresía acepta un choice con una rama de intervalo |
| 9 bajo | El oráculo ignora `properly` contra una lista | Aceptado |
| mutante | Rechazar el paso de un Long por debajo de −2³¹ sobrevive | Aceptado: test nuevo |

## Code review, ronda 2 (Codex, 28-12-2026): no convergió

Reproducidos en la rama y en 2264b14, salvo el 1 en ELM, visto por lectura (`In` importado no convierte el Period).

| # | Hallazgo | Resolución |
|---|---|---|
| 1 alto | `X starts during O.effective` por nuestro ELM: false con un Period; main true | Aceptado: `In` y `Contains` importados convierten el contenedor FHIR, como ya hace la frase. Con `effectiveDateTime` da true por ELM, igual que en main: falta el tipo estático, 1c92 |
| 2 alto | `X in P`, con `P Choice<Interval<Integer>, Interval<Date>>`, depende del orden de las ramas; `1 in P` da error | Aceptado, junto con 4 y 5: **no se elige una rama al compilar**. Se acepta el choice que tenga una rama de intervalo o de lista, y al evaluar decide el valor: si no es un contenedor, o sus puntos no se comparan con el elemento, null |
| 3 medio | `F(I Interval<Integer>): I starts before 3000000000L` pasa de null a true en el borde | Aceptado: el tipo declarado del operando también cuenta. Cierra el caso que el plan 013 dejó documentado |
| 4 medio | `Interval(null, null) starts during O.effective` deja de compilar | Resuelto por 2 |
| 5 medio | `1 in day of P`, con `P Choice<List<Integer>, String>`, da true; main lo rechaza | Con precisión solo cuenta una rama de intervalo |
| mutantes | Solo el primer `let`; última rama compatible; cualquier contenedor | El primero, con un test; los otros dos desaparecen con el rediseño |

## Code review, ronda 3 (Codex, 28-12-2026): no convergió

**Decisión del usuario (28-12-2026):** corregir los hallazgos 1 a 3, aceptar el residuo del 3 (1c94) y cerrar sin cuarta ronda.

Los cuatro se reprodujeron en la rama y en 2264b14. Las tres primeras correcciones se midieron en una copia: los casos responden bien, la suite pasa y el volcado eCQM es idéntico.

| # | Hallazgo | Propuesta |
|---|---|---|
| 1 alto | `1 'mg' in O.value`, con un `valueQuantity` que trae `comparator`, da un error que detiene la evaluación; se espera null. main rechaza la frase al compilar | Comprobar que el valor se convierte a un intervalo antes de convertirlo, también en `start of` y `end of` y en el ELM importado |
| 2 medio | `3 in P`, con `P Choice<Interval<Integer>, Interval<Date>>` y un límite incierto, da null; es true. main rechaza la frase | Comparar el tipo del punto con un valor de la incertidumbre |
| 3 medio | Con `F(I Interval<Integer>)` y `F(I Interval<Long>)`, `F(Interval[3000000000L, 3000000001L])` con `start of I` pasa de 3000000000 a null: la sobrecarga se elige al evaluar | Dar null solo cuando el paso cruza el borde del tipo. Queda un residuo: `Interval(2147483647L, …]` por esa sobrecarga da null y es 2147483648 |
| 4 medio | `O.value in {O.value}` con un Quantity de FHIR da false; es true | Ya era así en main: backlog 1c93 |
| mutantes | Elemento incierto, solo el límite inferior, la guarda en contenedores simples, el elemento sin convertir por ELM, y la precisión perdida por ELM | Tests nuevos |

### Correcciones de la ronda 3

- **1.** Un valor FHIR que el modelo no convierte a un intervalo no se convierte cuando se espera un contenedor (`convertsToScalar`, `eval/conversion.go`): da null.
- **2.** `ordersAgainst` compara con un valor de la incertidumbre, tanto en el punto como en los límites.
- **3.** `boundaryWithinItsType` recibe el límite y da null solo si el paso sale de los 32 bits. El residuo aceptado queda en `TestAnOverloadedStartKeepsALong`.
- **Mutantes.** Los cinco tienen test y mutación. Al sumar las mutaciones de los arreglos apareció uno equivalente (`closed`); se eliminó la condición, que era redundante.
- **ELM importado, medido contra 2264b14** con el operador del ELM cambiado a mano: `O.value contains 1 'mg'` con un `valueRange` pasa de false a true, que es lo correcto. Con un `valueQuantity` como contenedor, ELM mal tipado, true o false pasan a null, igual que desde CQL.
- **Fuera de alcance, sin corregir:** `width of` sobre un choice con un valor escalar lo sigue convirtiendo.
- Estas correcciones no pasaron por Codex, por decisión del usuario.

## Cierre (28-12-2026)

`make check` y `scripts/references.sh check` en verde. Pendiente: 1c52, 1c65, 1c87, 1c90, 1c93 y 1c94.
