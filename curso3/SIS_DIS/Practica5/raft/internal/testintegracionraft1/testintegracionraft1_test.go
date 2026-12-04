package testintegracionraft1

import (
	"fmt"
	"raft/internal/comun/check"
	"sync"

	//"log"
	//"crypto/rand"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"raft/internal/comun/rpctimeout"
	"raft/internal/despliegue"
	"raft/internal/raft"
)

const (
	//hosts
	MAQUINA1 = "127.0.0.1"
	MAQUINA2 = "127.0.0.1"
	MAQUINA3 = "127.0.0.1"

	//puertos
	PUERTOREPLICA1 = "29070"
	PUERTOREPLICA2 = "29071"
	PUERTOREPLICA3 = "29072"

	//nodos replicas
	REPLICA1 = MAQUINA1 + ":" + PUERTOREPLICA1
	REPLICA2 = MAQUINA2 + ":" + PUERTOREPLICA2
	REPLICA3 = MAQUINA3 + ":" + PUERTOREPLICA3

	// paquete main de ejecutables relativos a PATH previo
	EXECREPLICA = "cmd/srvraft/main.go"

	// comandos completo a ejecutar en máquinas remota con ssh. Ejemplo :
	// 				cd $HOME/raft; go run cmd/srvraft/main.go 127.0.0.1:29001

	// Ubicar, en esta constante, nombre de fichero de vuestra clave privada local
	// emparejada con la clave pública en authorized_keys de máquinas remotas

	PRIVKEYFILE = "id_ed25519"
)

// PATH de los ejecutables de modulo golang de servicio Raft
var PATH string = filepath.Join(os.Getenv("HOME"), "tmp", "p5", "raft")

// go run cmd/srvraft/main.go 0 127.0.0.1:29001 127.0.0.1:29002 127.0.0.1:29003
var EXECREPLICACMD string = "cd " + PATH + "; go run " + EXECREPLICA

// TEST primer rango
func TestPrimerasPruebas(t *testing.T) { // (m *testing.M) {
	// <setup code>
	// Crear canal de resultados de ejecuciones ssh en maquinas remotas
	cfg := makeCfgDespliegue(t,
		3,
		[]string{REPLICA1, REPLICA2, REPLICA3},
		[]bool{true, true, true})

	// tear down code
	// eliminar procesos en máquinas remotas
	defer cfg.stop()

	// Run test sequence

	// Test1 : No debería haber ningun primario, si SV no ha recibido aún latidos
	t.Run("T1:soloArranqueYparada",
		func(t *testing.T) { cfg.soloArranqueYparadaTest1(t) })

	// Test2 : No debería haber ningun primario, si SV no ha recibido aún latidos
	t.Run("T2:ElegirPrimerLider",
		func(t *testing.T) { cfg.elegirPrimerLiderTest2(t) })

	// Test3: tenemos el primer primario correcto
	t.Run("T3:FalloAnteriorElegirNuevoLider",
		func(t *testing.T) { cfg.falloAnteriorElegirNuevoLiderTest3(t) })

	// Test4: Tres operaciones comprometidas en configuración estable
	t.Run("T4:tresOperacionesComprometidasEstable",
		func(t *testing.T) { cfg.tresOperacionesComprometidasEstable(t) })
}

// TEST primer rango
func TestAcuerdosConFallos(t *testing.T) { // (m *testing.M) {
	// <setup code>
	// Crear canal de resultados de ejecuciones ssh en maquinas remotas
	cfg := makeCfgDespliegue(t,
		3,
		[]string{REPLICA1, REPLICA2, REPLICA3},
		[]bool{true, true, true})

	// tear down code
	// eliminar procesos en máquinas remotas
	defer cfg.stop()

	// Test5: Se consigue acuerdo a pesar de desconexiones de seguidor
	t.Run("T5:AcuerdoAPesarDeDesconexionesDeSeguidor ",
		func(t *testing.T) { cfg.AcuerdoApesarDeSeguidor(t) })

	t.Run("T6:SinAcuerdoPorFallos ",
		func(t *testing.T) { cfg.SinAcuerdoPorFallos(t) })

	t.Run("T7:SometerConcurrentementeOperaciones ",
		func(t *testing.T) { cfg.SometerConcurrentementeOperaciones(t) })

}

