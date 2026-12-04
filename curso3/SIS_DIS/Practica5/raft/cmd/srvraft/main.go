package main

import (
	//"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	//"log"
	"net"
	"net/rpc"
	"os"
	"raft/internal/comun/check"
	"raft/internal/comun/rpctimeout"
	"raft/internal/raft"
	//"time"
)

// MaquinaEstados
// almacén clave/valor en RAM sobre el que se aplican las operaciones comprometidas por Raft.
type MaquinaEstados struct {
	mux            sync.Mutex        // protege datos (otras goroutinas pueden leer)
	datos          map[string]string // el almacén
	resultados     map[int]string    // índice del log -> valor devuelto
	ultimoAplicado int               // ulitmo indice aplicado
}

// NuevaMaquinaEstados
// crea el almacén y lanza la goroutina que consume las operaciones comprometidas que Raft envía por el canal.
func NuevaMaquinaEstados(
	canal <-chan raft.AplicaOperacion) *MaquinaEstados {
	maq := &MaquinaEstados{
		datos:      make(map[string]string),
		resultados: make(map[int]string),
	}
	go maq.consumir(canal)
	return maq
}

// consumir aplica, en orden, cada operación que llega por el canal.
// El canal lo alimenta aplicarComprometidas, que ya respeta el orden
// del log (LastApplied crece de uno en uno).
func (maq *MaquinaEstados) consumir(canal <-chan raft.AplicaOperacion) {
	for op := range canal {
		maq.aplicar(op)
	}
}

// aplica una operación y devuelve el valor resultante
// "leer" devuelve el valor guardado
// "escribir" devuelve lo escrito
func (maq *MaquinaEstados) aplicar(ap raft.AplicaOperacion) {
	maq.mux.Lock()
	defer maq.mux.Unlock()
	op := ap.Operacion
	valor := ""
	switch op.Operacion {
	case "escribir":
		maq.datos[op.Clave] = op.Valor
		valor = op.Valor
	case "leer":
		valor = maq.datos[op.Clave] // "" si la clave no existe
	}
	maq.resultados[ap.Indice] = valor
	maq.ultimoAplicado = ap.Indice
}

// ObtenerResultado es la llamada RPC con la que el cliente consulta
// el resultado de la entrada indice. Responde siempre al momento.
func (maq *MaquinaEstados) ObtenerResultado(indice int,
	reply *raft.RespuestaResultado) error {
	maq.mux.Lock()
	defer maq.mux.Unlock()
	// Cuando lees un map te da el valor y si el indice existia
	reply.Valor, reply.Listo = maq.resultados[indice]
	return nil
}

// GetDatos es la llamada RPC que devuelve una copia del almacén clave/valor
// y el último índice aplicado. Sirve para comprobar, en los tests, que una
// réplica recuperada tiene el mismo mapa que el resto.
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

// Coge el indice a partir del nombre del pod
func indiceDeNombre(nombre string) (int, error) {
	pos := strings.LastIndex(nombre, "-")
	numero := nombre[pos+1:]
	return strconv.Atoi(numero)
}

// Uso:
//
//	srvraft <nombre-pod | índice> <nodo0> <nodo1> ... <nodoN-1>
//
// El primer argumento identifica a esta réplica. Puede ser el nombre del pod
// del StatefulSet (raft-0, raft-1, ...), del que se toma el número final, o
// directamente el índice (0, 1, ...).
//
// El resto de argumentos son el host:puerto de TODAS las réplicas, en el
// mismo orden en todas ellas. La réplica escucha en ":<puerto de su nodo>".
//
// Ejemplo en local (tests):
//
//	srvraft 0 127.0.0.1:29070 127.0.0.1:29071 127.0.0.1:29072
//
// Ejemplo en Kubernetes (StatefulSet "raft" con Service headless
// "raft-service"; MINOMBREPOD viene de metadata.name):
//
//	srvraft $(MINOMBREPOD) \
//	    raft-0.raft-service.default.svc.cluster.local:6000 \
//	    raft-1.raft-service.default.svc.cluster.local:6000 \
//	    raft-2.raft-service.default.svc.cluster.local:6000
func main() {
	// obtener entero de indice de este nodo
	me, err := indiceDeNombre(os.Args[1])
	check.CheckError(err, "Main, nombre de pod o índice incorrecto:")

	var nodos []rpctimeout.HostPort
	// Resto de argumento son los end points como strings
	// De todas la replicas-> pasarlos a HostPort
	for _, endPoint := range os.Args[2:] {
		nodos = append(nodos, rpctimeout.HostPort(endPoint))
	}
	if me < 0 || me >= len(nodos) {
		check.CheckError(fmt.Errorf("índice %d fuera de rango (hay %d nodos)", me, len(nodos)), "Main:")
	}

	// Canal por el que Raft entrega las operaciones comprometidas.
	canal := make(chan raft.AplicaOperacion, 1000)
	// Primero el consumidor, para que nunca se bloquee el envío.
	maq := NuevaMaquinaEstados(canal)
	// Parte Servidor
	nr := raft.NuevoNodo(nodos, me, canal)

	// Se comprueba el error del registro: si falla, el nodo no atendería
	// ninguna llamada RPC y no daría ningún aviso.
	err = rpc.Register(nr)
	check.CheckError(err, "Main, error registrando el nodo Raft:")
	err = rpc.Register(maq)
	check.CheckError(err, "Main, error registrando la máquina de estados:")

	fmt.Println("Replica", os.Args[1], "(índice", me, ") de", os.Args[2:])

	// escuchar solo en el puerto de tu nodo, en todas las interfaces
	l, err := net.Listen("tcp", ":"+nodos[me].Port())
	check.CheckError(err, "Main listen error:")

	rpc.Accept(l)
}
