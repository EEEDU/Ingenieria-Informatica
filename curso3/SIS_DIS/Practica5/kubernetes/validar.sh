#!/bin/bash
# Validación automática de la práctica 5 (prueba del apartado 3.1 del enunciado):
#
#   1. Las 3 réplicas Raft corren cada una en un worker distinto y hay líder.
#   2. 3 escrituras + 3 lecturas desde el pod cliente; las 3 réplicas quedan
#      con el mismo registro y el mismo mapa clave/valor.
#   3. kubectl delete pod <líder>: el pod se regenera en OTRO worker y Raft le
#      restituye el estado completo.
#   4. docker stop <nodo del líder>: el servicio sigue con 2 réplicas y, una
#      vez recreado el pod en otro worker, recupera también lo escrito
#      mientras estaba caído.
#
# Se ejecuta desde el host (no desde un pod), porque necesita "docker stop" sobre
# los nodos de kind. El cliente Raft sí se ejecuta dentro del pod "cliente".
#
# Todas las salidas se guardan en validacion/<fecha-hora>/ y al final se
# muestra un resumen con OK/FALLO por comprobación.
#
# Uso: ./validar.sh

# No se usa "set -e": un fallo en una comprobación no debe cortar el script
# (queremos el resumen completo y, sobre todo, dejar el clúster como estaba).
set -u # error si se usa una variable sin definir (evita erratas)

# ---------------------------------------------------------------------------
# CONFIGURACIÓN
# ---------------------------------------------------------------------------

DIR=$(cd "$(dirname "$0")" && pwd)                      # carpeta kubernetes/
SALIDA="$DIR/../validacion/$(date +%Y%m%d-%H%M%S)"      # carpeta de resultados
RESUMEN="$SALIDA/resumen.txt"

TIMEOUT_CLIENTE=15 # s máximos por llamada al cliente (rpc.Dial no tiene timeout)
ESPERA_MAX=120     # s máximos esperando a que se cumpla una condición

mkdir -p "$SALIDA"

# Contadores para el resumen final
NUM_OK=0
NUM_FALLO=0

# ---------------------------------------------------------------------------
# FUNCIONES DE APOYO
# ---------------------------------------------------------------------------

# info <texto>: mensaje con la hora, por pantalla y en el resumen
info() {
	echo "[$(date +%H:%M:%S)] $*" | tee -a "$RESUMEN"
}

# comprobar <descripción> <comando...>: ejecuta el comando y anota OK si
# termina bien (código 0) o FALLO si no.
comprobar() {
	local descripcion=$1
	shift
	if "$@"; then
		info "  OK     $descripcion"
		NUM_OK=$((NUM_OK + 1))
	else
		info "  FALLO  $descripcion"
		NUM_FALLO=$((NUM_FALLO + 1))
	fi
}

# cliente <estado|prueba> <fichero>: lanza el cliente en su pod y guarda la
# salida en el fichero. Si se queda colgado (el DNS aún da la IP de un pod que
# ya no existe y rpc.Dial no tiene timeout) se corta con "timeout" y se
# reintenta. Devuelve 0 si alguna ejecución terminó bien.
cliente() {
	local modo=$1 fichero=$2 intento
	for intento in 1 2 3 4 5; do
		if timeout "$TIMEOUT_CLIENTE" "$DIR/cliente.sh" "$modo" >"$fichero" 2>&1; then
			return 0
		fi
		info "  (cliente $modo: intento $intento sin éxito, se reintenta)"
		sleep 3
	done
	return 1
}

# esperar <descripción> <comando...>: repite el comando cada 3 s hasta que
# termine bien o pasen ESPERA_MAX segundos. Sustituye a los "sleep" fijos,
# porque los tiempos (elecciones, DNS, nodos NotReady) varían de una vez a otra.
esperar() {
	local descripcion=$1
	shift
	local inicio=$SECONDS
	info "  esperando: $descripcion"
	until "$@"; do
		if ((SECONDS - inicio > ESPERA_MAX)); then
			info "  (agotados ${ESPERA_MAX}s esperando: $descripcion)"
			return 1
		fi
		sleep 3
	done
	info "  conseguido en $((SECONDS - inicio))s: $descripcion"
}