// TEST practica 5
func TestAcuerdosConFallosYLogs(t *testing.T) { // (m *testing.M) {
	// <setup code>
	// Crear canal de resultados de ejecuciones ssh en maquinas remotas
	cfg := makeCfgDespliegue(t,
		3,
		[]string{REPLICA1, REPLICA2, REPLICA3},
		[]bool{true, true, true})

	// tear down code
	// eliminar procesos en máquinas remotas
	defer cfg.stop()

	// Test8: igual que el test 5 pero revisar log y ultimo aplicado
	t.Run("T8:AcuerdoAPesarDeDesconexionesDeSeguidorYRevisarLog ",
		func(t *testing.T) { cfg.AcuerdoApesarDeSeguidorRevisarLog(t) })

}

// ---------------------------------------------------------------------
//
// Canal de resultados de ejecución de comandos ssh remotos
type canalResultados chan string

func (cr canalResultados) stop() {
	close(cr)

	// Leer las salidas obtenidos de los comandos ssh ejecutados
	for s := range cr {
		fmt.Println(s)
	}
}

// ---------------------------------------------------------------------
// Operativa en configuracion de despliegue y pruebas asociadas
type configDespliegue struct {
	t           *testing.T
	conectados  []bool
	numReplicas int
	nodosRaft   []rpctimeout.HostPort
	cr          canalResultados
}

// Crear una configuracion de despliegue
func makeCfgDespliegue(t *testing.T, n int, nodosraft []string,
	conectados []bool) *configDespliegue {
	cfg := &configDespliegue{}
	cfg.t = t
	cfg.conectados = conectados
	cfg.numReplicas = n
	cfg.nodosRaft = rpctimeout.StringArrayToHostPortArray(nodosraft)
	cfg.cr = make(canalResultados, 2000)

	return cfg
}

func (cfg *configDespliegue) stop() {
	//cfg.stopDistributedProcesses()

	time.Sleep(50 * time.Millisecond)

	cfg.cr.stop()
}

// --------------------------------------------------------------------------
// FUNCIONES DE SUBTESTS

// Test 1
// Se pone en marcha una replica ?? - 3 NODOS RAFT
func (cfg *configDespliegue) soloArranqueYparadaTest1(t *testing.T) {
	//t.Skip("SKIPPED soloArranqueYparadaTest1")

	fmt.Println(t.Name(), ".....................")

	cfg.t = t // Actualizar la estructura de datos de tests para errores

	// Poner en marcha replicas en remoto con un tiempo de espera incluido
	cfg.startDistributedProcesses()

	// Comprobar estado replica 0
	cfg.comprobarEstadoRemoto(0)

	// Comprobar estado replica 1
	cfg.comprobarEstadoRemoto(1)

	// Comprobar estado replica 2
	cfg.comprobarEstadoRemoto(2)

	// Parar réplicas almacenamiento en remoto
	cfg.stopDistributedProcesses()

	fmt.Println(".............", t.Name(), "Superado")
}

// Test 2
// Primer lider en marcha - 3 NODOS RAFT
func (cfg *configDespliegue) elegirPrimerLiderTest2(t *testing.T) {
	// t.Skip("SKIPPED ElegirPrimerLiderTest2")

	fmt.Println(t.Name(), ".....................")

	cfg.startDistributedProcesses()

	// Se ha elegido lider ?
	fmt.Printf("Probando lider en curso\n")
	cfg.pruebaUnLider(3)

	// Parar réplicas alamcenamiento en remoto
	cfg.stopDistributedProcesses() // Parametros

	fmt.Println(".............", t.Name(), "Superado")
}

// Test 3
// Fallo de un primer lider y reeleccion de uno nuevo - 3 NODOS RAFT
func (cfg *configDespliegue) falloAnteriorElegirNuevoLiderTest3(t *testing.T) {
	// t.Skip("SKIPPED FalloAnteriorElegirNuevoLiderTest3")

	fmt.Println(t.Name(), ".....................")

	cfg.startDistributedProcesses()

	fmt.Printf("Lider inicial\n")
	lider := cfg.pruebaUnLider(3)

	cfg.pararNodo(lider)
	time.Sleep(2500 * time.Millisecond)

	fmt.Printf("Comprobar nuevo lider\n")
	if nuevo := cfg.pruebaUnLider(3); nuevo == lider {
		t.Fatalf("el nuevo lider %d es el lider parado", nuevo)
	}

	// Parar réplicas almacenamiento en remoto
	cfg.stopDistributedProcesses() //parametros

	fmt.Println(".............", t.Name(), "Superado")
}

