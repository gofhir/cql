# 039. Un null cerrado es el extremo de su tipo

Backlog 1c65. Rama `fix/numeric-null-end-of-type`, desde 8c6a613.

## Problema

`end of Interval[1, null]` da null, y por el texto es 2147483647. No es solo una respuesta que falta: hay respuestas equivocadas.

| Expresión | main | correcto |
|---|---|---|
| `Interval[1, null] starts Interval[1, 5]` (también Long, Decimal y Date) | true | false |
| `Interval[null, 5] ends Interval[1, 5]` | true | false |
| `Interval[-2147483648, 9] includes Interval[null, 9]` | false | true |
| `Interval[1, null] properly includes Interval[1, 2147483647]` | true | false |
| `Interval[2147483647, null] properly includes 2147483647` | true | false |
| `Interval[1, null] ~ Interval[1, 2147483647]` | false | true |
| `end of Interval[1, null] in {null as Integer}` | true | false |
| `Interval(null, 5] = Interval[null, 5]` | true | null |
| `Interval[1, null) starts Interval[1, 5]` | true | null |

## Estándar (CQL 1.5.3, https://cql.hl7.org/N1A/, leído el 29-12-2026)

- Appendix B, Start: «If the low boundary of the interval is closed and the low value of the interval is not null, this operator returns the low value of the interval. Otherwise, the result is the minimum value of the point type of the interval.» End es simétrico.
- ELM, Interval: «If the low bound of the interval is null and closed, the interval is interpreted to start at the minimum value of the point type, and computations involving the low boundary will be performed with that value.» El null abierto es una incertidumbre.
- ELM, Interval: «The static type of the low bound determines the type of the interval, and the high bound must be of the same type.»
- Contains e In: con límite cerrado null, «the result of the boundary comparison is considered true». `contains` no cambia.
- Maximum: Integer 2^31-1, Long 2^63-1, Decimal 99999999999999999999.99999999; Quantity, «the maximum representable decimal value with a default unit (1)».
- El texto no dice cómo se convierte un null cerrado entre intervalos de Integer, Long y Decimal, ni qué es `Interval[null, null]` cerrado.

## Referencias, ejecutadas (209 sondas; Java 5.8.0 y cql-execution 3.3.2)

- **Java** toma el extremo del tipo al que se **convierte** el intervalo: `Interval[1, null] ends Interval[0L, 9223372036854775807L]` es true y `… ends Interval[0L, 2147483647L]` es false. Al extremo de una Quantity le pone la unidad del otro límite.
- **cql-execution** usa siempre el extremo de 32 bits, también para Decimal y Quantity, y no evalúa parte de los Long. Solo sirve de guía con Integer.
- `width` y `Size` que no caben: Java da -2147483648 o un error, según el caso; cql-execution pasa de 32 bits. Por el texto, un resultado que no se puede representar es null.

## Diseño

El null no se puede reemplazar al construir el intervalo, porque su valor depende del tipo al que se compara. Se conserva el null y se resuelve en cada operador.

