# Práctica 5 — Detalle de modificaciones y comandos

Registro de **todo lo que se cambia y se ejecuta** en cada tarea. El resumen de qué
falta y qué está hecho está en [pasos.md](pasos.md).

Rutas relativas a `~/SIS_DIS/Practica5` salvo que se indique otra cosa.

---

## Tarea 0. Preparación del entorno

### 0.1 VS Code no abría WSL

- **Problema**: VS Code intentaba conectarse a la distro `docker-desktop` (la
  distro interna de Docker Desktop, una Alpine mínima). El log mostraba
  `authorityHierarchy: wsl+docker-desktop` y daba `WSL Daemon exited with code 0`.
- **Solución**: conectarse a la distro real (Ubuntu).
  ```bash
  wsl -l -v                  # (PowerShell) ver distros
  wsl --set-default Ubuntu   # (PowerShell) distro por defecto
  cd ~/SIS_DIS && code .     # (WSL) abrir la carpeta desde la distro buena
  ```
  En VS Code: `Ctrl+Shift+P` → *WSL: Connect to WSL using Distro...* → Ubuntu.

### 0.2 Copia del código de la P4

```bash
cp -r Practica4/raft Practica5/raft
```
`Practica5/raft` es el módulo Go (`module raft`) sobre el que se trabaja.

---

## Tarea 1. Recuperación completa del estado de una réplica

### 1.1 RPC para observar el mapa clave/valor

**Fichero `raft/internal/raft/raft.go`**: tipo de respuesta nuevo. Va en el paquete
`raft` (y no en `main`) porque el test no puede importar `main`.
```go
type RespuestaGetDatos struct {
	Datos          map[string]string // Almacen de maquina de estados
	UltimoAplicado int               // Ultimo indice aplicado
}
```

**Fichero `raft/cmd/srvraft/main.go`**:
- Campo nuevo en `MaquinaEstados`:
  ```go
  ultimoAplicado int // ultimo indice aplicado
  ```
- En `aplicar`, al final (ya dentro del lock):
  ```go
  maq.ultimoAplicado = ap.Indice
  ```
- RPC nuevo:
  ```go
  func (maq *MaquinaEstados) GetDatos(args raft.Vacio, reply *raft.RespuestaGetDatos) error {
  	maq.mux.Lock()
  	defer maq.mux.Unlock()
  	reply.Datos = make(map[string]string, len(maq.datos))
  	for k, v := range maq.datos {
  		reply.Datos[k] = v
  	}
  	reply.UltimoAplicado = maq.ultimoAplicado
  	return nil
  }
  ```

Errores que salieron por el camino y lo que se aprendió de cada uno:

| Error | Causa | Solución |
|---|---|---|
| `getDatos` no se podía llamar por RPC | minúscula y sin la firma RPC | `GetDatos(args raft.Vacio, reply *R) error` |
| `reply.datos undefined (cannot refer to unexported field datos)` | campo en minúscula en otro paquete; además gob no lo serializa | `Datos` en mayúscula |
| Solo tenía el parámetro `reply` | `net/rpc` exige 2 parámetros y si no, ignora el método sin avisar | añadir `args raft.Vacio` |
| `reply.Datos = maq.datos` | copia la referencia; gob serializa después del `return`, sin el mutex → carrera | copiar el mapa con un `for range` |

`MaquinaEstados` ya estaba registrada con `rpc.Register(maq)`, así que cualquier
método con la firma correcta queda disponible como `"MaquinaEstados.<Metodo>"`
en el mismo `host:puerto` que `NodoRaft`.

### 1.2 Devolver el log de Raft en `ObtenerEstadoNodo`

**Fichero `raft/internal/raft/raft.go`**:
```go
type EstadoRemoto struct {
	IdNodo      int
	CommitIndex int
	Log         []Entrada // registro completo de la réplica (Log[0] ficticia)
	EstadoParcial
}

func (nr *NodoRaft) ObtenerEstadoNodo(args Vacio, reply *EstadoRemoto) error {
	reply.IdNodo, reply.Mandato, reply.EsLider, reply.IdLider = nr.ObtenerEstado()
	nr.Mux.Lock()
	defer nr.Mux.Unlock()
	reply.CommitIndex = nr.CommitIndex
	// copia del slice: gob serializa la respuesta después del return,
	// ya sin el mutex, y el log puede cambiar mientras tanto
	reply.Log = append([]Entrada{}, nr.Log...)
	return nil
}
```
Decisión (para la memoria): se ha ampliado `ObtenerEstadoNodo`, como sugiere el
enunciado. Inconveniente: `cltraft.esperarCommit` llama a este RPC cada 20 ms y
ahora recibe el log entero cada vez. La alternativa era un RPC aparte solo para el log.

