# Práctica 5 — Pasos

Punto de partida: `Practica5/raft` es una copia de `Practica4/raft` (Raft completo
con almacén clave/valor).

---

## Paso 1. Recuperación completa del estado de una réplica caída

Cuando una réplica vuelve, tiene que recuperar tanto el **log de Raft** como el
**mapa clave/valor**. Primero se prueba en local, sin Kubernetes.

### Cómo se recupera (ya lo hace el código de la P4)

La réplica vuelve vacía (todo el estado está en RAM). El líder le envía
`AppendEntries`, falla la regla 2 y el líder baja `NextIndex` hasta que coinciden;
entonces le manda las entradas que le faltan. El seguidor avanza `CommitIndex`,
`aplicarComprometidas` le pasa las entradas a la máquina de estados y esta
reconstruye el mapa.

### 1.1 Observar el mapa clave/valor — HECHO

En `cmd/srvraft/main.go`:

- Campo `ultimoAplicado` en `MaquinaEstados`, que se actualiza en `aplicar` con
  `ap.Indice`.
- RPC `MaquinaEstados.GetDatos(args raft.Vacio, reply *raft.RespuestaGetDatos)`:
  - coge el mutex de la máquina;
  - devuelve una **copia** del mapa (los mapas son referencias y gob serializa
    después del `return`, ya sin el mutex);
  - devuelve también `UltimoAplicado`.
- El tipo `RespuestaGetDatos` está en el paquete `raft`, porque el test no puede
  importar `main`.

Para recordar:
- Un método RPC tiene que tener la forma `func (t *T) Metodo(args A, reply *R) error`,
  ser exportado y recibir 2 parámetros. Si no la cumple, `rpc.Register` lo ignora
  sin avisar.
- Los campos de los structs que viajan por RPC deben empezar por **mayúscula**
  para que gob los serialice.

### 1.2 Observar el log de Raft — HECHO

En `internal/raft/raft.go`:

- Campo `Log []Entrada` en `EstadoRemoto`.
- `ObtenerEstadoNodo` devuelve una **copia** del log
  (`append([]Entrada{}, nr.Log...)`) con el mutex de Raft cogido.
- Inconveniente: el cliente (`cltraft.esperarCommit`) llama a
  `ObtenerEstadoNodo` cada 20 ms y ahora recibe el log entero en cada llamada.
  Funciona, pero con logs grandes desperdicia ancho de banda. La alternativa
  sería un RPC aparte solo para el log (justificarlo en la memoria).

### 1.3 Test de recuperación — EN CURSO

Hecho:
- **T8** (`AcuerdoApesarDeSeguidorRevisarLog`, en `TestAcuerdosConFallosYLogs`):
  es igual que el T5 (para un seguidor, compromete entradas, lo vuelve a arrancar
  vacío y compromete más), y al final llama a `comprobarEstadoIgual(ultimo)`.
- Funciones de apoyo nuevas:
  - `datosRemotos(i)`: llama a `MaquinaEstados.GetDatos`.
  - `esperarAplicado(indice)`: reintenta durante 3 s como máximo hasta que todos
    tengan `UltimoAplicado >= indice`.
  - `comprobarEstadoIgual(ultimo)`: compara el `Log[1..ultimo]` entre nodos y
    comprueba que el mapa es exactamente `clave-k = val-k` para k = 1..ultimo.
  - `comprobarMapa(i, datos, esperado)`.

Pendiente:
- Ejecutarlo en local: cambiar `MAQUINA1..3` a `127.0.0.1`, tener `sshd` en
  WSL con la clave en `authorized_keys`, y que `PATH` (`~/tmp/p5/raft`) apunte
  al código.
- Variante tumbando **el líder** (es lo que pide la validación del enunciado).

Escenario completo (el mismo que la prueba de validación del enunciado, pero en local):

1. Arrancar 3 réplicas en `127.0.0.1` y esperar a que haya líder.
2. Hacer 3 escrituras y comprobarlas con 3 lecturas.
3. Matar una réplica (primero el líder) y comprobar que se elige otro.
4. Hacer más escrituras con las 2 réplicas que quedan.
5. Volver a arrancar la réplica caída, que arranca vacía.
6. Esperar a que todas tengan `UltimoAplicado == CommitIndex` y comprobar que:
   - el `Log[0..CommitIndex]` es igual en las 3 réplicas (las entradas no
     comprometidas pueden diferir y eso es correcto);
   - el mapa de `GetDatos` es igual en las 3 y tiene las claves esperadas.