# --- Consultas sobre la salida de "cliente.sh estado" -----------------------
# Formato de cada réplica (3 líneas):
#   nodo 1 (raft-1...:6000): LÍDER, mandato 7, commit 6, entradas log 6, aplicado 6
#       log:   [{7 {escribir clave-1 val-1}} ...]
#       datos: map[clave-1:val-1 ...]
# Una réplica que no responde ocupa una sola línea: "nodo 1 (...): CAÍDO (...)"

# indice_lider <fichero>: índice de la réplica que dice ser líder (vacío si
# no hay ninguna o hay más de una)
indice_lider() {
	local lineas
	lineas=$(grep 'LÍDER' "$1")
	if [ "$(echo "$lineas" | grep -c 'LÍDER')" -eq 1 ]; then
		echo "$lineas" | sed 's/^nodo \([0-9]*\).*/\1/'
	fi
}

# hay_un_lider <fichero>: consulta el estado y comprueba que hay exactamente
# un líder. Pensada para usarla con "esperar".
hay_un_lider() {
	cliente estado "$1" && [ -n "$(indice_lider "$1")" ]
}

# estado_igual <fichero>: comprueba la restitución completa de estado en las
# 3 réplicas: ninguna caída, cada una ha aplicado todo lo comprometido
# (commit == aplicado), y todas tienen el mismo registro y el mismo mapa.
# (fmt imprime los mapas de Go con las claves ordenadas, así que se pueden
# comparar como texto.)
estado_igual() {
	local f=$1
	# 3 réplicas respondiendo
	[ "$(grep -c '^nodo .*commit' "$f")" -eq 3 ] || return 1
	# en cada réplica, commit == aplicado
	grep '^nodo ' "$f" |
		sed 's/.*commit \([0-9]*\),.*aplicado \([0-9]*\)/\1 \2/' |
		awk '$1 != $2 { exit 1 }' || return 1
	# todas con el mismo commit, el mismo registro y el mismo mapa
	[ "$(grep '^nodo ' "$f" | sed 's/.*commit \([0-9]*\),.*/\1/' | sort -u | wc -l)" -eq 1 ] || return 1
	[ "$(grep '^    log:' "$f" | sort -u | wc -l)" -eq 1 ] || return 1
	[ "$(grep '^    datos:' "$f" | sort -u | wc -l)" -eq 1 ] || return 1
}

# commit_de <fichero>: CommitIndex de la primera réplica que responde
commit_de() {
	grep -m1 '^nodo .*commit' "$1" | sed 's/.*commit \([0-9]*\),.*/\1/'
}

# --- Consultas a Kubernetes -------------------------------------------------

# nodo_de_pod <pod>: worker de Kubernetes en el que se ejecuta el pod
nodo_de_pod() {
	kubectl get pod "$1" -o jsonpath='{.spec.nodeName}' 2>/dev/null
}

# workers_distintos: las 3 réplicas están en 3 workers diferentes
workers_distintos() {
	[ "$(kubectl get pods -l app=raft -o jsonpath='{range .items[*]}{.spec.nodeName}{"\n"}{end}' |
		sort -u | grep -c .)" -eq 3 ]
}

# guardar_pods <fichero>: foto de los pods con su nodo e IP
guardar_pods() {
	kubectl get pods -o wide >"$1" 2>&1
}

# uid_de_pod <pod>: identificador único del pod. Un pod recreado por el
# StatefulSet tiene el MISMO nombre pero un uid NUEVO, así se distingue el
# pod viejo del nuevo.
uid_de_pod() {
	kubectl get pod "$1" -o jsonpath='{.metadata.uid}' 2>/dev/null
}

