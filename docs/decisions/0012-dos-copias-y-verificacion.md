# ADR 0012 — Segunda copia opcional y comprobación periódica del almacén

- **Estado**: aceptada (en vigor)
- **Fecha**: 2026-11-26
- **Contexto**: Todo dependía de una única carpeta en un único proveedor, y de
  que alguien se acordara de comprobarla. Un repositorio dañado no se
  descubría hasta el día de restaurar.

## Decisión

- **`mirror`**: segunda copia en otro repositorio restic, con la misma frase,
  mediante `restic copy` (creado con los mismos parámetros de troceado para
  que deduplique). Incremental. La ruta se recuerda en `mirror_path`.
- `up` actualiza la segunda copia al cerrar **si el destino es accesible**. Si
  no, o si falla, avisa y cierra igual: la segunda copia nunca bloquea un cierre.
- Se rechaza un destino dentro del almacén.
- **`up` ejecuta `restic check` cada `verify_every_days`** (7). Si falla, avisa
  en grande pero **arranca**: el usuario necesita sus datos, y negarse a abrir
  no los protege.
- `verify` hace esa comprobación a demanda y además restaura un snapshot a la
  tmpfs y contrasta sus sha256 con el manifest.
- `status` muestra cuándo fue la última comprobación y la última copia.

## Consecuencias

- La segunda copia es otro repositorio, con sus propias claves. `passwd` le
  cambia la frase también si está conectada; si no lo está, avisa y da el
  comando para hacerlo después (`restic -r <ruta> key passwd`). *(Hasta el
  2026-11-29 `passwd` no la tocaba.)*
- La comprobación periódica alarga un arranque de cada siete.
- `restic check` sin `--read-data` verifica la estructura, no cada byte. La
  lectura real la hace cada restauración.
- Para volver a la segunda copia basta `init --vault <ruta de la copia>`.

## Validación

CI real, ambos motores: creación de la segunda copia y una segunda ejecución
sobre la copia ya creada, que termina bien (el CI no comprueba que sea
incremental). La comprobación periódica al arrancar y la actualización al
cerrar, con dobles. El cambio de frase de la segunda copia con `passwd` no lo
cubre ninguna prueba automática.

## Actualización 2026-11-29

- Al cerrar, `up` **no crea** la segunda copia: si no ve
  `mirror_path/config` (disco sin montar) avisa con "segunda copia no
  actualizada" y cierra. Crear un repositorio en esa ruta lo dejaría en el
  disco local haciéndose pasar por la copia. Crearla solo lo hace el comando
  `mirror`.
- `passwd` cambia también la frase de la segunda copia (ver Consecuencias).
- `selftest` no hereda `mirror_path`: la prueba no toca la copia real.

## Referencias

`internal/cli/mirror.go`, `internal/cli/verify.go`, `internal/store/store.go`,
`docs/manual/03-copias-y-recuperacion.md`.
