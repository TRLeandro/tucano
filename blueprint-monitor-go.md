# Blueprint — `tucano` (Monitor Self-Hosted de Aplicações e Deploys em Go)

> [!TIP]
> **Modo de estudo ativo:** este documento define **o quê** construir, **por quê** e **como validar**, sem entregar o código pronto. Você implementa cada marco na mão e traz para code review socrático ao concluir.

---

## 1. Visão Geral e Decisões Fechadas

Construir um **serviço self-hosted em Go** para monitorar a saúde, latência, certificados TLS e **janelas de deploy** das suas aplicações em cloud — unindo na mesma arquitetura:
- **Fundamentos de Sistemas Operacionais:** escalonamento, produtor-consumidor, worker pools, exclusão mútua (`sync.RWMutex`), prevenção de race conditions (`-race`) e tratamento de sinais POSIX (`SIGINT`/`SIGTERM`).
- **Fundamentos de Autômatos / Engenharia:** máquina de estados explícita por serviço (`UNKNOWN`, `UP`, `DEGRADED`, `DOWN`, `DEPLOYING`).
- **Fundamentos de Web, Cloud & Segurança:** HTTP cliente/servidor sem framework, timeouts e cancelamento via `context.Context`, inspeção de certificado TLS, streaming em tempo real via Server-Sent Events (SSE), webhooks assíncronos com retry/backoff e autenticação multiusuário anti-IDOR.

### Resumo das Decisões Arquiteturais

| Eixo | Decisão Fechada |
|---|---|
| **Nome & Identidade** | **`tucano`** (homenagem ao Embraer Super Tucano, aeronave brasileira de vigilância aérea): "voando acima das suas nuvens (cloud)". Tema de **Torre de Controle & Radar Aéreo** aplicado na marca, CLI/TUI, alertas e Dashboard Web; código, banco e API mantêm termos técnicos padrão (`services`, `deployments`, `incidents`). |
| **Domínio** | Monitor de aplicações + acompanhamento de janela de deploy (somente leitura na infra, sem SSH). |
| **Interface no MVP** | API REST + SSE + visualização ao vivo no terminal (CLI/TUI). Dashboard Web fica para a fase pós-MVP consumindo a mesma API. |
| **Persistência** | Interface `Store`: começa com `MemoryStore` (`sync.RWMutex`) nos marcos iniciais e pluga `SQLiteStore` com `database/sql` e SQL puro (sem ORM). |
| **Cadastro de Serviços** | Dinâmico via API/CLI (persistido no SQLite) + flag opcional `--seed services.json` na subida. |
| **Health Checks** | HTTP(S) status esperado, latência (ms), `N` falhas consecutivas antes de `DOWN`, extração opcional de versão (campo JSON ou header) e dias restantes do certificado TLS/HTTPS. |
| **Acompanhamento de Deploy** | Início via CLI/API/CI -> pausa alertas falsos -> acelera poll de readiness -> detecta volta `UP` + nova versão -> calcula downtime real -> alerta se exceder timeout (`DEPLOY_TIMEOUT`). |
| **Alertas** | Fila assíncrona dedicada para Webhooks HTTP (Discord ou genérico) com retry e exponential backoff + histórico de incidentes. |
| **Autenticação & Segurança** | Multiusuário com isolamento por dono (anti-IDOR), Argon2id + JWT para sessões humanas e API Token pessoal (com hash no banco) para scripts de deploy/CI — implementado em marco dedicado após o motor + SQLite. |
| **Stack Go** | Go 1.27 (`net/http` com `ServeMux` padrão, `context`, `sync`, `database/sql`, `log/slog`, `testing`). Pacotes externos mínimos apenas onde a stdlib não cobre (driver SQLite pure-Go, `argon2`, JWT e opcionalmente TUI). |

---

## 2. Arquitetura do Sistema

### 2.1 Fluxo de Concorrência (Produtor -> Filas -> Workers)

