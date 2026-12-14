# AgentCote Docker Sandboxes

AgentCote ships two optional Docker Compose setups so you can evaluate the dashboard or run isolated multi-agent sessions without touching your host machine — while keeping the production server image (`server/Dockerfile`) minimal and shell-free (`distroless`).

---

## 1. Zero-Key Interactive Demo (`docker-compose.demo.yml`)

Evaluate the full dashboard, question replies, and steering loop in under a minute with **no AI API keys**:

```bash
# 1. Start the demo hub on http://127.0.0.1:8090
docker compose -f docker-compose.demo.yml up -d --build agentcote-demo

# 2. Open the one-time setup link (scan Authenticator QR — zero SMTP required)
docker compose -f docker-compose.demo.yml logs agentcote-demo | grep "SETUP LINK:"

# 3. In the dashboard, go to Fleet -> Enroll -> Cloud / Headless Token and create a token.
# 4. Launch the simulator:
COTE_NODE_TOKEN="cote_nt_..." docker compose -f docker-compose.demo.yml --profile sim up demo-sim
```

Open `http://127.0.0.1:8090`: you'll see synthetic `demo-api`, `demo-paper` (waiting on a question), and `demo-docs` sessions. Click a reply chip or send a steering message and watch `demo-sim` lease, ack, and update the card live.

---

## 2. Multi-Agent Dev Sandbox (`docker-compose.sandbox.yml`)

Runs the AgentCote hub alongside an isolated Linux container (`agent-sandbox`) with **`cote`**, **Claude Code CLI**, and **OpenAI Codex CLI** installed locally at build time (no API keys are ever baked into the image).

```bash
mkdir -p sandbox/workspace
docker compose -f docker-compose.sandbox.yml up -d --build agentcote
docker compose -f docker-compose.sandbox.yml logs agentcote | grep "SETUP LINK:"
```

Create a single-workspace node token on `Fleet -> Enroll`, then enter the sandbox container:

### A. With cloud API keys
```bash
COTE_NODE_TOKEN="cote_nt_..." \
ANTHROPIC_API_KEY="sk-ant-..." \
OPENAI_API_KEY="sk-..." \
docker compose -f docker-compose.sandbox.yml run --rm agent-sandbox
```

### B. With local models on your host (Ollama / LM Studio / vLLM)
AgentCote works identically with local models where official vendor remote-control apps don't work. The sandbox maps `host.docker.internal` to your host machine:

```bash
COTE_NODE_TOKEN="cote_nt_..." \
ANTHROPIC_BASE_URL="http://host.docker.internal:11434" \
ANTHROPIC_API_KEY="ollama" \
OPENAI_BASE_URL="http://host.docker.internal:11434/v1" \
OPENAI_API_KEY="ollama" \
docker compose -f docker-compose.sandbox.yml run --rm agent-sandbox
```

Inside the container:
```bash
cote doctor --smoke
cote setup-harness --harness all
cote add --title "Sandbox Repo" --goal "Test local-model steering" --status "Ready"
claude    # or: codex
```

### C. Bridging Antigravity from your host into the same sandbox hub
Because Antigravity is a desktop/cloud IDE (not a redistributable Linux npm package), run Antigravity on your host machine and point it at the same sandbox hub:

```bash
cote init --url http://127.0.0.1:8090 --harness antigravity
```

All three harnesses (Claude Code in Docker, Codex in Docker, and Antigravity on the host) will appear together on the same `http://127.0.0.1:8090` board.
