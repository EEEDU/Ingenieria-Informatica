// Escribir vuestro código de funcionalidad Raft en este fichero
//

package raft

//
// API
// ===
// Este es el API que vuestra implementación debe exportar
//
// nodoRaft = NuevoNodo(...)
//   Crear un nuevo servidor del grupo de elección.
//
// nodoRaft.Para()
//   Solicitar la parado de un servidor
//
// nodo.ObtenerEstado() (yo, mandato, esLider)
//   Solicitar a un nodo de elección por "yo", su mandato en curso,
//   y si piensa que es el msmo el lider
//
// nodoRaft.SometerOperacion(operacion interface()) (indice, mandato, esLider)

// type AplicaOperacion

import (
	"fmt"
	"io/ioutil"
	"log"
	"math/rand"
	"os"

	//"crypto/rand"
	"sync"
	"time"

	//"net/rpc"

	"raft/internal/comun/rpctimeout"
)

const (
	// Constante para fijar valor entero no inicializado
	IntNOINICIALIZADO = -1

	//  false deshabilita por completo los logs de depuracion
	// Aseguraros de poner kEnableDebugLogs a false antes de la entrega
	kEnableDebugLogs = false

	// Poner a true para logear a stdout en lugar de a fichero
	kLogToStdout = true

	// Cambiar esto para salida de logs en un directorio diferente
	kLogOutputDir = "./logs_raft/"

	// Espera minima para escuchar un latido
	esperaMinimaEleccion = 150

	// tiempo de RCP
	timeoutRPC = 100 * time.Millisecond

	// máx. 20 latidos por segundo
	periodoLatido = 50 * time.Millisecond
)

// Enum de tipo Rol, para saber en que estado se encuentra el nodo
type Rol int

const (
	Seguidor  Rol = iota // 0
	Candidato            // 1
	Lider                // 2
)

type TipoOperacion struct {
	Operacion string // La operaciones posibles son "leer" y "escribir"
	Clave     string
	Valor     string // en el caso de la lectura Valor = ""
}

// A medida que el nodo Raft conoce las operaciones de las  entradas de registro
// comprometidas, envía un AplicaOperacion, con cada una de ellas, al canal
// "canalAplicar" (funcion NuevoNodo) de la maquina de estados
type AplicaOperacion struct {
	Indice    int // en la entrada de registro
	Operacion TipoOperacion
}

// Información de cada entrada del registro de operaciones (logs)
// se guarda la orden y el mandato en que el líder la recibió
type Entrada struct {
	Mandato   int
	Operacion TipoOperacion
}

// RespuestaResultado es la respuesta de la máquina de estados a la
// consulta del resultado de una entrada del log.
type RespuestaResultado struct {
	Listo bool   // false si la entrada aún no se ha aplicado
	Valor string // valor devuelto por la operación
}

// RespuestaGetDatos es la respuesta de la máquina de estados a la
// consulta de los datos almacenados.
type RespuestaGetDatos struct {
	Datos          map[string]string // Almacen de maquina de estados
	UltimoAplicado int               // Ultimo indice aplicado
}

// Tipo de dato Go que representa un solo nodo (réplica) de raft
type NodoRaft struct {
	Mux sync.Mutex // Mutex para proteger acceso a estado compartido

	// Host:Port de todos los nodos (réplicas) Raft, en mismo orden
	Nodos   []rpctimeout.HostPort
	Yo      int // indice de este nodos en campo array "nodos"
	IdLider int
	// Utilización opcional de este logger para depuración
	// Cada nodo Raft tiene su propio registro de trazas (logs)
	Logger *log.Logger

	EstadoRol      Rol       // Rol en el que se encuentra
	ReiniciarTimer chan bool // lo usan los manejadores RPC para reiniciar el timer

	// mirar figura 2 para descripción del estado que debe mantenre un nodo Raft

	// Estado perisistente
	CurrentTerm int       // mandato mas alto que nodo ha visto
	VotedFor    int       // a quien voto en el mandato actual
	Log         []Entrada // lista de operaciones. entrada guarda la orden y el mandato

	// Estado volatil (todos)
	CommitIndex int // hasta que posicion de logs e sabe qeu esta repliccado
	LastApplied int // hasta que posición se ha aplicado la maquina de estados

	// Estado volatil (lider)
	NextIndex  []int // para cada replica, siguiente posicion del log que le toca enviar
	MatchIndex []int // para cada replica, hata que posicion del log sabemos que tiene replicada con el server.

	CanalAplicar chan AplicaOperacion

	CondCommit *sync.Cond // Mutex que se puede dormir, para evitar time sleep en aplicarComprometidas()

}