```mermaid
flowchart LR
    API["API HTTP + SSE (net/http)"] --> SVC["Service Layer + State Machine"]
    CLI["CLI / TUI (watch)"] --> API
    SEED["--seed services.json"] --> SVC

    SCHED["Scheduler (Tickers / Timers)"] -->|"job de check"| Q1["Channel: checkJobs"]
    Q1 --> W1["Worker Pool (N goroutines)"]
    W1 -->|"HTTP(S) + TLS + Versão"| TARGET["Apps / Deploys na Cloud"]
    W1 -->|"resultado"| SVC

    SVC -->|"transição de estado"| Q2["Channel: alertEvents"]
    Q2 --> NW["Notification Worker (Retry + Backoff)"]
    NW -->|"HTTP POST"| WH["Webhook (Discord / Genérico)"]

    SVC --> STORE["Interface Store (Memory -> SQLite)"]
    SVC -->|"broadcast"| SSE["SSE Broker (Eventos ao Vivo)"]
    SSE --> CLI
```

### 2.2 Máquina de Estados de um Serviço

```mermaid
stateDiagram-v2
    [*] --> UNKNOWN
    UNKNOWN --> UP : "Check OK"
    UNKNOWN --> DEGRADED : "1..N-1 falhas (quando N > 1)"
    UNKNOWN --> DOWN : "Atingiu N falhas"
    UNKNOWN --> DEPLOYING : "POST /deploy/start"

    UP --> DEGRADED : "1..N-1 falhas ou latência > threshold"
    DEGRADED --> UP : "Check OK (latência normal)"
    DEGRADED --> DOWN : "Atingiu N falhas (abre incidente + alerta)"
    DOWN --> UP : "Check OK (fecha incidente + alerta)"

    UP --> DEPLOYING : "POST /deploy/start"
    DEGRADED --> DEPLOYING : "POST /deploy/start"
    DOWN --> DEPLOYING : "POST /deploy/start"

    DEPLOYING --> UP : "Readiness OK (+ versão confirmada se informada)"
    DEPLOYING --> DOWN : "Deploy timeout excedido (alerta DEPLOY_TIMEOUT)"
    DEPLOYING --> UNKNOWN : "POST /deploy/cancel (reavalia no próximo check)"
```

> [!IMPORTANT]
> **Regras de ouro da máquina de estados e janela de deploy:**
> - **Janela de deploy:** enquanto o serviço está em `DEPLOYING`, quedas normais do restart **não** abrem incidente nem disparam alerta de `DOWN`. O scheduler acelera o intervalo de checagem (ex: de 30s para 2s) até detectar a volta estável ou estourar o timeout.
> - **Critério de saída de `DEPLOYING`:** se `expected_version` foi informada, exige check saudável **e** `detected_version == expected_version`; se não foi informada, exige `M` checks saudáveis consecutivos (ex.: 2) para evitar falso positivo.
> - **Downtime real vs duração do deploy:** `downtime_ms` mede apenas o tempo efetivo fora do ar (da 1ª falha observada durante `DEPLOYING` até o 1º check saudável de recuperação). Em um rolling deploy zero-downtime, `downtime_ms == 0` mesmo que o deploy dure 40s.
> - **`DEGRADED` por latência:** só entra por latência alta se `degraded_latency_ms > 0` estiver configurado no serviço; falhas consecutivas ainda contam separadamente rumo ao `failure_threshold`.

---

## 3. Mapa Mental: Java/Quarkus -> Go Idiomático

Use esta tabela para traduzir seus reflexos de Java/Quarkus para o jeito Go sem tentar escrever "Java com sintaxe de Go":

