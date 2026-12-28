# 035: mutaciones y tests sin trabajo repetido

## Revisión previa (27-12-2026)

**Problema.** `make evidence` corre en serie los 34 scripts de `scripts/mutations`. En CI, el job tardó 52 minutos en #183 (17-11), 104 en #189, 89 en #190 (26-12) y 2h8m33s en el PR #191 (27-12).

**Cómo se midió**, sin repetir las mutaciones:

- Un `go` falso en el `PATH` anota cada comando que piden los scripts y sale con 0: 1251 comandos, 208 distintos.
- Cada comando distinto se corrió una vez, sobre el código sin mutar y con los binarios ya compilados: 206 de 208 medidos, que cubren 1249 de los 1251 usos.
- Límites: se midió con la máquina cargada y tres comandos a la vez; no incluye la recompilación de cada mutación; un test que falla con `-failfast` termina antes. Sirve para comparar scripts, no para predecir los minutos de CI.

**Dónde se va el tiempo:**

1. **Tests más amplios que lo necesario:** unos 2650 s en total (usos por duración).
   - 001 repite cinco paquetes enteros en cada mutación: 17 × 47 s = 805 s.
   - `TestAnswersMatchTheSnapshots` sobre todas las áreas, en vez del área que detecta la mutación: 96 × 7 s = 668 s.
   - `TestAnswersMatchTheReferences` sin filtro, solo o junto a otros tests, está en varios de los siguientes.
   - 001, 003-006 y 008-010 suman unos 2100 s. Los scripts desde 011 ya filtran casi siempre. Estos costos crecen con cada área nueva.
2. **Copia del repo por cada mutación:** 649 archivos y 182 MB, de los que 173 MB son `testdata/snapshots`. Cuesta unos 0,5 s de CPU por mutación: es poco (ver el prototipo).
3. **Todo en serie** en una sola máquina.

**Restricción.** `adr_test.go` (`adrVerificationJob`) exige el job de CI palabra por palabra. Repartirlo en varios jobs cambia esa regla; reducir el costo de los scripts no.

**Otras mediciones (27-12-2026, mismo Mac, cargado):**

- Recompilar y enlazar el paquete raíz después de cambiar `funcs` o `types`: 2,0 a 2,5 s. Con `-vet=off` baja 0,2 s: no vale la pena, se descarta.
- Comprobar con `stat` que una copia de 649 archivos no cambió: 3 ms.
- Paquete raíz: 41 s, de los que `TestAnswersMatchTheReferences` toma 7,8 s y `TestAnswersMatchTheSnapshots` 5,7 s. Sus subtests, uno por área, no son paralelos.
- `fresh_copy` es idéntico en los 34 scripts, y el resto del arnés está copiado con pocas variantes. Corregirlo hoy exige tocar 34 archivos.
- `make evidence conformance-provenance` corre 002 dos veces, la segunda con red.

**`gofhir/server` y otras referencias:** no aplica; es infraestructura de pruebas de este repo. No hay sección de la especificación en juego.

**Prototipo (029, de `scripts/mutations`, 13 mutaciones; mismas atrapadas en los tres casos):**

| Variante | CPU | Reloj, con la máquina cargada |
|---|---|---|
| Hoy, una copia por mutación | 75 s | 55 y 68 s |
| Copia reutilizada, un trabajador | 82 s | 188 s |
| Copia reutilizada, tres trabajadores | 100 s | 33 s |

Reutilizar la copia no ahorra CPU. El tiempo de reloj depende de la carga de otros procesos; por eso se compara la CPU. Lo que acorta es el paralelismo.

## Alcance

Los 34 scripts conservan su arnés y su copia nueva por mutación.