// Test 4
// 3 operaciones comprometidas con situacion estable y sin fallos - 3 NODOS RAFT
func (cfg *configDespliegue) tresOperacionesComprometidasEstable(t *testing.T) {
	// t.Skip("SKIPPED tresOperacionesComprometidasEstable")
	cfg.t = t
	cfg.startDistributedProcesses()
	defer cfg.stopDistributedProcesses() // Limpieza segura si falla un assert

	lider := cfg.pruebaUnLider(3)

	indice := -1
	for i := 0; i < 3; i++ {
		op := raft.TipoOperacion{
			Operacion: "escribir",
			Clave:     fmt.Sprintf("clave-%d", i),
			Valor:     fmt.Sprintf("val-%d", i),
		}
		res := cfg.someterOperacionRemota(lider, op)
		if !res.EsLider {
			t.Fatalf("el nodo %d ya no es líder", lider)
		}
		if i > 0 && res.IndiceRegistro != indice+1 {
			t.Fatalf("índice %d, esperado %d", res.IndiceRegistro, indice+1)
		}
		indice = res.IndiceRegistro
	}

	time.Sleep(500 * time.Millisecond)
	cfg.comprobarCommit(indice)

	fmt.Println(".............", t.Name(), "Superado")

}

// Test 5
// Se consigue acuerdo a pesar de desconexiones de seguidor -- 3 NODOS RAFT
func (cfg *configDespliegue) AcuerdoApesarDeSeguidor(t *testing.T) {
	cfg.t = t
	cfg.startDistributedProcesses()
	defer cfg.stopDistributedProcesses() // limpieza aunque falle un assert

	// Comprometer una entrada con los 3 nodos vivos
	lider := cfg.pruebaUnLider(3)
	ultimo := cfg.someterEntradas(lider, 0, 1)

	// Desconectar un seguidor (no el líder: así no hay reelección)
	seguidor := (lider + 1) % cfg.numReplicas
	cfg.pararNodo(seguidor)

	// Con 2 de 3 vivos sigue habiendo mayoría: varios acuerdos
	ultimo = cfg.someterEntradas(lider, ultimo, 3)
	time.Sleep(500 * time.Millisecond) // un latido propaga el commit
	cfg.comprobarCommit(ultimo)

	// Reconectar el seguidor y comprobar que se pone al día
	cfg.arrancarNodo(seguidor)
	ultimo = cfg.someterEntradas(lider, ultimo, 2)
	time.Sleep(1000 * time.Millisecond) // margen para el catch-up
	cfg.comprobarCommit(ultimo)         // ahora también incluye al reconectado

	fmt.Println(".............", t.Name(), "Superado")
}

// Test 6
// NO se consigue acuerdo al desconectarse mayoría de seguidores -- 3 NODOS RAFT
func (cfg *configDespliegue) SinAcuerdoPorFallos(t *testing.T) {
	cfg.t = t
	cfg.startDistributedProcesses()
	defer cfg.stopDistributedProcesses() // limpieza aunque falle un assert

	// Comprometer una entrada con los 3 nodos vivos
	lider := cfg.pruebaUnLider(3)
	comprometida := cfg.someterEntradas(lider, 0, 1)
	time.Sleep(500 * time.Millisecond)
	cfg.comprobarCommit(comprometida)

	// Desconectar los 2 seguidores: el líder se queda sin mayoría
	parados := cfg.pararSeguidores(lider)

	// El líder acepta entradas en su log, pero NO deben comprometerse:
	// el CommitIndex del líder se tiene que quedar donde estaba
	ultimo := cfg.someterEntradas(lider, comprometida, 3)
	time.Sleep(1000 * time.Millisecond)
	cfg.comprobarCommit(comprometida) // solo comprueba al líder (conectado)

	// Reconectar los 2 nodos: vuelven vacíos y el líder los pone al día,
	// con lo que las 3 entradas pendientes acaban comprometiéndose
	for _, i := range parados {
		cfg.arrancarNodo(i)
	}
	ultimo = cfg.someterEntradas(lider, ultimo, 2)
	time.Sleep(1500 * time.Millisecond)
	cfg.comprobarCommit(ultimo)

	fmt.Println(".............", t.Name(), "Superado")
}

