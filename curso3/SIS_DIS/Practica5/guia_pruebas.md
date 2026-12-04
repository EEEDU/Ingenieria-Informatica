# Práctica 5 — Pruebas de validación

Antes de empezar hay que tener Docker Desktop arrancado. Comprobar que
`which docker` da `/usr/bin/docker` y no la ruta de Windows (`/mnt/c/...`).

Hay dos formas de hacer las pruebas:

- **Automática:** lanzar `validar.sh`, que hace todas las pruebas seguidas y al
  final dice cuáles han ido bien.
- **A mano:** ir lanzando los comandos uno a uno (apartados 1 a 5).

En los dos casos primero hay que montar el clúster y desplegar (apartados A a D).

---

## A. Borrar lo que haya

```bash
kind delete cluster
```

```bash
docker stop kind-registry
```

```bash
docker rm kind-registry
```

Comprobar que no queda ningún contenedor `kind-*`:

```bash
docker ps -a
```

## B. Crear el clúster (1 master + 4 workers + registro)

```bash
cd ~/SIS_DIS/Practica5/MaterialDeAyudaParaAlumno/ejemplosKubernetes
```

```bash
./kind-with-registry.sh
```

Tarda unos minutos. Después tienen que salir 5 nodos en Ready con la versión
v1.25.3 (si alguno sale NotReady, esperar un poco y repetir):

```bash
kubectl get nodes -o wide
```

Si `kind-with-registry.sh` da error porque el clúster o el registro ya existen,
es que el paso A no ha ido bien y hay que repetirlo.

## C. Compilar y subir las imágenes al registro

```bash
cd ~/SIS_DIS/Practica5/kubernetes
```

```bash
./construir.sh
```

Al final enseña lo que hay en el registro: tienen que salir `srvraft` y `cltraft`.

## D. Desplegar

```bash
./desplegar.sh
```

Tiene que acabar con `raft-0`, `raft-1`, `raft-2` y `cliente` en Running.
Esperar unos 30 segundos para que se elija el primer líder.

---

## Opción automática: validar.sh

Desde la carpeta `kubernetes`:

```bash
./validar.sh
```

Hace las mismas pruebas que los apartados 1 a 4 y comprueba cada cosa sola:

1. Cada réplica está en un worker distinto y hay un solo líder.
2. 3 escrituras y 3 lecturas, y las 3 réplicas tienen el mismo log y el mismo mapa.
3. Borra el pod del líder (con `cordon` para que vuelva en otro nodo) y comprueba
   que vuelve con todo el estado.
4. Para el nodo del líder con `docker stop`, comprueba que se sigue pudiendo
   escribir con 2 réplicas, que el pod se queda en Terminating, lo borra con
   `--force` y comprueba que vuelve en otro nodo con todo, también lo que se
   escribió mientras estaba caído.

Tarda unos 3 o 4 minutos. Al final sale una línea como `RESUMEN: 21 OK, 0 FALLO`.

Si el cliente está en el mismo nodo que el líder, el script lo cambia de nodo
antes del `docker stop`, porque si no se caería con él.

Si se corta a mitad (por un error o con Ctrl+C), el script vuelve a arrancar el
nodo parado y quita el `cordon`, así que el clúster se queda como estaba.

---

## Opción a mano

### 1. Estado inicial

```bash
kubectl get pods -o wide
```

Las tres réplicas tienen que estar en workers distintos.

```bash
./cliente.sh estado
```

Tiene que haber un solo líder.

### 2. Tres escrituras y tres lecturas

```bash
./cliente.sh prueba
```

Tiene que acabar en PRUEBA SUPERADA.

```bash
./cliente.sh estado
```

Las tres réplicas tienen que tener el mismo commit, log y mapa.

### 3. Borrar el pod del líder (kubectl delete pod)

```bash
./lider.sh
```

Apuntar qué pod es el líder (por ejemplo `raft-1`) y en qué nodo está.

Marcar ese nodo para que no se puedan poner pods en él. Si no, Kubernetes puede
volver a poner el pod en el mismo nodo, porque el nodo sigue funcionando.
Cambiar `kind-workerX` por el nodo que diga `lider.sh`:

```bash
kubectl cordon kind-workerX
```

Borrar el pod, cambiando `raft-X` por el pod que diga `lider.sh`:

```bash
kubectl delete pod raft-X
```

Ver cómo vuelve a aparecer y en qué nodo. Salir con Ctrl+C cuando esté en Running:

```bash
kubectl get pods -o wide -w
```

Esperar unos 15 segundos y comprobar que hay un líder nuevo y que la réplica que
ha vuelto tiene el log y el mapa completos:

```bash
./cliente.sh estado
```

Si se queda colgado es porque el DNS todavía da la IP vieja del pod. Hacer Ctrl+C
y repetir en unos segundos.

Comprobar que se puede seguir escribiendo:

```bash
./cliente.sh prueba
```

Volver a dejar que se pongan pods en el nodo:

```bash
kubectl uncordon kind-workerX
```

### 4. Parar el nodo del líder (docker stop)

```bash
./lider.sh
```

Apuntar el pod y el nodo (por ejemplo `kind-worker2`).

Comprobar en qué nodo está el cliente. Si está en el mismo que el líder, hay que
cambiarlo de nodo antes, porque si no se para con él:

```bash
kubectl get pods -o wide
```

Parar el nodo, cambiando `kind-workerX` por el que diga `lider.sh`:

```bash
docker stop kind-workerX
```

Justo después, comprobar que hay un líder nuevo con 2 réplicas (la del nodo
parado sale como CAÍDO, es normal):

```bash
./cliente.sh estado
```

Comprobar que se puede escribir con solo 2 réplicas:

```bash
./cliente.sh prueba
```

El nodo tiene que salir como NotReady (tarda unos 30 o 40 segundos):

```bash
kubectl get nodes
```

Un poco después el pod se queda en Terminating y no vuelve a crearse solo:

```bash
kubectl get pods -o wide
```

Borrarlo a la fuerza:

```bash
kubectl delete pod raft-X --force --grace-period=0
```

Tiene que volver en otro worker. Salir con Ctrl+C cuando esté en Running:

```bash
kubectl get pods -o wide -w
```

Esperar unos 15 segundos y comprobar que las tres réplicas tienen el mismo commit,
log y mapa, también con lo que se escribió con el nodo parado:

```bash
./cliente.sh estado
```

### 5. Dejarlo como estaba

```bash
docker start kind-workerX
```

---

## Borrar el clúster al terminar (opcional)

```bash
kind delete cluster
```

```bash
docker stop kind-registry
```

```bash
docker rm kind-registry
```
