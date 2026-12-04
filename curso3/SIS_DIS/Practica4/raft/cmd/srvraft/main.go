package main

import (
	//"errors"
	"fmt"
	"sync"

	//"log"
	"net"
	"net/rpc"
	"os"
	"raft/internal/comun/check"
	"raft/internal/comun/rpctimeout"
	"raft/internal/raft"
	"strconv"
	//"time"
)

// MaquinaEstados
// almacén clave/valor en RAM sobre el que se aplican las operaciones comprometidas por Raft.
type MaquinaEstados struct {
	mux        sync.Mutex        // protege datos (otras goroutinas pueden leer)
	datos      map[string]string // el almacén
	resultados map[int]string    // índice del log -> valor devuelto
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

func main() {
	// obtener entero de indice de este nodo
	me, err := strconv.Atoi(os.Args[1])
	check.CheckError(err, "Main, mal numero entero de indice de nodo:")

	var nodos []rpctimeout.HostPort
	// Resto de argumento son los end points como strings
	// De todas la replicas-> pasarlos a HostPort
	for _, endPoint := range os.Args[2:] {
		nodos = append(nodos, rpctimeout.HostPort(endPoint))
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

	fmt.Println("Replica escucha en :", me, " de ", os.Args[2:])

	l, err := net.Listen("tcp", os.Args[2:][me])
	check.CheckError(err, "Main listen error:")

	rpc.Accept(l)
}
