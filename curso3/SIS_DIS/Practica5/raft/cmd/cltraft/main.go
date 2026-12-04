// Cliente del almacén clave/valor replicado con Raft.
//
// Se ejecuta en su propio Pod (sin tolerancia a fallos ni descubrimiento) y
// se lanza a mano con "kubectl exec" en cada momento de la validación.
package main

import (
	"fmt"
	"os"
	"time"

	"raft/internal/comun/rpctimeout"
	"raft/internal/raft"
	"raft/pkg/cltraft"
)

// timeout de cada llamada RPC de "estado". Dentro de Kubernetes la red es
// algo más lenta que en local.
const timeout = 500 * time.Millisecond

// número de escrituras y lecturas de la prueba básica del enunciado
const numOperaciones = 3

// prueba hace numOperaciones escrituras y después las lee, comprobando que
// cada lectura devuelve lo escrito. Termina con código 1 si algo falla.
// El cliente (pkg/cltraft) se encarga de encontrar al líder y de esperar a
// que cada operación se comprometa y se aplique.
func prueba(nodos []rpctimeout.HostPort) {
	cliente := cltraft.NuevoCliente(nodos)

	for i := 1; i <= numOperaciones; i++ {
		op := raft.TipoOperacion{
			Operacion: "escribir",
			Clave:     fmt.Sprintf("clave-%d", i),
			Valor:     fmt.Sprintf("val-%d", i),
		}
		indice, mandato, valor, ok := cliente.SometerOperacion(op)
		fmt.Printf("escribir %s=%s -> índice %d, mandato %d, devuelve %q, ok %v\n",
			op.Clave, op.Valor, indice, mandato, valor, ok)
		if !ok {
			fallo("no se ha podido comprometer la escritura de " + op.Clave)
		}
	}

	for i := 1; i <= numOperaciones; i++ {
		op := raft.TipoOperacion{
			Operacion: "leer",
			Clave:     fmt.Sprintf("clave-%d", i),
			Valor:     "",
		}
		esperado := fmt.Sprintf("val-%d", i)
		indice, mandato, valor, ok := cliente.SometerOperacion(op)
		fmt.Printf("leer %s -> índice %d, mandato %d, devuelve %q, ok %v\n",
			op.Clave, indice, mandato, valor, ok)
		if !ok {
			fallo("no se ha podido comprometer la lectura de " + op.Clave)
		}
		if valor != esperado {
			fallo(fmt.Sprintf("%s vale %q, esperado %q", op.Clave, valor, esperado))
		}
	}

	fmt.Println("PRUEBA SUPERADA")
}

// estado muestra, para cada réplica, su estado de Raft y su máquina de
// estados. Una réplica que no responde se marca como CAÍDA y se sigue con
// las demás (durante la validación habrá réplicas caídas a propósito).
func estado(nodos []rpctimeout.HostPort) {
	for i, nodo := range nodos {
		var e raft.EstadoRemoto
		err := nodo.CallTimeout("NodoRaft.ObtenerEstadoNodo", raft.Vacio{},
			&e, timeout)
		if err != nil {
			fmt.Printf("nodo %d (%s): CAÍDO (%v)\n", i, nodo, err)
			continue
		}

		var d raft.RespuestaGetDatos
		err = nodo.CallTimeout("MaquinaEstados.GetDatos", raft.Vacio{},
			&d, timeout)
		if err != nil {
			fmt.Printf("nodo %d (%s): CAÍDO (%v)\n", i, nodo, err)
			continue
		}

		rol := "seguidor"
		if e.EsLider {
			rol = "LÍDER"
		}
		// len(e.Log)-1 porque Log[0] es una entrada ficticia
		fmt.Printf("nodo %d (%s): %s, mandato %d, commit %d, "+
			"entradas log %d, aplicado %d\n",
			i, nodo, rol, e.Mandato, e.CommitIndex, len(e.Log)-1,
			d.UltimoAplicado)
		fmt.Printf("    log:   %v\n", e.Log[1:])
		fmt.Printf("    datos: %v\n", d.Datos)
	}
}

// fallo imprime el motivo y termina con código 1 (así "kubectl exec" y los
// scripts pueden saber que la prueba no ha pasado).
func fallo(motivo string) {
	fmt.Println("FALLO:", motivo)
	os.Exit(1)
}

func uso() {
	fmt.Println("Uso: cltraft <prueba | estado> <nodo0> <nodo1> ... <nodoN-1>")
	fmt.Println("  prueba: 3 escrituras + 3 lecturas, comprobando los valores")
	fmt.Println("  estado: líder, mandato, commit, log y mapa de cada réplica")
	fmt.Println("Nodos en Kubernetes: raft-0.raft-service.default.svc.cluster.local:6000 ...")
	fmt.Println("Nodos en local:      127.0.0.1:29070 127.0.0.1:29071 127.0.0.1:29072")
	os.Exit(1)
}

// main
//
// En Kubernetes el Pod del cliente se queda vivo sin hacer nada (con sleep) y
// se entra con kubectl exec para lanzar "cltraft prueba" o "cltraft estado"
// cuando haga falta: antes de tumbar el líder, después, etc. Así un solo Pod
// sirve para toda la validación.
func main() {
	if len(os.Args) < 3 {
		uso()
	}
	modo := os.Args[1]
	nodos := rpctimeout.StringArrayToHostPortArray(os.Args[2:])

	switch modo {
	case "prueba":
		prueba(nodos)
	case "estado":
		estado(nodos)
	default:
		uso()
	}
}