1. **Un corredor, `scripts/run-mutations.py`,** que corre varios scripts a la vez. Lo usan `make mutations` y `scripts/evidence.sh`.
   - Empieza por los más largos, según una lista en el propio corredor; un script que no está en ella corre primero.
   - Guarda la salida de cada script y la muestra completa y en orden, con su código de salida y su duración.
   - Termina con error si alguno falla, y corre todos aunque uno falle.
   - `MUTATION_JOBS` fija cuántos corren a la vez. Por defecto, los núcleos en CI y 3 en local.
   - Cada script corre en su propio grupo de procesos y con su propio `TMPDIR`. Al interrumpir el corredor, también desde `evidence.sh`, termina los grupos enteros y borra esos directorios.
   - Una mutación que solo se detecta por tiempo no corre junto a otras: su script va en una lista de exclusivos, que corren solos al final. El registro del punto 2 dice cuáles son; los candidatos son 009 y 010, cuyos tests de presupuesto fallan si tardan más de un segundo.
   - Los modos con red (002) y con Docker (007 y 028) siguen fuera, en sus targets.
2. **Comandos acotados en 001, 003-006 y 008-010.** Los demás no cambian.
   - Primero se registra, con el código actual y `go test -json`, qué tests y subtests fallan con cada mutación y con qué mensaje.
   - Cada mutación pasa a correr el test que nombra y, si es por área, un área de las que fallan en ese registro. Donde hoy se exigen varios comandos, se siguen exigiendo todos.
   - El filtro es exacto (`^Test$/^área$`), así que solo puede fallar esa hoja.
   - El texto esperado es siempre el mensaje de la comprobación que detecta la mutación, tomado del registro previo. La línea `--- FAIL` sola no se acepta, porque la hoja puede fallar por algo ajeno (ronda 3, hallazgo 1). Desaparece el `FAIL` a secas, que hoy está en 004 (35 líneas), 005 (22), 006 (20), 007 (6), 008 y 032 (1 cada uno). En 007 y 032 solo cambia ese texto.
   - Se conservan las exigencias de área que ya existen, como `answers moved in quantitystrings` en 009.
   - En los tests de presupuesto se exige el mensaje de memoria o de valor si el registro lo muestra; si solo aparece el de tiempo, el script es exclusivo.
   - No se agrega `-failfast`, que puede ocultar el mensaje esperado.
   - Un filtro que no encuentra tests, o un test que se salta, sale con 0, y la mutación queda como `SURVIVED`: el error no pasa en silencio.
3. **`TestAnswersMatchTheSnapshots` y `TestAnswersMatchTheReferences` corren sus áreas en paralelo** (`t.Parallel`). Ayuda a la suite, no a las mutaciones ya acotadas. Si `-race` muestra estado compartido, quedan en serie.
4. **031 no confunde un error con una detección.** Hoy su comando `VERDICTS` responde `verdicts moved: unexplained` también si falla `cp` o el generador. Solo una diferencia de `cmp` (código 1) da ese texto, y el archivo temporal queda dentro de la copia. Además, cinco mutaciones aceptan `selftest`, que también aparece en el traceback de un error cualquiera (`selftest_errors(open(…`): pasan a exigir el mensaje de la comprobación, que empieza con `selftest: `.
5. **`make mutations-affected`, opcional, para el ciclo de desarrollo.**
   - Compara con la base común con `main`, más los cambios sin commit y los archivos nuevos, renombrados y borrados.
   - Elige solo cuando lo que cambió es código de producción: corre entero cada script que nombra un archivo que cambió.
   - Ante la duda, corre todos: sin base, con un cambio en un `_test.go`, en `testdata/`, en `scripts/` o en `docs/adr/`, o con cualquier archivo cambiado que ningún script nombre. Solo se exceptúan los demás `.md` que ningún script nombra. Un script nuevo o modificado cuenta como cambio en `scripts/`.
   - Dice qué eligió y por qué.
6. **`make check` sigue corriendo todas las mutaciones,** ahora en paralelo. Durante el desarrollo se corre lo afectado; al cerrar, todo. Es la regla que ya rige, y no hace falta decidir D1.

