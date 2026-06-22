<div align="center">

# Eino Notebook

An agentic RAG knowledge notebook built on [CloudWeGo Eino](https://github.com/cloudwego/eino).
Turn documents into a queryable, source-grounded conversation partner with an OpenAI-compatible API.

![Go Version](https://img.shields.io/badge/Go-1.26-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-pgvector-4169E1?style=for-the-badge&logo=postgresql&logoColor=white)
![GitHub stars](https://img.shields.io/github/stars/oniharnantyo/eino-notebook-lm?style=for-the-badge)
![GitHub last commit](https://img.shields.io/github/last-commit/oniharnantyo/eino-notebook-lm?style=for-the-badge)

</div>

## What is this?

Eino Notebook is a Go service that lets you build a private, grounded chat assistant over your own documents. You create a **notebook**, upload documents into it (PDFs, images, multimodal content), and the service parses, chunks, embeds, and indexes them. You then query the notebook through an **OpenAI-compatible chat completions endpoint**, where an autonomous **retrieval agent** searches your sources (semantic, keyword, and image search) and reads the relevant chunks before answering.

Key capabilities:

- **Document ingestion pipeline** — parse via [Kreuzberg](https://github.com/Crossnock/Kreuzberg) (OCR, markdown, table extraction), recursive chunking, then embedding.
- **Hybrid retrieval** — semantic search over `pgvector`, keyword search, and image search, all exposed as agent tools.
- **Agentic RAG** — a source-aware retrieval agent (built on Eino ADK) decides which tools to call per turn.
- **Pluggable models** — independent chat and embedding providers: `gemini`, `openai`, `ollama`, and `llamacpp` (multimodal embeddings via `qwen3-vl`).
- **Conversation memory with summarization** — long conversations stay coherent via a background summarization worker.
- **Artifacts** — generate mindmaps from notebook contents.
- **Observability** — LLM calls traced end-to-end through [Langfuse](https://langfuse.com).

## How it works

```mermaid
graph LR
    subgraph Ingestion["Ingestion pipeline"]
        U[Upload document] --> K["POST /knowledges"]
        K --> P[Kreuzberg parser / OCR]
        P --> S[Recursive splitter]
        S --> E[Embedder]
        E --> PG[(pgvector index)]
        P --> M[(MinIO / S3 storage)]
    end

    subgraph Retrieval["Retrieval & chat"]
        Q["POST /chat/completions"] --> A[Retrieval Agent<br/>Eino ADK]
        A -->|tools| PG
        A -->|tools| M
        A --> LLM[Chat model]
        LLM --> R[Grounded response]
    end

    PG -.retrieves.-> A
    LF[Langfuse] -.traces.-> E
    LF -.traces.-> LLM
```

## Quick Start

### Prerequisites

- **Go** 1.26+
- **PostgreSQL** with the [`pgvector`](https://github.com/pgvector/pgvector) extension
- **MinIO** (or any S3-compatible store) — provided via `docker-compose.yml`
- API keys for at least one chat provider and one embedding provider

### Steps

```bash
# 1. Clone
git clone https://github.com/oniharnantyo/eino-notebook-lm.git
cd eino-notebook-lm

# 2. Configure
cp .env.example .env
# Edit .env — set DATABASE_*, chat (CHAT_*) and embedding (EMBEDDING_*) credentials

# 3. Start object storage
docker compose up -d            # launches MinIO on :9000 (console :9001)

# 4. Prepare the database (with pgvector enabled), then run migrations
make migrate-up                 # 39 migrations — schema, vector indexes, etc.

# 5. Build and run
make build && ./bin/eino-notebook serve
# or, for live reload:  make dev   (requires air)
```

The server listens on `http://localhost:8080` by default. Check `/health` and `/ready`.

## Configuration

All configuration flows through environment variables (or a `.env` file), loaded by Viper. See [`.env.example`](.env.example) for the full reference. The chat and embedding stacks are **configured independently**:

| Concern | Variables | Supported providers |
| --- | --- | --- |
| Chat model | `CHAT_PROVIDER`, `CHAT_MODEL`, `CHAT_API_KEY`, `CHAT_BASE_URL` | `gemini`, `openai` |
| Embedding model | `EMBEDDING_PROVIDER`, `EMBEDDING_MODEL`, `EMBEDDING_API_KEY`, `EMBEDDING_BASE_URL`, `EMBEDDING_DIMENSION` | `gemini`, `llamacpp` |
| Summarization | `SUMMARY_PROVIDER`, `SUMMARY_MODEL`, `SUMMARY_*` | `gemini` |
| Document parsing | `KREUZBERG_SERVICE_URL`, `KREUZBERG_*` | external Kreuzberg service |
| Observability | `LANGFUSE_*` | Langfuse (opt-in) |
| Storage | `S3_*` | MinIO / S3 |

Model factories live in `pkg/model/` (`chat_factory.go`, `embedding_factory.go`). Precedence (highest → lowest): CLI flags → environment variables → `.env` → defaults.

## HTTP API

All routes are versioned under `/api/v1`. Notebooks are the top-level container; sources, knowledge, conversations, and artifacts are nested under them.

### System

```text
GET /health
GET /ready
```

### Notebooks

```text
POST   /api/v1/notebooks                # create a notebook
GET    /api/v1/notebooks                # list notebooks
GET    /api/v1/notebooks/{id}           # get one
PUT    /api/v1/notebooks/{id}           # update
DELETE /api/v1/notebooks/{id}           # delete
```

### Knowledge ingestion (asynchronous)

```text
POST /api/v1/notebooks/{notebookId}/knowledges                     # ingest documents
GET  /api/v1/notebooks/{notebookId}/knowledges/status/{sourceId}/stream   # SSE progress stream
GET  /api/v1/notebooks/{notebookId}/sources                         # list indexed sources
GET  /api/v1/notebooks/{notebookId}/sources/{id}
DELETE /api/v1/notebooks/{notebookId}/sources/{id}
```

### Chat & conversations

```text
POST /api/v1/notebooks/{notebookId}/conversations                          # (via chat endpoint)
GET  /api/v1/notebooks/{notebookId}/conversations                          # list conversations
GET  /api/v1/notebooks/{notebookId}/conversations/{conversationId}/messages

POST /api/v1/chat/completions    # OpenAI-compatible chat completions
POST /v1/responses               # OpenAI Responses API
```

### Artifacts

```text
POST /api/v1/notebooks/{notebookId}/mindmap      # generate a mindmap
GET  /api/v1/notebooks/{notebookId}/artifacts
GET  /api/v1/notebooks/{notebookId}/artifacts/{id}
```

Routes are registered in [`internal/interfaces/http/routes/routes.go`](internal/interfaces/http/routes/routes.go). See the API docs for request/response shapes.

## Project Structure

```text
.
├── cmd/                          # Cobra CLI (root, serve, config, version)
├── internal/
│   ├── adk/                      # Eino ADK integration
│   │   └── middleware/           # conversation memory middleware
│   ├── core/                     # Clean Architecture core
│   │   ├── domain/               # entities, valueobjects, events, errors,
│   │   │                         #   repositories (ports), services
│   │   └── application/          # usecases, dtos, mappers, ports, agent
│   ├── infrastructure/           # adapters: config, persistence, storage,
│   │                             #   cache, external, messaging
│   ├── interfaces/               # delivery: http (handlers, routes, sse,
│   │                             #   middleware), grpc
│   └── mocks/                    # generated test doubles
├── pkg/                          # reusable packages
│   ├── embedding/                # embedding adapters (llamacpp, templates)
│   ├── indexer/pgvector/         # vector indexing
│   ├── retriever/pgvector/       # retrieval primitives
│   ├── model/                    # chat & embedding factories
│   ├── parser/kreuzberg/         # document parsing
│   ├── imageutil/  sentencex/  uuid/  logger/  validator/  description/
├── docs/                         # architecture & API documentation
├── migrations/                   # SQL migrations (Postgres)
├── openspec/                     # API specifications
├── scripts/                      # maintenance scripts
├── main.go                       # entry point
├── Makefile                      # build, test, migrate targets
├── docker-compose.yml            # MinIO
└── .env.example                  # configuration reference
```

## Development

```bash
make build              # compile → bin/eino-notebook
make run                # run the server
make dev                # hot reload (requires air)
make test               # run the test suite
make test-coverage      # tests + coverage report
make lint               # golangci-lint
make fmt                # gofmt the tree
make vet                # go vet
```

Tests live alongside source (standard Go `_test.go` convention); mocks are generated via `.mockery.yaml`.

## Documentation

| Resource | Description |
| --- | --- |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Architecture overview & layering |
| [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) | Development guide and examples |
| [docs/API_CONVERSATIONS.md](docs/API_CONVERSATIONS.md) | Conversation & chat API |
| [docs/API_KNOWLEDGE_CREATION.md](docs/API_KNOWLEDGE_CREATION.md) | Knowledge ingestion API |
| [docs/LANGFUSE.md](docs/LANGFUSE.md) | Tracing & observability setup |
| [docs/database_erd.txt](docs/database_erd.txt) | Database schema (ERD) |
| [docs/plans/](docs/plans/) | Design notes (hybrid search, multimodal ingestion, etc.) |
| [CLAUDE.md](CLAUDE.md) | Guidance for AI-assisted development |

## License

No license has been declared yet — the `LICENSE` file is empty, so the project defaults to **all rights reserved**. If you intend to allow reuse or contribution, add a `LICENSE` (e.g. MIT or Apache-2.0) and update this section.
