# 041. Dos valores del modelo se comparan por sus elementos, y fhirpath v1.16.9

Issue gofhir/cql#198. Rama `fix/model-values-by-element`, desde 5b69cb8. Sin código de producción hasta que el usuario apruebe el plan.

## Problema

Desde gofhir/fhirpath#275 (v1.16.9), `ObjectValue.Equal` compara dos Quantity FHIR como cantidades: `1 g` es igual a `1000 mg`, y también a `<1 g`, porque el comparador no se lee. Es la regla de FHIRPath. Este motor toma de ahí la igualdad de los elementos, así que con v1.16.9:

- **En una lista corta** (hasta `distinctPairwiseUpTo`, 32) `distinct { 1 g, 1000 mg }` queda en un elemento.
- **En una larga** quedan los dos, porque `distinctBucket` los archiva por sus hijos. Es lo que ve `TestBucketedDistinctAnswersAsTheQuadraticOne`, y lo que reporta el issue.

El issue da por correcta la respuesta de la lista corta. **No lo es en CQL**: la correcta es la de la larga, que es la que daba el motor con v1.16.7 en los dos casos.

## Estándar (CQL 1.5.3, https://cql.hl7.org/N1A/)

- Appendix B, Distinct: «The operator uses equality comparison semantics as defined in the Equal operator, with the exception that nulls are considered equal».
- Appendix B, Equal: «For tuple types, this means that equality returns true if and only if the tuples are of the same type, and the values for all elements that have values, by name, are equal». La regla de unidades es de `System.Quantity`.
- Author's Guide: «Clinical information such as a Medication, a Condition, or an Encounter is represented using tuples»; «For structured values, equality returns true if the values being compared are the same type […] and the values for all elements that have values are the same value».
- `FHIR.Quantity` es un tipo del modelo con los elementos `value`, `comparator`, `unit`, `system` y `code`. Solo es una `System.Quantity` donde el traductor inserta `FHIRHelpers.ToQuantity`, y en `distinct`, `union`, `except`, `intersect`, `IndexOf` y la igualdad de listas y tuplas de dos `FHIR.Quantity` no la inserta.

El texto no nombra los tipos del modelo en Equal: que se comparen como tuplas es una lectura, apoyada en el Author's Guide y en las dos referencias.

## Referencias, ejecutadas (99 sondas, Java 5.8.0 y cql-execution 3.3.2)

`g` = 1 g UCUM; `mg` = 1000 mg; `gram` = 1 g con `unit` «gram»; `gu` = 1 g sin `system` ni `code`; `gid` = 1 g con `id`; `lt` = `<1 g`.

| Expresión | Java | JS | v1.16.7 | v1.16.9 | Prototipo |
|---|---|---|---|---|---|
| `Count(distinct { g, x })`, x = mg, gram, gu, gid o lt | 2 | 2 | 2 | **1** | 2 |
| `Count({ g } union { x })` | 2 | 2 | 2 | **1** | 2 |
| `Count({ g } except { x })` | 1 | 1 | 1 | **0** | 1 |
| `Count({ g } intersect { x })` | 0 | 0 | 0 | **1** | 0 |
| `{ g } = { mg }`, `Tuple { q: g } = Tuple { q: mg }` | false | false | false | **true** | false |
| `IndexOf({ g }, mg)` | -1 | -1 | -1 | **0** | -1 |
| `[Observation] O … return O.value` (g y mg) | 2 | 2 | 2 | **1** | 2 |
| `distinct { g, 1.0 g }` | 1 | 1 | 1 | 1 | 1 |

Con `gid` en IndexOf Java da 0 y cql-execution -1. `<1 g` y `1 g` en un solo elemento pierde un resultado clínico distinto.

Otras sondas (45 y 30, mismas referencias):

| Expresión | Java | JS | v1.16.7 | v1.16.9 | Prototipo |
|---|---|---|---|---|---|
| `case g when lt then 1 else 2 end`, y con `mg` | 2 | 2 | 2 | **1** | 2 |
| `point from Interval[g, lt]` | error | null | error | **`1 g`** | error |
| `{ g } includes { mg }`, `included in`, `properly includes` | false | false | false | **true** | false |
| `aggregate distinct` sobre `{ g, mg }` | 2 | 2 | 2 | **1** | 2 |
| `Count(distinct Patient.name)`, 42 nombres iguales, unos con `given: [null]` y otros sin `given` | 1 | 1 | **2** | **2** | 1 |