1. **El tipo viaja con el valor.** `types.Interval` gana el campo exportado `Point` (`PointUnknown`, `PointInteger`, `PointLong`). Solo Integer y Long lo necesitan: en ejecución los dos son `fptypes.Integer`. Los demás tipos se saben por el otro límite. **Es una adición a la API pública**; `NewInterval` no cambia y deja `PointUnknown`.
2. **Quién lo escribe:** `evalIntervalExpr`, desde el tipo estático. En ELM importado, desde el literal o el `As` de los límites; con cualquier otra expresión, o un `As` de otro tipo, no se sabe. `start of`, `end of`, `width`, `Size` y las frases de tiempo lo completan con el tipo estático de su operando, igual en su forma de operador y de función. Al llamar una función, un argumento `Interval<Integer>` dado a un operando `Interval<Long>` pasa a ser de Long. La conversión de `Interval<Integer>` a `Interval<Long>` la registra la fase semántica (`sema.NumericPromotion`), como ya hace con la de Integer a Decimal, y se aplica en el mismo lugar: cubre listas, `if` y `Coalesce`. Al promover a Decimal o Quantity el campo se borra.
3. **Integer solo si es cierto.** `sema` puede llamar Integer a algo que vale un Long, así que se exige `certainInteger`. Sin certeza queda `PointUnknown`: el extremo es uno de los dos, 2147483647 o 9223372036854775807, y una comparación se responde solo si da lo mismo con ambos (`overEitherPoint`).
4. **Quién lo lee:** `Interval.Extreme` da el extremo. Lo usan `start of`, `end of`, `width`, `Size`, `point from`, las frases de tiempo, `includes`, `=`, `~`, `meets`, `overlaps` y `except`. Dos intervalos se emparejan antes: Long junto a Integer es Long; Decimal junto a Integer es Decimal.
5. **Dos null cerrados en el mismo extremo** son el mismo punto aunque no se sepa el tipo.
6. **`starts` y `ends`** se reescriben con Start y End y un `and` de tres valores, para todos los tipos, fechas incluidas. Un null abierto se compara como rango: `Interval[1, 1] starts Interval[1, null)` es true con cualquier valor del límite.
7. **`=` con un null abierto en un solo lado** deja de ser un sí o un no: ese extremo es desconocido, y el resultado es false solo si el otro extremo difiere.
8. **Equivalencia:** un null cerrado se comporta igual que el extremo escrito, también en lo que el motor ya hace mal con él. `(end of Interval[1, null]) + 1` es null, como `2147483647 + 1`. En cambio `First({end of Interval[1, null]}) + 1` da 2147483648, como hoy `First({2147483647}) + 1`: es 1c67 (D4).
9. **Los resultados conservan el null como está escrito,** en `union`, `intersect`, `except` y `collapse`, salvo en un empate con el extremo escrito: gana el escrito, porque una conversión posterior a Long no lo mueve. `Interval[1, null] intersect Interval[0, 2147483647]` da `Interval[1, 2147483647]` en los dos órdenes, y `collapse` igual. Es un ajuste a la decisión D1 del plan 034, donde ganaba el primero. `expand` sigue sin resultados, que el texto permite: «implementations are allowed to not return results for such an interval» (Appendix B, Expand).
10. **`as` entre `Interval<Integer>` e `Interval<Long>`** da null cuando el tipo se conoce («If the argument is not of the specified type at run-time the result is null», Appendix B, As). `convert` sí convierte, y convierte también los límites a Decimal y a Quantity.

## Decisiones para el usuario

- **D1. Campo nuevo en `types.Interval`.** Recomendado. La alternativa, resolver solo con el tipo estático en el operador, pierde el tipo en listas, tuplas y funciones: `First({ Interval[1, null] }) before Interval[5, 9]`, o `{ Interval[1, null] } contains Interval[1, 2147483647]`. Costo: dos intervalos de iguales límites y distinto `Point` son distintos con `==` de Go, aunque iguales con `Equal`. El tamaño del struct no cambia (40 bytes) y el servidor, único consumidor, solo usa `NewInterval`.
- **D2. Unidad del extremo de una Quantity.** Recomendado: unidad `1`, la del texto. `end of Interval[1 'cm', null]` da el máximo con unidad `1`; ese valor no se compara con centímetros (sí con `%`, que es convertible a `1`), así que las demás operaciones sobre ese intervalo siguen como hoy. Las dos opciones difieren así: Java usa la unidad del otro límite y responde `Interval[1 'cm', null] before Interval[5 'cm', 9 'cm']` con false, donde esta da null. Manda el texto y la diferencia se registra; la frase parece pensada para `maximum Quantity`, no para intervalos, y es candidata a observación a HL7.
- **D3. Integer sin certeza queda en null.** Recomendado. Medido en el prototipo: `end of Interval[First({1}), null]`, `… Interval[if true then 1 else 2, null]` y `({1, 2}) X return end of Interval[X, null]` siguen en null, mientras que `end of Interval[Count({1}), null]` y `Interval[1 + 1, null]` ya dan 2147483647. Ampliar la certeza es 1c67.
- **D4. Desborde después de pasar el extremo por `First`, `if` o una función.** Recomendado: aceptarlo como parte de 1c67. Hoy esas expresiones dan null y pasarían a dar 2147483648, igual que con el 2147483647 escrito (medido en main). La alternativa probada tras la ronda 1, no entregar el extremo sin certeza, dejaba en null respuestas correctas, como `end of First({ Interval[1, null] })`, y no cerraba el caso.