| Conceito no Java / Quarkus | Equivalente Idiomático em Go | Choque Cultural Importante |
|---|---|---|
| `@ApplicationScoped` + `@Inject` (CDI) | Construtores explícitos `NewX(...)` conectados no `main.go` | Sem mágica de reflexão/DI container; dependências ficam explícitas e triviais de testar. |
| `interface Foo` + `class Bar implements Foo` | Interfaces implícitas e pequenas (definidas por quem **consome**, não por quem implementa) | Se um struct tem os métodos da interface `Store`, ele já a implementa — sem `implements`. |
| `try / catch` e Exceptions | Retorno múltiplo `(valor, error)` + `errors.Is` / `errors.As` / `fmt.Errorf("%w", err)` | Erros são valores comuns tratados explicitamente na linha onde ocorrem. |
| Hibernate ORM / Panache | `database/sql` + SQL explícito + `rows.Scan(...)` | Você controla cada query, índice e transação sem lazy loading oculto. |
| `ExecutorService` / Virtual Threads | Goroutines (`go fn()`) + Channels (`chan T`) + `select` + `sync` | Goroutines custam ~2KB; prefira comunicar por channels ou proteger estado compartilhado com `sync.RWMutex`. |
| `CompletableFuture` / timeouts de cliente | `context.Context` (`WithTimeout`, `WithCancel`) passado como **1º parâmetro** | Toda chamada de rede/banco/worker respeita cancelamento propagado via `ctx`. |
| JAX-RS (`@Path`, `@GET`) | `http.ServeMux` (Go 1.22+ suporta `"POST /services/{id}/deploy/start"` e `r.PathValue("id")`) | Não precisa de Gin/Fiber/Echo; a biblioteca padrão já roteia com método e path params. |
| Bean Validation (`@NotBlank`, `@Valid`) | Métodos `Validate() error` puros nos structs de entrada | Validação simples, determinística e sem anotações mágicas. |
| SmallRye JWT + `Elytron` | Middleware `func(http.Handler) http.Handler` + `argon2` + lib JWT enxuta | Middlewares são apenas funções envolvendo `http.Handler` (padrão Decorator puro). |
| JUnit 5 + Mockito + RestAssured | `testing` + table-driven tests + `net/http/httptest` + `go test -race ./...` | `httptest.NewServer` cria servidores HTTP reais em localhost para testar seu checker sem mocks frágeis! |

---

## 4. Estrutura de Pastas Sugerida

```text
tucano/
├── cmd/
│   └── tucano/
│       └── main.go              # Entrypoint único: subcomandos `serve`, `watch`, `services`, `deploy`
├── internal/
│   ├── domain/                  # Entidades, máquina de estados pura e erros de domínio
│   ├── checker/                 # Executor HTTP(S) anti-SSRF, leitura de versão (JSON/header) e expiração TLS
│   ├── engine/                  # Orquestração de casos de uso, Scheduler, fila (channel), Worker Pool e janela de deploy
│   ├── notifier/                # Fila assíncrona de alertas + worker com retry e exponential backoff
│   ├── store/
│   │   ├── memory/              # Implementação em memória thread-safe (sync.RWMutex)
│   │   └── sqlite/              # Implementação SQLite (database/sql + migrations SQL embutidas)
│   ├── auth/                    # Argon2id, JWT, API Tokens (hash SHA-256) e middleware de contexto
│   ├── api/                     # Handlers HTTP, RFC 7807 (Problem Details), SSE broker multi-tenant e middlewares
│   └── cli/                     # Comandos de cliente e visualização ao vivo no terminal (`watch`)
├── migrations/                  # Scripts SQL versionados (embutidos via //go:embed)
├── docs/                        # Notas de estudo, decisões e contratos
├── go.mod
└── Makefile                     # Atalhos: test, test-race, build, run
```

> [!NOTE]
> - Em Go, qualquer pacote dentro de `internal/` é protegido pelo próprio compilador contra importação externa — é o encapsulamento arquitetural nativo da linguagem.
> - **Onde ficam as interfaces `Store`?** Comece simples definindo a interface onde ela é consumida (ex.: `internal/engine`) e mantenha-a enxuta. Handlers em `internal/api` chamam `engine` (e não acessam o `Store` diretamente), evitando duplicar regras de negócio entre API, `--seed` e scheduler.

---

## 5. Modelo de Dados (SQLite — SQL Puro)