Comprobación:
```bash
cd raft
gofmt -w cmd internal pkg
go build ./... && go vet ./...
```

### 1.3 Test T8: recuperación de un seguidor comprobando log y mapa

**Fichero `raft/internal/testintegracionraft1/testintegracionraft1_test.go`**:
- Test nuevo `TestAcuerdosConFallosYLogs`, que lanza el subtest
  `T8:AcuerdoAPesarDeDesconexionesDeSeguidorYRevisarLog`.
- `AcuerdoApesarDeSeguidorRevisarLog` es igual que el T5: para un seguidor,
  compromete entradas con 2 nodos, vuelve a arrancar el seguidor (vacío, porque
  `ParaNodo` hace `os.Exit`) y compromete más. Al final:
  ```go
  cfg.comprobarEstadoIgual(ultimo)
  ```
- Funciones de apoyo nuevas (sección FUNCIONES DE APOYO):
  - `datosRemotos(i)` → llama a `"MaquinaEstados.GetDatos"`.
  - `esperarAplicado(indice)` → reintenta cada 50 ms (máximo 3 s) hasta que todos
    los nodos conectados tengan `UltimoAplicado >= indice`.
  - `comprobarEstadoIgual(ultimo)` → compara `Log[1..ultimo]` entre nodos
    (`Entrada` se compara con `==`) y comprueba que el mapa es exactamente
    `clave-k = val-k` para k = 1..ultimo.
  - `comprobarMapa(i, datos, esperado)` → compara dos mapas, que no admiten `==`.
- Reorganización: `someterOperacionRemota`, `estadoRemoto` y `comprobarCommit` se
  movieron a la sección FUNCIONES DE APOYO, y se añadieron comentarios `// Test N`.

Limitación: la comprobación de claves solo vale para tests que escriben
únicamente con `someterEntradas` empezando desde 0.

### 1.4 Ejecutar los tests en local

Cambios en el test:
```go
MAQUINA1 = "127.0.0.1"
MAQUINA2 = "127.0.0.1"
MAQUINA3 = "127.0.0.1"
```

Primer intento:
```
In: Error en llamada RPC ObtenerEstadoRemoto, Fatal error: dial tcp 127.0.0.1:29070: connect: connection refused
```
Causa: el test lanza por ssh `cd ~/tmp/p5/raft; go run cmd/srvraft/main.go ...`
y ese directorio no existía. sshd, la clave y `go` estaban bien.

Comprobaciones hechas:
```bash
pgrep -a sshd                                     # sshd corriendo
ls -la ~/.ssh                                     # id_ed25519 + authorized_keys
ssh -o BatchMode=yes 127.0.0.1 'which go'         # ssh sin contraseña y go en el PATH
```

Solución (enlace simbólico a la ruta que espera el test):
```bash
mkdir -p ~/tmp/p5 && ln -s ~/SIS_DIS/Practica5/raft ~/tmp/p5/raft
```

Ejecución:
```bash
cd raft
go test ./internal/testintegracionraft1/ -run TestAcuerdosConFallosYLogs -v
```
Resultado: `--- PASS: TestAcuerdosConFallosYLogs (6.61s)`.

---

## Tarea 2. Despliegue en Kubernetes

### 2.1 Docker funcionando en WSL

- **Problema**: `which docker` daba `/mnt/c/Program Files/Docker/...` (el binario
  de Windows) y `failed to connect to the docker API at npipe:...dockerDesktopLinuxEngine`.
- **Solución**: arrancar Docker Desktop → Settings → Resources → WSL Integration →
  activar la distro → Apply & restart. Reabrir la terminal.
  ```bash
  which docker               # /usr/bin/docker
  docker run --rm hello-world
  docker info --format 'CPUs={{.NCPU}} RAM={{.MemTotal}}'   # 12 CPUs, ~8 GB
  ```

### 2.2 Instalar kind 0.17.0 y kubectl 1.25.3