## Límites

- El ELM que exporta este motor escribe el null sin tipo. Si el otro límite es un literal se sabe; si no, da null. El ELM de Java trae el tipo en `asType`, que el importador ignoraba y ahora lee.
- `Interval[2147483647, null) properly includes 2147483647` da false. Es lo que resulta con cualquier valor del límite desconocido; las dos referencias dan null.

- Una unión puede quedar `Interval[null, null]`. Con Integer y Long se conoce su tipo; con los demás, `start of` y `end of` siguen en null (1c63).
- `Interval(2147483647, null]` no contiene ningún punto; varias frases con él dan null (1c66).
- En ELM importado no hay certeza de Integer: `(end of Interval[1, null]) + 1` da 2147483648, igual que hoy `2147483647 + 1`.
- Una conversión de tipo que main ya acepta sin comprobarla (`Interval[First({1}), null] as Interval<Long>`, o `as List<Interval<Long>>`) toma el extremo del tipo pedido.
- `collapse` puede dejar `Interval[null, null]` y, salvo con Integer y Long, compararlo con `~` da false y con otras frases null (1c63).
- La unión y la intersección de Decimal con Quantity devuelven un límite Decimal sin unidad, con null y sin él; main ya es así.
- `convert` de un intervalo con límites Decimal o Quantity a `Interval<Long>` devuelve el operando sin convertir (main hace lo mismo con los límites escritos); no se marca como Long.
- El ELM propio no escribe las conversiones implícitas: `end of First({Interval[1, null], Interval[1L, 2L]})` da por él 2147483647 (backlog 4). Un `convert` sí nombra el tipo y convierte.
- Con fase semántica, solo ella convierte al tipo declarado dentro de una biblioteca. Un argumento o un default cuyo tipo no conoce (una expresión de una biblioteca incluida, `H(L.D)`) no se convierte: `H(L.D)` sigue siendo de Integer. La fase no recibe las bibliotecas incluidas.
- `before` entre intervalos sin null tarda unos 13 ns más (de 52 a 65), sin memoria nueva.

## Fuera de alcance

- `as` a un intervalo de otro tipo que no sea Integer o Long: hoy devuelve el operando (`Interval<Date> as Interval<DateTime>`); va al backlog.

- `Interval[null as T, null as T]`: null en Java y en el motor (1c63, 1c38).
- Intervalos inválidos (1c66) y certeza de Integer a través de condicionales (1c67).
- `maximum Quantity`, que da null aquí y un error en las dos referencias.
- `=` entre dos null abiertos con los mismos cierres: queda como está.

## Tests

