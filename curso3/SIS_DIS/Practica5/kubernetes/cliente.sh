#!/bin/sh
# Lanza el cliente Raft dentro del Pod "cliente" contra las 3 réplicas del
# StatefulSet, sin tener que escribir los nombres DNS.
#
# Uso: ./cliente.sh estado   líder, mandato, commit, log y mapa de cada réplica
#      ./cliente.sh prueba   3 escrituras + 3 lecturas comprobadas
#
# Si se queda colgado justo después de tumbar un pod o un nodo (el DNS aún da
# la IP vieja y rpc.Dial no tiene timeout), Ctrl+C y repetir en unos segundos.

if [ $# -ne 1 ]; then
	echo "Uso: $0 <estado | prueba>"
	exit 1
fi

# nombres DNS fijos de las réplicas: <pod>.<service headless>.<namespace>.svc.cluster.local
SUFIJO=raft-service.default.svc.cluster.local
PUERTO=6000
NODOS="raft-0.$SUFIJO:$PUERTO raft-1.$SUFIJO:$PUERTO raft-2.$SUFIJO:$PUERTO"

exec kubectl exec cliente -- cltraft "$1" $NODOS
