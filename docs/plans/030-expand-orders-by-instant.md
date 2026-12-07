# 030: `expand` ordena y corta las particiones por instante con offsets fraccionarios

Backlog 1c55 (revisión previa del 029; antes, r026c D29 del 026). Rama `fix/expand-order-fractional-offset`, desde main acff106.

## Revisión previa (02-12-2026)

**Especificación.** CQL 1.5.3, Interval Operators, Expand (https://cql.hl7.org/N1A/09-b-cqlreference.html#expand): para una lista, el resultado son las particiones de tamaño `per` contenidas en los intervalos de la entrada. Las decisiones del 026 siguen vigentes: los límites se truncan a la precisión de `per` (D1) y las particiones se anclan en el primer intervalo, después de ordenar (D2).

**`gofhir/server`.** No tiene `expand` propio; usa esta librería.

**Sondas.** Hay 136 expresiones en `scratchpad/r030/in/probe030.cql`:
- diez pares de intervalos, que mezclan `ToDateTime` sin offset, offsets escritos +05:30, +05:45 y -09:30, y Z;
- precisiones de segundo, minuto y hora;
- `per hour`, `per 2 hours`, `per 30 minutes`, `per minute`, `per day` y `per` omitido;
- cada par en los dos órdenes, y además intervalos solos.

Corrieron en el motor (main acff106), en Java 5.8.0 y en cql-execution, a -03:00, +05:30, +05:45 y -09:30. Salidas en `scratchpad/r030/out/*.tsv` y resumen en `scratchpad/r030/summary.txt`.

**Hallazgos.**
1. **El resultado depende del orden.** Pasa en 9 pares a -03:00 y -09:30, y en 20 pares a +05:30 y +05:45. Java depende del orden en 2 y 4, respectivamente.
   - Ejemplo, a -03:00 y `per hour`: `expand { [@…T10:00:00+05:30, @…T12:00:00+05:30], [@…T05:00:00Z, @…T13:00:00Z] }` ancla en 04:30Z. La lista al revés ancla en 05Z.
   - Java y cql-execution anclan en 04:30Z en los dos órdenes (D37 y D38, D97 y D98).
   - No hace falta `ToDateTime`: basta un offset escrito que difiera de otro en media hora.
2. **Falta la última partición.** En el mismo ejemplo, el motor no incluye la partición que empieza a las 12:30Z, y las dos referencias sí (D37, D49, D97, D107).
   - Esa partición empieza a las 12:30Z, antes del alto 13:00:00Z truncado a la hora.

**Causa.** `expandTemporal` (`funcs/interval_expand.go`) compara los límites truncados con `compareVals`. Desde el 025 (#182), dos horas con offsets que difieren en media hora son lapsos que se solapan, y esa comparación queda sin decidir.
- `sort.SliceStable` las deja en el orden de entrada, y el ancla pasa a ser la primera de la lista.
- La condición del final (`compareVals(end, r.hi)`) falla y corta la partición.

Dentro de `expand`, en cambio, cada valor truncado es el comienzo de una partición, o sea un instante: Java compara instantes.

**Fuera.** Hay otras diferencias que no son del 1c55 y ya existen en main:
- `per day` con un límite sin offset (la salida de las referencias no trae instante, así que no se compara);
- el `per` omitido con segundos, que choca con el límite de 100k;
- la truncación de `ToDateTime('…T10:20:00')` (D25 a D30, una decisión del 026);
- `ToDateTime` sin offset leído como UTC en cql-execution (defecto conocido);
- Java depende del orden en el par -09:30 contra Z (D61 y D63).

## Alcance

En `expandTemporal`, los límites DateTime truncados a la hora o más fino se comparan por el instante en que empiezan, con su offset, escrito o por defecto: al ordenar, al unir, al buscar la primera partición y al cortar la última. Vale para la lista y para el intervalo solo (puntos e intervalos), que pasan por el mismo camino.
- Como en el 029, si dos valores no se pueden comparar por instante, se cae a la comparación como están escritos, y así el orden sigue siendo transitivo.
- Los Time, los Date y `per day` o más grueso no cambian.

**Fuera de alcance:**
- `collapse`, que es el 029;
- `per day` y más gruesos;
- el orden del par -09:30 contra Z en Java;
- el `per` omitido con segundos.

## Tests y datos

- **Casos a mano** en `engine_expand_offset_test.go`. Citan Expand de N1A, y el valor esperado sale de las referencias, cuando las dos coinciden, o de la regla del instante:
  - D37/D38 y D97/D98 en los dos órdenes, a -03:00 y a +05:30;
  - la última partición, en D37 y D49;
  - offsets de -09:30, +05:45 y +14:00.
- **Casos a mano, intervalo solo** (ronda adversarial, hallazgo 1). A -03:00:
  - `expand { Interval[@…T05Z, @…T12+05:30] } per hour` tiene que dar 05Z y 06Z;
  - `expand Interval[@…T10+05:30, @…T13Z] per hour` tiene que llegar a 18+05:30, es decir 12:30Z.

  A +05:30, `{ Interval[ToDateTime('…T10:00:00'), @…T13:00:00Z] } per hour` tiene que incluir 12:30Z.
- **Más casos a mano** (hallazgo 5):
  - +05:45 contra +05:30 a la hora;
  - `per 2 hours` cruzando el año, con `[@2020-12-31T23+05:30, @2021-01-01T02+05:30]` y `[@…T18Z, @…T22Z]`;
  - cotas abiertas `(…+05:30)` contra `(…Z)`;
  - `per day` con Date y DateTime mezclados, que no cambia.
- **Propiedades contra un modelo independiente en instantes** (hallazgo 2). Se generan listas de 1 a 4 intervalos, con intervalos solos incluidos, offsets mezclados y precisión de hora, minuto y segundo. Se verifican:
  - **contención:** cada partición está dentro de la unión de las entradas truncadas;
  - **maximalidad:** se emite cada partición de la grilla, desde el ancla, que cabe;
  - **orden:** todas las permutaciones dan lo mismo.

  Las respuestas se comparan por instante y precisión, o por texto, nunca con `=`: una hora en +05:30 contra una en Z da null (hallazgo 3).
- **Área `expansions`:** un bloque nuevo, con estas sondas y variantes generadas, a dos offsets de evaluación. Su oráculo (`scripts/expansions-area.py`, o el que exista) calcula la regla por su cuenta. Las divergencias se clasifican con evidencia.
- **Diferencial:** los nueve corpus y el volcado eCQM, contra main.
- **Mutaciones** en `scripts/mutations/030-expand-instant.sh`: una por cada comparación que cambia (orden, unión, primera partición, última), más «compara como está escrito». La de la última partición tiene que detectarla un caso de intervalo solo (hallazgo 5).
- **Contra el sesgo del normalizador** (hallazgo 6): los `.tsv` reescriben todo a Z, al segundo. Las filas que se declaran iguales a una referencia se cotejan también en el texto crudo, con su precisión y su offset.

## Criterio de salida

- Ninguna lista de la propiedad depende del orden.
- Las filas en que Java y cql-execution coinciden y no involucran ninguna de las exclusiones de la sección «Fuera» coinciden con el motor.
- Las filas con `ToDateTime` coinciden con Java, porque cql-execution las lee como UTC (hallazgo 4).
- Las propiedades de contención, maximalidad y orden se cumplen en toda la población generada.
- `make check` en verde, con todas las mutaciones atrapadas.
- Diferencial: solo cambian filas con offsets mezclados a la hora o más fino.

## Ronda adversarial

Codex no tiene cuota hasta el 04-12 a las 10:04. Como en la ronda 3 del 029, revisa un Opus independiente.

### Ronda 1 (Opus independiente, 02-12-2026)

Evidencia en `/private/tmp/claude-501/r030-plan/rev/`. Se confirma el diagnóstico. La regla del instante coincide con las dos referencias en todas las filas en que ellas coinciden, a los cuatro offsets: D37, D38, D40, D49, D50, D52, D97, D98, D100, D107 y D108. No hay ninguna fila en que la regla contradiga a las dos.

Hallazgos, todos aceptados:
1. **Alta.** Un intervalo solo también pierde particiones, y el orquestador lo reprodujo: `expand { Interval[@…T05Z, @…T12+05:30] } per hour` da solo 05Z. Se agrega al alcance y a los tests.
2. **Alta.** La propiedad de orden solo confirmaba el código. Se agregan la contención y la maximalidad, contra un modelo independiente.
3. **Media.** Comparar con `=` da null entre offsets. Se compara por instante y precisión.
4. **Media.** Las filas con `ToDateTime` entran al criterio de salida contra Java.
5. **Media.** Faltaban casos: +05:45 contra +05:30, `per 2 hours` cruzando el año, cotas abiertas, y una mutación del final que detecte un intervalo solo.
6. **Baja.** El normalizador oculta la precisión y el offset. Las filas iguales se cotejan en el texto crudo.
7. **Baja.** La rama «como hoy» para valores sin instante no se alcanza a la hora o más fino. Se reemplaza por el patrón del 029: instante, y si no se puede, como están escritos.

## Aprobación del usuario

Aprobado el 02-12-2026, sin una segunda ronda adversarial. Sonnet escribe los tests y lo implementa.

## Implementación (03-12-2026)

**Producción:** solo `funcs/interval_expand.go`. `compareStarts` compara dos límites truncados por el instante en que empiezan (`complete(…, LowBoundary)`, que conserva el offset escrito o el de la evaluación) cuando los dos son DateTime a la hora o más fino, y si no puede, como están escritos. Reemplaza a `compareVals` en los cinco sitios de `expandTemporal`: orden, unión (bajo y alto), primera partición y última partición.

**Tests nuevos** (`engine_expand_offset_test.go`; esperados de las referencias, de la regla del instante hecha a mano y del modelo, no del motor):
- `TestExpandOrdersAndCutsByInstant`: 34 filas de la sonda (Java y cql-execution coinciden en 16; Java solo en 18 con `ToDateTime`), a -03:00 y +05:30, con la precisión.
- `TestExpandHandCasesByInstant`: +05:45 contra +05:30, `per 2 hours` cruzando el año, cotas abiertas, -09:30, +14:00, minutos y dos intervalos separados, en los dos órdenes.
- `TestExpandASingleIntervalByInstant`: el intervalo solo (lista de uno y sobrecarga de intervalo) y `ToDateTime` a los dos offsets.
- `TestExpandMatchesAnInstantModel`: 800 listas por offset (1 a 4 intervalos, 186 y 188 de uno, offsets Z, +05:30, +05:45, -09:30, +14:00 y sin offset, horas, minutos y segundos, cotas abiertas), todas las permutaciones hasta tres y seis órdenes con cuatro; contención, maximalidad y orden contra un modelo en instantes.
- Con el código de main (acff106) fallan las 25 filas de la sonda que Java cambia, los casos a mano, el intervalo solo y el modelo (unas 625 de 2.700 expansiones por offset); con el cambio pasan todos.

**Área.** `expansions` pasa de 836 a 1.242 filas (D837-D1242, bloque nuevo) y el área nueva `expansionsoffset` (405 filas, evaluada a +05:30, `evaloffset`, `references.sh`) repite el bloque donde un `ToDateTime` está en otro instante. El oráculo (`scripts/expansions-area.py`, `oracle.tsv` y `oracle-offset.tsv`) calcula la regla por su cuenta, en instantes: último y primer instante de cada intervalo, corte a la unidad de `per` en el reloj del offset de cada cota, tramos que se solapan o se tocan, ancla en el primer corte más temprano; el motor coincide con él en las 811 filas nuevas y las 836 antiguas no cambian. Las referencias se regeneraron con `scripts/references.sh write` (dos corridas idénticas; cambian los cuatro archivos de las dos áreas).

**Divergencias del bloque.** `--verdicts` las clasifica leyendo el JSON crudo de las referencias (instante y precisión de cada límite). Defecto de la referencia, con evidencia de cada fila: depende del orden de la lista (la respuesta de la fila inversa difiere); cql-execution lee el `ToDateTime` de un String como UTC; redondea el bajo hacia arriba, cuenta desde el inicio de cada intervalo unido o une intervalos a menos de un `per` (lecturas de Java y de cql-execution del 026, probadas por instantes); una partición fuera de todo intervalo de la lista, una partición de su propia grilla dentro de un intervalo que omite, una lista vacía donde hay particiones, piezas en más de una grilla, o intervalos para la sobrecarga de intervalo. Deliberada: los mismos instantes escritos de otro modo (`+00:00` por `Z`, el offset de la evaluación por ninguno), y el orden por el inicio sin truncar (D2 del 026 ordena por el inicio truncado). Las filas deliberadas que cita este plan:
- `expansions`, Java (228): D837 D838 D839 D840 D841 D842 D845 D846 D847 D848 D849 D850 D851 D852 D855 D856 D865 D866 D867 D868 D869 D870 D871 D872 D873 D874 D875 D876 D877 D878 D879 D880 D881 D882 D883 D884 D885 D886 D888 D890 D891 D892 D893 D894 D895 D896 D897 D898 D899 D900 D901 D902 D905 D906 D907 D908 D909 D910 D915 D916 D919 D921 D922 D923 D924 D929 D930 D931 D933 D935 D936 D937 D938 D940 D941 D942 D943 D944 D945 D946 D947 D950 D951 D952 D953 D954 D955 D956 D957 D958 D959 D960 D961 D966 D967 D968 D969 D975 D976 D977 D978 D979 D980 D981 D982 D983 D984 D985 D986 D995 D1000 D1004 D1005 D1008 D1009 D1013 D1014 D1025 D1026 D1027 D1028 D1031 D1032 D1037 D1042 D1043 D1044 D1045 D1046 D1047 D1052 D1053 D1054 D1055 D1056 D1057 D1058 D1059 D1060 D1061 D1066 D1067 D1074 D1075 D1076 D1077 D1078 D1079 D1080 D1081 D1096 D1097 D1098 D1099 D1100 D1101 D1106 D1107 D1108 D1109 D1110 D1111 D1112 D1113 D1114 D1117 D1118 D1123 D1124 D1127 D1128 D1129 D1131 D1132 D1137 D1138 D1141 D1145 D1146 D1147 D1148 D1149 D1152 D1153 D1157 D1158 D1165 D1166 D1167 D1168 D1169 D1170 D1171 D1173 D1174 D1179 D1180 D1188 D1189 D1190 D1191 D1192 D1193 D1194 D1195 D1196 D1197 D1198 D1208 D1209 D1210 D1211 D1212 D1215 D1216 D1222 D1223 D1228 D1229 D1230 D1231 D1232 D1233 D1236 D1237 D1238 D1241 D1242.
- `expansions`, cql-execution (83): D845 D846 D855 D856 D865 D866 D875 D876 D885 D886 D887 D888 D889 D890 D891 D892 D895 D896 D905 D906 D919 D933 D940 D941 D942 D944 D946 D971 D972 D981 D982 D984 D985 D986 D996 D997 D1010 D1025 D1027 D1033 D1034 D1042 D1043 D1044 D1045 D1052 D1053 D1056 D1057 D1110 D1111 D1113 D1114 D1115 D1116 D1117 D1118 D1127 D1128 D1131 D1132 D1147 D1148 D1150 D1151 D1152 D1153 D1154 D1155 D1166 D1167 D1168 D1169 D1173 D1174 D1190 D1191 D1209 D1210 D1213 D1214 D1223 D1238.
- `expansionsoffset`, Java (196): D9 D10 D19 D20 D29 D30 D31 D32 D33 D34 D35 D36 D37 D38 D39 D40 D41 D42 D43 D44 D45 D46 D47 D48 D49 D50 D52 D54 D55 D56 D57 D58 D59 D60 D69 D70 D83 D85 D86 D87 D88 D93 D94 D95 D97 D104 D105 D106 D107 D108 D109 D110 D111 D114 D115 D116 D117 D118 D119 D120 D121 D122 D123 D124 D125 D130 D131 D132 D133 D139 D140 D141 D142 D143 D144 D145 D146 D147 D148 D149 D150 D159 D164 D168 D169 D172 D173 D177 D178 D189 D190 D191 D192 D195 D196 D201 D206 D207 D208 D209 D210 D211 D216 D217 D218 D219 D220 D221 D222 D223 D224 D225 D230 D231 D238 D239 D240 D241 D242 D243 D244 D245 D260 D261 D262 D263 D264 D265 D270 D271 D272 D273 D274 D275 D276 D277 D278 D281 D282 D287 D288 D291 D292 D293 D295 D296 D301 D302 D305 D309 D310 D311 D312 D313 D316 D317 D318 D319 D320 D321 D324 D325 D330 D331 D335 D336 D337 D338 D339 D340 D341 D342 D350 D351 D352 D353 D354 D355 D356 D357 D358 D359 D360 D370 D371 D372 D373 D374 D377 D378 D384 D387 D388 D395 D396 D397.
- `expansionsoffset`, cql-execution (68): D9 D10 D19 D20 D29 D30 D39 D40 D49 D50 D51 D52 D53 D54 D55 D56 D59 D60 D69 D70 D83 D97 D104 D105 D106 D108 D110 D135 D136 D145 D146 D148 D160 D161 D174 D189 D191 D197 D198 D206 D207 D208 D209 D216 D217 D220 D221 D274 D275 D277 D278 D279 D280 D281 D282 D291 D292 D295 D296 D311 D312 D314 D315 D371 D372 D375 D376 D397.

**Divergencias (conteos finales).** `expansions` D837-D1242: Java 228 deliberadas y el resto defectos de la referencia; cql-execution 83 deliberadas y el resto defectos. `expansionsoffset`: Java 196 deliberadas y 133 defectos; cql-execution 68 deliberadas y 220 defectos. Ninguna queda sin clasificar (`--verdicts`: 0 sin explicar en las dos áreas). Revisado a mano contra el JSON crudo (instante, precisión y offset de cada límite): D1000 y D1004 de `expansions`, D1040 de `expansions` y D1, D100 de `expansionsoffset`; coinciden con la evidencia (D1004: cql-execution escribe `10:00+00:00`, el reloj escrito leído como UTC). Fuera de lo que el motor modela, quedan como defectos de la referencia sin reproducir su algoritmo las filas que solo se explican por una de las evidencias generales (partición fuera de la lista, partición que omite, lista vacía, piezas en más de una grilla).

**Mutaciones.** `scripts/mutations/030-expand-instant.sh`: 19 de 19 atrapadas (orden, unión del bajo y del alto, primera partición, última partición por el intervalo solo, «compara como está escrito», hora sin instante, `ToDateTime` en UTC, cuatro del modelo, dos del oráculo, una del área). Las dos de unión exigieron dos casos nuevos («a partition across the join», «the later high by instant»): al principio sobrevivían. `026-expand-truncates.sh`: 24 de 24 atrapadas (dos anclas actualizadas a `compareStarts`).

**Validación (03-12-2026).** `go test -count=1 ./...`: 12 paquetes en verde (27 s); `golangci-lint` v2.15.0: 0 hallazgos; `gofmt -l`: limpio. Propiedad y casos a mano: 1,0 s y 48 MB de RSS (binario de test). Diferencial contra main (acff106): los demás `*.answers.tsv` y los demás corpus de referencia no cambian (`TestAnswersMatchTheSnapshots` en verde sin regenerarlos); las 836 filas antiguas de `expansions` son idénticas (406 inserciones y ninguna línea cambiada); volcado eCQM: idéntico a main, 3345 líneas. `make check` no corrido (lo corre el orquestador). `docs/plans/README.md` sin tocar, sin commit.

## Code review, ronda 1 (Opus independiente, 03-12-2026): convergió

Codex no tiene cuota hasta el 04-12, así que la ronda la hizo un Opus independiente. Evidencia en `/private/tmp/claude-501/r030-review1/probe`: `gen.py`, `model.py`, `cmp.py` y `chk.py`, más las salidas `out-main.tsv` y `out-repo.tsv`.

- **Correctitud.** 2.393 expresiones a -12:00, -03:00, +05:30 y +14:00, 9.572 evaluaciones en total.
  - Contra un modelo de instantes propio del revisor: 0 regresiones, 1.426 filas corregidas y 0 que siguen mal.
  - `per day`, Date, Time y los extremos de los años 0001 y 9999 dan lo mismo que main.
- **Transitividad.** Dentro de una llamada, todas las cotas truncadas tienen la precisión de `per`, y los Time van aparte. O todas tienen instante o ninguna, así que el respaldo nunca mezcla las dos clases. No se encontró ninguna dependencia del orden.
- **Tests y oráculo.** El modelo del test (`xModel`) es independiente de la implementación.
  - Las 571 filas «deliberate» del tipo «los mismos instantes» coinciden con el JSON crudo de las referencias.
  - Las 297 filas que se atribuyen a la lectura UTC de cql-execution contienen todas `ToDateTime`.
  - No se verificaron por separado las clases genéricas: «rounds low up», «partition in no interval» y «leaves out partition».
- **Mutaciones.** 19 de 19 atrapadas. El revisor no encontró ningún mutante sobreviviente.

Hallazgos bajos:
1. El test de propiedades descarta los rangos invertidos, en los que el bajo truncado queda después del alto en otro offset. Se agrega un caso a mano: `{ [@2020-01-01T05Z, @2020-01-01T07Z], [@2020-01-01T10+05:30, @2020-01-01T04:40Z] } per hour` da 04:30Z, 05:30Z y 06:30Z en los dos órdenes; main dependía del orden.
2. Si dos rangos empiezan en el mismo instante con distinto offset, el offset en que se escribe la respuesta depende del orden de la lista. Los instantes son iguales, y en main pasa lo mismo. Va al backlog como 1c58.

make check del 03-12 (`scratchpad/r030/check1.log`): falló en la mutación «references.sh does not tell the harness the offset» de `024-same-precision-offset.sh`, cuya ancla era la línea `offsets=` que el 030 extiende. Ancla corregida; la 024 vuelve a atrapar todo (`scratchpad/r030/mut024.log`). Agregado el caso a mano del rango invertido (hallazgo bajo 1). make check repetido (`check2.log`).

## Cierre (03-12-2026)

- `make check` en verde: rc=0, 4196 s, 790 mutaciones atrapadas, 0 sobrevivientes, 0 sin aplicar y ninguna línea base que falle (`scratchpad/r030/check2.log`). El check1, que tardó 14198 s, compitió con las corridas del revisor.
- El code review convergió en la ronda 1. El hallazgo bajo 1 se aplicó como caso a mano. El bajo 2 quedó como backlog 1c58, y main tiene el mismo comportamiento.
- Queda pendiente:
  - 1c57: `included in` con un bajo abierto grueso.
  - 1c58: el offset escrito en un empate.
  - Las clases genéricas de divergencia («rounds low up», «partition in no interval», «leaves out partition») no se verificaron por separado.
- No hay commit ni PR; esperan el pedido del usuario.

## Verificación de las clases genéricas de divergencia (04-12-2026)

Lo que el review no verificó por separado. Verificador independiente, que no importa `scripts/expansions-area.py`: `scratchpad/r030v/verify.py`. Lee la expresión CQL y la respuesta cruda (instantes) de cada referencia.

- **«rounds the low bound up» (Java, 217 filas).**
  - 214 filas no vacías: el modelo propio con la lectura que declara el veredicto (redondeo hacia arriba, más el anclaje o la unión que nombre) da exactamente los instantes de Java.
  - La misma lectura con truncamiento no los da, así que hay una partición que solo explica el redondeo hacia arriba. Por ejemplo, D134 de `expansionsoffset`: `13:15:52Z per 15 minutes` → Java `13:16`.
  - Las 3 filas en que Java responde una lista vacía (D1001 y D1224 de `expansions`, D165 de `expansionsoffset`) también las explica ordenar por el inicio sin truncar. En los dos casos es un defecto de la referencia, porque la regla da `13Z`; el redondeo hacia arriba queda como la lectura que las otras 214 filas ya demuestran.
  - 8 filas no coincidían en la primera pasada. El error era del verificador: no descartaba un intervalo que el redondeo deja con el bajo después del alto. Corregido eso, coinciden.
- **«partition in no interval» (cql-execution, 30 filas).** Las 30 se confirman. Cada una tiene una partición que no cabe en la unión de los intervalos ni siquiera en la lectura más ancha (truncados hacia abajo y extendidos una unidad hacia arriba), con el offset de la evaluación y también con UTC.
- **«leaves out partition» (20 filas).** Las 20 se confirman: hay una partición de la grilla de la propia respuesta, entera dentro de un intervalo tal como se escribe, que la respuesta no trae.
  - D299 y D300 de `expansionsoffset` (Java) estaban mal descritas. Las piezas de Java están en dos grillas (14:30Z… y 17Z…) y se solapan. Java no une esos dos intervalos solapados y cuenta cada uno desde su bajo redondeado hacia arriba; el modelo de intervalos separados lo reproduce exacto. Es la misma clase que D1175 y D1176 de `expansions`.
  - Corrección en `scripts/expansions-area.py`: la comprobación «more than one start» va antes que «in no interval» y «leaves out». Al regenerar los veredictos solo cambian D299 y D300; `--verdicts` da 0 sin explicar en las dos áreas.
  - Tests del área en verde, y mutaciones 030 19 de 19 atrapadas (`scratchpad/r030v/mut030.log`).
- **Causa en cql-execution** (`lib/elm/interval.js`, `Expand`):
  - `collapseIntervals(intervals, per)` une los intervalos que distan menos de un `per`.
  - Cada intervalo unido se cuenta desde su propio bajo.
  - El fin de cada pieza se compara con `sameOrBefore` contra el alto truncado en sus propios campos locales, con el offset que ese límite escribe.
  - El modelo del script cubre la unión solo a distancia de `per` menos una unidad, así que esas filas caen en las clases de hechos. Las dos clases son hechos verificados sobre los valores, no lecturas.

make check después de la verificación (04-12-2026): verde, rc=0, 5919 s, 790 mutaciones atrapadas, 0 sobrevivientes y 0 sin aplicar (`scratchpad/r030v/check3.log`).
