# tucano

Monitor **self-hosted** de aplicações e janelas de deploy escrito em **Go** — *voando acima das suas nuvens*.

Inspirado no Embraer Super Tucano, o projeto monitora disponibilidade, latência, expiração de certificados TLS e **janelas de deploy** das suas aplicações em cloud, evitando alertas falsos durante restarts e medindo o downtime real de cada atualização.

> **Status do projeto:** em desenvolvimento ativo por marcos incrementais (atualmente no **Marco 0 concluído**).

---

## Principais objetivos técnicos

- **Biblioteca padrão primeiro:** roteamento HTTP (`net/http`), concorrência (`goroutines`, `channels`, `sync`, `context`), SQL puro (`database/sql`), logging estruturado (`log/slog`) e testes (`testing`, `httptest`), sem frameworks web ou ORM.
- **Máquina de estados explícita:** cada serviço transita de forma determinística entre `UNKNOWN`, `UP`, `DEGRADED`, `DOWN` e `DEPLOYING`.
- **Janela de deploy consciente:** pausa alertas de queda durante o restart, acelera checagens de readiness, confirma a nova versão e calcula o downtime efetivo (`0ms` em rolling deploys sem queda).
- **Segurança desde o desenho:** proteção anti-SSRF nos checks e webhooks, isolamento multiusuário (anti-IDOR), Argon2id, JWT e API Tokens com hash.

---

## Máquina de Estados (implementada em `internal/domain`)

```mermaid
stateDiagram-v2
    [*] --> UNKNOWN
    UNKNOWN --> UP : "Check OK"
    UNKNOWN --> DEGRADED : "1..N-1 falhas (N > 1)"
    UNKNOWN --> DOWN : "Atingiu N falhas"
    UNKNOWN --> DEPLOYING : "StartDeploy"

    UP --> DEGRADED : "1..N-1 falhas ou latência alta"
    DEGRADED --> UP : "Check OK (latência normal)"
    DEGRADED --> DOWN : "Atingiu N falhas (abre incidente)"
    DOWN --> UP : "Check OK (resolve incidente)"

    UP --> DEPLOYING : "StartDeploy"
    DEGRADED --> DEPLOYING : "StartDeploy"
    DOWN --> DEPLOYING : "StartDeploy"

    DEPLOYING --> UP : "Readiness OK (+ versão confirmada)"
    DEPLOYING --> DOWN : "Deploy timeout excedido"
    DEPLOYING --> UNKNOWN : "CancelDeploy"
```

---

## Arquitetura planejada

```mermaid
flowchart LR
    API["API HTTP + SSE (net/http)"] --> ENG["Engine + State Machine"]
    CLI["CLI / TUI (tucano watch)"] --> API

    SCHED["Scheduler"] -->|"checkJobs"| WP["Worker Pool"]
    WP -->|"HTTP(S) + TLS + Versão"| TARGET["Apps na Cloud"]
    WP -->|"CheckResult"| ENG

    ENG -->|"alertEvents"| NW["Notification Worker (Retry + Backoff)"]
    NW -->|"Webhook POST"| WH["Discord / Genérico"]

    ENG --> STORE["Store (Memory -> SQLite)"]
    ENG -->|"broadcast"| SSE["SSE Broker"]
    SSE --> CLI
```

---

## Estrutura atual

```text
tucano/
├── cmd/
│   └── tucano/
│       └── main.go                 # Entrypoint da aplicação
├── internal/
│   └── domain/
│       ├── status.go               # StatusService e StatusDeployment
│       ├── service.go              # Entidade Service e validação pura
│       ├── deployment.go           # Entidade Deployment
│       ├── incident.go             # Entidade Incident
│       ├── check_result.go         # Resultado de health check
│       ├── user.go                 # Entidade User
│       ├── errors.go               # Erros sentinela de domínio
│       ├── state_machine.go        # Regras puras de transição e janela de deploy
│       ├── service_test.go         # Testes table-driven de validação
│       └── state_machine_test.go   # Testes de transições, deploy e downtime
└── go.mod
```

---

## Roadmap

- [x] **Marco 0 — Domínio puro e Máquina de Estados:** entidades, validação, erros sentinela, máquina de estados completa e testes unitários table-driven com `-race`.
- [ ] **Marco 1 — Checker HTTP(S), Versão, TLS e Anti-SSRF:** cliente HTTP reutilizável, timeouts por contexto, extração de versão (header/JSON), leitura de certificado TLS e bloqueio de IPs privados.
- [ ] **Marco 2 — Motor Concorrente:** `MemoryStore` thread-safe (`sync.RWMutex`), Scheduler, Worker Pool, anti-overlap e graceful shutdown (`SIGINT`/`SIGTERM`).
- [ ] **Marco 3 — API REST, SSE e Seed:** CRUD de serviços (`net/http` + RFC 7807), percentis p50/p95/p99, `--seed services.json` e stream SSE em tempo real.
- [ ] **Marco 4 — Janela de Deploy e Notificações:** endpoints de deploy + fila dedicada de webhooks com retry e exponential backoff.
- [ ] **Marco 5 — SQLite (SQL puro) e Auth Multiusuário:** `SQLiteStore` em WAL mode com migrations embutidas (`//go:embed`), Argon2id, JWT, API Tokens e isolamento anti-IDOR (incluindo SSE).
- [ ] **Marco 6 — CLI e Visualização ao Vivo:** subcomandos `tucano serve`, `tucano watch`, `tucano services` e `tucano deploy start`.
- [ ] **Marco 7 — Empacotamento e Deploy Real:** binário estático (`CGO_ENABLED=0`), container leve e monitoramento em produção.
- [ ] **Pós-MVP — Dashboard Web:** interface animada consumindo a mesma API REST + SSE.

---

## Como executar localmente

**Pré-requisito:** Go 1.27+

```bash
# Executar o entrypoint atual
go run ./cmd/tucano

# Análise estática
go vet ./...

# Rodar todos os testes com detector de race conditions
go test -race -v ./...
```
