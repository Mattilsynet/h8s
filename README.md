# h8s - HTTPToNATS - Event-Gapped Ingress

This is a infrastructure solution you may use to get http and websocket traffic into NATS.

It is designed for workloads that connect directly to NATS and act as responders on "by-convention" subjects.

The motivation for creating this is to never directly expose our wasmcloud environments or other workloads
directly. They should not have any incoming infrastructure requirements.

> *Just egress!*

<!-- end_slide -->

## Diagram - Vision 

```mermaid +render
graph LR

    client
    geodns
    subgraph IngressA
        h8s-a
    end

    subgraph IngressB
        h8s-b
    end

    subgraph IngressC
        h8s-c
    end

    subgraph NATS
        direction TB
        subgraph NATS-A
            NATS-A-Account[NATSAccount]
        end
        subgraph NATS-B
            NATS-B-Account[NATSAccount]
        end
    end

    subgraph Cloud 
       CloudApp[YourApp<br>/endpoint1]
    end

    subgraph DC
        DCApp[YourApp<br>/endpoint2]
    end

    subgraph wasmCloud 
        subgraph Cloud 
            WCApp1[YourApp<br>/endpoint3]
        end
        subgraph DC 
            WCApp2[YourApp<br>/endpoint4]
        end
    end

    client --> geodns
    client -..->|http,ws| h8s-a
    client -..->|http,ws| h8s-b
    client -..->|http,ws| h8s-c
    
    NATS-A ==> |gateway| NATS-B
    NATS-B ==> |gateway| NATS-A

    h8s-a -...->|pub,sub| NATS
    h8s-b -...->|pub,sub| NATS
    h8s-c -...->|pub,sub| NATS

    CloudApp -.->|pub,sub| NATS
    DCApp -.->|pub,sub| NATS
    WCApp1 -.->|pub,sub| NATS
    WCApp2 -.->|pub,sub| NATS
    
```


## Diagram 1 - Workloads connected to NATS

```mermaid +render
graph TB 
    client

    subgraph edge-infrastructure 
        h8s
    end

    subgraph NATS-Infrastructure
        subgraph Account
            subject
            inbox
        end
    end

    subgraph workloads-with-nats
        workload
    end

    client --> |http,ws| h8s
    h8s --> |pub| subject 
    h8s --> |sub| inbox
    workload --> |subscribe| subject
    workload --> |publish| inbox
```
<!-- end_slide -->

## Diagram 2 - Workloads connected via h8srd (Reverse Daemon)

```mermaid +render
graph TB 
    client[HTTP Client]

    subgraph edge-infrastructure 
        h8sd[h8sd]
    end

    subgraph NATS-Infrastructure
        subgraph Account
            subject
            inbox
            control[h8s.control.ws.conn.*]
        end
    end

    subgraph Internal-Network
        h8srd
        backend-service[Internal Service<br>:80 or :443]
    end

    client --> |http,ws| h8sd
    h8sd --> |pub| subject 
    h8sd --> |sub| inbox

    h8srd --> |sub| subject
    h8srd --> |pub| inbox
    h8srd --> |sub| control

    h8srd --> |http,ws| backend-service

    note[h8srd acts as a reverse proxy,<br>connecting to local HTTP/WS services<br>via NATS messages]
```
<!-- end_slide -->



## Running the Daemons

### h8sd (Ingress Proxy)

`h8sd` is the ingress point that accepts HTTP/WS connections and forwards them to NATS.

```bash
# Basic usage
./h8sd --nats-url="nats://localhost:4222"

# Bind to a different port (PORT=9090 is equivalent)
./h8sd --port=9090 --nats-url="nats://localhost:4222"

# With credentials and OpenTelemetry
./h8sd \
  --nats-url="nats://demo.nats.io:4222" \
  --nats-creds="./user.creds" \
  --otel-enabled=true \
  --otel-endpoint="localhost:4317"

# With security option (Max Body Size, Host Filters, Request Timeout, Allowed Origins)
./h8sd \
  --nats-url="nats://localhost:4222" \
  --max-body-size=10485760 \
  --host-filters="example.com,api.example.com" \
  --allowed-origins="https://app.example.com,https://admin.example.com" \
  --request-timeout=5s

# Static TLS termination (certificate must cover all served domains via SANs or a wildcard)
./h8sd \
  --nats-url="nats://localhost:4222" \
  --tls-mode="static" \
  --tls-cert="/run/secrets/tls.crt" \
  --tls-key="/run/secrets/tls.key"

# Self-signed TLS for local development (cert generated in memory at startup;
# host filters are added as SANs)
./h8sd \
  --nats-url="nats://localhost:4222" \
  --tls-mode="selfsigned" \
  --host-filters="example.com,api.example.com"
```

