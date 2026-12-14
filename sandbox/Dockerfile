# syntax=docker/dockerfile:1
# Multi-Agent Dev Sandbox: cote CLI + Claude Code CLI + OpenAI Codex CLI
# Built locally by the user; never bakes API keys or vendor credentials into the image.

FROM golang:1.27-bookworm AS cote-builder
WORKDIR /src/cli
COPY cli/go.mod cli/go.sum* ./
RUN go mod download || true
COPY cli/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/cote ./cmd/cote

FROM node:22-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
      git curl jq ca-certificates bash openssh-client \
    && rm -rf /var/lib/apt/lists/*

COPY --from=cote-builder /out/cote /usr/local/bin/cote

# Install Claude Code CLI and Codex CLI locally at build time (user supplies keys or local model URLs at runtime).
RUN npm install -g @anthropic-ai/claude-code @openai/codex && npm cache clean --force

WORKDIR /workspace
ENV COTE_SECRETS_BACKEND=file
CMD ["bash"]