De las 99 primeras, 98 tienen respuesta de las dos referencias: el traductor rechaza D94.

## Diseño

**En fhirpath (primero, con su propia versión):** `func (o *ObjectValue) EqualElements(other *ObjectValue) bool`, que expone la comparación por elementos que `Equal` ya hace antes de mirar el tipo (`equalJSON`). Es de fhirpath porque es quien lee el JSON. La versión que lo publique trae también #316, que el 040 espera.

**En cql:**

1. `types.ModelValuesEqual(a, b) (equal, decided bool)`, junto a `ModelAgainstSystem`: decide solo si los dos son `*ObjectValue`, con `EqualElements`.
2. `types.EqualValues(a, b) bool`: `ModelValuesEqual` y, si no decide, `a.Equal(b)`. La usa todo lugar que hoy llama a `Equal` entre dos valores cualesquiera: `=` y `!=`, `case` y `point from` (`eval/evaluator.go:1650`, `1685`, `3185`, `3247`) y `funcs.IntervalPointFrom`. No la usan el colapso de una incertidumbre (`9075`), que solo recibe resultados aritméticos, ni `overEitherPoint` (`funcs/closed_null.go:24`), que solo recibe valores de verdad: a ninguno llega un objeto.
3. `valuesEqual` (types), la igualdad de contenedores (`eval/evaluator.go:101`) y `sameValue` usan `ModelValuesEqual` antes de sus reglas propias.
4. `objectKey` cuenta y archiva solo los elementos con valor, y también sus extensiones (`_given`), sin las vacías: `given: [null]` junto a `_given` tiene un elemento sin valor, y sin `given` no tiene ninguno, aunque son iguales. Defecto anterior, de la misma propiedad del índice.
5. Lo demás de `distinctBucket` no cambia.
6. `go.mod` pasa a fhirpath v1.17.0.
7. `incomparableQuantities` pregunta por `Quantity.Decidable`, no por `Comparable`: una escala logarítmica contra otra unidad da null también en `=` y `!=` (agregado al implementar, ver D2).

### Alternativas descartadas

- **Cambiar las cubetas para que la larga dé lo de la corta** (lo que pide el issue): deja el motor contra las dos referencias.
- **Comparar los hijos en cql con la API pública de fhirpath v1.16.9** (diseño de las rondas 1 y 2). Relee el JSON con otras reglas: dos `unit` con forma de fecha eran iguales, y `23000000000000000000` y `23000000000000000000.0`, distintos. Además `distinct` de 30 cantidades costaba 0,3 ms contra 0,04.

## Qué más cambia con v1.16.9 (medido)

- Suite completa: solo falla el test del issue.
- 3.050 expresiones generadas (seed 41, nueve áreas): 0 diferencias.
- 6.168 cruces de 26 cantidades y 16 fechas: 12 diferencias, todas del orden (`<`, `Max`) entre una escala logarítmica (`[pH]`, `B`) y otra unidad, que pasa a null. `7 '[pH]' < 1 'mol/L'` daba false, que es falso (10⁻⁷ mol/L). Java da false; cql-execution, null.
- **Corrección del 31-12, al implementar.** Los cruces no tenían un par igual entre escalas. v1.16.7 respondía bien `=` (`2 'B' = 100 '1'` y `7 '[pH]' = 0.0000001 'mol/L'` daban true) y el orden de `B`; lo único incorrecto era el orden de `[pH]`. Con la versión nueva `=` daba false, que es incorrecto.

## Decisiones para aprobar