**Fuera de alcance:** el arnés compartido y la copia reutilizada (no ahorran), repartir el job de CI (cambia `adrVerificationJob`), quitar mutaciones, y los tests sueltos del motor que tardan 2 a 3 s.

## Tests

1. **El corredor, con scripts de juguete:**
   - uno que pasa, uno que falla, uno que sale con 2 y uno que no está en la lista: código de salida, orden de la salida con 1 y con 3 a la vez, y un fallo no detiene a los demás;
   - una barrera que solo se abre si dos scripts están corriendo a la vez, y un exclusivo que comprueba que corre solo;
   - al interrumpirlo, con un script que tiene un proceso nieto dormido, no quedan procesos ni directorios.
2. **`evidence.sh`, en un repo de juguete:** con dos scripts que pasan sale con 0. Cambiando solo el código de salida de uno, cada uno corre una sola vez, su código queda en el informe y la salida es distinta de cero. Con `CQL_EVIDENCE_NO_MUTATIONS=1` no corre ninguno. No va como mutación de 003, porque se llamaría a sí misma.
3. **Equivalencia:** en los scripts que cambian, los nombres atrapados son los mismos, y el test, el área y el mensaje de cada uno están en el registro previo. En los demás, la salida es la misma.
4. **Detección por el motivo correcto:** sobre un script acotado, una hoja que se salta, otra hoja que falla y la misma hoja que falla por algo ajeno (su archivo no se puede leer) dan `SURVIVED`.
5. **031:** con `cp` ausente, con el archivo de veredictos inexistente y con `cmp` en código 2, el comando no da ninguno de los textos esperados; con una diferencia real, sí.
6. **Tests por área en paralelo:** `-race`; y con respuestas y divergencias dañadas a propósito, `-update-snapshots` y `-update-divergences` las reescriben, en serie y en paralelo, iguales byte a byte.
7. **`mutations-affected`,** sobre un repo de juguete: archivo modificado, nuevo, renombrado, borrado, en el índice y sin base; un `_test.go`, un archivo de `testdata/`, un `.py` compartido, un ADR y un script borrado corren todos.
8. `adr_test.go` y `adrVerificationJob` no cambian.

## Criterio de salida

- Las mismas mutaciones atrapadas, por nombre, en los 34 scripts.
- `ADR verification` en CI en 30 minutos o menos en el PR de este incremento (hoy, 2h8m33s). Si no llega, se informa la medición y el usuario decide sobre los jobs paralelos.
- CPU, reloj y memoria máxima de todo el árbol de procesos de `make mutations`, antes y después. La cantidad por defecto en CI se fija con esa memoria.

## Excepciones a la regla 5 y dependencias

Ninguna. Solo la biblioteca estándar de Python, que los scripts ya usan.

## Ronda adversarial 1 (Codex, 27-12-2026): no convergió

Seis hallazgos altos y dos medios. Comprobados contra el código:

1. **Alto, aceptado.** Tamaño y `mtime` no prueban que la copia quedó limpia; lo reproduje. Ya no aplica: la copia nueva se mantiene.
2. **Alto, aceptado.** 031 toma un error de `cp` por una detección (`031:39-41`). Punto 4 del alcance.
3. **Alto, aceptado.** Los nombres atrapados no bastan para probar equivalencia. Registro previo con `-json`, sin `-failfast` nuevo, y se exigen todos los comandos de hoy.
4. **Alto, aceptado.** Las tablas de los scripts tienen formas distintas; el prototipo falló por eso. Ya no aplica: no hay arnés compartido. La observación sobre `debt-only-shrinks.sh` se rechaza: ese control compara contra una base de git, y la copia que le di a Codex no tiene historia.
5. **Alto, aceptado.** D1 podía saltarse evidencia. `make check` sigue completo, y la selección es opcional y cae a «todos» ante la duda.
6. **Medio, ya no aplica:** no hay módulo compartido que importar con `python3 -I`.
7. **Medio, aceptado.** Verificación de los `-update-*` en paralelo.
8. **Medio, aceptado.** El candidato simple gana: el prototipo mostró que la copia reutilizada no ahorra.

