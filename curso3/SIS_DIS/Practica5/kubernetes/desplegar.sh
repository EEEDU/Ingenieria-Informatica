#!/bin/sh
# (Re)despliega el servicio Raft en Kubernetes:
#   - Service headless "raft-service" + StatefulSet "raft" (3 réplicas, cada
#     una en un worker distinto)
#   - Pod básico "cliente"
# Borra antes lo que hubiera, así los pods arrancan desde cero y con la
# última imagen del registro (imagePullPolicy: Always).
#
# Uso: ./desplegar.sh          desplegar (borrando lo anterior)
#      ./desplegar.sh borrar   solo borrar
set -e

DIR=$(cd "$(dirname "$0")" && pwd)
cd "$DIR"

echo "== Borrando despliegue anterior (si lo hay)"
kubectl delete -f cliente_pod.yml --ignore-not-found --wait=true
kubectl delete -f raft_statefulset.yml --ignore-not-found --wait=true
# esperar a que desaparezcan los pods raft-* (el StatefulSet los borra en
# segundo plano)
kubectl wait --for=delete pod -l app=raft --timeout=60s 2>/dev/null || true

if [ "$1" = "borrar" ]; then
	exit 0
fi

echo "== Desplegando réplicas Raft y cliente"
kubectl apply -f raft_statefulset.yml
kubectl apply -f cliente_pod.yml

echo "== Esperando a que estén listos"
kubectl rollout status statefulset/raft --timeout=120s
kubectl wait --for=condition=Ready pod/cliente --timeout=120s

kubectl get pods -o wide
echo
# La caché DNS del clúster puede dar unos segundos las IPs de los pods
# anteriores y, como rpc.Dial no tiene timeout, el cliente se quedaría colgado.
echo "Esperar ~30 s (DNS y primera elección) y después: ./cliente.sh prueba"