# pod_recreado <pod> <uid viejo>: el pod existe con otro uid y está Ready
pod_recreado() {
	local uid listo
	uid=$(uid_de_pod "$1")
	listo=$(kubectl get pod "$1" -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}' 2>/dev/null)
	[ -n "$uid" ] && [ "$uid" != "$2" ] && [ "$listo" = "True" ]
}

# nodo_no_listo <nodo>: Kubernetes ha detectado que el nodo no responde
nodo_no_listo() {
	[ "$(kubectl get node "$1" -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}')" != "True" ]
}

# nodo_listo <nodo>: el nodo vuelve a estar Ready
nodo_listo() {
	! nodo_no_listo "$1"
}

# pod_terminating <pod> <uid>: el pod viejo (mismo uid) está marcado para
# borrarse (tiene deletionTimestamp), es decir, en estado "Terminating"
pod_terminating() {
	[ "$(uid_de_pod "$1")" = "$2" ] &&
		[ -n "$(kubectl get pod "$1" -o jsonpath='{.metadata.deletionTimestamp}' 2>/dev/null)" ]
}

# ---------------------------------------------------------------------------
# LIMPIEZA: dejar el clúster como estaba aunque el script falle o se corte
# con Ctrl+C. "trap ... EXIT" ejecuta limpiar() siempre que el script termina.
# Las variables se rellenan justo después de cordon / docker stop.
# ---------------------------------------------------------------------------

NODO_CORDON=""  # nodo marcado como no planificable (paso 3)
NODO_PARADO=""  # nodo detenido con docker stop (paso 4)

limpiar() {
	if [ -n "$NODO_CORDON" ]; then
		info "LIMPIEZA: kubectl uncordon $NODO_CORDON"
		kubectl uncordon "$NODO_CORDON" >/dev/null
	fi
	if [ -n "$NODO_PARADO" ]; then
		info "LIMPIEZA: docker start $NODO_PARADO"
		docker start "$NODO_PARADO" >/dev/null
	fi
}
trap limpiar EXIT

# ---------------------------------------------------------------------------
# PASO 1: despliegue inicial
# ---------------------------------------------------------------------------

info "Resultados en: $SALIDA"
info "PASO 1: despliegue inicial"

guardar_pods "$SALIDA/01_pods.txt"
comprobar "cada réplica en un worker distinto" workers_distintos
comprobar "hay un único líder" esperar "un único líder" hay_un_lider "$SALIDA/01_estado.txt"

# ---------------------------------------------------------------------------
# PASO 2: 3 escrituras + 3 lecturas
# ---------------------------------------------------------------------------

info "PASO 2: 3 escrituras + 3 lecturas"

comprobar "prueba del cliente superada" cliente prueba "$SALIDA/02_prueba.txt"
comprobar "registro y mapa iguales en las 3 réplicas" \
	esperar "réplicas al día" eval 'cliente estado "$SALIDA/02_estado.txt" && estado_igual "$SALIDA/02_estado.txt"'
info "  commit tras la prueba: $(commit_de "$SALIDA/02_estado.txt")"

# ---------------------------------------------------------------------------
# PASO 3: kubectl delete pod del líder
# ---------------------------------------------------------------------------

info "PASO 3: kubectl delete pod del líder"

# Localizar el líder, su pod y su nodo, y lo que llevaba comprometido
esperar "un único líder" hay_un_lider "$SALIDA/03_estado_antes.txt"
LIDER="raft-$(indice_lider "$SALIDA/03_estado_antes.txt")"
NODO_ANTES=$(nodo_de_pod "$LIDER")
UID_ANTES=$(uid_de_pod "$LIDER")
COMMIT_ANTES=$(commit_de "$SALIDA/03_estado_antes.txt")
info "  líder: $LIDER en $NODO_ANTES (commit $COMMIT_ANTES)"

