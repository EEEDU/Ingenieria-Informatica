# Práctica 5: lo que hay que saber

Orden de estudio: de abajo arriba (A → G). En cada tema: explicación con
diagrama → dónde está en el código → preguntas tipo defensa.

## Mapa general

```
   TU PORTÁTIL (Windows + WSL2 Ubuntu)
   ┌──────────────────────────────────────────────────────────────────┐
   │  go build ──► binarios ──► docker build ──► docker push          │
   │                                               │                  │
   │                              ┌────────────────▼───────┐          │
   │                              │ registro localhost:5001│          │
   │                              └────────────────┬───────┘          │
   │   CLÚSTER KIND (cada "nodo" es un contenedor  │ docker)          │
   │  ┌──────────────┐  ┌────────────┐ ┌───────────▼┐ ┌────────────┐  │
   │  │control-plane │  │kind-worker │ │kind-worker2│ │kind-worker3│…│
   │  │ (API, etcd,  │  │ ┌────────┐ │ │ ┌────────┐ │ │ ┌────────┐ │  │
   │  │  scheduler)  │  │ │ raft-0 │◄┼─┼►│ raft-1 │◄┼─┼►│ raft-2 │ │  │
   │  └──────▲───────┘  │ └────────┘ │ │ └────────┘ │ │ └────────┘ │  │
   │         │          └─────▲──────┘ └────────────┘ └────────────┘  │
   │     kubectl              │ RPC (net/rpc + gob, puerto 6000)      │
   │                     ┌────┴────┐                                  │
   │                     │ cliente │  cltraft prueba / estado         │
   │                     └─────────┘                                  │
   └──────────────────────────────────────────────────────────────────┘
```

---

## Bloque A. Fundamentos de sistemas distribuidos
- [ ] 1. Qué es un sistema distribuido y por qué falla (caídas, red, relojes).
      Modelo *crash-stop* frente a *crash-recovery*.
- [ ] 2. Replicación de máquinas de estados: misma secuencia de operaciones,
      mismo estado.
- [ ] 3. Consenso y quórum: por qué 3 réplicas toleran 1 fallo (mayoría = 2).

## Bloque B. Raft (el corazón de la práctica)
- [ ] 4. Roles (seguidor, candidato, líder) y mandatos (*terms*).
- [ ] 5. Elección de líder: timeouts aleatorios, `RequestVote`, voto único por
      mandato.
- [ ] 6. Replicación del log: `AppendEntries`, latidos, `NextIndex` /
      `MatchIndex`.
- [ ] 7. Compromiso (`CommitIndex`) y aplicación (`aplicarComprometidas` →
      máquina de estados).
- [ ] 8. **Recuperación de una réplica vacía**: falla la regla 2, `NextIndex`
      va bajando y el log se reconstruye (lo nuevo de la P5).
- [ ] 9. Seguridad: un solo líder por mandato, y por qué se pueden *ver* dos
      líderes un instante.

## Bloque C. Go para sistemas distribuidos
- [ ] 10. Goroutines, canales y `sync.Mutex`: por qué se copia el mapa bajo el
      mutex.
- [ ] 11. `net/rpc` + `gob`: métodos exportados, firma `(args, *reply) error`,
      campos en mayúscula.
- [ ] 12. Timeouts en RPC: `CallTimeout` y por qué `rpc.Dial` sin timeout se
      cuelga.
- [ ] 13. Tests de integración: cómo se arrancan las réplicas por ssh y cómo
      comprueba T8 el estado.
- [ ] 14. Compilación estática (`CGO_ENABLED=0`) y por qué hace falta para
      `FROM scratch`.

## Bloque D. Contenedores (Docker)
- [ ] 15. Imagen frente a contenedor; Dockerfile (`FROM`, `COPY`, `EXPOSE`).
- [ ] 16. `scratch` frente a `alpine`: por qué el cliente necesita una shell y
      `sleep`.
- [ ] 17. Registro de imágenes: `build`, `tag`, `push`, `pull`.

## Bloque E. Kubernetes
- [ ] 18. Arquitectura: control plane (API server, etcd, scheduler) y workers
      (kubelet).
- [ ] 19. kind: Kubernetes dentro de contenedores Docker. Por qué
      `docker stop kind-worker` equivale a apagar una máquina.
- [ ] 20. Objetos: Pod, StatefulSet (frente a Deployment), Service headless.
- [ ] 21. DNS de Kubernetes: `raft-0.raft-service.default.svc.cluster.local`
      y la caché que da IPs viejas.
- [ ] 22. Planificación: `podAntiAffinity` (una réplica por worker) y
      `tolerations` (10 s).
- [ ] 23. Ciclo de vida: `Terminating`, `--force --grace-period=0`, y por qué
      el StatefulSet no recrea el pod si el nodo está muerto.
- [ ] 24. `kubectl`: `apply`, `get -o wide`, `exec`, `logs`, `describe`,
      `wait`, `rollout status`.

## Bloque F. Shell y operación
- [ ] 25. Scripts `sh`: `set -e`, `$1`, `$#`, `exec`, pipes con `grep` y `sed`,
      `jsonpath`.
- [ ] 26. Flujo completo: construir → desplegar → probar → tumbar → observar la
      recuperación.

## Bloque G. Para la memoria y la defensa
- [ ] 27. Analizar lo observado: subidas de mandato, cuelgues por DNS, Pre-Vote
      como mejora.
- [ ] 28. (Opcional) TLS: certificados, CA, `tls.Dial` frente a `rpc.Dial`.