```mermaid
erDiagram
    USERS ||--o{ API_TOKENS : "possui"
    USERS ||--o{ SERVICES : "gerencia"
    SERVICES ||--o{ CHECK_RESULTS : "gera"
    SERVICES ||--o{ INCIDENTS : "registra"
    SERVICES ||--o{ DEPLOYMENTS : "acompanha"

    USERS {
        text id PK
        text email UK
        text password_hash
        datetime created_at
    }
    API_TOKENS {
        text id PK
        text user_id FK
        text name
        text token_hash UK
        datetime last_used_at
        datetime revoked_at
        datetime created_at
    }
    SERVICES {
        text id PK
        text user_id FK
        text name
        text url
        int interval_seconds
        int timeout_ms
        int degraded_latency_ms
        int expected_status
        int failure_threshold
        int consecutive_failures
        text version_source
        text version_key
        text webhook_url
        text current_status
        text current_version
        datetime created_at
        datetime updated_at
    }
    CHECK_RESULTS {
        int id PK
        text service_id FK
        int status_code
        int latency_ms
        bool healthy
        text detected_version
        int tls_days_remaining
        text error_message
        datetime checked_at
    }
    INCIDENTS {
        text id PK
        text service_id FK
        text reason
        datetime started_at
        datetime resolved_at
    }
    DEPLOYMENTS {
        text id PK
        text service_id FK
        text expected_version
        text previous_version
        text final_version
        text status
        int timeout_seconds
        int downtime_ms
        datetime started_at
        datetime finished_at
    }
```

> [!NOTE]
> **Índices, retenção e reinício (Marco 5):**
> - Crie índices compostos para as consultas quentes: `CHECK_RESULTS(service_id, checked_at DESC)`, `INCIDENTS(service_id, started_at DESC)`, `DEPLOYMENTS(service_id, started_at DESC)` e `SERVICES(user_id)`.
> - Preveja limpeza/retenção periódica de `CHECK_RESULTS` antigos (ex.: manter últimos 7 ou 30 dias) para o arquivo `.db` não crescer indefinidamente.
> - No boot com SQLite, recarregue os serviços no scheduler e reconcilie qualquer `DEPLOYMENT` ainda `IN_PROGRESS` (retomando o timer restante ou marcando `DEPLOY_TIMEOUT` se já expirou).

---

## 6. Contratos Iniciais (API HTTP + CLI)

### 6.1 Endpoints HTTP (erros no formato RFC 7807 `application/problem+json`)

- **Auth (Marco 5):**
  - `POST /api/v1/auth/register` — cria conta (Argon2id)
  - `POST /api/v1/auth/login` — retorna JWT
  - `POST /api/v1/tokens` / `GET /api/v1/tokens` / `DELETE /api/v1/tokens/{id}` — gerencia API Tokens pessoais para scripts/CI (o segredo puro aparece **apenas na criação**; o banco guarda apenas o hash)
- **Serviços (Marcos 3 e 5):**
  - `GET /api/v1/services` — lista serviços do usuário com status atual, latência e resumo de uptime
  - `POST /api/v1/services` — cadastra serviço
  - `GET /api/v1/services/{id}` — detalhes + métricas p50/p95/p99 + último check TLS/versão
  - `PATCH /api/v1/services/{id}` / `DELETE /api/v1/services/{id}` — atualiza / remove
  - `GET /api/v1/services/{id}/checks` — histórico paginado de checks
  - `GET /api/v1/services/{id}/incidents` — histórico de incidentes
- **Acompanhamento de Deploy (Marco 4):**
  - `POST /api/v1/services/{id}/deploy/start` — inicia janela de deploy (`expected_version`, `timeout_seconds`)
  - `POST /api/v1/services/{id}/deploy/cancel` — cancela janela manualmente se necessário
  - `GET /api/v1/services/{id}/deployments` — timeline de deploys com downtime medido
- **Tempo Real & Saúde Própria:**
  - `GET /api/v1/events` — stream **Server-Sent Events (SSE)** com transições de estado, resultados de check e eventos de deploy
  - `GET /healthz` — health check do próprio monitor

### 6.2 Comandos CLI / Visualização no Terminal (Marco 6)

- `tucano serve --addr :8080 --db tucano.db [--seed services.json]` — sobe o servidor + motor concorrente
- `tucano watch --server http://localhost:8080` — painel de radar/torre ao vivo no terminal consumindo o stream SSE (status, latência, versão, dias de TLS e indicador de deploy em andamento)
- `tucano deploy start <service-id> [--version v1.2.0] [--timeout 300s]` — ideal para plugar direto no seu script de deploy!