// Creacion de un nuevo nodo de eleccion
//
// Tabla de <Direccion IP:puerto> de cada nodo incluido a si mismo.
//
// <Direccion IP:puerto> de este nodo esta en nodos[yo]
//
// Todos los arrays nodos[] de los nodos tienen el mismo orden

// canalAplicar es un canal donde, en la practica 5, se recogerán las
// operaciones a aplicar a la máquina de estados. Se puede asumir que
// este canal se consumira de forma continúa.
//
// NuevoNodo() debe devolver resultado rápido, por lo que se deberían
// poner en marcha Gorutinas para trabajos de larga duracion
func NuevoNodo(nodos []rpctimeout.HostPort, yo int,
	canalAplicarOperacion chan AplicaOperacion) *NodoRaft {
	nr := &NodoRaft{}
	nr.Nodos = nodos
	nr.Yo = yo
	nr.IdLider = -1

	// configuración del logger de depuración
	if kEnableDebugLogs {
		nombreNodo := nodos[yo].Host() + "_" + nodos[yo].Port()
		logPrefix := fmt.Sprintf("%s", nombreNodo)

		fmt.Println("LogPrefix: ", logPrefix)

		if kLogToStdout {
			nr.Logger = log.New(os.Stdout, nombreNodo+" -->> ",
				log.Lmicroseconds|log.Lshortfile)
		} else {
			err := os.MkdirAll(kLogOutputDir, os.ModePerm)
			if err != nil {
				panic(err.Error())
			}
			logOutputFile, err := os.OpenFile(fmt.Sprintf("%s/%s.txt",
				kLogOutputDir, logPrefix), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0755)
			if err != nil {
				panic(err.Error())
			}
			nr.Logger = log.New(logOutputFile,
				logPrefix+" -> ", log.Lmicroseconds|log.Lshortfile)
		}
		nr.Logger.Println("logger initialized")
	} else {
		nr.Logger = log.New(ioutil.Discard, "", 0)
	}

	// Añadir codigo de inicialización
	// nr.EstadoRol por defecto es Seguidor
	// nr.CurrentTerm por defecto es 0
	nr.VotedFor = IntNOINICIALIZADO
	nr.Log = []Entrada{{Mandato: 0}} // entrada ficticia Así, cuando el primer líder mande AppendEntries con prevLogIndex = 0 y prevLogTerm = 0, la comprobación de la regla 2 coincide sin tratar ningún caso especial.
	// nr.CommitIndex por defecto es 0
	// nr.LastApplied por defecto es 0
	// nr.NextIndex se creara cuando sea lider
	// nr.MatchIndex se creara cuano sea lider
	nr.CondCommit = sync.NewCond(&nr.Mux)

	// canales
	nr.ReiniciarTimer = make(chan bool, 1)
	nr.CanalAplicar = canalAplicarOperacion

	go nr.gestionarRol()

	go nr.aplicarComprometidas()

	return nr
}

// aplicarComprometidas
// traslada a la máquina de estados las entradas
// comprometidas del registro. Se ejecuta en su propia goroutina durante toda
// la vida del nodo, de modo que aplicar queda separado de replicar.
//
// Duerme en CondCommit mientras LastApplied >= CommitIndex; la despiertan
// actualizarCommit (líder) y AppendEntries (seguidor) al avanzar CommitIndex.
// Con el mutex cogido recoge, en orden, las entradas entre LastApplied y
// CommitIndex. Lo suelta y solo entonces las envía a CanalAplicar, para
// que un consumidor lento no bloquee los RPC ni los latidos.
func (nr *NodoRaft) aplicarComprometidas() {
	for {
		nr.Mux.Lock()
		// Si no hay nada pendiente suelta el mutex y duerme
		for nr.LastApplied >= nr.CommitIndex {
			nr.CondCommit.Wait()
		}
		var pendientes []AplicaOperacion
		// Recoger todas las operciones pendientes
		for nr.LastApplied < nr.CommitIndex {
			nr.LastApplied++
			pendientes = append(pendientes, AplicaOperacion{
				Indice:    nr.LastApplied,
				Operacion: nr.Log[nr.LastApplied].Operacion})
		}
		nr.Mux.Unlock()
		for _, op := range pendientes {
			nr.CanalAplicar <- op
		}
	}
}