```bash
curl -Lo ./kind https://kind.sigs.k8s.io/dl/v0.17.0/kind-linux-amd64
sudo install -m 0755 ./kind /usr/local/bin/kind && rm ./kind
curl -LO https://dl.k8s.io/release/v1.25.3/bin/linux/amd64/kubectl
sudo install -m 0755 ./kubectl /usr/local/bin/kubectl && rm ./kubectl
kind version               # kind v0.17.0 go1.19.2 linux/amd64
kubectl version --client   # v1.25.3 (el WARNING de "deprecated" es normal)
```

### 2.3 Arrancar el clúster

```bash
cd MaterialDeAyudaParaAlumno/ejemplosKubernetes
chmod +x kind-with-registry.sh && ./kind-with-registry.sh
kubectl get nodes -o wide          # 5 nodos Ready: control-plane + worker..worker4
docker ps                          # 5 contenedores kind-* + kind-registry
curl http://localhost:5001/v2/_catalog   # {"repositories":[]}
```
Para borrarlo todo:
```bash
kind delete cluster && docker stop kind-registry && docker rm kind-registry
```

### 2.4 Ejemplo `conversa` del profesor (para practicar el ciclo)

```bash
cd MaterialDeAyudaParaAlumno/ejemplosKubernetes/conversa
CGO_ENABLED=0 go build -o . ./...
cp servidor ../Dockerfiles/servidor/ && cd ../Dockerfiles/servidor
docker build . -t localhost:5001/servidor:latest && docker push localhost:5001/servidor:latest
cd ../.. && kubectl create -f statefulset_go.yaml
```
Error:
```
error validating "statefulset_go.yaml": error validating data: apiVersion not set
```
Causa: en el YAML del profesor, `apiVersion: v1` está pegado al final de una
línea de comentario (`...servidor:latest)apiVersion: v1`), así que forma parte
del comentario. Solución: ponerlo en su propia línea. Al final no se llegó a
desplegar nada (`kubectl get all` solo mostraba el Service `kubernetes`).

### 2.5 Adaptar `main.go` al StatefulSet

**Fichero `raft/cmd/srvraft/main.go`**:
- Imports: añadido `"strings"` (`strconv` se sigue usando).
- Función nueva: saca el índice del nombre del pod (`raft-2` → 2) y sigue
  aceptando un número a secas (`2` → 2) para los tests locales.
  ```go
  func indiceDeNombre(nombre string) (int, error) {
  	pos := strings.LastIndex(nombre, "-")
  	numero := nombre[pos+1:]
  	return strconv.Atoi(numero)
  }
  ```
  | `nombre` | `LastIndex` | `nombre[pos+1:]` | `Atoi` |
  |---|---|---|---|
  | `"raft-2"` | 4 | `"2"` | 2 |
  | `"1"` | -1 | `"1"` | 1 |
  | `"raft-x"` | 4 | `"x"` | error |
- Comentario de uso encima de `main` (local y Kubernetes).
- En `main`:
  ```go
  me, err := indiceDeNombre(os.Args[1])        // antes: strconv.Atoi(os.Args[1])
  check.CheckError(err, "Main, nombre de pod o índice incorrecto:")
  ...
  fmt.Println("Replica", os.Args[1], "(índice", me, ") de", os.Args[2:])
  l, err := net.Listen("tcp", ":"+nodos[me].Port())   // antes: os.Args[2:][me]
  ```
  Se escucha en `:puerto` (todas las interfaces) en lugar de en el nombre DNS
  propio, porque al nacer un pod su registro DNS puede no existir todavía y
  `Listen` fallaría (CrashLoopBackOff).
- Comprobación de rango del índice:
  ```go
  if me < 0 || me >= len(nodos) {
  	check.CheckError(fmt.Errorf("índice %d fuera de rango (hay %d nodos)", me, len(nodos)), "Main:")
  }
  ```
  **Fallo (ya corregido)**: al principio estaba colocada **antes** del `for` que
  rellena `nodos`, así que `len(nodos)` valía 0 y el servidor nunca arrancaba:
  ```
  $ ./srvraft 0 127.0.0.1:6100 127.0.0.1:6101 127.0.0.1:6102
  In: Main:, Fatal error: índice 0 fuera de rango (hay 0 nodos)
  ```
  Se movió **después** del `for`.

Errores de compilación que salieron al cambiar `me` a string (y su causa):
```
cannot use me (variable of type string) as int value in argument to raft.NuevoNodo
invalid argument: index me (variable of type string) must be integer
undefined: err            # se quitó el `me, err := strconv.Atoi(...)` que lo declaraba
"strconv" imported and not used
```