# Con "delete pod" el nodo sigue sano y el StatefulSet podría recrear el pod
# en el mismo nodo. Para comprobar la regeneración en OTRO nodo, se marca
# antes el nodo como no planificable (cordon).
kubectl cordon "$NODO_ANTES" >/dev/null
NODO_CORDON=$NODO_ANTES # a partir de aquí, limpiar() hará uncordon si algo falla

kubectl delete pod "$LIDER" >/dev/null
info "  kubectl delete pod $LIDER"

# Esperar al pod nuevo (mismo nombre, uid distinto) y comprobar dónde está
comprobar "$LIDER regenerado automáticamente" \
	esperar "$LIDER recreado y Ready" pod_recreado "$LIDER" "$UID_ANTES"
guardar_pods "$SALIDA/03_pods_despues.txt"
NODO_DESPUES=$(nodo_de_pod "$LIDER")
info "  $LIDER: $NODO_ANTES -> $NODO_DESPUES"
comprobar "$LIDER regenerado en otro worker" [ "$NODO_DESPUES" != "$NODO_ANTES" ]
comprobar "réplicas en workers distintos" workers_distintos

# La réplica nueva arranca vacía: Raft debe restituirle todo lo comprometido
comprobar "nuevo líder elegido" esperar "un único líder" hay_un_lider "$SALIDA/03_estado_despues.txt"
comprobar "estado restituido en $LIDER (registro y mapa iguales)" \
	esperar "réplicas al día" eval 'cliente estado "$SALIDA/03_estado_despues.txt" && estado_igual "$SALIDA/03_estado_despues.txt"'
comprobar "conserva las $COMMIT_ANTES entradas comprometidas antes" \
	[ "$(commit_de "$SALIDA/03_estado_despues.txt")" -ge "$COMMIT_ANTES" ]

# El servicio sigue aceptando operaciones
comprobar "prueba del cliente superada tras la recuperación" cliente prueba "$SALIDA/03_prueba.txt"

kubectl uncordon "$NODO_ANTES" >/dev/null
NODO_CORDON=""
info "  kubectl uncordon $NODO_ANTES"

# ---------------------------------------------------------------------------
# PASO 4: docker stop del nodo del líder
# ---------------------------------------------------------------------------

info "PASO 4: docker stop del nodo del líder"

esperar "un único líder" hay_un_lider "$SALIDA/04_estado_antes.txt"
LIDER="raft-$(indice_lider "$SALIDA/04_estado_antes.txt")"
NODO_ANTES=$(nodo_de_pod "$LIDER")
UID_ANTES=$(uid_de_pod "$LIDER")
info "  líder: $LIDER en $NODO_ANTES"

# El cliente es un Pod básico (sin tolerancia a fallos): si está en el mismo
# nodo que el líder, "docker stop" lo tumbaría también y no se recrearía. En
# ese caso se mueve antes a otro nodo: cordon del nodo, borrar el pod cliente
# y volver a crearlo (Kubernetes no puede ponerlo en el nodo con cordon).
if [ "$(nodo_de_pod cliente)" = "$NODO_ANTES" ]; then
	info "  el cliente está en $NODO_ANTES: se mueve a otro nodo"
	kubectl cordon "$NODO_ANTES" >/dev/null
	NODO_CORDON=$NODO_ANTES
	kubectl delete pod cliente --wait=true >/dev/null
	kubectl apply -f "$DIR/cliente_pod.yml" >/dev/null
	kubectl wait --for=condition=Ready pod/cliente --timeout=120s >/dev/null
	kubectl uncordon "$NODO_ANTES" >/dev/null
	NODO_CORDON=""
	info "  cliente ahora en $(nodo_de_pod cliente)"
fi

# Tumbar el nodo entero (el contenedor de kind que hace de worker)
docker stop "$NODO_ANTES" >/dev/null
NODO_PARADO=$NODO_ANTES # a partir de aquí, limpiar() hará docker start si algo falla
info "  docker stop $NODO_ANTES"