// Goroutina que gestiona el rol
// Bucle infinito que dice que hacer segun el rol
func (nr *NodoRaft) gestionarRol() {
	for {
		// leer el rol con el mutex (por si acaso algunta otra gorotina esta escribiendo el rol)
		nr.Mux.Lock()
		rol := nr.EstadoRol
		nr.Mux.Unlock()
		// según el rol, llamar a la función correspondiente
		switch rol {
		case Seguidor:
			nr.gestionarSeguidor()
		case Candidato:
			nr.gestionarCandidato()
		case Lider:
			nr.gestionarLider()
		default:
			nr.Logger.Panicf("rol desconocido: %d", rol) // escribe mensaje y hace panic
		}
	}
}

func esperaEleccion() time.Duration {
	return time.Duration(esperaMinimaEleccion+rand.Intn(150)) * time.Millisecond
}

func (nr *NodoRaft) cambiarRol(nuevoRol Rol) {
	nr.Mux.Lock()
	nr.EstadoRol = nuevoRol
	nr.Mux.Unlock()
}

func (nr *NodoRaft) pasarASeguidor(mandato int) {
	nr.Mux.Lock()
	defer nr.Mux.Unlock()
	if mandato > nr.CurrentTerm {
		nr.EstadoRol = Seguidor
		nr.CurrentTerm = mandato
		nr.VotedFor = IntNOINICIALIZADO
		nr.Logger.Printf("%d pasa a seguidor en el mandato %d", nr.Yo, nr.CurrentTerm)
	}
}

func (nr *NodoRaft) hacerseLider(mandato int) {
	nr.Mux.Lock()
	defer nr.Mux.Unlock()

	if nr.EstadoRol == Candidato && nr.CurrentTerm == mandato {
		nr.EstadoRol = Lider
		nr.IdLider = nr.Yo
		nr.NextIndex = make([]int, len(nr.Nodos))  // el siguiente índice del log que el líder cree que tiene que enviar al nodo i
		nr.MatchIndex = make([]int, len(nr.Nodos)) // hasta qué índice sabe el líder con certeza que el nodo i tiene replicado
		for posicion := range nr.NextIndex {
			nr.NextIndex[posicion] = len(nr.Log)
		}
		nr.Logger.Printf("%d Se convierte en lideren mandato %d", nr.Yo, nr.CurrentTerm)
	}
}

// Realiza las tareas del seguidor.
// espera hasta recibir latido o dar voto
// Si pasa election timeout y no hace ninguna, pasa a se candidato
func (nr *NodoRaft) gestionarSeguidor() {
	// El lider manda 20 latidos por seg (50 ms), la espera es aleatoria 150ms mayor que la espera minima
	timer := time.NewTimer(esperaEleccion())
	defer timer.Stop()
	select {
	case <-nr.ReiniciarTimer: // recibe latido o concede un voto
		return
	case <-timer.C:
		nr.cambiarRol(Candidato)
	}
}

// Realizar las tareas de candidato.
// incia eleccion
//
//		Si gana, pasa a lider
//	 	Si recibe latido de lider, pasa a seguidr
//	 	Si timeout sin resultado, inicia una nueva elección
func (nr *NodoRaft) gestionarCandidato() {
	timerEleccion := time.NewTimer(esperaEleccion()) // Inicia el timer de eleccion
	defer timerEleccion.Stop()
	respuestasPeticiones := make(chan RespuestaPeticionVoto, len(nr.Nodos)-1)
	args := nr.inicarlEleccion()
	nr.bucleEnviarPeticionVoto(args, respuestasPeticiones)
	nr.esperarVotos(respuestasPeticiones, timerEleccion, args.Term)
}

func (nr *NodoRaft) bucleEnviarPeticionVoto(args *ArgsPeticionVoto,
	respuestasPeticiones chan<- RespuestaPeticionVoto) {
	for indice := range nr.Nodos {
		if indice != nr.Yo {
			go func(destino int) {
				reply := &RespuestaPeticionVoto{}
				// enviarPeticionVoto devuelve true si no ha habido error
				if nr.enviarPeticionVoto(destino, args, reply) {
					respuestasPeticiones <- *reply
				}
			}(indice)
		}
	}
}