Por decidir: los tests de la P4 arrancan las réplicas por ssh en las IPs del
laboratorio. Para probar en local, usar ssh a `127.0.0.1` o lanzar los procesos
directamente desde el test (`os/exec`).

### 1.4 (Opcional) Retroceso rápido de NextIndex — PENDIENTE

Ahora el líder baja `NextIndex` de uno en uno por latido (50 ms). Una réplica
vacía con N entradas que recuperar tarda unos N × 50 ms. Mejora: que el
seguidor devuelva en `Results` desde qué índice le falta información y que el
líder salte directamente ahí.

---

## Paso 2. Despliegue en Kubernetes — HECHO

- [x] Docker en WSL: Docker Desktop → Settings → Resources → WSL Integration →
      activar la distro. Comprobar que `which docker` da `/usr/bin/docker`
      (no la ruta `/mnt/c/...` de Windows) y que funciona `docker run --rm hello-world`.
- [x] Instalar kind 0.17.0 y kubectl 1.25.3 (las versiones que pide el enunciado):
      ```bash
      curl -Lo ./kind https://kind.sigs.k8s.io/dl/v0.17.0/kind-linux-amd64
      sudo install -m 0755 ./kind /usr/local/bin/kind && rm ./kind
      curl -LO https://dl.k8s.io/release/v1.25.3/bin/linux/amd64/kubectl
      sudo install -m 0755 ./kubectl /usr/local/bin/kubectl && rm ./kubectl
      kind version             # kind v0.17.0
      kubectl version --client # v1.25.3
      ```
- [x] Arrancar el clúster (1 master + 4 workers + registro en `localhost:5001`):
      ```bash
      cd Practica5/MaterialDeAyudaParaAlumno/ejemplosKubernetes
      chmod +x kind-with-registry.sh && ./kind-with-registry.sh
      kubectl get nodes -o wide
      ```
      Para borrarlo: `kind delete cluster && docker stop kind-registry && docker rm kind-registry`.
- [x] Adaptar `main.go` del servidor: índice sacado del nombre del pod
      (`raft-0` → 0) y `Listen` en `:puerto`.
- [x] Imagen del servidor (`FROM scratch`, binario `CGO_ENABLED=0`) subida a
      `localhost:5001/srvraft:latest`.
- [x] Réplicas: StatefulSet `raft` + Service headless `raft-service`, con
      `podAntiAffinity` → 3 pods Running, cada uno en un worker distinto.
- [x] Programa cliente (`cmd/cltraft/main.go`) que usa `pkg/cltraft`, con dos
      modos: `prueba` (3 escrituras + 3 lecturas) y `estado` (líder, commit,
      log y mapa de cada réplica).
- [x] Imagen del cliente (`FROM alpine`) y Pod básico `cliente` (no necesita
      tolerancia a fallos ni descubrimiento). `kubectl exec cliente -- cltraft
      prueba ...` → PRUEBA SUPERADA dentro del clúster.

## Paso 3. Validación en Kubernetes — HECHO

- [x] 3 escrituras + 3 lecturas desde el pod cliente.
- [x] `kubectl delete pod <líder>` → el pod se regenera y recupera el estado.
      Hay unos segundos de liderazgo inestable y el cliente puede quedarse
      colgado (`rpc.Dial` en `CallTimeout` no tiene timeout y el DNS tarda en
      dar la IP nueva); después se estabiliza solo. **Decisión: no se modifica
      `rpctimeout.go`** (lo da el profesor y la parte obligatoria no lo pide);
      se explica en la memoria. Si se hace TLS sí habrá que tocarlo.
- [x] `docker stop <nodo del líder>` → igual, pero tumbando el nodo entero.
      Raft elige nuevo líder al momento y sigue funcionando con 2 de 3. El
      StatefulSet deja el pod en `Terminating` hasta confirmarlo a mano con
      `kubectl delete pod <pod> --force --grace-period=0` (una sola vez); se
      recrea en otro worker (`kind-worker2`) con estado completo (28 entradas).

- [x] Scripts de shell en `kubernetes/`: `construir.sh` (compilar + imágenes +
      push), `desplegar.sh` (StatefulSet + cliente; `borrar`), `cliente.sh`
      (`estado` / `prueba`) y `lider.sh` (pod y nodo del líder).

## Paso 4. (Opcional) TLS en las llamadas RPC — PENDIENTE

## Paso 5. Memoria y entrega — PENDIENTE