> [!NOTE]
> **Mapeamento visual do tema (CLI/TUI, alertas e futuro Dashboard Web):**
> - `UP` -> **Em rota / Cruzeiro** (sinal firme no radar)
> - `DEGRADED` -> **Turbulência** (latência alta ou falhas parciais)
> - `DOWN` -> **Sinal perdido / Mayday** (incidente aberto)
> - `DEPLOYING` -> **Em pista / Hangar** (atualização em andamento, alertas de queda pausados)

---

## 7. Roadmap em Marcos Incrementais (Seu Roteiro de Execução)

> [!IMPORTANT]
> **Regra de fechamento de cada marco:** nenhum marco está pronto sem testes automatizados passando com `go test -race ./...`. Quando terminar um marco, me chame para um **code review socrático** antes de avançar para o próximo.

### Marco 0 — Setup e Fundamentos da Linguagem (1–2 dias)
- **Foco em Go:** `go mod init`, pacotes, structs, slices, maps, ponteiros, retorno de erros, `log/slog`, table-driven tests.
- **Entregáveis:**
  - Criar o projeto, `Makefile` e entidades básicas em `internal/domain` (`Service`, `CheckResult`, `Status`).
  - Implementar as regras puras de transição da máquina de estados (sem HTTP e sem goroutines ainda).
- **Critérios de aceite:**
  - Testes unitários table-driven cobrindo todas as transições válidas e inválidas da máquina de estados (incluindo contagem de `N` falhas consecutivas antes de `DOWN`).

### Marco 1 — Checker HTTP(S), Versão, TLS e Anti-SSRF (2–3 dias)
- **Foco em Go & Web:** `net/http.Client`, `http.Transport` reutilizável (por que nunca usar `http.DefaultClient` sem timeout!), `context.WithTimeout`, `io.ReadAll` com `io.LimitReader` (proteção contra payload gigante), leitura de `resp.TLS.PeerCertificates`, `CheckRedirect` e proteção **anti-SSRF** no `DialContext` (bloqueando loopback/private/link-local/metadata por padrão, com opção explícita `AllowPrivateIPs` para testes e ambientes locais).
- **Entregáveis:**
  - Pacote `internal/checker` que executa um check único retornando status, latência (ms), erro tipado, versão extraída (header ou chave JSON) e dias restantes do certificado TLS.
- **Critérios de aceite:**
  - Testes usando `httptest.NewServer` e `httptest.NewTLSServer` (com `AllowPrivateIPs: true` no teste) cobrindo: 200 OK, 500 inesperado, timeout real de contexto, payload acima do limite, extração de versão por JSON e por header, e leitura de certificado TLS.
  - Teste dedicado validando bloqueio de SSRF (ex.: `127.0.0.1`, `169.254.169.254`, `10.0.0.1` e redirect malicioso para IP privado quando `AllowPrivateIPs: false`).

### Marco 2 — Motor Concorrente: Scheduler + Fila + Worker Pool + Graceful Shutdown (3–5 dias)
- **Foco em Go & SO:** goroutines, channels com buffer, padrão Worker Pool, `select`, `time.Ticker`, `sync.WaitGroup`, `sync.RWMutex` no `MemoryStore`, backpressure/dedup de checks em andamento (não empilhar 2 checks simultâneos para o mesmo serviço lento), sinais do SO (`signal.NotifyContext` para `SIGINT`/`SIGTERM`).
- **Entregáveis:**
  - `MemoryStore` implementando a interface `Store` de forma thread-safe.
  - `engine.Scheduler` disparando jobs na fila (`chan`) sem travar em backpressure e `engine.WorkerPool` com `N` workers fixos processando em paralelo.
  - Encerramento gracioso: ao apertar `Ctrl+C`, para de agendar novos jobs, espera os checks em andamento concluírem (com deadline) e encerra sem vazar goroutines.
- **Critérios de aceite:**
  - Teste concorrente simulando 20 serviços checados em paralelo rodando com `go test -race ./...` sem nenhuma data race.
  - Teste validando que um serviço lento não recebe checks sobrepostos nem trava os demais serviços.
  - Teste validando que `ctx` cancelado encerra scheduler e workers limpos.