## Ronda adversarial 2 (Codex, 27-12-2026): no convergió

Cuatro hallazgos altos y tres medios, todos aceptados. Codex confirmó que los hallazgos 1, 4, 5 y 6 de la ronda 1 quedaron resueltos.

1. **Alto.** 031 acepta `selftest`, que también está en un traceback. Reproducido con un archivo inexistente. Punto 4 del alcance.
2. **Alto.** El `FAIL` a secas también está en 005-008 y 032. Filtro exacto y diagnóstico de la hoja, en el punto 2.
3. **Alto.** La mutación nueva de 003 se llamaría a sí misma. Pasa a un repo de juguete.
4. **Alto.** La carga puede hacer fallar los tests con límite de un segundo (`funcs/decimal_scale_test.go:161`, `funcs/quantity_string_test.go:355`). El límite existe; que la carga lo dispare es una hipótesis de Codex. Exclusivos o diagnóstico de memoria.
5. **Medio.** Interrumpir deja procesos nietos, y una salida ordenada no prueba que haya paralelismo. Grupos de procesos y barrera.
6. **Medio.** La selección no veía los `_test.go`. Ahora sigue los nombres de los tests, y ante la duda corre todo.
7. **Medio.** Comparar los archivos regenerados no sirve si nadie los escribe. Se parte de archivos dañados.

## Ronda adversarial 3 (Codex, 27-12-2026): no convergió

Un hallazgo alto y dos medios. Codex dio por resueltos los hallazgos 1, 4, 5 y 7 de la ronda 2, y la recursión del 3. Mi lectura es que los tres son correctos y se corrigen con reglas cortas:

1. **Alto.** La línea `--- FAIL: Test/área` también aparece si la hoja falla por algo ajeno, como no poder leer su archivo. **Propuesta:** el texto esperado es siempre el mensaje de la comprobación que detecta la mutación, tomado del registro previo; la línea `--- FAIL` sola no se acepta. Se prueba con un error ajeno dentro de la misma hoja.
2. **Medio.** Un `_test.go` compartido puede afectar a un script que no lo nombra, y otra coincidencia lo oculta; y 002 lee todos los ADR. **Propuesta:** cualquier cambio en un `_test.go`, en `testdata/`, en `scripts/` o en `docs/adr/` corre todas. La selección queda solo para cambios en código de producción.
3. **Medio.** Falta el control que pasa en la prueba de `evidence.sh`. **Propuesta:** el mismo repo de juguete con los dos scripts pasando sale con 0; después se cambia solo el código de salida de uno, y falla.

Por la regla de tres rondas, me detuve y consulté al usuario.

## Aprobación

El usuario aprobó el plan el 27-12-2026, con las tres correcciones de la ronda 3 incorporadas y sin cuarta ronda. La rama `chore/faster-mutations` sale de `main` en c07b29c.

## Implementación y validación (27-12-2026)

La implementación la escribió Sonnet con los tests primero (`internal/scripttools`).

