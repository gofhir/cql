# 028: el arnés de referencia pasa del engine Java 5.4.0 a 5.8.0

Regla «siempre la última versión de las referencias» (memoria `feedback_ultimas-versiones`). Rama `chore/reference-engine-5.8`. Sigue al 027 (#184, 0fc09ed).

## Revisión previa (29-11-2026)

**Versiones.** `internal/referenceharness/pom.xml` fija `cql-to-elm-jvm`, `quick`, `engine-jvm` y `engine-fhir-jvm` en 5.4.0. La última en Maven Central es 5.8.0 (25-11-2026). cql-execution 3.3.2 y cql-exec-fhir 2.2.0 ya son las últimas. La imagen `node:24.22.1` tiene parches más nuevos (24.22.3), y `maven:3.10.0-eclipse-temurin-25` es la última 3.x.

**Qué cambió en el engine** (notas de 5.5.0, 5.6.0, 5.6.1, 5.7.0 y 5.8.0; copia en `scratchpad/r028/releases.md`). Las que pueden mover respuestas: milisegundos de literales (#1701), Ceiling/Floor/Truncate fuera del rango de Integer (#1863), Negate del Long mínimo (#1867), Long como string en R4 (#1866), Split (#1843), valores inmutables (#1900, que trajo la regresión #1930: intervalos invertidos sin error), `null` en listas de Concept y ValueSet (#1914), HAPI FHIR 9.0.0 (#1947).

**El arnés no compila con 5.8.0.** La 5.8.0 ya no trae Jackson 2 (`com.fasterxml.jackson.databind`); trae Jackson 3 (`tools.jackson.databind` 3.1.8). `Evaluate.java` y `RoundTrip.java` usan Jackson 2 para su propio JSON. Dos salidas:

- agregar `jackson-databind` 2.21.1 al pom: una dependencia nueva que solo existe para no migrar;
- migrar los dos archivos a Jackson 3, que ya viene con el engine: cambiar el paquete, `enable(SerializationFeature.INDENT_OUTPUT)` por `writerWithDefaultPrettyPrinter()` y `fields().forEachRemaining` por `properties().forEach`.

Se toma la segunda (sin dependencias nuevas). Probado en una copia (`scratchpad/r028/h58`): compila y corre.

**Medición** (clon en `scratchpad/r028/repo`, `references.sh write`, 886 s, las dos corridas idénticas). 40 archivos cambian; en 30 solo cambia el campo `engine`. Las respuestas que cambian son 103 (`scratchpad/r028/changes.tsv`):

| Área | Filas | Qué cambia en Java |
|---|---|---|
| `integer` | 75 (42 a null, 32 a otro valor, 1 a error) | 62 dejan de divergir: Java da ahora lo que da el motor, null en 42 y el valor exacto en 20 (p. ej. D65 0 → 65535). 12 siguen siendo defectos con otro valor envuelto, y D373 es nueva: dentro de su suma, `Product({-9223372036854775807L, 4294967296L})` da 4294967296, el producto módulo 2^64. D910 pasa de envolver a TypeOverflow. El inventario por definición lo genera un script (ver Ronda 1) |
| `arithmetic` | 2 (D535, D755) | dejan de divergir |
| `types` | 1 (D429) | deja de divergir |
| `differences`, `durationrange` | 6 + 10 | antes «Invalid Interval», ahora un intervalo invertido (`Interval[1600828929, -1222909440]`): la regresión #1930. Siguen siendo defectos |
| `fhir` | D345, D788 | el NullPointerException es **del arnés**: su codificador recorre `getCodeSystems()`, que en 5.8.0 es null para un ValueSet sin codesystems (#1914). Con el codificador corregido, Java da `ValueSet{id: 'x'}` con `codesystems: null` (sonda en `scratchpad/r028/h58/probe/p3.json`) |
| `fhir` | D322, D406, D890 | solo el texto del InvalidCast (cambia el orden de los campos) |
| `limits` | D7 | antes envolvía, ahora TypeUnderflow; el motor da null (CQL 1.5.3, Predecessor) |
| `temporal` | D1 (Java y cql-execution) | `@2016-12-31T23:59:60.5Z` ahora se lee como 500 ms (#1701); cql-execution cambia porque evalúa el ELM que traduce Java |
| `reference/runtime.expected.json` | IntegerTruncatePastTheType | ahora null, como el motor |

Además cambia el ELM que traduce la 5.8.0 en `ages`, `membership`, `membershipmodel`, `mixeddates` y `reference/probe.expected.json`.

**La suite del clon.** Ninguna respuesta del motor cambia. Fallan tres tests, todos de registro: `TestAnswersMatchTheReferences` (113 divergencias: 65 desaparecen, 47 cambian, 1 nueva; con el codificador corregido son 67 las que desaparecen, porque D345 y D788 pasan a coincidir, y sus dos excepciones de `fhirReferenceDefectValues` se retiran), `TestTheArithmeticVerdictsFollowTheOracle` (D535, D755) y `TestTheFHIRVerdictsFollowTheOracle` (D345, D788). Los demás paquetes pasan.

**`gofhir/server`** no tiene arnés de referencia: no aplica.

## Alcance

1. `pom.xml`: las cuatro piezas a 5.8.0.
2. `Evaluate.java` y `RoundTrip.java` a Jackson 3, sin dependencias nuevas. El codificador del ValueSet escribe `codesystems: null` cuando el engine lo da null (el lector de Go ya distingue null de la lista vacía). `Evaluate.java` separa la evaluación de la codificación: solo una excepción de `evaluate` es una respuesta de la referencia; una excepción de `encode`, en cualquier nivel, se vuelve `EncodingError` y la corrida termina con código distinto de 0, en las dos entradas (normal y `-each`).
3. `node:24.22.1` → `node:24.22.3`, solo si cql-execution da respuestas idénticas byte a byte con las dos imágenes sobre el mismo ELM, los mismos datos, el mismo lockfile y los mismos offsets (el ELM de 5.8.0 ya mueve `temporal` D1 por sí solo). Si se adopta, se actualizan los comandos del README del arnés.
4. `references.sh write`: todas las referencias regeneradas.
5. Cada divergencia que cambia se revisa una por una:
   - las 65 que desaparecen se borran del registro;
   - las que cambian conservan su clase solo si la evidencia sigue valiendo para la respuesta nueva; si no, se reescribe con la cita de la especificación (p. ej. D910 y D7: CQL 1.5.3, Successor y Predecessor, «a null is returned», contra TypeOverflow/TypeUnderflow; los intervalos invertidos: Author's Guide, Interval Values, «the ending boundary must be greater than or equal to the starting boundary»);
   - D373 (nueva) se clasifica con su evidencia.
6. Las mutaciones cuyos anclajes nombran 5.4.0 o la forma vieja del ValueSet (`002-adr.sh`, `007-references.sh`) se actualizan, y cada mutación tiene que aplicarse y fallar por la razón que nombra.
7. Los oráculos de veredictos (`engine_arithmetic_oracle_test.go`, `engine_fhir_oracle_test.go`) y los textos que afirman qué hace «Java 5.4.0» hoy (p. ej. `valueSetCodesystems`, que pasa a ser falso) se actualizan. Los comentarios que registran una medición fechada de 5.4.0 se dejan: son historia.

## Fuera

- Ningún cambio de semántica del motor: si una respuesta nueva de Java muestra un defecto propio, va al backlog y se detiene el incremento para consultar.
- Reportar las regresiones nuevas de Java (Long envuelto en Product, NullPointerException del ValueSet) queda redactado y sin publicar hasta que el usuario lo decida. La de los intervalos invertidos ya está reportada (#1930).

## Criterio de salida

- Ningún error de codificación del arnés entre las respuestas, comprobado por ejecución: mutaciones que inyectan una excepción en `encode` (en el valor y en uno anidado) hacen fallar las dos entradas con código distinto de 0.
- El inventario (`scripts/reference-bump-inventory.py`, generado desde el diff de las referencias) tiene exactamente una clasificación por definición que cambia, y se rechaza si falta una, sobra una, se repite o queda sin clase. Sus clases se concilian con la comparación motor-referencia real y con el diff revisado de `*.divergences.tsv`: una «corregida» tiene que haber desaparecido del registro, y una «sigue siendo defecto» tiene que seguir en él. El script concilia clase, valor esperado y respuestas; no verifica los textos de evidencia: la evidencia de las filas que se conservan se revisó a mano.
- Cada entrada de los mapas de excepciones de los oráculos (p. ej. `fhirReferenceDefectValues`) se usa o se retira; una mutación muestra que un valor exceptuado que pasa a error no salta su evidencia.
- `sh scripts/references.sh check` sin diferencias con 5.8.0, y todos los `*.java.json` con `"engine": "5.8.0"` (lo exige `engine_runtime_reference_test.go`, que lee la versión del pom).
- `go test ./...` en verde, con cada divergencia cambiada revisada (no regenerada a ciegas con `-update-divergences` sin revisar el diff).
- Diferencial de los nueve corpus y volcado eCQM idénticos a main (el motor no cambia).
- Mutaciones 001 a 027 detectadas: cambian las referencias que algunos oráculos leen.
- `make check` en verde.

## Tests

No hay tests nuevos de semántica. Los tests que fallan hoy contra las referencias nuevas (`TestAnswersMatchTheReferences` y los dos de veredictos) son la prueba: tienen que pasar con registros revisados, no con el oráculo relajado. Ninguna regla de los oráculos de veredictos se afloja para que una fila nueva pase.

## Excepciones a la regla 5

Ninguna.

## Dependencias nuevas

Ninguna. Jackson 3 ya viene con el engine 5.8.0.

## Ronda 1 (Codex, 29-11-2026)

Cinco hallazgos, todos verificados y aceptados:

1. **Alto: el NullPointerException de D345 y D788 es del arnés, no de Java.** `Evaluate.java:376` recorre `vs.getCodeSystems()` sin mirar null, y la evaluación y `encode` comparten el `catch`. Verificado con una sonda: con el codificador corregido, Java da el ValueSet con `codesystems: null`. El plan exige separar los errores del arnés de los del engine, y la regresión que iba a redactarse sobre el ValueSet se descarta.
2. **Medio: la tabla de `integer` contaba mal.** Son 42 a null, 32 a otro valor y 1 a error; 20 de los valores coinciden ahora con el motor. Se reemplaza la narrativa por un inventario por definición generado por un script (null corregido, valor corregido, error cambiado, defecto que sigue). D322 no perdió `extension: null`: cambió de lugar.
3. **Medio: el oráculo FHIR deja de mirar las excepciones que cambian de tipo.** D345 y D788 siguen en `fhirReferenceDefectValues` con la explicación vieja y el test pasa, porque salta la fila antes de mirar el mapa. Se agrega al criterio de salida que cada excepción se use o se retire, con una mutación.
4. **Medio: las mutaciones 002 y 007 anclan en «5.4.0».** Con la versión nueva no se aplican y la 007 las cuenta como fallo. Entran en el alcance.
5. **Bajo: la comparación de las imágenes de node necesita el mismo ELM.** Aceptado; también los tres comandos del README del arnés.

## Ronda 2 (Codex, 29-11-2026)

No convergió. Tres hallazgos, verificados y aceptados:

1. **Medio: «ningún error de codificación» no tenía cómo comprobarse.** `Evaluate.java:258-266` envuelve `evaluate` y `encode` en el mismo `catch (Exception …)`: `EncodingError` (un `Error`) aborta, pero cualquier otra excepción de `encode` se escribe como respuesta de Java. Codex inyectó una excepción y las dos entradas terminaron con 0. El plan separa evaluación y codificación, y lo prueba con mutaciones.
2. **Medio: el inventario no tenía regla de aceptación.** Ahora exige una clasificación por definición cambiada y se concilia con la comparación real y con el diff de los registros.
3. **Bajo: con el codificador corregido desaparecen 67 divergencias, no 65** (D345 y D788). Codex lo midió (log `/private/tmp/claude-501/r028/round2-references-test.log`). Las cifras se regeneran después de aplicar la corrección.

## Ronda 3 (Codex, 29-11-2026)

Convergió: ningún hallazgo de severidad media o mayor sobre las correcciones de la ronda 2.

## Aprobación (29-11-2026)

El usuario aprobó el plan el 29-11. Implementa Sonnet.

## Validación (29-11-2026)

- `sh scripts/references.sh check`: las dos corridas idénticas (72 archivos), 0 diferencias con el repo (468 s).
- `make check` en verde (2783 s): fmt, lint, tests con `-race`, zonas y las mutaciones 001 a 028, sin sobrevivientes ni anclajes sin aplicar.
- Ningún `.go` de producción cambia: la diferencial de los nueve corpus y el volcado eCQM son los de main por construcción.
- Inventario: `python3 scripts/reference-bump-inventory.py --check` en verde; ninguna divergencia conservada cambió de clase.

## Code review

Ronda 1: Codex se quedó sin cuota a mitad de la ronda (vuelve a las 19:31 del 29-11) sin dejar hallazgos. El usuario eligió un Opus independiente para el review.

Ronda 1 (Opus independiente, 29-11-2026): no convergió. Cuatro hallazgos, verificados y aceptados:

1. **Alto: el inventario compara contra `main`** (`reference-bump-inventory.py:39`). Después del merge, el diff contra main queda vacío y `--check`, la mutación 028 y `make check` fallan para siempre. Corrección: la base queda fija en 0fc09ed, y el inventario y sus mutaciones corren solo con `CQL_MUTATIONS_INVENTORY=1`, porque es un registro congelado del cambio de versión.
2. **Medio: la 028 exige Docker y un `lib/` construido dentro de `make check`.** Corrección: la parte del arnés corre solo con `CQL_MUTATIONS_DOCKER=1`, como en la 007, y el target `references` la corre.
3. **Bajo: el criterio de salida daba a entender que el inventario verifica la evidencia.** No lo hace; la evidencia de las filas conservadas se revisó a mano. Se corrige la redacción.
4. **Bajo: `engine_ages_test.go:420` decía 5.4.0** para un ELM que ahora viene de la 5.8.0.

Verificado limpio por el revisor: no hay excepciones perezosas dentro de `encode`; Jackson 3 no cambia la salida; los registros de divergencias describen las respuestas nuevas, y las citas son de CQL 1.5.3.

Ronda 2 (Opus independiente, 29-11-2026): no convergió. Un hallazgo medio, verificado y aceptado: con la base fija y el lado nuevo leído del árbol de trabajo, el primer incremento posterior que cambie una referencia rompía `make references`, que corría el inventario. Corrección: el inventario y sus mutaciones (`CQL_MUTATIONS_INVENTORY=1`) no corren en ningún target; se corrieron al cerrar el 028 y quedan como registro congelado. `make references` corre solo la parte Docker de la 028.

Ronda 3 (Opus independiente, 29-11-2026): convergió. El comando de `make references` atrapa 6 de 6, y un cambio posterior a una referencia ya no rompe ni `make check` ni `make references`.

## Cierre: verificación final (29-11-2026)

- `make check` después de las correcciones del review: verde (3316 s), 758 atrapadas, sin sobrevivientes ni anclajes sin aplicar. Las dos partes de la 028 que dependen del entorno aparecen como `skipped`.
- `CQL_MUTATIONS_INVENTORY=1 sh scripts/mutations/028-reference-bump.sh`: la línea base pasa y las 7 mutaciones del inventario se atrapan (24 s).
- `CQL_MUTATIONS_DOCKER=1 sh scripts/mutations/007-references.sh`: **una sobreviviente** (4643 s), «toHapi builds a backbone element by its type's name». Al apagar la rama `RuntimeResourceBlockDefinition` de `toHapi`, ninguna referencia cambia.
  - Causa: cqframework #1892 (en 5.6.0). Desde ahí, R4 y R5 nombran los elementos backbone por su tipo en la model info (`Claim.Payee`) y no por la clase HAPI (`PayeeComponent`), que se repetía entre recursos.
  - Con 5.8.0, `createHapiInstance` sobre el nombre del tipo resuelve sin ambigüedad. La rama del arnés, que cubría esa ambigüedad de 5.4.0, quedó redundante, y la mutación es equivalente.
  - Decisión pendiente del usuario: el review ya usó sus 3 rondas.
  - Decisión del usuario (29-11): quitar la rama y la mutación, re-verificar y no abrir una cuarta ronda. `toHapi` queda en una sola función que resuelve la clase por el nombre del tipo. Re-verificación: `references.sh check` y luego las mutaciones Docker de la 007 y de la 028 (`scratchpad/r028/refs3.log`, `m007-docker2.log`, `m028-docker2.log`).
  - Re-verificación (29-11-2026), toda en verde:
    - `sh scripts/references.sh check`: 0 diferencias con el repo (478 s), así que la rama era redundante.
    - `CQL_MUTATIONS_DOCKER=1 sh scripts/mutations/007-references.sh`: 35 atrapadas y ninguna sobreviviente (3126 s).
    - `CQL_MUTATIONS_DOCKER=1 sh scripts/mutations/028-reference-bump.sh`: 6 atrapadas (12 s).
    - El cambio toca solo el arnés Java y una mutación de Docker; `make check` no los compila ni los corre.

**028 CERRADO el 29-11-2026.** Notadas y no publicadas, por decisión del usuario:
- la regresión de 5.8.0 en el producto Long, que da la vuelta módulo 2^64 (D373);
- el intervalo con extremo alto abierto y más grueso (borrador en `scratchpad/r027/issue-java-interval.md`; relacionado con #1930).
