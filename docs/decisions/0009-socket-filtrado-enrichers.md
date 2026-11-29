# ADR 0009 — Flowsint no recibe el socket real del motor: proxy filtrado

- **Estado**: aceptada (en vigor)
- **Fecha**: 2026-11-26
- **Contexto**: Seis enrichers de Flowsint (subfinder, httpx, naabu, dnsx,
  asnmap, mapcidr) lanzan contenedores con el SDK de Python de Docker contra
  `/var/run/docker.sock`. El compose montaba ahí el socket del motor de la
  sesión. Quien habla con ese socket puede pedir cualquier cosa: un RCE en la
  API, o un enricher manipulado, podía crear un contenedor con el home del
  usuario montado, o inspeccionar los contenedores de las bases de datos y leer
  sus contraseñas. `:ro` en un socket no limita nada. Era el hallazgo A2 (alto)
  de la auditoría del 20/11.

## Decisión

Lo que se monta en `api` y `celery` es un socket que atiende la propia CLI
(`internal/sockproxy`), delante del real.

- **Lista de endpoints permitidos**, sacada de leer
  `flowsint-enrichers/src/tools/dockertool.py`: ping, versión, pull e inspect
  de imágenes, y create / start / wait / logs / attach / stop / kill / delete
  de contenedores. Lo demás, 403.
- **`HostConfig` contra una lista de claves permitidas.** Cualquier otra clave
  debe venir vacía. Es deliberado que sea lista de lo permitido: una opción
  nueva del motor se deniega sin que nadie tenga que acordarse.
- Se rechaza: montajes, privilegios, capacidades, dispositivos, publicar
  puertos, compartir namespaces, políticas de reinicio, la red del stack, y
  rutas con `..` o barras codificadas.
- **Solo se opera sobre contenedores creados a través del proxy.**
- **Cada create se reescribe**: sin capacidades, `no-new-privileges` y, si el
  sistema delega los controladores de cgroup, tope de memoria y de procesos.
- Clave `docker_socket`: `filtrado` (por defecto), `directo`, `no`.

## Actualización 2026-11-29

La revisión previa al merge encontró que el filtro **se podía saltar**: la
validación y la reescritura del create leían el JSON de forma distinta. El
decodificador de Go casa los campos sin distinguir mayúsculas y, con claves
repetidas, se queda con la última; un cuerpo con `HostConfig` y además
`HOSTCONFIG` (o con la clave repetida) hacía que se validase una cosa y al
motor le llegase otra. Corregido, con tests de regresión
(`TestCreateRechazaClavesAmbiguas`, `TestHardenSoloReenviaLoPermitidoYTopaLimites`,
`TestOldAPI`). **No se ha reproducido el salto contra un motor real**, ni antes
ni después del arreglo.

Regla que queda: **el proxy valida exactamente los bytes que va a leer el
motor.**

- El cuerpo del create se rechaza si tiene, a cualquier nivel, claves
  repetidas o iguales salvo por mayúsculas, o si `HostConfig` /
  `NetworkingConfig` vienen escritas de otra forma.
- Al motor solo se le reenvían las claves de `HostConfig` de la lista
  permitida (más las que fuerza el proxy), y el cuerpo ya reescrito **se
  valida otra vez** antes de enviarlo.
- Los topes de memoria y de procesos son **máximos**: el contenedor puede pedir
  menos; cero, negativo o más se rebaja al tope. Antes solo se ponían si el
  create no traía ninguno.
- `LogConfig`: solo controladores a fichero (`json-file`, `k8s-file`, `none`).
  Ni el diario del sistema (disco, en claro) ni un servidor de fuera.
- `MaskedPaths` y `ReadonlyPaths` salen de la lista permitida.
- En cualquier petición que no sea el create **no se reenvía cuerpo**.
- Se rechazan las versiones de la API anteriores a la 1.24.
- Las rutas denegadas se registran entrecomilladas (no pueden colar secuencias
  de escape en la terminal de `up`).

Fuera del proxy, en la misma revisión: Podman se niega a actuar si no está
usando el almacén de la sesión (`podmanScoped`), para que un `rm -a` no pueda
caer sobre el Podman personal del usuario; y sus logs de contenedor quedan
limitados a 10 MB.

## Consecuencias

- Un fallo en Flowsint ya no equivale a "todo lo que el usuario puede leer".
- Si Flowsint cambia cómo lanza contenedores, puede hacer falta ampliar la
  lista. `up` imprime cada denegación; la respuesta correcta es añadir la
  opción con su test, no pasar a `directo`.
- El proxy vive en el proceso `up`: si `up` muere, los enrichers pierden el
  socket (y la sesión ya está muerta de todos modos).
- No limita la salida a internet de esos contenedores ni qué imagen descargan.
- Vale igual para Docker y para Podman, y resuelve de paso el problema de
  permisos del socket para el usuario sin privilegios del contenedor (el socket
  del proxy es accesible dentro; fuera lo protege un directorio `0700`).

## Alternativas descartadas

- **tecnativa/docker-socket-proxy**: filtra por endpoint, no por el contenido
  del create; no impide un montaje.
- **Quitar el socket**: deja sin funcionar seis enrichers. Es la opción `no`.
- **Parchear Flowsint**: contra la regla del proyecto.

## Validación

Tests contra un daemon simulado con HTTP real. En el CI, con ambos motores y
software real: subfinder lanza su contenedor, y montar `/etc`, publicar un
puerto y un contenedor privilegiado salen denegados por el proxy. La red del
stack, las rutas con trucos y las claves repetidas o con otras mayúsculas, solo
en test unitario.

## Referencias

`internal/sockproxy/`, `docs/manual/07-seguridad.md`,
`docs/security/2026-11-auditoria-seguridad.md` (A2).
