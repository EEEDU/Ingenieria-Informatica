package cltraft

import (
	"time"

	"raft/internal/comun/rpctimeout"
	"raft/internal/raft"
)

const (
	// Tiempos de espera para llamadas RPC y reintentos del cliente
	timeoutRPC      = 200 * time.Millisecond
	esperaReintento = 30 * time.Millisecond
	esperaCommit    = 20 * time.Millisecond
	// Tiempo máximo que el cliente espera antes de rendirse
	timeoutTotal = 5 * time.Second
)

// ClienteRaft representa un cliente que envía operaciones al clúster.
type ClienteRaft struct {
	nodos      []rpctimeout.HostPort // Lista de endpoints del clúster
	liderPista int                   // Índice del nodo que se cree líder
}

// NuevoCliente crea e inicializa un nuevo cliente Raft.
func NuevoCliente(nodos []rpctimeout.HostPort) *ClienteRaft {
	return &ClienteRaft{
		nodos:      nodos,
		liderPista: 0,
	}
}

// SometerOperacion envía la operación al clúster y espera a que se
// comprometa. Devuelve false si se agota el tiempo o se pierde la entrada.
func (c *ClienteRaft) SometerOperacion(
	op raft.TipoOperacion) (int, int, string, bool) {

	limite := time.Now().Add(timeoutTotal)
	for time.Now().Before(limite) {
		// el líder mete la operación en su log y devuelve (indice, mandato)
		indice, mandato, _, ok := c.intentarSometer(op)
		if ok {
			// espero a que Raft la haya comprometido
			ok = c.esperarCommit(c.liderPista, indice, mandato, limite)
			valor := ""
			if ok {
				// espero a que la máquina de estados la haya aplicado y pido su valor
				valor, ok = c.esperarResultado(c.liderPista, indice, limite)
			}
			return indice, mandato, valor, ok
		}
		time.Sleep(esperaReintento)
	}
	return -1, -1, "", false
}

// intentarSometer hace un RPC SometerOperacionRaft al nodo de liderPista.
// Si falla, actualiza la pista para el siguiente intento.
func (c *ClienteRaft) intentarSometer(
	op raft.TipoOperacion) (int, int, string, bool) {

	var reply raft.ResultadoRemoto
	nodo := c.liderPista
	err := c.nodos[nodo].CallTimeout("NodoRaft.SometerOperacionRaft",
		op, &reply, timeoutRPC)
	if err == nil && reply.EsLider {
		return reply.IndiceRegistro, reply.Mandato,
			reply.ValorADevolver, true
	}
	c.actualizarPista(nodo, err, reply.IdLider)
	return -1, -1, "", false
}

// actualizarPista usa el líder indicado por el nodo si es creíble
// (respuesta válida, distinto del propio nodo); si no, prueba el siguiente.
func (c *ClienteRaft) actualizarPista(nodo int, err error, idLider int) {
	if err == nil && idLider >= 0 && idLider < len(c.nodos) &&
		idLider != nodo {
		c.liderPista = idLider
		return
	}
	c.avanzarLiderPista()
}

// avanzarLiderPista pasa de forma circular al siguiente nodo.
func (c *ClienteRaft) avanzarLiderPista() {
	c.liderPista = (c.liderPista + 1) % len(c.nodos)
}

// esperarCommit consulta al líder hasta que su CommitIndex >= indice.
// Devuelve false si se agota el tiempo o si el nodo deja de ser líder
// o cambia de mandato (la entrada podría haberse perdido).
func (c *ClienteRaft) esperarCommit(nodo, indice, mandato int,
	limite time.Time) bool {

	for time.Now().Before(limite) {
		var reply raft.EstadoRemoto
		err := c.nodos[nodo].CallTimeout("NodoRaft.ObtenerEstadoNodo",
			raft.Vacio{}, &reply, timeoutRPC)
		if err == nil {
			if !reply.EsLider || reply.Mandato != mandato {
				return false
			}
			if reply.CommitIndex >= indice {
				return true
			}
		}
		time.Sleep(esperaCommit)
	}
	return false
}

// esperarResultado consulta a la máquina de estados del nodo hasta que
// haya aplicado la entrada indice. Devuelve su valor, o false si se
// agota el tiempo.
func (c *ClienteRaft) esperarResultado(nodo, indice int,
	limite time.Time) (string, bool) {

	for time.Now().Before(limite) {
		var reply raft.RespuestaResultado
		err := c.nodos[nodo].CallTimeout(
			"MaquinaEstados.ObtenerResultado", indice, &reply, timeoutRPC)
		if err == nil && reply.Listo {
			return reply.Valor, true
		}
		time.Sleep(esperaCommit)
	}
	return "", false
}