- **D1. Dos valores del modelo se comparan por sus elementos**, contra lo que espera el issue. Recomendada.
- **D2 (corregida el 31-12; la corrección la aprobó el usuario el 01-01-2027).** Aprobada como «aceptar el null entre escalas logarítmicas y otras unidades», con el argumento de que la respuesta anterior era incorrecta; lo era solo en el orden de `[pH]`. Queda: null en toda comparación de una escala logarítmica, de tangente (`%[slope]`) o de raíz cuadrada (`[m/s2/Hz^(1/2)]`) contra otra unidad, incluidos `=` y `!=`, y `~` false, que el estándar permite («implementations are not required to support unit conversion and so are allowed to return false for equivalence of quantities with different units», Appendix B, Equivalent; definición D201 del área). fhirpath las deja sin respuesta porque la conversión no es exacta y dependía de la dirección (gofhir/fhirpath#281). La conversión correcta queda como incremento propio en fhirpath.

- **D3. Dejar `~` fuera de este incremento.** El motor ya tomaba como equivalentes dos objetos FHIR con cantidades anidadas `1 g` y `1000 mg`, o `<1 g`; Java y cql-execution no. Con la versión nueva pasa también cuando la cantidad viene en un arreglo (`Device.property.valueQuantity`). Corregirlo pide otro método en fhirpath, que recorra los hijos con la regla de `~`. Recomendada, con ese arreglo como incremento siguiente.

## Criterio de salida

- `go.mod` pide la versión de fhirpath con `EqualElements` y `TestBucketedDistinctAnswersAsTheQuadraticOne` pasa sin cambios.
- Para cada par del issue, y para `<1 g`, `id` y `unit` distintos, la lista de 2 y la de 42 dan lo mismo, y conservan los dos.
- Una lista de más de 32 nombres con y sin `given: [null]` da lo mismo que la corta.
- Las sondas pasan a `testdata/snapshots`, con las respuestas de Java y cql-execution.
- Diferencial contra main: 0 diferencias salvo las 18 de D2, las dos de `Patient.name`, el número más allá de int64, `~` con cantidades en un arreglo (D3), `=` entre escalas logarítmicas (D2) y una semana de calendario contra milisegundos: `1 week = 604799999.99999999 milliseconds` daba true y ahora false, y `0 'Ym' < 0.00000001 'ym'` daba false y ahora true; las dos nuevas son las correctas (code review, rondas 1 y 2).
- Un test recorre el código de `eval`, `types` y `funcs` y falla si aparece una llamada nueva a `Equal` entre dos `fptypes.Value` fuera de las funciones de igualdad y de las dos excepciones del diseño.
- Mutaciones, cada una con el test que la detecta: quitar la regla en cada uno de los ocho lugares (la de `valuesEqual` la detecta `distinct` de tuplas), contar los elementos sin valor en `objectKey`. Las que ninguna sonda detecta (`=`, `!=`, `IntervalPointFrom`) llevan un test de Go que llama a la función con dos objetos.
- Costo de `distinct` medido con `testing.B` contra main (30 y 2.000; con y sin duplicados): las mismas asignaciones, y a lo más 50 % más de tiempo en la lista corta, que es costo de `equalJSON` desde fhirpath v1.16.8 (de 77 a 98 µs en la medición de la ronda 3). 256 nombres con `_family` siguen en 256 cubetas.
- Las sondas llevan sus propios datos en el arnés de snapshots, y las que una referencia no responde se listan con su causa.
- `make check` en verde.

## Evidencia del prototipo

Con fhirpath main (d52e50c) más `EqualElements`:

- Las 174 sondas dan lo mismo que v1.16.7, salvo las dos de `Patient.name`, que pasan a coincidir con las referencias.
- 650 objetos cruzados todos con todos, 422.500 pares: las mismas igualdades que v1.16.7.
- `distinct`: 30 cantidades, 0,04 ms (v1.16.7: 0,03); 2.000, 2,2 ms (2,3).

## Fuera de alcance, al backlog

- `g in { g2 }`, dos `FHIR.Quantity` idénticas, da false y las referencias dan true. Anterior (1c14).
- `(O.value as FHIR.Quantity)` de un `valueQuantity` que solo trae `value` da null, y las referencias dan la cantidad. Anterior (backlog 7, ahora verificado).
- `=` de dos `FHIR.Quantity` convierte con `ToQuantity`; las referencias comparan por elementos, y dan null si uno falta. Anterior.
- La igualdad de tuplas y listas con un elemento que solo trae un lado da false; Java da null (D37, D39, D79). Anterior.
- `~` de dos `FHIR.Quantity` dentro de una lista o una tupla compara como cantidades; las referencias, por elementos. Anterior.
- `Mode` y `funcs.Distinct` agrupan por texto: `1` y `1.0` FHIR quedan aparte. Anterior.
- Un DateTime dentro de un objeto se compara por su texto: dos `Period` con el mismo instante y otro offset son distintos. Anterior.
- Dos tipos del modelo distintos con los mismos hijos son iguales. Anterior.
- `point from Interval[g, g]` da `g`; las referencias rechazan el intervalo. Anterior.
- `~` de cantidades con la clave `value` escrita con escape cambia de false a true dentro de una lista: v1.16.9 las trata igual que a las demás.

- **Convertir las escalas logarítmicas** (`[pH]`, `B`, `dB`, `Np`), la de tangente (`%[slope]`) y las de raíz cuadrada (`[m/s2/Hz^(1/2)]`) contra otra unidad: la respuesta correcta es la de UCUM y hoy es null, y false para `in`. Es de fhirpath (D192 a D200, D206 y D207 del área).
- Dos listas de una tupla cuyo elemento es una comparación sin respuesta dan false y no null: `{Tuple{a: 2 'g'}} = {Tuple{a: 100 'm'}}`; las tuplas solas dan null. Anterior (ronda 2 de code review).
- El motor acepta expresiones que el traductor rechaza por ambiguas (`=` e `in` de dos choices), y un intervalo de un tipo del modelo.

## Ronda adversarial 1 (Codex, 30-12-2026): no convergió

| # | Hallazgo | Severidad | Resolución |
|---|---|---|---|
| 1 | `point from Interval[g, lt]` da `1 g` | alta | **Aceptado.** Al verificarlo apareció también `case`. Diseño, punto 2 |
| 2 | `distinct Patient.name` depende del largo (`given: [null]`) | alta | **Aceptado**, anterior. Diseño, punto 4 |
| 3 | La igualdad de contenedores no da null si falta un elemento | alta | Confirmado y anterior: v1.16.7 da false. Al backlog |
| 4 | Offsets dentro de objetos, y tipos distintos | media | Confirmado y anterior. Al backlog |
| 5 | `Mode`, `funcs.Distinct` y `~` | media | Confirmado y anterior. Al backlog |
| 6 | Sobrevive la mutación de `valuesEqual`; son 98 respuestas pareadas, no 99 | media | **Aceptado.** Criterio de salida y tabla |
| 7 | Con duplicados, el prototipo asigna 727 contra 2 | media | **Aceptado.** Comparación por bytes primero, y criterio de costo |
| 8 | Un objeto que repite una clave rompe la simetría | baja | **Aceptado en parte:** simétrico al mirar el `value` de los dos lados. La transitividad con claves repetidas queda fuera: RFC 8259 §4 pide nombres únicos |

## Ronda adversarial 2 (Codex, 30-12-2026): no convergió

| # | Hallazgo | Severidad | Resolución |
|---|---|---|---|
| 1 | Dos `unit` con forma de fecha y el mismo instante son iguales en la lista corta | alta | **Aceptado.** Lo causaba la comparación propia de hijos: diseño nuevo |
| 2 | `23000000000000000000` y `…000.0` son distintos | alta | **Aceptado.** Misma causa. El resto (lista larga) venía de jsonparser v1.1.1 (gofhir/fhirpath#289) y se corrige con v1.1.2 |
| 3 | `~` con la clave `value` escapada cambia con v1.16.9 | media | Confirmado. Es el `~` del backlog, que solo esa grafía evitaba |
| 4 | 256 nombres con `_family` caen en una cubeta | media | **Aceptado.** `objectKey` descarta los elementos sin valor, no el nombre: 256 cubetas |
| 5 | Seis mutaciones sobreviven a las sondas | media | **Aceptado.** Test de Go para cada una; dos desaparecen con el diseño nuevo |
| 6 | Las sondas necesitan sus datos; al JS le faltan 20 respuestas | baja | **Aceptado.** Criterio de salida |

## Ronda adversarial 3 (Codex, 30-12-2026): no convergió; es la última

Sin hallazgos altos. No encontró más diferencias de igualdad ni entre la lista corta y la larga.

| # | Hallazgo | Severidad | Resolución propuesta |
|---|---|---|---|
| 1 | `~` de dos `Device.property` con `1 g` y `<1 g` pasa de false a true | media | Confirmado con las dos referencias (false). D3 |
| 2 | La mutación de la incertidumbre no se puede detectar: ningún objeto llega ahí | media | **Aceptado.** Ese lugar no se toca |
| 3 | La lista corta cuesta 28 % más que con v1.16.7, y el criterio pedía cero | media | **Aceptado.** Criterio corregido |
| 4 | El texto sobre el número más allá de int64 quedó viejo | baja | **Aceptado.** Corregido |
| 5 | Queda una llamada a `Equal` en `overEitherPoint` | baja | **Aceptado** como excepción escrita: solo recibe valores de verdad |

## Aprobación

Aprobado por el usuario el 31-12-2026 con D1, D2 y D3, y sin una cuarta ronda.

## Implementación (31-12-2026)

La escribió un subagente Sonnet. Área `modelvalues` (209 definiciones), guardián `TestEqualityOfValuesGoesThroughTheModel`, script `041-model-values.sh`. Diferencial contra main sobre 9.218 expresiones, repetido después de la ronda 2: 18 diferencias, todas de D2 (`B` y `[pH]` contra otra unidad, en `<`, `=` y `Max`).

## Code review, ronda 1 (Codex, 31-12-2026): no convergió

| # | Hallazgo | Severidad | Resolución |
|---|---|---|---|
| 1 | Los nombres que solo traen extensiones quedan en una cubeta (main: 64 de 64) | media | **Aceptado.** `_given` se archiva (ronda 2: siempre). Dos tests: cubetas, e iguales en la misma cubeta |
| 2 | El guardián no ve `EqualityIndex` de fhirpath | media | **Aceptado.** Con su mutación |
| 3 | El test de `IntervalPointFrom` acepta null donde el estándar pide error | media | **Aceptado en parte.** El evaluador ya da el error (D139); el test ya no exige el null |
| 4 | Cambia `1 week` contra milisegundos y el plan no lo dice | media | **Aceptado.** Escrito arriba; D203 a D205 |
| 5 | La evidencia de D187 dice que el orden anterior era incorrecto | baja | **Aceptado.** Ya corregido al corregir D2 |

## Code review, ronda 2 (Codex, 31-12-2026): no convergió

| # | Hallazgo | Severidad | Resolución |
|---|---|---|---|
| 1 | `given: [null, "Ann"]` con extensiones distintas sigue en una cubeta | media | **Aceptado.** `_given` se archiva siempre, sin las extensiones vacías, que la igualdad no cuenta. Costo: un nombre con extensión pasa de 0,9 a 2,7 µs, un concepto sube 20 % |
| 2 | `0 '%[slope]' = 0 'rad'` y `3 '[m/s2/Hz^(1/2)]' = 9 'm2/s4/Hz'` pasan de true a null | media | **Aceptado como parte de D2**, cuyo texto solo nombraba las logarítmicas. D206 y D207 |
| 3 | `"id": "e"` y `"id": ["e"]` son iguales y van a cubetas distintas | baja | **Rechazado:** `id` no se repite en FHIR, y main hace lo mismo con todo hijo que no empieza con `_` |
| 4 | Evidencia de D193, y falta `0 'Ym' < 0.00000001 'ym'` en el plan | baja | **Aceptado.** Corregido; D208 |
| 5 | `=` de listas de tuplas da false donde las tuplas dan null | media, anterior | Confirmado en main. Al backlog |

## Code review, ronda 3 (Codex, 31-12-2026): no convergió; corregida por decisión del usuario, sin cuarta ronda (01-01-2027)

| # | Hallazgo | Severidad | Resolución |
|---|---|---|---|
| 1 | `distinct` de 40 `Questionnaire.item` con diez niveles tarda casi seis veces lo de main (88 MB contra 0,38 MB): `childless` recorre todo el objeto | media | Reproducido: ocurre cuando `item` va escrito antes que `linkId`. Corrección probada en una copia (parar en el primer hijo con valor, los simples primero): 243 ms → 66 ms, 88 MB → 0,7 MB; main, 41 ms. **Aceptado y aplicado.** `TestTheKeyOfADeepObjectDoesNotWalkIt`, con su mutación |

Las correcciones de la ronda 2 y el hallazgo rechazado quedaron confirmados.

## Cierre (01-01-2027)

- `make check` en verde (lint, `-race`, zonas y todas las mutaciones, 1.187 detectadas). Un intento anterior llegó al límite de 10 minutos del paquete raíz con la máquina a una carga de 130, sin ningún test fallido.
- Diferencial contra main con el código final: 18 diferencias de 9.218, todas de D2.
- Queda para fhirpath la conversión de las escalas no lineales (D2), y lo de «Fuera de alcance».