### Marco 3 — API REST, SSE ao Vivo e Seed JSON (3–4 dias)
- **Foco em Go:** `http.ServeMux` (Go 1.22+), `encoding/json`, `http.MaxBytesReader` (limite de tamanho de body), timeouts seguros no `http.Server` (`ReadHeaderTimeout`, `IdleTimeout` — atenção para `WriteTimeout` não derrubar conexões SSE de longa duração!), middleware de logging e recovery, RFC 7807, **Server-Sent Events (`http.Flusher`)** e fan-out de eventos com channels por cliente conectado (com descarte não-bloqueante para cliente lento).
- **Entregáveis:**
  - CRUD de serviços + histórico de checks/incidentes + cálculo de latência p50/p95/p99.
  - Flag `--seed services.json` para importar serviços iniciais.
  - Endpoint `GET /api/v1/events` enviando eventos em tempo real via SSE (removendo o cliente do broker quando `r.Context().Done()` dispara).
- **Critérios de aceite:**
  - Testes de API com `httptest.NewRecorder` / `httptest.NewServer` validando CRUD, RFC 7807 em payloads inválidos ou grandes demais, seed idempotente e desconexão limpa de clientes SSE sob `-race`.

### Marco 4 — Janela de Deploy + Webhooks Assíncronos com Retry/Backoff (3–4 dias)
- **Foco em Go & Resiliência:** coordenação concorrente de estado (`DEPLOYING`), poll acelerado de readiness, timeout de deploy, fila dedicada de notificações com retry + exponential backoff + jitter, reutilização da proteção anti-SSRF nos webhooks e sanitização de logs (nunca logar `webhook_url` completo, pois URLs de Discord contêm token secreto).
- **Entregáveis:**
  - Endpoints `/deploy/start` e `/deploy/cancel` e timeline `/deployments` com cálculo de downtime real e confirmação de versão.
  - Pacote `internal/notifier`: consome eventos de transição (`DOWN`, `UP`, `DEPLOY_TIMEOUT`, `DEPLOY_SUCCESS`) em uma fila separada e entrega via HTTP POST para Discord/webhook genérico com até `K` tentativas em backoff exponencial.
- **Critérios de aceite:**
  - Teste de ponta a ponta simulando um serviço que cai durante `DEPLOYING` (não dispara alerta `DOWN`), sobe com nova versão (fecha deploy, calcula downtime real, notifica sucesso), um cenário zero-downtime (`downtime_ms == 0`) e outro onde excede o timeout (dispara `DEPLOY_TIMEOUT`).
  - Teste do `notifier` contra servidor falso que retorna `500` duas vezes e `200` na terceira, comprovando retry com backoff sem travar o motor principal.

### Marco 5 — Persistência SQLite (SQL Puro) + Autenticação Multiusuário (4–5 dias)
- **Foco em Go & Segurança:** `database/sql`, WAL mode no SQLite (`PRAGMA journal_mode=WAL`, `PRAGMA foreign_keys=ON`, `PRAGMA busy_timeout=5000`, `PRAGMA synchronous=NORMAL`, cuidado com `SetMaxOpenConns(1)` para escritas para evitar `SQLITE_BUSY`), migrations embutidas com `//go:embed`, Argon2id, JWT, API Tokens com hash SHA-256 + `crypto/subtle.ConstantTimeCompare`, isolamento por `user_id` (anti-IDOR **também no SSE Broker**), rate limiting básico no login e flag `--allow-signup`.
- **Entregáveis:**
  - `SQLiteStore` plugado no lugar do `MemoryStore` sem alterar as regras do `engine`.
  - Módulo `internal/auth`: cadastro, login (JWT), CRUD de API Tokens e middleware que aceita `Authorization: Bearer <jwt-ou-api-token>` e injeta o `userID` no `context.Context`.
- **Critérios de aceite:**
  - Mesma suíte de testes de contrato rodando contra `MemoryStore` e `SQLiteStore` (SQLite `:memory:` ou temp file).
  - Testes explícitos de **anti-IDOR**: Usuário B tentando ler, editar, deletar, iniciar deploy ou receber eventos SSE de um serviço do Usuário A é bloqueado/isolado.
  - Testes de revogação de API Token e login com senha inválida.