func (nr *NodoRaft) inicarlEleccion() *ArgsPeticionVoto {
	nr.Mux.Lock()
	nr.CurrentTerm++    // Incrementa currentTerm
	nr.VotedFor = nr.Yo // Se vota a si mismo

	// Enviar peticion de voto al resto de servidores
	mandato := nr.CurrentTerm
	nr.Logger.Printf("Iniciando elección con mandato: %d", mandato)

	indiceUltimo := len(nr.Log) - 1
	ultmoLog := nr.Log[indiceUltimo]
	nr.Mux.Unlock()
	args := &ArgsPeticionVoto{mandato, nr.Yo, indiceUltimo, ultmoLog.Mandato}
	return args
}

func (nr *NodoRaft) esperarVotos(respuestas <-chan RespuestaPeticionVoto,
	timer *time.Timer, mandato int) {
	votos := 1
	mayoria := len(nr.Nodos)/2 + 1
	for {
		select {
		case resp := <-respuestas:
			if resp.Term > mandato {
				// si resp.Term > mandato pasar a seguidor
				nr.pasarASeguidor(resp.Term)
				return
			}
			if resp.VoteGranted {
				// si resp.VoteGranted incrementar votos
				votos++
			}
			if votos >= mayoria {
				// si  votos >= mayoria hacerseLider(mandato)
				nr.hacerseLider(mandato)
				return
			}
		case <-nr.ReiniciarTimer:
			return
		case <-timer.C:
			return
		}
	}
}

// Realiza las tareas del lider.
// Mandata latidos periodicamente al resto
func (nr *NodoRaft) gestionarLider() {
	timer := time.NewTimer(periodoLatido)
	defer timer.Stop()
	nr.enviarLatidos()
	select {
	case <-timer.C:
	case <-nr.ReiniciarTimer: // otro RPC me ha hecho seguidor
	}
}

// enviarLatidos lanza un AppendEntries por cada seguidor, en paralelo.
func (nr *NodoRaft) enviarLatidos() {
	for destino := range nr.Nodos {
		if destino == nr.Yo {
			continue
		}
		args, esLider := nr.argsLatido(destino)
		if !esLider {
			return // ya no soy líder: no mando nada
		}
		go nr.latidoA(destino, args)
	}
}

// argsLatido construye los argumentos para un seguidor, bajo mutex.
// Si NextIndex no tiene entradas nuevas, Entries queda vacío (latido).
func (nr *NodoRaft) argsLatido(destino int) (*ArgAppendEntries, bool) {
	nr.Mux.Lock()
	defer nr.Mux.Unlock()
	if nr.EstadoRol != Lider {
		return nil, false
	}
	siguiente := nr.NextIndex[destino]
	prev := siguiente - 1
	// copia: el log puede crecer mientras el RPC se serializa
	entradas := append([]Entrada{}, nr.Log[siguiente:]...)
	return &ArgAppendEntries{
		Term:         nr.CurrentTerm,
		LeaderId:     nr.Yo,
		PrevLogIndex: prev,
		PrevLogTerm:  nr.Log[prev].Mandato,
		Entries:      entradas,
		LeaderCommit: nr.CommitIndex,
	}, true
}

// latidoA envía el RPC y, si hay respuesta válida, la procesa.
func (nr *NodoRaft) latidoA(destino int, args *ArgAppendEntries) {
	res := &Results{}
	if nr.enviarAppendEntries(destino, args, res) {
		nr.tratarRespuesta(destino, args, res)
	}
}

// tratarRespuesta aplica la respuesta de un seguidor.
func (nr *NodoRaft) tratarRespuesta(destino int, args *ArgAppendEntries,
	res *Results) {
	nr.Mux.Lock()
	defer nr.Mux.Unlock()
	if res.Term > nr.CurrentTerm { // hay un mandato mayor: cedo
		nr.CurrentTerm = res.Term
		nr.EstadoRol = Seguidor
		nr.VotedFor = IntNOINICIALIZADO
		return
	}
	// respuesta atrasada: ya no soy líder o cambió el mandato
	if nr.EstadoRol != Lider || args.Term != nr.CurrentTerm {
		return
	}
	if res.Success {
		nr.registrarExito(destino, args)
	} else if nr.NextIndex[destino] > 1 {
		nr.NextIndex[destino]-- // log inconsistente: retrocedo y reintento
	}
}