# Raft no depende de Kubernetes para esto: las 2 réplicas restantes tienen
# mayoría, eligen nuevo líder y siguen comprometiendo operaciones
comprobar "nuevo líder con 2 réplicas" \
	esperar "un único líder" hay_un_lider "$SALIDA/04_estado_2replicas.txt"
comprobar "prueba del cliente superada con 2 réplicas" cliente prueba "$SALIDA/04_prueba_2replicas.txt"
cliente estado "$SALIDA/04_estado_tras_prueba.txt"
COMMIT_CAIDO=$(commit_de "$SALIDA/04_estado_tras_prueba.txt")
info "  commit con $LIDER caído: $COMMIT_CAIDO"

# Kubernetes detecta el nodo caído (NotReady, unos 40 s) y, pasados los 10 s
# de las tolerations, marca el pod para borrarlo: queda en "Terminating"
comprobar "$NODO_ANTES detectado como NotReady" \
	esperar "$NODO_ANTES NotReady" nodo_no_listo "$NODO_ANTES"
kubectl get nodes >"$SALIDA/04_nodes.txt" 2>&1
comprobar "$LIDER en estado Terminating" \
	esperar "$LIDER Terminating" pod_terminating "$LIDER" "$UID_ANTES"
guardar_pods "$SALIDA/04_pods_terminating.txt"

# El StatefulSet no lo recrea por su cuenta: no puede confirmar que el pod
# viejo haya muerto (el nodo no responde) y nunca permite dos pods con el
# mismo nombre. Se comprueba que sigue así pasados 30 s (apartado 5.5).
sleep 30
comprobar "$LIDER sigue en Terminating 30 s después (no se recrea solo)" \
	pod_terminating "$LIDER" "$UID_ANTES"

# Confirmar a mano que el pod viejo ya no existe. Solo si sigue siendo el pod
# viejo (mismo uid): nunca forzar el borrado de un pod nuevo que esté sano.
if [ "$(uid_de_pod "$LIDER")" = "$UID_ANTES" ]; then
	kubectl delete pod "$LIDER" --force --grace-period=0 >/dev/null 2>&1
	info "  kubectl delete pod $LIDER --force --grace-period=0"
fi

comprobar "$LIDER regenerado tras confirmar el borrado" \
	esperar "$LIDER recreado y Ready" pod_recreado "$LIDER" "$UID_ANTES"
guardar_pods "$SALIDA/04_pods_despues.txt"
NODO_DESPUES=$(nodo_de_pod "$LIDER")
info "  $LIDER: $NODO_ANTES -> $NODO_DESPUES"
comprobar "$LIDER regenerado en otro worker" [ "$NODO_DESPUES" != "$NODO_ANTES" ]
comprobar "réplicas en workers distintos" workers_distintos

# La réplica nueva debe tener también lo comprometido mientras estaba caída
comprobar "estado restituido en $LIDER (registro y mapa iguales)" \
	esperar "réplicas al día" eval 'cliente estado "$SALIDA/04_estado_despues.txt" && estado_igual "$SALIDA/04_estado_despues.txt"'
comprobar "incluye las entradas comprometidas con el nodo caído (commit >= $COMMIT_CAIDO)" \
	[ "$(commit_de "$SALIDA/04_estado_despues.txt")" -ge "$COMMIT_CAIDO" ]

# Volver a arrancar el nodo para dejar el clúster como estaba
docker start "$NODO_ANTES" >/dev/null
NODO_PARADO=""
info "  docker start $NODO_ANTES"
esperar "$NODO_ANTES Ready de nuevo" nodo_listo "$NODO_ANTES"

# ---------------------------------------------------------------------------
# RESUMEN
# ---------------------------------------------------------------------------

info "RESUMEN: $NUM_OK OK, $NUM_FALLO FALLO"
[ "$NUM_FALLO" -eq 0 ]