### Marco 6 — CLI / Visualização ao Vivo no Terminal (`watch`) (2–3 dias)
- **Foco em Go:** `flag` (ou subcomandos limpos), cliente HTTP consumindo sua própria API e parser de stream SSE no cliente para renderizar a tabela em tempo real no terminal.
- **Entregáveis:**
  - Subcomandos `tucano serve`, `tucano watch`, `tucano services` e `tucano deploy start`.
- **Critérios de aceite:**
  - Teste do cliente SSE e do formatador de tabela de status (incluindo destaque visual para `UP`, `DEGRADED`, `DOWN`, `DEPLOYING` e alerta de TLS próximo do vencimento).

### Marco 7 — Empacotamento e Deploy Real em Cloud/VM (1–2 dias)
- **Foco em Go & Cloud/Linux:** cross-compilation (`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build`), Dockerfile multi-stage (`scratch` ou `distroless`, binário < 20MB) ou unit file `systemd` na VM + README técnico com arquitetura e benchmarks.
- **Entregáveis:**
  - Binário único rodando de verdade monitorando pelo menos 1 aplicação sua na cloud (ou local/Docker) com alerta chegando no Discord!

### Fase Pós-MVP (Marco 8 — Futuro: Dashboard Web Animado)
- **Conceito visual (Cena Aérea acima das Nuvens):**
  - Cada serviço monitorado é representado por um **avião Tucano voando acima das nuvens** (referência direta aos serviços hospedados em cloud).
  - As **animações mudam em tempo real** via stream SSE (`GET /api/v1/events`) conforme o estado da máquina de estados:
    - `UP` — voo estável em cruzeiro acima das nuvens.
    - `DEGRADED` — turbulência/oscilação visual e alerta âmbar.
    - `DOWN` — falha/queda ou alerta vermelho de emergência (Mayday).
    - `DEPLOYING` — descida para pista/hangar durante a atualização e nova decolagem ao confirmar `UP` + nova versão.
  - **Interação de Zoom:** ao clicar em um avião Tucano, a interface dá **zoom na aeronave** e abre o painel detalhado do serviço (latência p50/p95/p99, versão atual, dias restantes do certificado TLS, histórico de checks, incidentes e timeline de deploys).
- **Arquitetura:** consome exatamente a mesma API REST + SSE já pronta no MVP (podendo ser embutido no binário Go via `//go:embed` ou construído em React/Angular + GSAP/SVG/Canvas).

---

## 8. Política de Dependências (Para Forçar Aprendizado Real)

- **100% Biblioteca Padrão (proibido usar framework):** roteamento HTTP (`net/http`), JSON (`encoding/json`), logging (`log/slog`), concorrência (`sync`, `context`), HTTP client, flags/CLI básica e testes (`testing`, `httptest`).
- **Pacotes externos permitidos (apenas onde a stdlib não implementa):**
  1. SQLite pure-Go (ex: `modernc.org/sqlite`) — permite compilar estaticamente com `CGO_ENABLED=0`!
  2. `golang.org/x/crypto/argon2` — hash de senha padrão oficial da equipe Go.
  3. Biblioteca JWT enxuta (ex: `github.com/golang-jwt/jwt/v5`).
  4. *(Opcional no Marco 6)* TUI leve se quiser ir além de ANSI puro no terminal (ex: `charmbracelet/bubbletea`).

---

## 9. Como Trabalharemos em Cada Marco

1. Trabalhamos direto neste repositório (`tucano`, já com Go 1.27 instalado).
2. Você estuda os conceitos do marco e implementa o código + testes na mão.
3. Ao finalizar o marco (ou travar conceitualmente), me chama aqui:
   - Faço **code review socrático** focado em Go idiomático, concorrência, segurança e contraste com Java/Quarkus (sem reescrever tudo por você, apontando *por que* algo pode dar race condition, leak de goroutine ou ficar menos idiomático).
   - Validamos juntos os critérios de aceite antes de destravar o próximo marco.