// registrarExito actualiza MatchIndex/NextIndex. Mutex ya cogido.
func (nr *NodoRaft) registrarExito(destino int, args *ArgAppendEntries) {
	match := args.PrevLogIndex + len(args.Entries)
	if match > nr.MatchIndex[destino] { // ignora respuestas viejas
		nr.MatchIndex[destino] = match
		nr.NextIndex[destino] = match + 1
		nr.actualizarCommit()
	}
}

// actualizarCommit busca el mayor N con mayoría de réplicas y
// Log[N].Mandato == CurrentTerm. Mutex ya cogido.
func (nr *NodoRaft) actualizarCommit() {
	mayoria := len(nr.Nodos)/2 + 1
	for n := len(nr.Log) - 1; n > nr.CommitIndex; n-- {
		cuenta := 1 // yo
		for i, m := range nr.MatchIndex {
			if i != nr.Yo && m >= n {
				cuenta++
			}
		}
		if cuenta >= mayoria && nr.Log[n].Mandato == nr.CurrentTerm {
			nr.CommitIndex = n
			// El commit ha avanzado: hay operaciones nuevas que
			// aplicar, así que se despierta a aplicarComprometidas.
			nr.CondCommit.Broadcast()
			return
		}
	}
}

// enviarAppendEntries: cliente RPC, igual que enviarPeticionVoto.
func (nr *NodoRaft) enviarAppendEntries(nodo int, args *ArgAppendEntries,
	res *Results) bool {
	err := nr.Nodos[nodo].CallTimeout("NodoRaft.AppendEntries", args, res,
		timeoutRPC)
	return err == nil
}

// Metodo Para() utilizado cuando no se necesita mas al nodo
//
// Quizas interesante desactivar la salida de depuracion
// de este nodo
func (nr *NodoRaft) Para() {
	go func() { time.Sleep(5 * time.Millisecond); os.Exit(0) }()
}

// Devuelve "yo", mandato en curso y si este nodo cree ser lider
//
// Primer valor devuelto es el indice de este  nodo Raft el el conjunto de nodos
// la operacion si consigue comprometerse.
// El segundo valor es el mandato en curso
// El tercer valor es true si el nodo cree ser el lider
// Cuarto valor es el lider, es el indice del líder si no es él
func (nr *NodoRaft) ObtenerEstado() (int, int, bool, int) {
	nr.Mux.Lock()
	defer nr.Mux.Unlock()
	var yo int = nr.Yo
	var mandato int = nr.CurrentTerm
	var esLider bool = nr.EstadoRol == Lider
	var idLider int = nr.IdLider

	return yo, mandato, esLider, idLider
}

// El servicio que utilice Raft (base de datos clave/valor, por ejemplo)
// Quiere buscar un acuerdo de posicion en registro para siguiente operacion
// solicitada por cliente.

// Si el nodo no es el lider, devolver falso
// Sino, comenzar la operacion de consenso sobre la operacion y devolver en
// cuanto se consiga
//
// No hay garantia que esta operacion consiga comprometerse en una entrada de
// de registro, dado que el lider puede fallar y la entrada ser reemplazada
// en el futuro.
// Primer valor devuelto es el indice del registro donde se va a colocar
// la operacion si consigue comprometerse.
// El segundo valor es el mandato en curso
// El tercer valor es true si el nodo cree ser el lider
// Cuarto valor es el lider, es el indice del líder si no es él
func (nr *NodoRaft) SometerOperacion(operacion TipoOperacion) (int, int,
	bool, int, string) {
	indice := -1
	mandato := -1
	EsLider := false
	idLider := -1
	valorADevolver := ""
	nr.Mux.Lock()
	if nr.EstadoRol != Lider {
		mandato = nr.CurrentTerm
		idLider = nr.IdLider
	} else {
		nr.Log = append(nr.Log,
			Entrada{Mandato: nr.CurrentTerm, Operacion: operacion})
		indice = len(nr.Log) - 1
		mandato = nr.CurrentTerm
		EsLider = true
		idLider = nr.Yo
	}
	nr.Mux.Unlock()

	return indice, mandato, EsLider, idLider, valorADevolver
}

// -----------------------------------------------------------------------
// LLAMADAS RPC al API
//
// Si no tenemos argumentos o respuesta estructura vacia (tamaño cero)
type Vacio struct{}

func (nr *NodoRaft) ParaNodo(args Vacio, reply *Vacio) error {
	defer nr.Para()
	return nil
}

type EstadoParcial struct {
	Mandato int
	EsLider bool
	IdLider int
}