1. Tabla a mano por tipo (Integer, Long, Decimal, Quantity, Date, DateTime, Time) y por extremo, para cada operador del punto 4 del diseño; con el valor escrito y con null deben dar lo mismo.
2. **Propiedad:** reemplazar el null cerrado por el extremo escrito no cambia ninguna respuesta, salvo la forma del resultado de los operadores de conjuntos. Es el oráculo principal y no depende de las referencias. El extremo es el del tipo común de los dos operandos; en `end of A` y las frases que lo usan (`ends during`, `ends after end`), el del tipo propio de A. Se excluyen Quantity con otra unidad, `expand` y los intervalos que escritos dan error. El test falla ante cualquier diferencia que no esté en la lista de límites. Medida en el prototipo: 39.413 comparaciones válidas y 58 contradicciones (56 por la unidad ausente en Decimal con Quantity y 2 de 1c63) y 550 null, 474 de `union` y `collapse` y 76 de intervalos abiertos en el extremo. En main: 665 y 10.198.
3. Mezclas Integer/Long/Decimal, en los dos órdenes.
4. El tipo sobrevive a listas, `First`, `if`, `Coalesce`, `as`, parámetros, funciones y bibliotecas incluidas.
5. Desbordes: `width`, `Size`, `+ 1`, `successor`, sobre el literal, sobre `First` y sobre uniones; con valores esperados escritos a mano.
6. Área nueva `closednull` en `testdata/snapshots`, con las 209 sondas respondidas por Java y cql-execution, y cada divergencia clasificada.
7. ELM propio y de Java.
8. Tests que fijan la lectura anterior y cambian; cada fila se revisa contra el texto, no se regenera en bloque: `TestIntervalBoundsByHand`, `TestOpenBoundsStartsAndEnds`, `TestOpenNullByHand`, `TestProperlyIncludesAPointByHand`, `TestQuantityStepByHand`, `TestQuantityStepThroughImportedELM`, `TestBeforeAndAfterReadStartAndEnd`, `TestANumericClosedNullIsNullBehindAWord` y `TestTimingWordsAgreeWithStartOfAndEndOf`.
9. Mutaciones: Integer con el extremo de Long y al revés, no emparejar los tipos, dar por cierto un Integer que no lo es, perder `Point` al promover, tratar el null abierto como cerrado, conservar `Point` al promover a Decimal, responder con un solo extremo cuando el tipo no se sabe, tomar el tipo común de `collapse` de solo dos intervalos, elegir el null en un empate, no convertir el argumento de una función, tratar el tipo desconocido como conocido, resolver el null en `contains`, usar la unidad del otro límite, y quitar la mitad de `starts` y de `ends`.

## Criterio de salida

- Todas las filas de la tabla del problema, y la propiedad 2 sin excepciones fuera de las escritas.
- En los corpus existentes se mueven solo filas con un límite null. Medido en el prototipo: 142 (87 `timingwords`, 46 `opennull`, 7 `properpoints`, 2 `overlapsunion`). Cada una se explica.
- Sin asignaciones de memoria nuevas en `IntervalBefore` con límites Integer (benchmark contra main).
- eCQM idéntico a main (medido en el prototipo, 3345 líneas).
- `make check` y `scripts/references.sh check` en verde.

Sin dependencias nuevas.

## Ronda adversarial 1 (Codex, 29-12-2026): no converge

Seis hallazgos altos y tres medios. Todos se reprodujeron, y se aceptan todos.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 | `(end of First({Interval[1, null]})) + 1` pasaba de null a 2147483648 | Se filtró; la ronda 2 mostró que no bastaba. Ahora, diseño 8 y D4 |
| 2 | Con un operando `Interval<Long>`, `Width(x)` y `width of x` diferían; el ELM propio de `Interval[1, null as Long]` tomaba Integer | Diseño 2; un Long en cualquier límite manda |
| 3 | `end of (Interval[1, null] as Interval<Long>)` ganaba un valor | Diseño 10 |
| 4 | `Interval[1 '%', 5 '%'] starts Interval[1 '%', null]` pasaba de true a null | Se pregunta si las unidades son comparables, no si son iguales |
| 5 | `end of (Interval[null, 3] union Interval[1, null])` seguía en null | Resuelto con Integer y Long; límite escrito para los demás |
| 6 | `point from Interval[2147483647, null]` daba error | Lee los extremos |
| 7 | Con tipo desconocido, `properly includes Interval[1, 2147483647]` daba true y `except` inventaba 2147483648 | Diseño 3; ahora null |
| 8 | El oráculo de sustitución falla con `expand` y con tipos mezclados | Tests 2 y 5 |
| 9 | `==` de Go cambia y `IntervalBefore` asignaba más memoria | D1 y criterio de salida |