- **Mismas mutaciones.** Los nombres son los mismos que en c07b29c en los 34 scripts. En los ocho acotados, las 332 se compararon con el registro previo (test, área y mensaje): sin diferencias.
- **Corrida completa con el corredor, 3 a la vez:** los 34 scripts salen con 0, con 958 mutaciones detectadas y ninguna sobreviviente, no aplicada o sin compilar.
- **Costo de esa corrida:** 3393 s de reloj, 5499 s de CPU y 1,66 GB de memoria máxima en todo el árbol de procesos. La carga de la máquina era de 21 a 36 sobre 12 núcleos, por otros procesos, así que el reloj no sirve para comparar.
- **No hay medición previa equivalente** de CPU y memoria de `make mutations` completo. Lo que se midió antes son los ocho scripts por separado: 4402 s sumados, 3 a la vez; acotados, 1651 s, 2 a la vez.
- **CI usa tantos trabajos como núcleos.** La memoria medida con 3 deja margen en un runner de 16 GB con 4 núcleos. El criterio de 30 minutos se mide en el PR.
- **Exclusivos: 009 y 010.** Cada uno tiene una mutación que solo se detecta porque no vuelve en 5 s.
- **Áreas en paralelo:** `TestAnswersMatchTheSnapshots` y `TestAnswersMatchTheReferences` bajan de 22,8 a 11,3 s, y su memoria sube de 400 a 888 MB. `-race` pasa.
- **Una excepción al mensaje de comprobación:** en 004, «the snapshot writes null as the empty String» termina en un pánico, sin mensaje propio. Se exige la línea de la pila `gofhir/cql.snapshotElement(`.

## Code review, ronda 1 (Codex, 27-12-2026): no convergió

2 altos, 6 medios y 1 bajo. Aceptados: el mensaje genérico de A11 en 004; el éxito de `evidence.sh` leído de su propio informe (queda sin objeto con el cambio de abajo); un plan citado que cambia o se borra y `mutations-affected`; procesos que sobreviven a un script terminado; directorios sin borrar y `GOTMPDIR`; el `selftest: ` genérico de 031; dos tests que no fallaban al romper lo que prueban; scripts repetidos; el orden de la salida. Rechazado: interrumpir `evidence.sh` mientras corre `go test` deja ese proceso, que termina solo; ya era así y no es del corredor.

## Cambio de alcance (aprobado por el usuario el 27-12-2026)

**Motivo.** `ADR verification` gastó 1329 de los 1582 minutos de CI de `cql` en diciembre. Sin las mutaciones, `make evidence` y `make conformance-provenance` tardan unos 23 s en local. Además, `main` está en rojo: el job `Test` llegó a los 10 minutos que `go test` da por defecto (c07b29c; también e662695). El usuario es el único desarrollador y pidió que las pruebas pesadas corran en su máquina.

**En la máquina:**

1. `make check` sigue corriendo todo, también las mutaciones. Si pasa, anota en el directorio de git el hash del contenido que probó. Solo lo anota si nada cambió durante la corrida.
2. Hook `pre-push`: deja subir un commit solo si su contenido es el anotado. Si no, dice que hay que correr `make check`; no lo corre él, porque una conexión abierta casi una hora se puede cortar. `git push --no-verify` lo salta.
3. El hash no cuenta `docs/plans/`, porque el registro local nunca se sube. Si falta un plan citado, lo ve el job `Test`.
4. Hook `pre-commit`: solo lo rápido (`gofmt`, `go vet`).
5. `make install-hooks` los activa.

**En GitHub:**

1. `make evidence` deja de correr las mutaciones. El job `ADR verification` no cambia ni una palabra.
2. Las mutaciones quedan en un workflow aparte, solo a mano.
3. `Test` se acorta hasta quedar lejos del límite, sin quitar tests ni `-race`.
4. Un push nuevo a un PR cancela la corrida anterior de ese PR. Se quita la caché de módulos duplicada (`setup-go` ya guarda la suya).

**Costo aceptado:** si se sube con `--no-verify`, un test debilitado no se detecta en CI.

**Criterio de salida nuevo**, en lugar de los 30 minutos: en el PR, `ADR verification` en 5 minutos o menos y `Test` en 7 o menos.

## Code review, ronda 2 (Codex, 27-12-2026): no convergió

4 altos, 4 medios y 2 bajos, todos reproducidos por Codex. El hook es una ayuda para no olvidar `make check`, no una defensa contra quien lo quiere esquivar: para eso ya está `--no-verify`.