type EstadoRemoto struct {
	IdNodo      int
	CommitIndex int
	Log         []Entrada // registro completo de la réplica
	EstadoParcial
}

func (nr *NodoRaft) ObtenerEstadoNodo(args Vacio, reply *EstadoRemoto) error {
	reply.IdNodo, reply.Mandato, reply.EsLider, reply.IdLider = nr.ObtenerEstado()
	nr.Mux.Lock()
	defer nr.Mux.Unlock()
	reply.CommitIndex = nr.CommitIndex
	reply.Log = append([]Entrada{}, nr.Log...)
	return nil
}

type ResultadoRemoto struct {
	ValorADevolver string
	IndiceRegistro int
	EstadoParcial
}

func (nr *NodoRaft) SometerOperacionRaft(operacion TipoOperacion,
	reply *ResultadoRemoto) error {
	reply.IndiceRegistro, reply.Mandato, reply.EsLider,
		reply.IdLider, reply.ValorADevolver = nr.SometerOperacion(operacion)
	return nil
}

// -----------------------------------------------------------------------
// LLAMADAS RPC protocolo RAFT
//
// Structura de ejemplo de argumentos de RPC PedirVoto.
//
// Recordar
// -----------
// Nombres de campos deben comenzar con letra mayuscula !
type ArgsPeticionVoto struct {
	Term         int // Candidato a mandato
	CandidateId  int // Candidato pidiendo voto
	LastLogIndex int // Index de ultima entrada del log del candidato
	LastLogTerm  int // Mandato de ultima entrada del log del candidato
}

// Structura de ejemplo de respuesta de RPC PedirVoto,
//
// Recordar
// -----------
// Nombres de campos deben comenzar con letra mayuscula !
type RespuestaPeticionVoto struct {
	Term        int  // mandato del nodo que responde
	VoteGranted bool // Verdad mientras candidato ha recibido voto
}

// Metodo para RPC PedirVoto
func (nr *NodoRaft) PedirVoto(peticion *ArgsPeticionVoto,
	reply *RespuestaPeticionVoto) error {
	nr.Mux.Lock() // Toda la función va en mutex
	defer nr.Mux.Unlock()
	// Si el mandato de la peticion es menor que el mandato actual -> rechazar
	if peticion.Term < nr.CurrentTerm {
		// 		No lo vota y el mandato se mantiene
		// 		Asi el candidato sabe que va atrasado
		reply.VoteGranted = false
		reply.Term = nr.CurrentTerm
		return nil
	}
	// Si el mandato de la peticion es mayor que el mandato actual -> actualizar y pasar a seguidor
	if peticion.Term > nr.CurrentTerm {
		nr.CurrentTerm = peticion.Term
		nr.EstadoRol = Seguidor // ahora el nodo es seguidor
		nr.VotedFor = IntNOINICIALIZADO
		// nr.avisarReinicioTimer()
	}

	// Voto si no he votado a otro Y su log está al día
	puedoVotar := nr.VotedFor == IntNOINICIALIZADO ||
		nr.VotedFor == peticion.CandidateId
	if puedoVotar && nr.logAlDia(peticion.LastLogTerm, peticion.LastLogIndex) {
		nr.VotedFor = peticion.CandidateId
		reply.VoteGranted = true
		nr.avisarReinicioTimer()
	}
	reply.Term = nr.CurrentTerm

	return nil
}

// la funcion logAlDia mira si el log del candidato es al menos tan actualizado como el
// mío (5.4.1). Mutex ya cogido.
func (nr *NodoRaft) logAlDia(ultimoMandato, ultimoIndice int) bool {
	miIndice := len(nr.Log) - 1
	miMandato := nr.Log[miIndice].Mandato
	if ultimoMandato != miMandato {
		return ultimoMandato > miMandato
	}
	return ultimoIndice >= miIndice
}

func (nr *NodoRaft) avisarReinicioTimer() {
	// Se necesita hacer select paraque no se bloquee
	select {
	case nr.ReiniciarTimer <- true:
		// se envió
	default:
		// el buffer estaba lleno: ya hay un aviso pendiente, no hace falta otro
	}
}

type ArgAppendEntries struct {
	Term         int       // mandato del líder
	LeaderId     int       // Id del lider
	PrevLogIndex int       // indice de la entrada que precede a las nuevas
	PrevLogTerm  int       // mandato de la entrada PrevLogIndex
	Entries      []Entrada // entradas a guardar (vacío en un latido)
	LeaderCommit int       // CommitIndex del lider
}