El oráculo de la propiedad, corrido después, encontró otro: `start of (Interval[1.0, null] union Interval[null, 1L))` daba el mínimo de Long. `Point` se borra al promover.

## Ronda adversarial 2 (Codex, 29-12-2026): no converge

Cinco altos y tres medios, reproducidos junto a la misma expresión con el extremo escrito.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 | `First({end of Interval[1, null]}) + 1` da 2147483648 | Main da lo mismo con 2147483647 escrito: es 1c67. Se quita el filtro de la ronda 1 (D4) |
| 2 | `intersect` dependía del orden al comparar después con un Long | Diseño 9 |
| 3 | `collapse` con tres intervalos perdía el tipo Long | El tipo común se toma de toda la lista |
| 4 | ELM propio de `Interval[1, null as Decimal]` tomaba el máximo de Integer | Diseño 2; ahora null |
| 5 | `as` después de `convert` daba null; un `as` sin tipo conocido tomaba el extremo de Long | `convert` marca el tipo; lo segundo es un límite, main ya acepta ese `as` |
| 6 | `Interval[1, 1] starts Interval[1, null)` pasaba de true a null | Diseño 6 |
| 7 | Sin tipo conocido, `overlaps after Interval[1, 2147483647]` seguía en true | Diseño 3 |
| 8 | El oráculo solo imprimía las diferencias | El test del repo falla |

El oráculo, ampliado después con `collapse` e `intersect` en los dos órdenes, encontró otro: una lista promovida a Decimal conservaba el tipo Long. Corregido.

## Ronda adversarial 3 (Codex, 29-12-2026), la última: no converge

Cinco altos y un medio. Los cinco altos se reprodujeron y están corregidos en el prototipo; esas correcciones no pasaron por otra ronda.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 | `Interval[2, null] includes Interval[2 '1', …'1']` pasaba de true a false | Integer y Decimal se promueven a Quantity antes de leer el null |
| 2 | Una unión sin null perdía el tipo Long según el orden | El tipo común se calcula también sin null |
| 3 | `First({Interval[2, null], Interval[2L, 4L]})` era Integer para `=` y Long para `end of` | La conversión la registra `sema` (diseño 2) |
| 4 | `convert Interval[2, null] to Interval<Decimal>` conservaba el máximo de Integer | Convierte los límites |
| 5 | `collapse` perdía el extremo escrito en un empate | Diseño 9 |
| 6 | El oráculo del prototipo solo imprime | Es una sonda; el test del repo falla (Tests 2) |

El oráculo, ampliado con estos casos, encontró otro: un `Interval[null, null]` sin tipo se comparaba como Long y `ends` daba true. Corregido.

Sobre D4, la ronda la considera aceptable para la regla de equivalencia, y recuerda que 1c67 sigue siendo un incumplimiento: «overflow and underflow will result in null» (Appendix B, Arithmetic Operators).

## Implementación (29-12-2026)

- Los tests nuevos fallan en main y pasan con el cambio. El oráculo completo de la propiedad da en el código lo mismo que en el prototipo. El test del repo muestrea la mitad de los pares de operadores, con todos los tipos, operadores y extremos, y exige al menos 24.000 comparaciones válidas.
- El importador ignoraba `asType`, el atributo donde Java escribe el tipo de un `As`; ahora lo lee. Ninguna respuesta de los corpus de ELM medidos cambió. Quedan 6 de 19 casos sin respuesta por ELM de Java, cada uno con su motivo en `closedNullELMGaps`: el importador no lee `ToLong` ni el selector `Date`, ni `properly includes` de un punto escrito, y sin fase semántica no se conoce el tipo de otra expresión.
- `Interval[5, null) = Interval(null, 5)` es false, como en main: el prototipo daba null (diseño 7).
- `width` y `Size` de un intervalo que se sabe de Integer son null si no caben en 32 bits, también tras `First` y por ELM importado, donde antes daban 2147483648.
- Al backlog, todos presentes en main: `2L is Long` da false; `Interval[1, 5].high` es un error semántico; `ToString` acepta un intervalo; `convert … to Interval<Quantity>` con el modelo FHIR devuelve un Integer; una suma de Decimal más allá del máximo no es null; el ELM propio pierde los operandos de una función; `as` a un intervalo de otro tipo devuelve el operando.