`--allowed-origins` is optional; if omitted, WebSocket origins are not restricted.

`h8sd` listens on port `8080` by default. Set `--port` or the `PORT` environment variable to change it; the command-line flag takes precedence.

TLS is disabled by default (`--tls-mode="off"`). Set `--tls-mode="static"` with `--tls-cert` and `--tls-key` to terminate TLS. Both files are required in static mode, and the certificate must cover all served domains via SANs or a wildcard. Misconfigured TLS fails at startup.

For local development, `--tls-mode="selfsigned"` generates a self-signed certificate in memory at startup (a fresh one each run). It is valid for `localhost`, `127.0.0.1`, `::1`, and any `--host-filters` hosts (ports are stripped). Clients must trust the certificate or skip verification; it is not suitable for production.

### h8srd (Reverse Daemon)

`h8srd` runs alongside your backend service, subscribes to NATS subjects, and forwards requests to your local service.

> [!IMPORTANT]
> **Breaking change (per-hostname routing):** `h8srd` now subscribes per hostname.
> You must set `--hostname` (or `H8SRD_HOSTNAME`) for each `h8srd` instance.

#### h8srd configuration reference

| Flag | Env var | Required | Default | Description |
|---|---|---|---|---|
| `--nats-url` | `NATS_URL` | No | `nats://0.0.0.0:4222` | NATS server URL |
| `--nats-creds` | `NATS_CREDS_PATH` | No | empty | Path to NATS credentials |
| `--hostname` | `H8SRD_HOSTNAME` | **Yes** | empty | Public hostname this instance handles |
| `--backend-url` | `H8SRD_BACKEND_URL` | No (recommended) | empty | Local/backend URL (e.g. `http://localhost:8080`) |
| `--queue-group` | `H8SRD_QUEUE_GROUP` | No | empty | Queue group for data subjects |

#### Hostname semantics

- `--hostname`/`H8SRD_HOSTNAME` must match the host your `h8sd` traffic uses for this route.
- In many deployments this includes port in development (for example `localhost:8080`).
- If host matching is inconsistent, you may see **HTTP requests working while WebSocket upgrade/control flow fails**.

#### Recommended run examples

```bash
# CLI flags (recommended)
./h8srd \
  --nats-url="nats://demo.nats.io:4222" \
  --hostname="api.example.com" \
  --backend-url="http://localhost:8080"

# With credentials and queue group
./h8srd \
  --nats-url="nats://demo.nats.io:4222" \
  --nats-creds="./user.creds" \
  --hostname="api.example.com" \
  --backend-url="http://localhost:8080" \
  --queue-group="api-workers"

# Environment-variable style
export NATS_URL="nats://demo.nats.io:4222"
export H8SRD_HOSTNAME="api.example.com"
export H8SRD_BACKEND_URL="http://localhost:8080"
./h8srd
```

#### Multi-instance deployment notes

- Run one or more `h8srd` instances per hostname.
- Queue groups are used for **data subjects** (HTTP/WS frames) for load balancing.
- WebSocket control subjects are intentionally not queue-grouped, so each relevant instance receives control messages.

#### HTTP concurrency and long polls

HTTP requests are dispatched concurrently, with at most 128 active requests per
`ReverseProxy` across all its host/path subscriptions. A slot remains occupied
until the backend response body finishes. Requests above the limit receive an
immediate, finite HTTP 503 rather than spawning more workers or waiting behind
a long poll. WebSocket data and control callbacks retain their existing ordered
dispatch path.

This matters for video and other long-polling applications: a NATS subscription
invokes callbacks serially, so doing a complete HTTP request inside the callback
would otherwise make different clients take turns. Responses still preserve
their per-request ordering, first-message headers and empty streaming EOF.