// Test 7
// Se somete 5 operaciones de forma concurrente -- 3 NODOS RAFT
func (cfg *configDespliegue) SometerConcurrentementeOperaciones(t *testing.T) {
	cfg.t = t
	cfg.startDistributedProcesses()
	defer cfg.stopDistributedProcesses() // limpieza aunque falle un assert

	// pruebaUnLider ya reintenta hasta que la ejecución se estabiliza
	lider := cfg.pruebaUnLider(3)

	// Una operación secuencial primero, para partir de un log no vacío
	ultimo := cfg.someterEntradas(lider, 0, 1)

	// 5 operaciones a la vez: deben ocupar los índices ultimo+1..ultimo+5
	resultados := cfg.someterConcurrentes(lider, 5)
	cfg.comprobarIndicesDistintos(resultados, ultimo)
	ultimo += 5

	// Tras un latido, todos los nodos deben tener el mismo commit y mandato
	time.Sleep(1000 * time.Millisecond)
	cfg.comprobarCommit(ultimo)
	cfg.comprobarMismoMandato()

	fmt.Println(".............", t.Name(), "Superado")
}

// Test 8
func (cfg *configDespliegue) AcuerdoApesarDeSeguidorRevisarLog(t *testing.T) {
	cfg.t = t
	cfg.startDistributedProcesses()
	defer cfg.stopDistributedProcesses() // limpieza aunque falle un assert

	// Comprometer una entrada con los 3 nodos vivos
	lider := cfg.pruebaUnLider(3)
	ultimo := cfg.someterEntradas(lider, 0, 1)

	// Desconectar un seguidor (no el líder: así no hay reelección)
	seguidor := (lider + 1) % cfg.numReplicas
	cfg.pararNodo(seguidor)

	// Con 2 de 3 vivos sigue habiendo mayoría: varios acuerdos
	ultimo = cfg.someterEntradas(lider, ultimo, 3)
	time.Sleep(500 * time.Millisecond) // un latido propaga el commit
	cfg.comprobarCommit(ultimo)

	// Reconectar el seguidor y comprobar que se pone al día
	cfg.arrancarNodo(seguidor)
	ultimo = cfg.someterEntradas(lider, ultimo, 2)
	time.Sleep(1000 * time.Millisecond) // margen para el catch-up
	cfg.comprobarCommit(ultimo)         // ahora también incluye al reconectado

	// El reconectado volvió vacío: debe tener el mismo log y el mismo mapa
	cfg.comprobarEstadoIgual(ultimo)

	fmt.Println(".............", t.Name(), "Superado")
}

// --------------------------------------------------------------------------
// FUNCIONES DE APOYO

// Somete una operación al nodo i y devuelve el resultado
func (cfg *configDespliegue) someterOperacionRemota(i int,
	op raft.TipoOperacion) raft.ResultadoRemoto {
	var reply raft.ResultadoRemoto

	err := cfg.nodosRaft[i].CallTimeout("NodoRaft.SometerOperacionRaft",
		op, &reply, 200*time.Millisecond)
	check.CheckError(err, "Error en llamada RPC SometerOperacionRaft")

	return reply
}

// Devuelve el estado completo (incluido CommitIndex) del nodo i
func (cfg *configDespliegue) estadoRemoto(i int) raft.EstadoRemoto {
	var reply raft.EstadoRemoto

	err := cfg.nodosRaft[i].CallTimeout("NodoRaft.ObtenerEstadoNodo",
		raft.Vacio{}, &reply, 200*time.Millisecond)
	check.CheckError(err, "Error en llamada RPC ObtenerEstadoNodo")

	return reply
}

