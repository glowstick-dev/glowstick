# GlowStick

Go HTTP reverse proxy and guardrail layer for AI agents (path blocking, per-agent rate limiting, and expired-entry cleanup).

## Quick Start

go test -race -v ./...
go run .

## What v0.1 Covers
- Blocks restricted paths with 403 Forbidden 
- Enforces per-agent rate limits with 429 Too Many Requests and Retry-After
- Cleans up expired rate-limit entries

## Roadmap
- v0.2+: Config files, agent wake-up hooks, real-time scanning, and routing/toll policies 