type Results struct {
	Term    int  // CurrentTerm
	Success bool // true si el seguidor coincide con PrevLogIndex y PrevLogTerm
}

// reconciliarLog aplica las reglas 3 y 4
// Se llama con el mutex YA cogido (no hace Lock).
func (nr *NodoRaft) reconciliarLog(args *ArgAppendEntries) {
	for i, entrada := range args.Entries {
		// posición que ocupa esta entrada en mi log
		indice := args.PrevLogIndex + 1 + i
		if indice < len(nr.Log) {
			if nr.Log[indice].Mandato == entrada.Mandato {
				continue // ya la tengo (reenvío): no hago nada
			}
			// conflicto: borro esta entrada y todas las siguientes
			nr.Log = nr.Log[:indice]
		}
		// no la tenía, o acabo de truncar: la añado
		nr.Log = append(nr.Log, entrada)
	}
}

// aceptarLider actualiza mandato y rol ante un AppendEntries válido
// (mandato mayor o igual). Se llama con el mutex ya cogido.
func (nr *NodoRaft) aceptarLider(args *ArgAppendEntries) {
	if args.Term > nr.CurrentTerm {
		nr.CurrentTerm = args.Term
		nr.VotedFor = IntNOINICIALIZADO
	}
	if nr.IdLider != args.LeaderId {
		nr.Logger.Printf("Aceptas al lider %d en el mandato %d y pasas a seguidor", args.LeaderId, nr.CurrentTerm)
	}
	nr.EstadoRol = Seguidor // un candidato cede ante el líder
	nr.IdLider = args.LeaderId
	nr.avisarReinicioTimer() // evita que expire el timer de elección
}

// Metodo de tratamiento de llamadas RPC AppendEntries
func (nr *NodoRaft) AppendEntries(args *ArgAppendEntries,
	results *Results) error {
	nr.Mux.Lock()
	defer nr.Mux.Unlock()
	// Regla 1: líder con mandato atrasado
	if args.Term < nr.CurrentTerm {
		results.Success = false
		results.Term = nr.CurrentTerm
		return nil
	}
	results.Term = nr.CurrentTerm
	nr.aceptarLider(args)

	// Regla 2: mi log debe tener PrevLogIndex con el mismo mandato
	if args.PrevLogIndex >= len(nr.Log) ||
		nr.Log[args.PrevLogIndex].Mandato != args.PrevLogTerm {
		return nil
	}
	nr.reconciliarLog(args) // reglas 3 y 4
	// Regla 5: avanzar CommitIndex hasta la última entrada nueva
	if args.LeaderCommit > nr.CommitIndex {
		ultimaNueva := args.PrevLogIndex + len(args.Entries)
		nr.CommitIndex = minimo(args.LeaderCommit, ultimaNueva)
		nr.CondCommit.Broadcast()
	}
	results.Success = true
	return nil
}

func minimo(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ----- Metodos/Funciones a utilizar como clientes
//
//

// Ejemplo de código enviarPeticionVoto
//
// nodo int -- indice del servidor destino en nr.nodos[]
//
// args *RequestVoteArgs -- argumentos par la llamada RPC
//
// reply *RequestVoteReply -- respuesta RPC
//
// Los tipos de argumentos y respuesta pasados a CallTimeout deben ser
// los mismos que los argumentos declarados en el metodo de tratamiento
// de la llamada (incluido si son punteros
//
// Si en la llamada RPC, la respuesta llega en un intervalo de tiempo,
// la funcion devuelve true, sino devuelve false
//
// la llamada RPC deberia tener un timout adecuado.
//
// Un resultado falso podria ser causado por una replica caida,
// un servidor vivo que no es alcanzable (por problemas de red ?),
// una petición perdida, o una respuesta perdida
//
// Para problemas con funcionamiento de RPC, comprobar que la primera letra
// del nombre  todo los campos de la estructura (y sus subestructuras)
// pasadas como parametros en las llamadas RPC es una mayuscula,
// Y que la estructura de recuperacion de resultado sea un puntero a estructura
// y no la estructura misma.
func (nr *NodoRaft) enviarPeticionVoto(nodo int, args *ArgsPeticionVoto,
	reply *RespuestaPeticionVoto) bool {

	err := nr.Nodos[nodo].CallTimeout("NodoRaft.PedirVoto", args, reply, timeoutRPC)
	return err == nil
}
