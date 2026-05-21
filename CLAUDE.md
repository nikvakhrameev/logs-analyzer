# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

AI log investigation agent built on `internal/llmv2` with tool-use. Two-stage pipeline: Parser stage clarifies user queries via multi-round dialogue, Search stage iteratively queries Grafana/Loki logs to investigate and surface findings. Static business knowledge file (`prompts/business_knowledge.md`) injected as a cached system block in both stages.

## Build & Run Commands

```bash
# Build
go build -o agent ./cmd/agent/

# Run (requires dev.env with credentials)
./agent

# Run unit tests
go test -short ./internal/...

# Run Grafana integration tests (requires session cookie in dev.env)
go test -v ./tests/grafana/...
```

## Configuration

Environment-based via `envconfig` with prefix `LOGS_ANALYZER`. `dev.env` at project root holds credentials. `utils.LoadDevEnv()` loads it at startup.

**LLM configuration** (required):
- `LOGS_ANALYZER_LLM_API_KEY` — API key for Anthropic-compatible LLM provider (e.g., DeepSeek)
- `LOGS_ANALYZER_LLM_BASE_URL` — default `https://api.deepseek.com/anthropic`
- `LOGS_ANALYZER_LLM_MODEL_SMALL` — default `deepseek-v4-pro`
- `LOGS_ANALYZER_LLM_MODEL_MEDIUM` — default `deepseek-v4-pro`
- `LOGS_ANALYZER_LLM_MODEL_LARGE` — default `deepseek-v4-pro`

**Grafana configuration** (required):
- `LOGS_ANALYZER_GRAFANA_BASE_URL` — Grafana instance URL
- `LOGS_ANALYZER_GRAFANA_DATASOURCE_UID` — Loki datasource UID
- `LOGS_ANALYZER_GRAFANA_DATASOURCE_NUMERIC_ID` — Loki datasource numeric ID
- `LOGS_ANALYZER_GRAFANA_SESSION_FILE` — Path to file containing session cookie (from browser DevTools)
- `LOGS_ANALYZER_GRAFANA_TIMEOUT` — default `30s`

**Search configuration** (required):
- `LOGS_ANALYZER_SEARCH_LOG_STREAM_SELECTOR` — LogQL stream selector (e.g., `{service="api"}`)
- `LOGS_ANALYZER_SEARCH_MAX_STEPS` — default `15` (max agent iterations)
- `LOGS_ANALYZER_SEARCH_LOG_TOKEN_BUDGET` — default `4000` (per-search compaction budget)

## Architecture

### Parser Stage (`internal/agent/parser/`)

Clarifies natural-language user queries via multi-round dialogue. Two tools:
- **ask_user** — Asks user a clarifying question; returns answer via stdin
- **submit_parsed_request** — Finalizes parsing; ends loop via `ErrToolInterruptConversation`

Produces `ParsedRequest` (user_request, request_classification, entities, known_identifiers, time_range).

### Search Stage (`internal/agent/search/`)

Iteratively searches logs and synthesizes findings. Two tools:
- **search_logs** — Executes LogQL query against Grafana/Loki; applies internal compaction
- **finish_investigation** — Concludes with structured findings; ends loop via `ErrToolInterruptConversation`

Produces `Result` (findings, summary, step count, message history).

### Orchestrator (`internal/agent/orchestrator/`)

Wires Parser → Search, saves result to `completed_investigations/<timestamp>.json`, prints findings table to stdout.

### Static Knowledge

`prompts/business_knowledge.md` is required at startup and injected as a cached system block in both stages. Both stages read the same knowledge file; no dynamic retrieval.

### LLM Provider

`internal/llmv2` with Anthropic-compatible HTTP endpoint (DeepSeek by default). Single provider for both stages. Provider created once in `cmd/agent/main.go` and passed to both Parser and Searcher.

## Testing Conventions

- **Unit tests:** `internal/logs/compact_test.go`, `internal/utils/env_test.go`, `internal/grafana/logql/builder_test.go`, `internal/agent/search/time_test.go`
- **Integration tests:** `tests/grafana/` — requires fresh Grafana session cookie in `LOGS_ANALYZER_GRAFANA_SESSION_FILE`. Sessions are short-lived and must be updated manually.
- Run all unit tests: `go test -short ./internal/...`

## Key Patterns

- **Tool-use agent:** Parser and Search stages both build an `llmv2.RequestBuilder` and call `Run(ctx, llmv2.AgentOptions{...})` to drive a tool-constrained dialogue loop
- **Message history:** Each tool result is final; no in-place compaction. Compaction happens only inside `search_logs` tool.
- **System prompts:** Markdown templates in `prompts/` (`prompt_parser_system.md`, `search_planner_system.md`) with static content injection
- **Cached knowledge:** Business knowledge loaded once and injected via `SystemCached()` in both stages for efficient token usage

## Status

**Functional end-to-end.** Build is green; unit tests pass under `-short`. Grafana integration tests available but require fresh session cookie.