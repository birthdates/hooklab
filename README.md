# HookLab

[![CI](https://github.com/birthdates/hooklab/actions/workflows/ci.yml/badge.svg)](https://github.com/birthdates/hooklab/actions/workflows/ci.yml)
[![License: GPL-3.0](https://img.shields.io/badge/License-GPL--3.0-blue.svg)](./LICENSE)
[![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)

A local-first **Webhook Inspector, Replay Studio & Rule Engine** built as a single zero-dependency Go binary (~6.8 MB) with an embedded real-time web UI.

Receive webhooks locally, verify HMAC signatures (GitHub, Stripe, custom), diff payloads side-by-side, edit & replay requests to your dev server, and persist everything locally with undo/redo.

## Why I built this

Testing webhooks from GitHub, Stripe, Slack, or internal microservices locally is still unnecessarily painful. You lose payloads when a tunnel restarts, you can't easily tweak a body and replay it against `localhost`, and debugging broken HMAC signatures means squinting at raw headers. **HookLab** gives you a fast, offline-friendly studio that feels alive on first launch with realistic preloaded endpoints and deliveries—no account, no Docker Compose, and no setup wizard required.

## Quick Start

```bash
git clone https://github.com/birthdates/hooklab.git
cd hooklab
make run
```

Open **http://127.0.0.1:8787** in your browser. HookLab starts immediately with preloaded demo endpoints (`github-push`, `stripe-billing`, `slack-events`, `orders-api`), signed deliveries, and sample rules.

Send a live webhook from another terminal using the built-in CLI or `curl`:

```bash
./hooklab send \
  --url http://127.0.0.1:8787/in/github-push \
  --secret whsec_demo_github_2026 \
  --body '{"event":"push","ref":"refs/heads/main"}'
```

## Features

| Feature | Description |
| :--- | :--- |
| **Live Ingestion & SSE** | Accept any HTTP method on `/in/<endpoint>` with real-time Server-Sent Events streaming into the UI |
| **HMAC Signature Verification** | Built-in constant-time verification for GitHub (`X-Hub-Signature-256`), Stripe (`Stripe-Signature`), and custom `hmac-sha256` / `hmac-sha1` headers |
| **Edit & Replay** | Modify method, target URL, or body and replay any captured webhook while recording response status, headers, body, and latency |
| **Payload Diff** | Built-in LCS line-diff engine to compare any two deliveries with added/removed/unchanged line counts |
| **Forwarding & Tagging Rules** | Match deliveries by endpoint, header, or body substring to inject headers or auto-forward to local targets |
| **Local Persistence + Undo/Redo** | Atomic JSON persistence (`hooklab-data.json`) with undo/redo stacks (`z` / `Z`) for safe editing and deletion |
| **Keyboard-First UX** | Full shortcut support (`j`/`k` navigate, `/` search, `r` replay, `d` diff, `t` theme, `?` help overlay, `Esc` close modals) |
| **cURL Export** | One-click export of any captured delivery as a ready-to-run `curl` command |
| **Theme Support** | Polished dark and light themes persisted locally |
| **Zero-CGO Single Binary** | Embedded static assets via `go:embed`; compiles cleanly for Linux, macOS, and Windows |

## CLI Reference

```text
hooklab serve [--port 8787] [--host 127.0.0.1] [--data hooklab-data.json]
hooklab send  [--url http://127.0.0.1:8787/in/github-push] [--body '{}'] [--secret whsec_...]
hooklab version
```

## Benchmarks

Reproducible Go benchmarks measured on Apple M1 (`darwin/arm64`, Go 1.27.5):

```bash
make bench
```

| Benchmark | Iterations | Latency | Memory / op | Allocs / op |
| :--- | ---: | ---: | ---: | ---: |
| `BenchmarkVerifyGitHub-8` | 215,230 | 7,795 ns/op | 736 B/op | 10 allocs/op |
| `BenchmarkLines-8` (LCS Diff) | 29,401 | 35,250 ns/op | 2,432 B/op | 15 allocs/op |
| `BenchmarkAddDelivery-8` | 10,000 | 287,378 ns/op | 144,139 B/op | 3 allocs/op |

Compiled static binary size (`CGO_ENABLED=0`, `-ldflags="-s -w"`): **6.8 MB**.

## License

Licensed under the [GNU General Public License v3.0](./LICENSE).