// Comprueba que todos los nodos conectados han comprometido hasta indice
func (cfg *configDespliegue) comprobarCommit(indice int) {
	for i := 0; i < cfg.numReplicas; i++ {
		if !cfg.conectados[i] {
			continue // un nodo parado no puede responder al RPC
		}
		e := cfg.estadoRemoto(i)
		fmt.Println("nodo", i, "lider:", e.EsLider, "commit:", e.CommitIndex)
		if e.CommitIndex != indice {
			cfg.t.Fatalf("nodo %d: CommitIndex %d, esperado %d",
				i, e.CommitIndex, indice)
		}
	}
}

// Devuelve el mapa clave/valor y el último índice aplicado por la máquina
// de estados del nodo i
func (cfg *configDespliegue) datosRemotos(i int) raft.RespuestaGetDatos {
	var reply raft.RespuestaGetDatos

	err := cfg.nodosRaft[i].CallTimeout("MaquinaEstados.GetDatos",
		raft.Vacio{}, &reply, 200*time.Millisecond)
	check.CheckError(err, "Error en llamada RPC GetDatos")

	return reply
}

// esperarAplicado espera (máximo 3 s) a que la máquina de estados de cada
// nodo conectado haya aplicado hasta indice. Sin esta espera, una réplica
// recién recuperada podría estar aún aplicando y el test fallaría sin que
// haya ningún error.
func (cfg *configDespliegue) esperarAplicado(indice int) {
	limite := time.Now().Add(3 * time.Second)
	for i := 0; i < cfg.numReplicas; i++ {
		if !cfg.conectados[i] {
			continue
		}
		for cfg.datosRemotos(i).UltimoAplicado < indice {
			if time.Now().After(limite) {
				cfg.t.Fatalf("nodo %d: no ha aplicado hasta %d", i, indice)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// comprobarEstadoIgual comprueba la restitución completa de estado:
//   - todos los nodos conectados tienen el mismo log hasta ultimo (las
//     entradas no comprometidas pueden diferir, y eso es correcto)
//   - la máquina de estados de todos tiene exactamente las claves escritas
//     por someterEntradas
func (cfg *configDespliegue) comprobarEstadoIgual(ultimo int) {
	cfg.esperarAplicado(ultimo)

	esperado := make(map[string]string)
	for k := 1; k <= ultimo; k++ {
		esperado[fmt.Sprintf("clave-%d", k)] = fmt.Sprintf("val-%d", k)
	}

	var logRef []raft.Entrada // log del primer nodo, para comparar con el resto
	ref := -1
	for i := 0; i < cfg.numReplicas; i++ {
		if !cfg.conectados[i] {
			continue
		}
		e := cfg.estadoRemoto(i)
		d := cfg.datosRemotos(i)
		fmt.Println("nodo", i, "commit:", e.CommitIndex,
			"aplicado:", d.UltimoAplicado, "entradas log:", len(e.Log)-1,
			"datos:", d.Datos)

		if len(e.Log) <= ultimo { // Log[0] es ficticia
			cfg.t.Fatalf("nodo %d: log con %d entradas, esperadas %d",
				i, len(e.Log)-1, ultimo)
		}
		if ref == -1 {
			ref, logRef = i, e.Log
		} else {
			for k := 1; k <= ultimo; k++ {
				// Entrada solo tiene int y string: se compara con ==
				if e.Log[k] != logRef[k] {
					cfg.t.Fatalf("entrada %d distinta: nodo %d %v, nodo %d %v",
						k, i, e.Log[k], ref, logRef[k])
				}
			}
		}
		cfg.comprobarMapa(i, d.Datos, esperado)
	}
}

// comprobarMapa verifica que el mapa del nodo i es igual al esperado
// (los mapas no se pueden comparar con ==)
func (cfg *configDespliegue) comprobarMapa(i int, datos,
	esperado map[string]string) {
	if len(datos) != len(esperado) {
		cfg.t.Fatalf("nodo %d: %d claves, esperadas %d",
			i, len(datos), len(esperado))
	}
	for clave, valor := range esperado {
		if datos[clave] != valor {
			cfg.t.Fatalf("nodo %d: %s=%q, esperado %q",
				i, clave, datos[clave], valor)
		}
	}
}

// Comprobar que hay un solo lider
// probar varias veces si se necesitan reelecciones
func (cfg *configDespliegue) pruebaUnLider(numreplicas int) int {
	for iters := 0; iters < 10; iters++ {
		time.Sleep(500 * time.Millisecond)
		mapaLideres := make(map[int][]int)
		for i := 0; i < numreplicas; i++ {
			if cfg.conectados[i] {
				if _, mandato, eslider, _ := cfg.obtenerEstadoRemoto(i); eslider {
					mapaLideres[mandato] = append(mapaLideres[mandato], i)
				}
			}
		}

		ultimoMandatoConLider := -1
		for mandato, lideres := range mapaLideres {
			if len(lideres) > 1 {
				cfg.t.Fatalf("mandato %d tiene %d (>1) lideres",
					mandato, len(lideres))
			}
			if mandato > ultimoMandatoConLider {
				ultimoMandatoConLider = mandato
			}
		}

		if len(mapaLideres) != 0 {

			return mapaLideres[ultimoMandatoConLider][0] // Termina

		}
	}
	cfg.t.Fatalf("un lider esperado, ninguno obtenido")

	return -1 // Termina
}

func (cfg *configDespliegue) obtenerEstadoRemoto(
	indiceNodo int) (int, int, bool, int) {
	var reply raft.EstadoRemoto
	err := cfg.nodosRaft[indiceNodo].CallTimeout("NodoRaft.ObtenerEstadoNodo",
		raft.Vacio{}, &reply, 200*time.Millisecond)
	check.CheckError(err, "Error en llamada RPC ObtenerEstadoRemoto")

	return reply.IdNodo, reply.Mandato, reply.EsLider, reply.IdLider
}

// start  gestor de vistas; mapa de replicas y maquinas donde ubicarlos;
// y lista clientes (host:puerto)
func (cfg *configDespliegue) startDistributedProcesses() {
	cfg.t.Log("Before starting following distributed processes: ", cfg.nodosRaft)

	// Poner todos los conectados a true
	for i := range cfg.conectados {
		cfg.conectados[i] = true
	}
	for i, endPoint := range cfg.nodosRaft {
		despliegue.ExecMutipleHosts(EXECREPLICACMD+
			" "+strconv.Itoa(i)+" "+
			rpctimeout.HostPortArrayToString(cfg.nodosRaft),
			[]string{endPoint.Host()}, cfg.cr, PRIVKEYFILE)

		// dar tiempo para se establezcan las replicas
		//time.Sleep(2000 * time.Millisecond)
	}

	// aproximadamente 500 ms para cada arranque por ssh en portatil
	time.Sleep(2000 * time.Millisecond)
}

// Para el nodo i remotamente y lo marca como desconectado
func (cfg *configDespliegue) pararNodo(i int) {
	var reply raft.Vacio

	err := cfg.nodosRaft[i].CallTimeout("NodoRaft.ParaNodo",
		raft.Vacio{}, &reply, 200*time.Millisecond)
	check.CheckError(err, "Error en llamada RPC Para nodo")
	cfg.conectados[i] = false
}

func (cfg *configDespliegue) stopDistributedProcesses() {
	for i := range cfg.nodosRaft {
		if cfg.conectados[i] {
			cfg.pararNodo(i)
		}
	}
}

// Comprobar estado remoto de un nodo con respecto a un estado prefijado
func (cfg *configDespliegue) comprobarEstadoRemoto(idNodoDeseado int) {
	idNodo, _, _, _ := cfg.obtenerEstadoRemoto(idNodoDeseado)

	//cfg.t.Log("Estado replica 0: ", idNodo, mandato, esLider, idLider, "\n")

	if idNodo != idNodoDeseado {
		cfg.t.Fatalf("Estado incorrecto en replica %d en subtest %s",
			idNodoDeseado, cfg.t.Name())
	}

}

// arrancarNodo relanza el proceso del nodo i (previamente parado) y
// lo marca como conectado. El nodo vuelve con el estado vacío, porque
// el log está solo en RAM: el líder tendrá que ponerlo al día.
func (cfg *configDespliegue) arrancarNodo(i int) {
	despliegue.ExecMutipleHosts(EXECREPLICACMD+
		" "+strconv.Itoa(i)+" "+
		rpctimeout.HostPortArrayToString(cfg.nodosRaft),
		[]string{cfg.nodosRaft[i].Host()}, cfg.cr, PRIVKEYFILE)
	cfg.conectados[i] = true
	// tiempo de compilación/arranque de "go run" por ssh
	time.Sleep(2000 * time.Millisecond)
}

// someterEntradas somete n operaciones al líder, una detrás de otra, y
// comprueba que los índices son consecutivos a partir de ultimo.
// Devuelve el índice de la última entrada.
func (cfg *configDespliegue) someterEntradas(lider, ultimo, n int) int {
	for i := 0; i < n; i++ {
		op := raft.TipoOperacion{
			Operacion: "escribir",
			Clave:     fmt.Sprintf("clave-%d", ultimo+1),
			Valor:     fmt.Sprintf("val-%d", ultimo+1),
		}
		res := cfg.someterOperacionRemota(lider, op)
		if !res.EsLider {
			cfg.t.Fatalf("el nodo %d ya no es líder", lider)
		}
		if res.IndiceRegistro != ultimo+1 {
			cfg.t.Fatalf("índice %d, esperado %d",
				res.IndiceRegistro, ultimo+1)
		}
		ultimo = res.IndiceRegistro
	}
	return ultimo
}

// pararSeguidores para todos los nodos menos el líder y devuelve los
// índices de los nodos parados (para poder reconectarlos después).
func (cfg *configDespliegue) pararSeguidores(lider int) []int {
	var parados []int
	for i := 0; i < cfg.numReplicas; i++ {
		if i != lider {
			cfg.pararNodo(i)
			parados = append(parados, i)
		}
	}
	return parados
}

// someterConcurrentes lanza n goroutinas, cada una somete una operación
// al líder a la vez, y devuelve los resultados en orden de goroutina.
// Las goroutinas no tocan cfg.t: cada una escribe solo en su posición
// del slice (sin carreras) y los errores se miran al terminar.
func (cfg *configDespliegue) someterConcurrentes(lider,
	n int) []raft.ResultadoRemoto {
	// donde la goroutina i dejará su respuesta y su posible error.
	resultados := make([]raft.ResultadoRemoto, n)
	errores := make([]error, n)
	// contador que permite esperar a que termine un grupo de goroutinas
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		// crear una goroutina por bucle
		go func(i int) {
			defer wg.Done()
			// mandan una operacion
			op := raft.TipoOperacion{
				Operacion: "escribir",
				Clave:     fmt.Sprintf("conc-%d", i),
				Valor:     fmt.Sprintf("val-%d", i),
			}
			errores[i] = cfg.nodosRaft[lider].CallTimeout(
				"NodoRaft.SometerOperacionRaft", op, &resultados[i],
				200*time.Millisecond)
		}(i)
	}
	wg.Wait() // aquí ya han terminado todas
	for i, err := range errores {
		if err != nil {
			cfg.t.Fatalf("operación concurrente %d: %v", i, err)
		}
	}
	return resultados
}

// comprobarIndicesDistintos verifica que las n operaciones ocuparon n
// entradas distintas, todas dentro de (ultimo, ultimo+n].
func (cfg *configDespliegue) comprobarIndicesDistintos(
	resultados []raft.ResultadoRemoto, ultimo int) {
	vistos := make(map[int]bool)
	// recorre las respuestas
	for i, res := range resultados {
		// nodo respondió que ya no era líder
		if !res.EsLider {
			cfg.t.Fatalf("operación %d: el nodo ya no es líder", i)
		}
		ind := res.IndiceRegistro
		// el índice está fuera del rango esperado
		// ese índice ya lo devolvió otra operación
		if ind <= ultimo || ind > ultimo+len(resultados) || vistos[ind] {
			cfg.t.Fatalf("operación %d: índice %d repetido o fuera de rango",
				i, ind)
		}
		vistos[ind] = true
	}
}

// comprobarMismoMandato verifica que todos los nodos conectados están
// en el mismo mandato (no ha habido elecciones por el camino).
func (cfg *configDespliegue) comprobarMismoMandato() {
	mandato := -1
	for i := 0; i < cfg.numReplicas; i++ {
		if !cfg.conectados[i] {
			continue
		}
		m := cfg.estadoRemoto(i).Mandato
		if mandato != -1 && m != mandato {
			cfg.t.Fatalf("nodo %d en mandato %d, otros en %d", i, m, mandato)
		}
		mandato = m
	}
}