Aceptados:

- Un cambio hecho y deshecho durante la corrida queda anotado como probado. `make check` pasa a correr sobre una copia fija del contenido, así que además se puede seguir editando mientras corre.
- `checked.sh run` aceptaba cualquier meta de `make`. La lista queda fija.
- El hash fallaba con «staged content different» si el plan difería en el índice, el commit y el archivo.
- Con los flags que reescriben archivos (`-classify-*`, `-update-*`), un test podía leer un manifiesto a medio escribir. Con ellos, los tests corren en serie.
- `pre-commit` se saltaba un archivo con comillas en el nombre y revisaba un enlace simbólico como si fuera Go.
- El corredor dejaba un directorio si `GOTMPDIR` no existe.

Rechazados:

- **El hook no actúa en una rama vieja que no lo tiene.** Bloquear esas ramas impediría subirlas: no tienen con qué comprobar. Desaparece al rebasarlas.
- **Una etiqueta puede publicar un commit no probado.** Las etiquetas las crea release-please en GitHub, y exigirles la huella impediría subir las de versiones anteriores.
- **`core.fileMode=false` cambia el hash.** El repo usa `true`; en el peor caso rechaza de más.
- **Correr una sola hoja de `TestDurationOfAnIntervalIsBetweenItsStartAndEnd` falla por la cuenta mínima.** La cuenta vale para el test entero, que es lo que corre siempre.

De `pre-commit` se rechaza una parte: `go vet` mira los archivos de trabajo, no los del índice. Es la revisión rápida; la completa es `make check`.

## Code review, ronda 3 (Codex, 27-12-2026): no convergió

2 medios y 4 bajos. Los dos medios están confirmados. Es la última ronda permitida: decide el usuario.

1. **Medio.** Dos mutaciones de `Mode` en 004 esperan un texto que solo contiene el comienzo de la expresión. Un error de sintaxis que la repita contaría como detección. Son las únicas dos así en los ocho scripts. Corrección: exigir el valor obtenido y el esperado.
2. **Medio.** Al terminar, `checked.sh` calcula la huella con el script de la carpeta de trabajo. Si mientras tanto se cambia a una rama que no lo tiene, un `make check` que pasó no queda anotado. Corrección: calcularla al comienzo.
3. **Bajo.** Una interrupción durante ese último cálculo se ignora. Lo resuelve la corrección del 2.
4. **Bajo.** Cada worktree guarda su propia huella. Corrección: guardarla en el directorio común de git.
5. **Bajo.** Con un `GOTMPDIR` sin permiso de escritura queda un directorio temporal.
6. **Bajo.** El test de `parallelUnlessRewriting` falla si se corre uno solo de sus subtests.

El usuario aprobó el 27-12-2026 corregir los seis y cerrar sin cuarta ronda.

## Cierre (27-12-2026)

- Los seis hallazgos de la ronda 3 quedaron corregidos, con tests.
- `make check` completo pasó: linter, tests con `-race`, seis zonas horarias y los 34 scripts, con las mismas 958 mutaciones detectadas y ninguna sobreviviente. 2555 s de reloj, 6417 s de CPU y 2,15 GB de memoria máxima en todo el árbol de procesos, con la máquina compartida.
- `adrVerificationJob` y el job `adr-verification` no cambian.
- El paquete principal con `-race` y 4 núcleos bajó de 324 a 164 s (medido por Sonnet, con la máquina cargada).

**Medido en el PR #193:** `ADR verification` en 30 s (criterio: 5 minutos o menos) y `Test` en 6 min 54 s (criterio: 7 o menos).

Al hacer el commit, el hook `pre-commit` falló: `go vet` marca código inalcanzable en el parser que genera ANTLR, y el hook solo se había probado en repos de juguete. Pasa a correr con `-unreachable=false`; `make lint` revisa eso en el resto del código. `make check` se repitió completo con ese cambio.