Backend resolvers and configuration must be safe for concurrent reads; configure
the resolver/host/queue settings before subscribing. HTTP work inherits the
context passed to `SubscribeAll` or `SubscribeForHost`, in addition to the
30-second backend HTTP client timeout. Cancel that context when removing a route
to abort its in-flight HTTP requests. Unsubscribing stops new requests but does
not itself wait for the HTTP workers; NATS connection draining alone is not a
worker-shutdown barrier.

#### Troubleshooting

- **`hostname flag is required` on startup**
  - Set `--hostname` or `H8SRD_HOSTNAME`.
- **HTTP works, WebSocket fails/intermittent WS issues**
  - Verify hostname consistency between ingress host and `H8SRD_HOSTNAME` (including host:port where applicable).
- **Unexpected backend routing**
  - Set `--backend-url`/`H8SRD_BACKEND_URL` explicitly; leaving it unset can cause fallback routing based on request host.

## Message Encryption for Custom NATS Subscribers

`h8sd` can seal request bodies to an `nkeys` curve public key advertised in a
responder's interest, and responders can seal replies back to `h8sd`. The
standalone `pkg/msgcrypto` package implements the primitive; it has no NATS or
HTTP dependencies. It uses the post-quantum xkv2 format (X-Wing + ML-DSA-44);
see `docs/crypto-subscribers.md` for the wire contract and migration notes.

> [!IMPORTANT]
> xkv2 (X-Wing + ML-DSA-44) is **not interoperable** with the legacy xkv1
> (X25519/NaCl box) format. Both ends of a sealed exchange must use the same
> algorithm, and existing xkv1 ciphertext cannot be decrypted after the switch.
> Migrate the proxy and all responder replicas to xkv2 seeds together.

If you are writing a subscriber outside `h8sservice`/`h8sreverse`, see
[docs/crypto-subscribers.md](docs/crypto-subscribers.md) for the wire contract,
interest registration, HTTP and WebSocket handling, response framing, and
multi-replica guidance.

> [!IMPORTANT]
> `h8sd` must run with `--track-interest` to discover responder keys. Without
> it, requests are forwarded without encryption.

## Task-based Project Automation

This project ships with a root `Taskfile.yml` for repeatable local automation and CI consistency.

Install Task (go-task):

```bash
# Linux / macOS via script
sh -c "$(curl --location https://taskfile.dev/install.sh)" -- -d

# Homebrew
brew install go-task
```

Common commands:

```bash
# Show available tasks
task

# Deterministic CI checks (format check, vet, tests, coverage)
task ci

# Build all binaries (h8sd, h8srd, k8srd)
task build

# Heavier race detector checks (run separately)
task test-race
```

Notes:

- `task ci` is verification-oriented and should not mutate tracked files.
- In CI, we enforce a clean working tree after `task ci` (`git status --porcelain` must be empty).
- Race tests are intentionally separate from `task ci` to keep default CI fast and predictable.
- Docker image publishing is performed from tagged releases (`v*`) in GitHub Actions.
- Stable tags (no `-` in tag name) publish both `:<tag>` and `:latest`; pre-release tags publish only `:<tag>`.

## Performance & Benchmarking

h8s includes a built-in benchmark suite to verify throughput and latency characteristics. The benchmarks test the core `h8sproxy` handler and NATS dispatcher loop.

To run the benchmarks:

```bash
go test -bench=. -benchmem -v ./pkg/h8sproxy
```

### Recent Results (Ryzen 7 7700X)

- **Sequential Request Processing**: ~68 µs/op (~14,000 req/sec per core)
- **Parallel Request Processing**: ~17 µs/op (~58,000 req/sec)

These benchmarks confirm that `h8sd` adds minimal overhead, with the primary bottleneck pushed to the downstream backend service.

## Code Coverage

To generate a coverage report:

```bash
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
go tool cover -html=coverage.out -o coverage.html
```

This writes `coverage.html` for a visual report.

## Performance Profiling (pprof)

To capture CPU and memory profiles during benchmarks:

```bash
go test ./pkg/h8sproxy -bench=. -benchmem -cpuprofile=cpu.out -memprofile=mem.out
go tool pprof -http=:8080 cpu.out
go tool pprof -http=:8081 mem.out
```

This opens an interactive web UI for profiling.

Note: `go tool pprof` uses Graphviz for some visualizations, so install `graphviz` for full functionality.