### 2.6 Imagen Docker del servidor

Estructura nueva:
```
Practica5/kubernetes/servidor/
├── Dockerfile
└── srvraft      ← binario generado
```
Se separa de `raft/` porque `docker build .` envía todo el directorio a Docker
(el *contexto*).

**Fichero `kubernetes/servidor/Dockerfile`**:
```dockerfile
FROM scratch
COPY srvraft /srvraft
EXPOSE 6000
```
- `scratch`: imagen vacía (sin SO ni shell) → hace falta compilar en estático y no
  se puede hacer `kubectl exec ... sh` en los servidores.
- `EXPOSE` solo documenta; el puerto real sale de los argumentos.
- Sin `ENTRYPOINT`: el comando se pone en el manifiesto.

Comandos:
```bash
cd raft
CGO_ENABLED=0 go build -o ../kubernetes/servidor/srvraft ./cmd/srvraft
cd ../kubernetes/servidor
docker build . -t localhost:5001/srvraft:latest
docker push localhost:5001/srvraft:latest
curl http://localhost:5001/v2/_catalog   # {"repositories":["servidor","srvraft"]}
```
Error del primer intento: `failed to read dockerfile: open Dockerfile: no such file
or directory` → faltaba crear el `Dockerfile` en esa carpeta.

La primera imagen subida llevaba el fallo de 2.5. Tras corregir `main.go` se
recompiló y se volvió a subir (es el ciclo a repetir **cada vez que cambie el código**):
```bash
cd ~/SIS_DIS/Practica5/raft
CGO_ENABLED=0 go build -o ../kubernetes/servidor/srvraft ./cmd/srvraft
cd ../kubernetes/servidor
docker build . -t localhost:5001/srvraft:latest && docker push localhost:5001/srvraft:latest
# prueba rápida sin Kubernetes (debe quedarse esperando; Ctrl+C para salir):
docker run --rm localhost:5001/srvraft:latest /srvraft 0 127.0.0.1:6000 127.0.0.1:6001 127.0.0.1:6002
```
Resultado: `Replica 0 (índice 0 ) de [127.0.0.1:6000 127.0.0.1:6001 127.0.0.1:6002]`
y se queda esperando. Imagen correcta.

### 2.7 Manifiesto del StatefulSet — HECHO

**Fichero nuevo `kubernetes/raft_statefulset.yml`** (creado a mano). Contiene dos
objetos separados por `---`: un Service headless `raft-service` y un StatefulSet
`raft` con 3 réplicas. Parte del ejemplo del profesor
(`MaterialDeAyudaParaAlumno/ejemplosKubernetes/statefulset_go.yaml`) con estos cambios:

| En el ejemplo del profesor | En el tuyo | Por qué |
|---|---|---|
| `ss-service` / `ss` | `raft-service` / `raft` | nombres propios; de ahí salen los DNS `raft-0.raft-service...` |
| `app: rep` | `app: raft` | etiqueta que une el Service con los pods |
| `localhost:5001/servidor:latest` | `localhost:5001/srvraft:latest` | tu imagen |
| `command: /servidor $(MINOMBREPOD).$(MISUBDOMINIODNS):6000` | `/srvraft $(MINOMBREPOD)` + las 3 direcciones | tu `main` necesita su nombre **y** la lista de todos los nodos |
| — | `affinity.podAntiAffinity` | **añadido**: una réplica por worker (lo exige el enunciado) |
| — | `tolerations` | **añadido**: reaccionar rápido al `docker stop` |
| — | `imagePullPolicy: Always` | **añadido**: usar siempre la última `:latest` |
| — | `publishNotReadyAddresses: true` | **añadido**: DNS disponible desde el arranque |

Comandos:
```bash
cd ~/SIS_DIS/Practica5/kubernetes
kubectl apply -f raft_statefulset.yml --dry-run=server   # validar sin crear nada
kubectl apply -f raft_statefulset.yml
kubectl get pods -o wide -w        # 3 pods Running, cada uno en un NODE distinto
kubectl logs raft-0                # Replica raft-0 (índice 0 ) de [...]
```

