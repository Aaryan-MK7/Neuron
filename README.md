# Neuron

**Observe. Route. Optimize.**

Self-hosted AI inference infrastructure for connecting model runtimes, making routing decisions explainable, and evaluating latency, throughput, GPU pressure, and cache reuse.

> **Status: In development — runnable scaffold, not an inference product.** A loopback-only Go status service, tested routing/admission foundations, and React development console are implemented. Inference, authentication, durable storage, and runtime integration remain unimplemented. No benchmark results or performance improvements are claimed.

**Design revision:** v0.2 · 2026-12-08 · service version `0.2.0-dev`

**First usable target:** one Go gateway routing streaming text-generation requests to explicitly registered runtime replicas.

## Contents

- [Implemented scaffold](#implemented-scaffold)
- [Local development](#local-development)
- [Scaffold verification](#scaffold-verification)
- [Product scope](#product-scope)
- [Architecture](#architecture)
- [Request lifecycle](#request-lifecycle)
- [Routing and admission](#routing-and-admission)
- [Runtime adapters](#runtime-adapters)
- [Cache intelligence](#cache-intelligence)
- [State and persistence](#state-and-persistence)
- [Proposed interfaces](#proposed-interfaces)
- [Failure semantics](#failure-semantics)
- [Security and privacy](#security-and-privacy)
- [Observability](#observability)
- [Deployment and operations](#deployment-and-operations)
- [Validation and benchmarks](#validation-and-benchmarks)
- [Implementation milestones](#implementation-milestones)
- [Proposed repository layout](#proposed-repository-layout)
- [Relationship to Nexus](#relationship-to-nexus)
- [Architecture decisions and evolution](#architecture-decisions-and-evolution)

## Implemented scaffold

- **Service:** `neuron serve`, `neuron version`, and `neuron config check`; finite validated HTTP/shutdown timeouts, JSON process logs, and graceful shutdown.
- **HTTP:** `GET /healthz`, `/version`, and `/api/v1/status` report `service: "neuron"`, `live: true`, `ready: false`, and `status: "development"`. `/readyz` returns `503 not_ready`. Inference/control operations and metrics return `501`; no inference or configuration writes are accepted.
- **Primitives:** a bounded concurrency semaphore with cancellation and idempotent release; copy-safe replica snapshots; pure eligibility/least-outstanding selection with stable rotating ties. Selection validates exact deployment identity, scope, capabilities, labels, freshness, drain/circuit state, and capacity.
- **Console:** a React/TypeScript status view with manual refresh, bounded requests, outage/recovery handling, responsive layout, and explicit implemented/deferred lists. It reads the actual backend and never invents replicas, metrics, or generation results.
- **Verification:** Go unit/race and executable integration tests, frontend unit/type checks, real-browser tests, Make targets, and a Linux CI workflow.

The semaphore is **not** a FIFO queue, fairness policy, or bounded pending-request queue. The router is a pure selector: it does **not** atomically reserve capacity or dispatch requests. Runtime/store packages expose provisional interfaces, not adapters or SQLite implementations. Metrics, traces, health polling, authentication, streaming, and cache affinity are deferred.

The architecture sections after these development instructions describe the **target system**, not additional shipped behavior.

## Local development

Requires Go **1.27+**, Node **22.12+**, npm, and Make. Use a Go installation on `PATH`, or supply `GO=/absolute/path/to/go` to Make. No model runtime, GPU, database, or credentials are required for this scaffold.

From the repository root:

```sh
make web-install build
./bin/neuron config check
./bin/neuron version
./bin/neuron serve
```

In a second terminal, run `make web-dev` and open **http://127.0.0.1:5173**. The backend defaults to **127.0.0.1:8080**. A live backend must still display **Not ready**.

For custom ports, start the backend with `NEURON_LISTEN=127.0.0.1:8082 ./bin/neuron serve` and the console with `NEURON_API_TARGET=http://127.0.0.1:8082 npm --prefix web run dev -- --port 5175`.

Available timeout settings are `NEURON_READ_HEADER_TIMEOUT`, `NEURON_READ_TIMEOUT`, `NEURON_WRITE_TIMEOUT`, `NEURON_IDLE_TIMEOUT`, and `NEURON_SHUTDOWN_TIMEOUT`. Values are positive Go durations up to `5m`; header timeout must not exceed read timeout. Defaults are `5s`, `10s`, `10s`, `30s`, and `5s`, respectively.

Backend listeners require literal loopback IPs and explicit ports. Vite dev/preview listeners reject public-host overrides, and the API target must be a loopback HTTP origin with an explicit port and no credentials, path, query, or fragment. These restrictions do **not** implement authentication; do not publish or reverse-proxy this development service.

`npm --prefix web run build` checks TypeScript and creates `web/dist`. `npm --prefix web run preview` serves those assets locally on port **4173**, using the same API-target setting. Preview is a verification server, not a production deployment.

## Scaffold verification

Install dependencies and Playwright's Chromium once, then run the complete repeatable checks:

```sh
make web-install
npm exec --prefix web -- playwright install chromium
make check integration
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...
```

`make check` checks Go formatting, vets/builds the service, runs uncached Go tests with the race detector, and runs frontend unit tests, TypeScript checks, and production builds. `make integration` runs the executable integration package and the browser suite. The race detector requires a supported native Go/C toolchain. On Linux, Playwright may require `playwright install --with-deps chromium`; CI installs those dependencies.

If Chrome is already installed, `PLAYWRIGHT_CHANNEL=chrome make integration` uses it instead. `make fmt` formats Go sources; `make test` runs Go tests without the race detector.

Executable tests build and launch the real service on isolated loopback ports and verify HTTP contracts, configuration rejection, and graceful process shutdown. Browser tests launch the real backend and Vite, check status/refresh, 1440/390/320px layouts, backend outage/restart, invalid readiness responses, and production preview. Processes and temporary binaries are cleaned up. These tests do **not** validate inference, runtime compatibility, or GPU behavior.

## Product scope

An application should not need to know which machine hosts a model, whether a replica is saturated, or which routing policy produced a decision. Neuron's intended role is the control and observability layer around existing inference engines.

The first deployment serves one trusted operator or team in a private environment. The baseline is a modular monolith, not a fleet of independent microservices.

### Intended capabilities

- A stable, explicitly limited OpenAI-compatible text-generation surface.
- Model aliases mapped to verified deployment identities and capabilities.
- Health-aware routing, bounded admission, deadlines, and streamed responses.
- Per-replica load visibility and optional host/GPU telemetry.
- Traceable decisions explaining candidate filtering and worker selection.
- Later, measured cache-affinity policies and recommendations for replica placement.

### Ownership boundaries

**Neuron owns** authentication, API validation, admission, replica selection, stream proxying, routing policy, operational metadata, and end-to-end measurements.

**The runtime owns** tokenization, prompt rendering, inference, continuous batching, model weights, GPU memory allocation, KV-cache implementation, and any tensor or pipeline parallelism it supports.

**The operator initially owns** starting runtimes, downloading models, selecting compatible hardware, and registering reachable endpoints. Neuron does not initially install software or move model weights between machines.

### Non-goals for the first release

- A new transformer engine, custom CUDA kernels, or a replacement for llama.cpp/vLLM.
- Training, arbitrary job scheduling, or transparent pooling of GPU memory across hosts.
- Full OpenAI API parity, multimodal inference, or automatic cross-model substitution.
- Response caching, distributed KV-cache transfer, or guaranteed cache hits.
- Public multi-tenant hosting, billing, autonomous scaling, or high availability.

## Architecture

```mermaid
flowchart LR
  App["Application / SDK"] --> API["Go gateway<br/>authentication and validation"]
  API --> Admission["Bounded admission<br/>deadlines and reservations"]
  Admission --> Router["Router<br/>eligibility and policy"]
  Router --> Adapters["Runtime adapters"]
  Adapters --> Llama["llama.cpp replicas"]
  Adapters --> VLLM["vLLM replicas"]
  Poller["Health and telemetry poller"] --> Llama
  Poller --> VLLM
  Poller --> Snapshot["In-memory replica snapshot"]
  Snapshot --> Router
  Admin["CLI / React dashboard"] --> Control["Control API"]
  Control --> DB[("SQLite<br/>configuration and audit metadata")]
  DB --> Snapshot
  API --> Telemetry["Metrics and traces"]
  Router --> Telemetry
```

The gateway, control API, router, polling loops, and adapter implementations live in one Go service initially. They have separate packages and ownership, not separate network hops. The future React/TypeScript dashboard consumes the same authenticated control API as the CLI.

### Component responsibilities

1. **Gateway:** validate a bounded request body, authenticate the caller, resolve model aliases, enforce quotas, and stream bytes with cancellation propagation.
2. **Admission controller:** manage bounded queues and atomic reservations. Request concurrency is governed by local accounting, not just eventually consistent backend metrics.
3. **Router:** filter incompatible replicas, rank eligible candidates, and record the policy version and reason for selection.
4. **Registry/control service:** validate configuration changes, manage replica draining, and publish versioned in-memory snapshots.
5. **Runtime adapters:** translate the supported API subset and normalize capabilities, readiness, errors, and available measurements.
6. **Poller:** collect independent liveness, readiness, load, and optional GPU observations with observation timestamps.
7. **Telemetry pipeline:** export bounded, non-blocking metrics and traces; telemetry export failure must not stop inference.

SQLite stores low-volume operational state. It is not a required synchronous write for each streamed chunk or token, and it is not a time-series database.

## Request lifecycle

```mermaid
sequenceDiagram
  participant C as Client
  participant G as Gateway
  participant R as Admission / router
  participant E as Runtime
  C->>G: Chat completion request
  G->>G: Authenticate, validate, resolve alias
  G->>R: Acquire bounded admission slot
  R->>R: Filter, select, reserve replica capacity
  R-->>G: Replica and decision metadata
  G->>E: Request with remaining deadline
  E-->>G: Headers and streamed events
  G-->>C: Forward bounded stream
  E-->>G: Completion or error
  G->>R: Release reservation exactly once
  G->>G: Record outcome and timing
```

1. Assign a request ID and establish one total deadline covering queue wait, upstream connection, and generation.
2. Resolve the requested alias to a configuration revision. Pin that revision for the lifetime of the request.
3. Check that the requested parameters are supported by at least one registered deployment. Reject unsupported semantics rather than silently dropping fields.
4. Enter a bounded FIFO queue within the caller's quota. Reject when the queue is full or its wait budget expires.
5. Select and reserve capacity atomically. If a concurrent request consumes the last slot, re-evaluate within the existing queue/deadline budget.
6. Dispatch through the selected adapter, validate the upstream response, and forward the supported server-sent event stream.
7. Propagate disconnects and cancellation upstream. Release local resources on every terminal path, including panics and write failures.
8. Mark completion only after the expected terminal signal. An interrupted stream is not a successful response.

Buffer sizes, queue limits, body limits, connect timeout, first-output timeout, idle-stream timeout, and total timeout must be explicit configuration fields with finite validated values. A deployment may raise them; zero must not silently mean unlimited.

Client backpressure must not cause unbounded buffering. If the client cannot drain the bounded write buffer within the write timeout, abort the upstream request and record a slow-client outcome.

## Routing and admission

### Eligibility before optimization

A replica is eligible only when all required checks pass:

- It belongs to the resolved alias and the authorized routing pool.
- Its configured model identity, revision, tokenizer/chat-template identity, context limit, and API capabilities match the deployment contract.
- It is administratively enabled, ready, not draining, and outside its circuit-open period.
- Readiness information is fresh enough and its local reservation limit is not exhausted.
- The request fits the configured input/output bounds and any required hardware labels.

Different quantizations or runtime versions may change behavior. They are distinct deployment variants; an operator must explicitly group acceptable variants behind an alias. Neuron must not treat matching marketing model names as proof of equivalence.

### Initial selection policy

Use **least outstanding reservations**, with a stable rotating tie-breaker, after eligibility filtering. This is deterministic enough to test and does not depend on GPU metrics being available.

The reservation covers both dispatch-in-progress and active streaming work. Release it exactly once when the upstream request has terminated or been abandoned. Backend-side work may outlive an unsuccessful cancellation; record that uncertainty rather than claiming the GPU is idle.

Later policies may combine normalized queue delay, runtime load, and cache affinity. Each added signal needs a documented unit, freshness window, missing-value behavior, and benchmark evidence. GPU utilization alone is not an inference scheduler.

### Overload and fairness

- Apply a per-credential concurrency cap and a bounded global pending queue.
- Use FIFO admission initially; per-credential caps bound each caller's contribution but do not by themselves guarantee fair sharing.
- Do not promise strict weighted fairness or starvation freedom beyond the tested policy.
- Reject unsupported or invalid requests with `400`, unauthorized requests with `401`/`403`, and configured admission-limit exhaustion with `429`.
- Return `503` when no compatible healthy replica is available, and `504` when a request exceeds its deadline before streaming begins.
- Never queue indefinitely waiting for a model to appear.

## Runtime adapters

Start with a llama.cpp adapter and add vLLM after the gateway contract is covered by tests. Both are external services, not embedded engines.

Each adapter must define:

- Runtime version identification and an explicit tested-version range.
- Model discovery, readiness probing, and the supported request/response fields.
- Streaming framing, completion detection, error mapping, and cancellation behavior.
- Context-length/tokenization support and how unknown token counts are represented.
- Optional metrics with their units and availability; missing metrics remain unknown.

The [llama.cpp server interface](https://github.com/ggml-org/llama.cpp/tree/master/tools/server) and [vLLM serving interface](https://docs.vllm.ai/en/latest/serving/online_serving/) expose different capabilities despite overlapping OpenAI-compatible APIs. Compatibility must be established by adapter contract tests, not by assuming identical endpoints or metrics.

**Context validation:** use a verified tokenizer adapter when available. Without one, enforce body/output bounds and the configured deployment limit, but delegate exact context validation to the runtime. Do not describe a character-count estimate as an exact token count.

**Telemetry sources:** runtime metrics describe queues and cache behavior; optional host collectors describe hardware. Initial GPU telemetry targets NVIDIA through an opt-in collector. CPU-only operation must remain usable, and unsupported Apple/AMD GPU metrics must be displayed as unavailable, not zero.

## Cache intelligence

Three concepts must remain distinct:

1. **Runtime prefix/KV caching:** actual cache storage and reuse inside an engine.
2. **Routing affinity:** Neuron choosing a replica likely to retain useful prefix state.
3. **Response caching:** replaying a previous output without generation; out of scope initially.

The first gateway works without cache affinity. A later opt-in policy may use a bounded, expiring map keyed by authenticated routing scope, exact deployment identity, and an opaque affinity key. The caller must use a stable prefix identity for the hint to be useful. A hint is not proof that a cache entry exists.

If token-aware prefix matching is later added, keys must account for tokenizer, rendered prompt, model revision, adapter/LoRA, and other runtime cache-compatibility requirements. Do not infer compatibility from a substring of raw user text.

Additional constraints:

- Capacity, readiness, and authorization always outrank affinity.
- Reset affinity on model reload, runtime restart, or deployment-identity change.
- Do not share affinity metadata across authorization scopes or persist raw prompts.
- Bound map size and expiry; affinity is disposable state, not a correctness dependency.
- Distinguish predicted affinity from runtime-reported cache hits in the dashboard.
- Treat aggregate cache hit rates as aggregate observations, not per-request evidence.
- Do not claim remote KV transfer, ownership of engine cache blocks, or guaranteed reuse.

[vLLM prefix caching](https://docs.vllm.ai/en/latest/features/automatic_prefix_caching/) can reduce repeated prefill work for compatible prefixes; it does not eliminate autoregressive decode work. Any claimed Neuron improvement must isolate routing effects from the runtime's own caching.

## State and persistence

### Durable entities

- **Model alias:** public name, deployment-group ID, authorization pool, and revision.
- **Deployment identity:** model/revision, tokenizer/template identity, variant, capabilities, and declared limits.
- **Replica:** stable ID, operator-approved endpoint, adapter type, credential reference, concurrency limit, labels, and drain state.
- **Policy revision:** named strategy, validated parameters, revision, and activation time.
- **Audit event:** actor, configuration action, affected IDs, revision, and timestamp; no prompt or credential contents.

Store metadata in SQLite with migrations, foreign keys, short transactions, a busy timeout, WAL mode, and an explicit durability setting. Use `synchronous=FULL` for durable configuration acknowledgments. Database files must be on local storage: [SQLite WAL](https://sqlite.org/wal.html) is not a multi-host/network-filesystem coordination mechanism.

### Ephemeral state

In-flight reservations, queue entries, circuit state, current health snapshots, rolling load estimates, and affinity maps live in memory. Replica observations include `observed_at`, source, and validity.

After restart, drop old ephemeral state and require fresh readiness checks before routing. The gateway does not resume interrupted streams. Client retries after a restart may duplicate backend work.

Configuration writes commit before a new immutable snapshot is published. Each response from the control API includes the active configuration revision. Do not put a SQLite query on the per-token path.

## Proposed interfaces

**These are target contracts.** Only the development status/readiness routes described above exist with scaffold semantics; inference, control, and metrics functionality below remains deferred.

### Inference surface

- `GET /v1/models`: list only model aliases authorized for the caller.
- `POST /v1/chat/completions`: text-only chat; initially `model`, `messages`, `stream`, and a documented subset of sampling/output limits.
- Streaming: supported OpenAI-style SSE events, explicit completion handling, bounded event size.

Tool calling, embeddings, multimodal inputs, arbitrary extension fields, and full API parity are deferred until their adapter contracts exist. Unknown or unsupported fields are rejected with a useful error.

Errors before response commitment use a structured error body with a stable error code and request ID. After response headers or stream data are committed, preserve HTTP semantics: use a compatible stream error when possible and otherwise terminate the connection. A stream error must not be followed by a successful completion marker.

### Control and operator surface

- `GET /healthz`: process liveness, not proof that a model can serve.
- `GET /readyz`: configuration/store readiness and at least one freshly ready serving route.
- `GET /metrics`: protected Prometheus scrape endpoint.
- `GET /api/v1/replicas` and `GET /api/v1/routing-decisions`: bounded operational views.
- `POST /api/v1/replicas`: admin-only registration with endpoint validation.
- `PATCH /api/v1/replicas/{id}`: revision-checked configuration or drain changes.

Administrative credentials are distinct from inference credentials. Administrative endpoints must not become writable merely because the inference API is reachable.

## Failure semantics

- **Failure before dispatch:** release admission/reservations and return an explicit error. Selecting another eligible candidate is allowed within the original deadline.
- **Failure after dispatch:** no automatic retry by default, even if the caller has not received a token. An upstream timeout does not prove that generation never started.
- **Partial response:** never replay or switch replicas mid-stream. Terminate and mark the request incomplete.
- **Client disconnect:** cancel the upstream context and close the connection; record that cancellation is best-effort unless the adapter confirms termination.
- **Stale readiness:** exclude the replica once its configured freshness window expires. Missing optional GPU metrics alone do not imply unhealthy inference.
- **Repeated upstream failure:** open a per-replica circuit, probe in a bounded half-open state, and only restore service after successful readiness evidence.
- **Gateway shutdown:** stop admission, drain existing streams up to a finite grace period, then cancel remaining work.
- **Store unavailable:** keep an already validated serving snapshot while rejecting configuration writes and marking control readiness degraded; a fresh process fails closed if it cannot load its initial configuration.
- **Telemetry export failure:** drop/buffer only within bounded limits and increment local drop counters; never stall the data path.

Request IDs are for correlation, not an exactly-once or idempotency guarantee. A future retry mode must be opt-in, bounded, and explicit about duplicate generation and usage.

## Security and privacy

The private-network baseline still requires authentication and transport protection.

- Default listeners bind to loopback; remote access requires deliberate configuration and TLS, directly or through an operator-managed reverse proxy.
- Separate inference and administration permissions. Store API-token verifiers, not reusable plaintext tokens; redact authorization headers.
- Protect runtime connections with TLS and credentials where supported, or isolate unauthenticated runtime ports on a private network. Do not expose them publicly.
- Registration accepts only operator-approved destinations and schemes. Validate resolved addresses, restrict egress, and revalidate redirects/resolution to prevent an administrative endpoint from becoming an SSRF proxy.
- Do not fetch arbitrary user-supplied URLs, model files, templates, or code.
- Bound request size, queue depth, stream buffers, output limits, and timeouts to limit resource exhaustion.
- Do not record prompts, generated text, API keys, or authorization headers by default. Traces contain IDs, timings, policy metadata, and error classes.
- Restrict CORS, protect browser-authenticated admin writes against CSRF if cookie authentication is introduced, and avoid persistent browser storage of admin secrets.
- Keep backend credentials outside SQLite and version control; store references to restricted secret files or process-environment names.

One trusted operator is the initial trust model. Request-level access control and scoped affinity are not a claim of hostile-tenant isolation.

## Observability

Use OpenTelemetry instrumentation in Go, Prometheus-compatible metrics, and a React/TypeScript operational dashboard. A collector is optional and must not be needed for routing correctness.

### Measurements

- Request rate, status/error class, active requests, queue depth, and rejection count.
- Queue wait, upstream connect time, end-to-end latency, and time to first content output.
- Per-replica readiness age, reservation utilization, circuit transitions, and adapter errors.
- Runtime-reported input/output tokens and cache metrics when available.
- Optional GPU memory usage/utilization and host resource observations with source/freshness.

Use monotonic elapsed timing within a process. Do not subtract wall-clock timestamps from separate hosts to invent precise stage latency. Gateway first-content latency and runtime token-level TTFT are different measurements. SSE events may contain multiple tokens; event spacing is not necessarily inter-token latency.

Keep model/replica/policy labels bounded. Never put request IDs, prompts, affinity keys, or arbitrary user labels into metric labels. Detailed sampled routing traces can use a request ID without creating metric cardinality explosions.

## Deployment and operations

### Intended first topology

One Go process with a local SQLite volume, reaching one or more separately operated runtimes over a private network. The dashboard is static assets served by the same service once implemented. Start without Kubernetes, Redis, a message broker, or a required observability stack.

Operational expectations:

- Persist configuration and audit metadata, not live generation state.
- Back up SQLite with its online backup facilities or while the process is stopped; do not copy only the main database file during live WAL writes.
- Drain a replica before a planned model reload and invalidate its previous capability/affinity snapshot.
- Validate endpoint reachability and compatibility before enabling a new configuration.
- Expose readiness separately from liveness so an unavailable model does not trigger a process-restart loop.
- Document supported runtime versions and deployment resource limits with the first runnable release.

The local scaffold startup commands are documented above. A production installation, authenticated deployment, embedded dashboard, SQLite volume, and runtime-backed serving are not implemented yet.

## Validation and benchmarks

### Correctness gates

- Unit/property tests for eligibility, stable selection, queue bounds, and exactly-once local reservation release.
- Adapter contract tests with recorded synthetic fixtures and real pinned runtime versions.
- Streaming tests for split SSE frames, oversized events, slow clients, disconnects, and missing completion signals.
- Fault tests for failed connections, ambiguous timeouts, stale health, saturated replicas, gateway restart, and unavailable metrics.
- Security tests for endpoint registration/SSRF, scope isolation, secret redaction, and resource limits.
- Concurrency/race tests for admission, reload/drain transitions, and snapshot publication.

### Reproducible performance evaluation

Compare direct-to-runtime, Neuron static routing, least-reservations routing, and later affinity-aware routing on the same hardware, model revision, quantization, runtime version, and runtime configuration.

Record:

- Input/output token distributions, concurrency and arrival process, warm-up, run duration, seeds, and cancellation rate.
- Cold/warm model state and runtime cache settings; run cache-disabled and cache-enabled controls when evaluating affinity.
- Success/error/rejection rate, queue wait, first-content latency, p50/p95/p99 completion latency, and completed output tokens per second.
- Gateway CPU/memory overhead and runtime/GPU measurements where available.
- Repeated trials and variability; include rejected/failed requests rather than reporting successful requests alone.

Use a pinned, generated or explicitly redistributable workload without real private prompts. Do not compare unlike model variants or conflate upstream batching gains with Neuron routing gains.

**No numerical latency, throughput, availability, or cache-hit target is a measured result today.** Set release budgets after a working baseline is measured on documented hardware.

## Implementation milestones

The v0.2 scaffold establishes package boundaries and local verification before milestone 1. None of the product milestones below is complete.

### 1. Observable single-runtime proxy

Build the Go service, bounded validation/admission, llama.cpp adapter, streaming/cancellation, authentication, and baseline metrics.

**Acceptance:** one synthetic request completes through a pinned runtime; partial streams, deadlines, queue saturation, and disconnected clients have automated coverage. Installation instructions are added only after this works.

### 2. Multiple replicas and durable control

Add aliases, SQLite migrations, registry API, health freshness, draining, least-reservations routing, and the vLLM adapter.

**Acceptance:** incompatible or stale replicas are never selected; concurrency accounting survives error paths; restart reloads configuration without claiming to resume streams.

### 3. Explainable operations

Add the dashboard, routing-decision traces, optional GPU collector, and reproducible comparison harness.

**Acceptance:** an operator can explain a selection/rejection and reproduce baseline overhead measurements.

### 4. Evidence-led cache and placement policies

Add opt-in affinity and compare against the prior routing baseline. Start with recommendations, not autonomous runtime relocation.

**Acceptance:** benefits and regressions are published with workload/runtime details; missing telemetry and invalidated affinity cannot break correctness.

These are dependency-ordered deliverables, not shipped features or delivery-date promises.

## Proposed repository layout

```text
cmd/neuron/                # Go service entry point
internal/gateway/          # HTTP validation, SSE, cancellation
internal/admission/        # Queues, quotas, atomic reservations
internal/router/           # Eligibility and versioned policies
internal/registry/         # Aliases, deployments, replica snapshots
internal/runtime/          # Adapter contracts and implementations
internal/store/            # SQLite repositories and migrations
internal/telemetry/        # Metrics, tracing, observations
web/                       # React/TypeScript dashboard
bench/                     # Reproducible workloads and reports
tests/                     # Contract, integration, fault tests
```

This is the target layout. The command, internal packages, `web/`, and `tests/integration/` now exist with the limited scaffold behavior described above. The comments describe their intended eventual responsibilities; `bench/`, runtime implementations, SQLite migrations, and product fault/benchmark harnesses do not exist yet.

## Relationship to Nexus

[Nexus](https://github.com/Aaryan-MK7/Nexus) coordinates independent tasks across trusted machines. Neuron coordinates requests across inference runtimes. Either project must work without the other.

A later integration may let Nexus provision or supervise runtime processes and publish ready endpoint metadata. Neuron would still own request admission, model compatibility, routing, streaming, and cache policy; Nexus would own host-level resource reservations and process lifecycle.

The initial Nexus batch-task contract is not a long-lived service supervisor. That lifecycle extension, readiness handoff, draining, credentials, and failure ownership must be designed before integration. Never have two schedulers independently reserve the same host capacity.

## Architecture decisions and evolution

### Decisions in baseline v0.1

- **One Go service before microservices:** fewer failure boundaries and measurable overhead. Split only when independent scaling or isolation is demonstrated.
- **Existing engines before custom inference:** concentrate on routing and operations without duplicating mature GPU execution.
- **Deterministic admission before adaptive optimization:** correctness must not depend on optional or stale telemetry.
- **SQLite for control metadata:** simple private deployment; not distributed state or a token-level write path.
- **No transparent retry after dispatch:** ambiguity is visible instead of hidden as duplicate generation.
- **Runtime-owned caching:** affinity is a probabilistic optimization, not shared KV memory.

### Updating the design

This README is the living architecture source of truth, not a claim that the first design is permanent.

For every material change:

1. State the observed problem or new requirement and the affected contract.
2. Describe alternatives, the selected trade-off, compatibility/migration impact, failure behavior, and security implications.
3. Update diagrams, data entities, APIs, milestones, and operational instructions in the same change as the implementation.
4. Add or revise tests and measurements that justify the decision.
5. Update the design revision/date below. Move features into an implemented-status section only when checked-in code and reproducible verification support them.

Do not silently turn a proposed API into documentation for a different implemented API. When a decision becomes too large for this README, introduce a focused design record and link it here without making the primary architecture ambiguous.

### Design history

- **v0.2 · 2026-12-08:** runnable loopback-only development service and console; tested admission/registry/router primitives; explicit fail-closed readiness; repeatable Go/frontend/browser validation and CI. No change to the target product architecture or inference guarantees.
- **v0.1 · 2026-12-08:** initial documentation-only baseline; modular gateway, runtime adapters, conservative streaming/retry semantics, and staged cache-aware optimization.
