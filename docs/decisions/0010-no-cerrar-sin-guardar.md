# ADR 0010 — Si no se puede guardar, no se cierra; y un arranque fallido se desmonta

- **Estado**: aceptada (en vigor)
- **Fecha**: 2026-11-26
- **Contexto**: Los datos de la sesión solo existen en RAM. Al cerrar, `up`
  hacía un snapshot final y después lo borraba todo. Si el snapshot fallaba
  (pCloud desmontado o sin sesión, bloqueo perdido, error de restic), imprimía
  un aviso y **borraba igualmente**: lo trabajado desde el último snapshot
  bueno se perdía sin remedio. Era el fallo más grave de la auditoría. En el
  otro extremo, un arranque que fallaba o se cancelaba dejaba contenedores y
  datos restaurados vivos en RAM.

## Decisión

1. **Un snapshot final fallido no destruye la sesión.** `up` sigue abierto,
   dice qué falló y hace cuánto fue el último snapshot bueno.
2. **Cerrar sin guardar es una decisión explícita**: repetir la orden de cierre
   dentro de 2 minutos (`closeGrace`). Pasado ese plazo, una nueva orden vuelve
   a intentar guardar.
3. `down` detecta el fallo mediante un marcador en la tmpfs y devuelve el mismo
   aviso en lugar de agotar su espera.
4. **Un arranque que falla tras tomar el bloqueo, o que se cancela con Ctrl+C,
   se desmonta entero** antes de salir.
5. **Todo desmontaje pasa por `teardown()`**, que tolera cualquier estado.
6. `down` sin sesión viva desmonta los restos de una sesión muerta y suelta su
   bloqueo.
7. Las señales se registran al entrar en `up` y `session.json` existe desde el
   principio con fase `arrancando`.

## Actualización 2026-11-29

- **SIGHUP es una orden de cierre.** Cerrar la ventana de la terminal o perder
  la conexión ssh mataba `up` con lo que hubiera sin guardar; ahora guarda y
  cierra, como Ctrl+C. SIGPIPE se ignora: con la salida en una tubería, que el
  otro extremo muera no interrumpe el cierre.
- **Insistir solo cuenta después del aviso.** Las órdenes de cierre que llegan
  mientras se intenta el snapshot final se descartan: un segundo Ctrl+C
  impaciente ya no cierra sin guardar. Un snapshot bueno posterior anula el
  plazo de `closeGrace`.
- Tras un snapshot final fallido, el inhibidor de apagado solo se suelta si el
  cierre venía de un apagado real del equipo; si no, la sesión sigue y un
  apagado posterior aún debe avisar.
- **Bloqueo desaparecido**: si el fichero de bloqueo ya no existe, se vuelve a
  tomar (`lock.Reclaim`) en vez de dejar de guardar. Si lo tiene otro equipo o
  no se puede leer, no se guarda.
- Los restos de una sesión muerta pierden lo que tengan en claro (frase,
  secretos, volcados) en cuanto empieza el siguiente `up` o `down`; el estado
  del motor se barre después de cargar las imágenes.

## Consecuencias

- Cerrar puede "no funcionar" a la primera. Es lo que se quiere: la alternativa
  es perder trabajo en silencio.
- Al **apagar el equipo** no hay segunda oportunidad: la RAM se pierde igual.
  Ahí cuenta el último snapshot automático (ver ADR 0003, actualización).
- Tras un arranque fallido no queda el log del motor en disco: el error incluye
  sus últimas líneas.

## Validación

CI real, ambos motores: almacén inaccesible al cerrar (`down` avisa, la sesión
sigue viva, al recuperarlo se guarda y cierra), `kill -9` + `down`, `kill -9` +
`up`; y cierre por SIGHUP (guarda el snapshot final y cierra). Cancelación con
Ctrl+C durante el arranque: solo con dobles. Las órdenes de cierre encoladas
durante el snapshot final y la recuperación del bloqueo en una sesión viva no
están en el CI real (`lock.Reclaim` tiene test unitario).

## Referencias

`internal/cli/up.go` (`teardown`, `closeGrace`), `internal/cli/down.go`,
`docs/manual/02-uso-diario.md`.