Incidencias:
- `The connection to the server 127.0.0.1:43903 was refused` → Docker Desktop
  estaba parado y con él el clúster (los nodos de kind son contenedores Docker).
  Solución: arrancar Docker Desktop y comprobar `docker ps` y `kubectl get nodes`.
  Si el clúster no vuelve: `kind delete cluster` y relanzar `kind-with-registry.sh`
  (la imagen se conserva en `kind-registry`).
- El fichero se llama `.yml` y no `.yaml`: el nombre en `kubectl apply -f` tiene
  que coincidir.

Resultado del despliegue (cada réplica en un worker distinto; `kind-worker2`
queda libre para recibir la réplica cuando se tumbe un nodo):
```
NAME     READY   STATUS    RESTARTS   AGE   IP           NODE
raft-0   1/1     Running   0          15s   10.244.3.2   kind-worker
raft-1   1/1     Running   0          15s   10.244.4.2   kind-worker4
raft-2   1/1     Running   0          15s   10.244.2.2   kind-worker3
```

Comprobaciones opcionales:
```bash
kubectl logs raft-0     # Replica raft-0 (índice 0 ) de [...]
kubectl run dnstest --rm -ti --image=busybox:1.36 --restart=Never -- \
    nslookup raft-1.raft-service.default.svc.cluster.local   # IP de raft-1
```

### 2.8 Programa cliente — HECHO