## Code review, ronda 1 (Codex, 29-12-2026): no converge

Todos los hallazgos se confirmaron, y los del motor se reprodujeron en la rama y en main.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 alto | `Interval[1, null) contains 2147483648L` pasaba de null a false | Aceptado: el intervalo se lleva antes al tipo que comparte con el punto |
| 2 alto | `collapse` escribía en la lista de quien llama: carrera de datos | Aceptado |
| 3 alto | El valor por defecto de un parámetro no tomaba el tipo declarado (`Interval<Long>`, y también Decimal) | Aceptado, también dentro de listas y tuplas. Un intervalo que se entrega desde Go con límites Integer a un parámetro Decimal o Quantity sigue en null, como en main |
| 4 alto | `convert Interval[1.5, null] to Interval<Long>` se marcaba Long con un límite Decimal | En parte: no se marca. Que `convert` devuelva el operando sin convertir es de main |
| 5 alto | Por ELM propio, `convert … to Interval<Decimal>` y una lista mixta daban el máximo de Integer | En parte: `convert` se corrige; la lista es un límite, el ELM propio no escribe las conversiones implícitas (backlog 4) |
| 6 medio | `cast` de Integer a Long entregaba un valor y debe fallar | Aceptado |
| 7 medio | `Interval[First({1}), null] = Interval[1, 2]` daba null con respuesta segura | Aceptado (previo) |
| 8 medio | La clase 1c63 del test de propiedad era demasiado ancha | Aceptado |
| 9 medio | El `--check` del área no comparaba el tipo | Aceptado |
| 10 bajo | El oráculo contaba los null en `Count` | Aceptado |
| 11 bajo | `Includes` sin null tardaba el doble | Aceptado |

## Code review, ronda 2 (Codex, 29-12-2026): no converge

Los hallazgos altos se reprodujeron en la rama y en main; el resto se confirmó en el código. Se aceptan todos.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 alto | Con FHIR, `parameter P Interval<Quantity>` tomaba el Quantity de System por su nombre (nuevo, de la corrección anterior) | Con plan semántico decide `sema`; el nombre solo se usa en ELM importado |
| 2 alto | `convert` a una tupla con un `Interval<Decimal>` daba el máximo de Integer | La conversión entra en las tuplas |
| 3 alto | `collapse` perdía un extremo escrito cuando el otro límite se fusionaba antes (también en main) | Los dos empates se deciden antes de fusionar |
| 4 alto | `Interval[First({1}), null] = Interval(0, 2147483647]` da false y es null (también en main) | Se responde solo lo que dan los dos tipos |
| 5 alto | `Interval[First({2147483647}), null] properly includes 2147483647` da true y es null (también en main) | Igual |
| 6 medio | Un argumento `List<Interval<Long>>` se copiaba entero en cada llamada | Con plan no se recorre; sin plan se copia solo si cambia |
| 7 medio | La clase 1c63 del test de propiedad seguía demasiado ancha | Solo donde el resultado tiene los dos límites null |
| 8 bajo | El `--check` aceptaba un límite sin tipo | Corregido |
| 9 bajo | `Count` de una lista null era un error del oráculo | Corregido |

Al backlog, presente en main: por ELM propio, `cast` de un intervalo de Long a `Interval<Integer>` no falla si el tipo no se conoce.

## Code review, ronda 3 (Codex, 29-12-2026), la última: no converge

Los cinco altos y el medio se reprodujeron. El usuario aprobó el 29-12-2026 corregir los siete, comparar la rama con `main` en expresiones sin null y cerrar sin una cuarta ronda.

