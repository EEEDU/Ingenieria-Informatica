#!/bin/sh
# Compila el servidor y el cliente en estático, construye sus imágenes Docker
# y las sube al registro local (localhost:5001) para que Kubernetes las use.
#
# Uso: ./construir.sh
# Lanzarlo cada vez que cambie el código Go. Después, ./desplegar.sh para que
# los pods arranquen con las imágenes nuevas.
set -e # parar en el primer comando que falle

DIR=$(cd "$(dirname "$0")" && pwd) # carpeta kubernetes/ (este script)
RAFT="$DIR/../raft"                # módulo Go
REGISTRO=localhost:5001

# 1. Compilar en estático: las imágenes (scratch / alpine) no tienen la
#    librería de C del sistema
echo "== Compilando (CGO_ENABLED=0)"
cd "$RAFT"
CGO_ENABLED=0 go build -o "$DIR/servidor/srvraft" ./cmd/srvraft
CGO_ENABLED=0 go build -o "$DIR/cliente/cltraft" ./cmd/cltraft

# 2. Construir y subir cada imagen. El contexto de cada "docker build" es su
#    carpeta, que solo tiene el Dockerfile y el binario
for imagen in servidor:srvraft cliente:cltraft; do
	carpeta=${imagen%%:*} # servidor | cliente
	nombre=${imagen##*:}  # srvraft  | cltraft
	echo "== Imagen $REGISTRO/$nombre:latest"
	docker build -q "$DIR/$carpeta" -t "$REGISTRO/$nombre:latest"
	docker push -q "$REGISTRO/$nombre:latest"
done

echo "== Imágenes en el registro:"
curl -s "http://$REGISTRO/v2/_catalog"
echo