Lo pide el enunciado: sección 2 ("se compilarán [...] el de clientes y pruebas en
varios ejecutables [...] un contenedor Docker para cada uno"), sección 3
("incluidos clientes de almacenamiento y pruebas [...] se ejecutarán en Pods") y
sección 3.1 ("3 operaciones de escritura [...] desde un cliente remoto [...] El
cliente [...] se debería ejecutar desde otro Pod").

**Fichero nuevo `raft/cmd/cltraft/main.go`**. Uso:
```
cltraft prueba <nodo0> <nodo1> <nodo2>   # 3 escrituras + 3 lecturas comprobadas
cltraft estado <nodo0> <nodo1> <nodo2>   # líder, mandato, commit, log y mapa de cada réplica
```
- `prueba`: usa `cltraft.NuevoCliente(nodos)` y `cliente.SometerOperacion(op)`
  (busca al líder y espera commit + aplicación). Escribe `clave-1..3 = val-1..3`,
  las lee y comprueba los valores. Si algo falla imprime `FALLO: ...` y sale con
  código 1; si no, `PRUEBA SUPERADA`.
- `estado`: para cada nodo llama a `NodoRaft.ObtenerEstadoNodo` y a
  `MaquinaEstados.GetDatos` (timeout 500 ms). Si no responde, lo marca como
  `CAÍDO` y sigue con el siguiente.

Fallos de la primera versión (y por qué):

| Dónde | Problema |
|---|---|
| imports | faltaban `fmt`, `time`, `raft/internal/raft`, `raft/pkg/cltraft` (y Go no compila con imports sin usar) |
| `prueba` | `SometerOperacion(op)` llamada antes de crear `op`; código copiado del test (`cfg`, `t`, `lider` no existen aquí) |
| `prueba` | no se comprobaba que lo leído fuera lo escrito; en `leer` el `Valor` va vacío |
| `estado` | `for nodo, i := range` al revés (`range` da primero el índice); `e`, `d`, `timeout` sin declarar; errores ignorados |
| `main` | `"esado"` → `"estado"`; `case default:` no existe en Go (es `default:`); sin mensaje de uso |

Prueba en local:
```bash
cd ~/SIS_DIS/Practica5/raft
go run ./cmd/srvraft 0 127.0.0.1:29070 127.0.0.1:29071 127.0.0.1:29072   # una terminal por réplica (0, 1, 2)
go run ./cmd/cltraft prueba 127.0.0.1:29070 127.0.0.1:29071 127.0.0.1:29072
go run ./cmd/cltraft estado 127.0.0.1:29070 127.0.0.1:29071 127.0.0.1:29072
```
Resultado: `PRUEBA SUPERADA`; `estado` muestra 1 LÍDER y 2 seguidores con el
mismo log y el mismo mapa. Los seguidores pueden ir un commit por detrás del
líder: se enteran del nuevo `CommitIndex` en el siguiente latido (`LeaderCommit`).

### 2.9 Imagen y Pod del cliente — HECHO

**Fichero nuevo `kubernetes/cliente/Dockerfile`**:
```dockerfile
FROM alpine
COPY cltraft /usr/local/bin/cltraft
EXPOSE 6000
```
- `alpine` (y no `scratch`): el Pod necesita un shell y `sleep` para quedarse
  vivo, y poder entrar con `kubectl exec`.
- En `/usr/local/bin` → se invoca como `cltraft`, sin ruta.
- `EXPOSE 6000` sobra (el cliente no escucha en ningún puerto); es inofensivo.

**Fichero nuevo `kubernetes/cliente_pod.yml`**: Pod básico, sin controlador.
El cliente no necesita tolerancia a fallos ni ser descubierto (es él quien
contacta con las réplicas), así que no hace falta Deployment ni StatefulSet.
```yaml
apiVersion: v1
kind: Pod
metadata:
  name: cliente
spec:
  restartPolicy: Never
  containers:
  - name: cltraft
    image: localhost:5001/cltraft:latest
    imagePullPolicy: Always
    command: ["sleep", "infinity"]
```

Comandos:
```bash
cd ~/SIS_DIS/Practica5/raft
CGO_ENABLED=0 go build -o ../kubernetes/cliente/cltraft ./cmd/cltraft
cd ../kubernetes/cliente
docker build . -t localhost:5001/cltraft:latest && docker push localhost:5001/cltraft:latest
cd .. && kubectl apply -f cliente_pod.yml
kubectl get pods -o wide        # cliente Running (en kind-worker2)

N="raft-0.raft-service.default.svc.cluster.local:6000 raft-1.raft-service.default.svc.cluster.local:6000 raft-2.raft-service.default.svc.cluster.local:6000"
kubectl exec cliente -- cltraft prueba $N    # PRUEBA SUPERADA
kubectl exec cliente -- cltraft estado $N
```

Resultado de `estado`:
```
nodo 0 (raft-0...): seguidor, mandato 181, commit 6, entradas log 6, aplicado 6
nodo 1 (raft-1...): seguidor, mandato 181, commit 6, entradas log 6, aplicado 6
nodo 2 (raft-2...): LÍDER,    mandato 181, commit 6, entradas log 6, aplicado 6
    datos: map[clave-1:val-1 clave-2:val-2 clave-3:val-3]   (igual en los 3)
```

Observaciones (para la memoria / defensa):
- **Mandato 181**: los 3 pods de Raft se reiniciaron a la vez (`RESTARTS 1`, al
  rearrancar Docker Desktop). Mientras la red/DNS del clúster no está lista las
  RPC fallan; cada réplica agota su timeout de elección (150-300 ms), sube el
  mandato y vuelve a intentarlo → ~180 elecciones ≈ 40 s. Es el comportamiento
  normal de Raft básico cuando los nodos no se ven (la extensión *Pre-Vote*
  evita esta subida de mandatos). Al reiniciarse los 3, el estado anterior se
  pierde (está en RAM); el log mostrado es el de la `prueba` posterior.
- El Pod `cliente` cayó en `kind-worker2`, el worker libre. No impide nada: el
  `podAntiAffinity` solo separa pods `app=raft` entre sí.

---

## Tarea 3. Validación en Kubernetes — HECHO

### 3.1 `kubectl delete pod <líder>` (primer intento)

```bash
N="raft-0.raft-service.default.svc.cluster.local:6000 raft-1.raft-service.default.svc.cluster.local:6000 raft-2.raft-service.default.svc.cluster.local:6000"
kubectl get pods -o wide -w                  # en otra terminal
kubectl exec cliente -- cltraft estado $N    # líder: raft-2
kubectl delete pod raft-2
kubectl exec cliente -- cltraft prueba $N
kubectl exec cliente -- cltraft estado $N
```

Lo que pasó:
- Kubernetes recreó `raft-2` con el mismo nombre, en `kind-worker3`, con **IP
  nueva** (`10.244.2.2` → `10.244.2.5`); el Service headless se actualizó.
- `estado` se **quedó colgado** al consultar el nodo 2.
- El mandato saltó de ~297 a 381 y luego a 402. La `prueba` solo llegó a
  comprometer `{297 escribir clave-1}`.
- Pasados unos segundos todo se estabilizó y **`raft-2` quedó recuperada**:
  ```
  nodo 0: seguidor, mandato 402, commit 16, entradas log 16, aplicado 16
  nodo 1: LÍDER,    mandato 402, commit 16, entradas log 16, aplicado 16
  nodo 2: seguidor, mandato 402, commit 16, entradas log 16, aplicado 16
      datos: map[clave-1:val-1 clave-2:val-2 clave-3:val-3]   (igual en los 3)
  ```
  y estable (mismo mandato y líder durante 30 s).

**Causa**: `CallTimeout` (`internal/comun/rpctimeout/rpctimeout.go`) usa
`rpc.Dial`, que **no tiene timeout**; el `timeout` solo se aplica a la llamada,
una vez conectado. Durante unos segundos el DNS de `raft-2` siguió dando la IP
vieja (caché de CoreDNS), y un `connect` a una IP que no existe no recibe
respuesta: Linux reintenta durante hasta ~2 minutos. Consecuencias:
1. El cliente se bloqueó en `Dial` → `estado` colgado.
2. Los latidos del líder a `raft-2` también se bloqueaban en `Dial` → `raft-2`
   (nueva y vacía) no recibía latidos, agotaba su timeout, subía el mandato y
   pedía votos → el líder veía un mandato mayor y dejaba de serlo. Como `raft-2`
   no podía ganar (log vacío), se repetía → subida de mandatos y liderazgo
   inestable hasta que el DNS se actualizó.

**Posible solución** (conectar con timeout):
```go
conn, err := net.DialTimeout("tcp", string(hp), timeout)
if err != nil {
	return err
}
client := rpc.NewClient(conn)
defer client.Close()
```
Se probó (pasaban T1–T8 en local) pero **se descartó**: `rpctimeout.go` lo
proporciona el profesor y la parte obligatoria no pide modificarlo. Se deja
el comportamiento y se explica en la memoria: la recuperación es correcta y
el sistema se estabiliza solo en unos segundos.

En la validación: si `estado`/`prueba` se cuelgan, Ctrl+C y repetir; esperar
~30 s tras tumbar el pod/nodo antes de lanzar `prueba`.

### 3.2 `docker stop <nodo del líder>` — HECHO

Estado inicial: líder `raft-1` en `kind-worker4`; las 3 réplicas con 16
entradas; `kind-worker2` sin réplica Raft (solo el Pod `cliente`).

```bash
kubectl get pods -o wide -w                     # terminal aparte
docker stop kind-worker4                        # tumbar el nodo del líder
kubectl exec cliente -- cltraft estado $N       # nuevo líder raft-2; raft-1 CAÍDO
kubectl exec cliente -- cltraft prueba $N       # PRUEBA SUPERADA con 2 de 3 (índices 17-22, mandato 452)
kubectl get nodes                               # kind-worker4 NotReady (~40 s)
kubectl delete pod raft-1 --force --grace-period=0   # UNA sola vez (ver abajo)
kubectl exec cliente -- cltraft estado $N       # esperar ~30 s (DNS)
docker start kind-worker4                       # dejar el clúster como estaba
kubectl exec cliente -- cltraft prueba $N       # PRUEBA SUPERADA (índices 23-28, mandato 564)
kubectl exec cliente -- cltraft estado $N
```

Secuencia observada (`kubectl get events`):
1. `docker stop` → Raft reacciona al momento: `raft-2` pasa a líder (mandato
   452) y el sistema sigue funcionando con 2 de 3 (hay mayoría).
2. `NodeNotReady` en `kind-worker4` → 15 s después `TaintManagerEviction:
   Marking for deletion Pod default/raft-1` (gracias a las `tolerations` de 10 s).
3. `raft-1` se queda en `Terminating`: el StatefulSet garantiza como mucho un
   pod por nombre y no puede confirmar con el nodo caído que el pod ha muerto,
   así que **no lo recrea solo**. Hay que confirmarlo a mano con
   `kubectl delete pod raft-1 --force --grace-period=0` (alternativa:
   `kubectl delete node kind-worker4`).
4. El StatefulSet recrea `raft-1` en **`kind-worker2`** (otro nodo), IP nueva
   `10.244.1.4` (antes `10.244.4.2`).

Resultado final (recuperación completa, incluidas las 6 entradas del mandato
452 escritas mientras `raft-1` estaba caída):
```
NAME      READY   STATUS    IP           NODE
raft-0    1/1     Running   10.244.3.2   kind-worker
raft-1    1/1     Running   10.244.1.4   kind-worker2     ← recreado en otro nodo
raft-2    1/1     Running   10.244.2.5   kind-worker3

nodo 0: LÍDER,    mandato 564, commit 28, entradas log 28, aplicado 28
nodo 1: seguidor, mandato 564, commit 28, entradas log 28, aplicado 28
nodo 2: seguidor, mandato 564, commit 28, entradas log 28, aplicado 28
    datos: map[clave-1:val-1 clave-2:val-2 clave-3:val-3]   (mismo log y mapa en los 3)
```

Observaciones (para la memoria / defensa):
- **El `--force` se lanzó dos veces**: el primero borró el pod atascado y el
  StatefulSet creó uno nuevo; el segundo borró **ese pod nuevo** (evento
  `Killing`) y se creó otra vez. Sin consecuencias, pero hay que lanzarlo una vez.
- **Dos LÍDER en un mismo `estado`** (`raft-0` en mandato 533 y `raft-2` en
  546): no viola Raft, que garantiza como mucho un líder **por mandato**.
  `raft-0` aún no había visto el mandato 546; no puede comprometer nada (sin
  mayoría en su mandato) y en cuanto contacta con otra réplica pasa a seguidor.
- **Subida de mandatos 452 → 564** y `raft-1 CAÍDO (dial tcp 10.244.4.2...)`
  justo tras recrearse: el DNS seguía dando la IP vieja; el `raft-1` nuevo
  (vacío) no recibía latidos, convocaba elecciones y desbancaba al líder. Mismo
  mecanismo que en 3.1 (`rpc.Dial` sin timeout + caché DNS); se estabiliza solo.
- `kind-worker4` vuelve a `Ready` con `docker start`, pero no recupera ninguna
  réplica: `raft-1` sigue en `kind-worker2` (Kubernetes no mueve pods sanos).

### 3.3 Scripts de shell — HECHO

El enunciado pide entregar "los ficheros de código Golang, **shell** y manifiestos".
Cuatro scripts nuevos en `kubernetes/` (`chmod +x` hecho), que agrupan los
comandos de las tareas anteriores:

| Script | Qué hace | Cuándo |
|---|---|---|
| `construir.sh` | compila `srvraft` y `cltraft` con `CGO_ENABLED=0`, `docker build` + `docker push` de las 2 imágenes, muestra el catálogo del registro | cada vez que cambie el código Go |
| `desplegar.sh` | borra lo anterior y aplica `raft_statefulset.yml` + `cliente_pod.yml`; espera con `kubectl rollout status` / `kubectl wait`. `./desplegar.sh borrar` solo borra | tras `construir.sh` o para empezar de cero |
| `cliente.sh` | `kubectl exec cliente -- cltraft <estado\|prueba> <los 3 DNS>` | durante la validación |
| `lider.sh` | lee `cliente.sh estado`, saca el índice del LÍDER y con `kubectl get pod raft-N -o jsonpath='{.spec.nodeName}'` su nodo; imprime los comandos `kubectl delete pod` / `docker stop` | antes de tumbar el líder |

Flujo completo:
```bash
cd ~/SIS_DIS/Practica5/kubernetes
./construir.sh
./desplegar.sh          # esperar ~30 s
./cliente.sh prueba     # PRUEBA SUPERADA
./lider.sh              # Pod líder: raft-2 / Nodo: kind-worker
kubectl delete pod raft-2        # o: docker stop kind-worker (+ kubectl delete pod raft-2 --force --grace-period=0)
./cliente.sh estado
```

Probados: `construir.sh` y `desplegar.sh` de principio a fin, `cliente.sh
prueba/estado`, `lider.sh` y `cliente.sh` sin argumentos (muestra el uso, sale
con 1). La primera `prueba`, lanzada 4 s después de desplegar, se quedó
colgada (caché DNS con las IPs de los pods anteriores + `rpc.Dial` sin
timeout); repetida pasados unos segundos: `PRUEBA SUPERADA` en 0,5 s. Por eso
`desplegar.sh` avisa de esperar ~30 s.

Tras el redespliegue el mandato inicial fue 31: elecciones fallidas mientras
la red/DNS de los pods nuevos no estaba lista (mismo fenómeno que el mandato 181).

### Nota sobre `rpctimeout.go`

Si se hace la parte opcional de TLS, el enunciado sí pide modificar
`CallTimeout` ("Modificación tanto del servidor rpc (main.go) como de la llamada
CallTimeout"): el `rpc.Dial` pasa a ser un `tls.Dial...` + `rpc.NewClient`, y
ahí se podría añadir también el timeout de conexión.