| # | Hallazgo | Resolución |
|---|---|---|
| 1 alto | `parameter Q System.Quantity default 2`: `2.0 / Q` y `Q div 2` dan error y en main dan 1. Main da el mismo error con `default 2 '1'`: el defecto de la división es previo y ahora se alcanza | Registrar la conversión solo donde el tipo declarado contiene un intervalo |
| 2 alto | `Interval[First({1}), null] = Interval(0, null]` pasó de true a null | Dos null cerrados en el mismo extremo son iguales con cualquier tipo (diseño 5) |
| 3 alto | `collapse` de tres intervalos de Date pierde el máximo escrito (también en main) | Decidir el empate con el tipo de toda la lista |
| 4 alto | Un default con una lista de tuplas que mezcla Integer y Long deja un intervalo de Integer | Convertir cada elemento |
| 5 alto | `cast (convert Interval[1L, 3L] to Interval<Integer>) as Interval<Integer>` falla, y en main da 3 | `convert` a Integer marca Integer |
| 6 medio | El `--check` acepta un null cambiado por el extremo y un offset cambiado | Comparar la forma escrita y el offset |
| 7 bajo | El test de propiedad no cubre DateTime ni Time | Agregarlos |

Previos, al backlog: `convert` de un intervalo de Date a `Interval<Long>` devuelve la fecha; la sobrecarga de una función elige Integer para Long dentro de una tupla; dividir por una Quantity (`2.0 / 2 '1'`) es un error.

### Comparación con `main` antes del cierre

En lugar de una cuarta ronda se compararon la rama y `main` con programas generados: cada tipo escrito, dado a cada tipo declarado al que se convierte, por parámetro, función, función fluida, lista, tupla, `convert`, `as` y `cast`, y con todos los operadores de su clase. El oráculo es independiente de la rama: el mismo operador con el valor escrito en el tipo declarado, y con el extremo escrito en el lugar del null.

- Sobre el código de la ronda 3 encontró las regresiones 1 y 5 y una que Codex no vio:
- 8 alto: un `Interval<Date>` dado a un `Interval<DateTime>` dentro de una tupla, o con `convert`, no se convertía; con un null cerrado, `includes` y `starts` pasaron de true a null. Corregido, también en una biblioteca incluida y sin análisis semántico.

Después de corregir los ocho:

- **Con null** (55.168 programas): ninguna respuesta distinta de la del extremo escrito. En `main` difieren 14.889.
- **Sin null** (32.153): 1.611 respuestas cambian y son las del valor escrito en el tipo declarado. Otras 73 difieren de esa referencia, y en ellas es `main` quien contradice el texto: `Interval[1L, 5L] is Interval<Integer>` daba true, y `as` y `cast` de un intervalo de Integer a uno de Long devolvían el operando.
- **`collapse`, `union` y otras sobre dos y tres intervalos en todos los órdenes** (10.878): 1.020 distintas, todas el límite 1c63 (una fusión que queda `Interval[null, null]`, sin tipo); ninguna es peor que en `main`.

Se quitaron de `039-closed-null.sh` dos mutaciones de la ronda 2 que el código nuevo dejó sin sentido.

### El caché de las mutaciones

`make check` llenó dos veces un disco: todos los scripts de mutación compartían el `GOCACHE`, y lo compilado para cada mutante quedaba ahí (20 GB medidos). Desde ahora `scripts/run-mutations.py` da a cada script su propio caché, junto a su `GOTMPDIR`, y lo borra cuando el script termina. Con 001, 004, 036 y 039 a la vez el máximo fue de 2,5 GB. Lo prueba `TestRunnerGivesEachScriptItsOwnGOCACHE`, que falla sin el cambio.

### Duración de los tests en CI

La primera corrida de CI pasó los 10 minutos que Go da a un paquete: `TestAClosedNullWrittenAsTheExtremeChangesNoAnswer` tardaba 134 s con `-race`, y `main` ya usaba 495 s. Casi todo era analizar los mismos intervalos en decenas de miles de expresiones. Ahora cada intervalo se escribe una vez, como definición; las 61.537 expresiones respondieron igual de las dos formas. Ese test y otros tres pesados corren en paralelo.
