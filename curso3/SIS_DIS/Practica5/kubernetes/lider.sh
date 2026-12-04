#!/bin/sh
# Localiza el pod líder de Raft y el nodo Kubernetes en el que se ejecuta,
# para la validación del enunciado:
#   kubectl delete pod <pod líder>     y     docker stop <nodo del líder>
#
# Uso: ./lider.sh

DIR=$(cd "$(dirname "$0")" && pwd)

# "./cliente.sh estado" imprime líneas como:
#   nodo 1 (raft-1.raft-service...:6000): LÍDER, mandato 7, commit 6, ...
# Se toma el número de la línea del LÍDER (si hubiera varias, en un cambio de
# líder, se avisa y se usa la primera).
lineas=$("$DIR/cliente.sh" estado | grep 'LÍDER')
num=$(echo "$lineas" | grep -c 'LÍDER')

if [ "$num" -eq 0 ]; then
	echo "No hay líder ahora mismo (¿elección en curso?). Repetir en unos segundos."
	exit 1
fi
if [ "$num" -gt 1 ]; then
	echo "AVISO: $num réplicas dicen ser líder (mandatos distintos, cambio de"
	echo "líder en curso). Repetir en unos segundos para un resultado estable."
fi

indice=$(echo "$lineas" | head -n 1 | sed 's/^nodo \([0-9]*\).*/\1/')
pod="raft-$indice"
nodo=$(kubectl get pod "$pod" -o jsonpath='{.spec.nodeName}')

echo "$lineas" | head -n 1
echo
echo "Pod líder:  $pod"
echo "Nodo:       $nodo"
echo
echo "Para tumbarlo:  kubectl delete pod $pod"
echo "            o:  docker stop $nodo"
