# AgentCote documentation

## For people

| Guide | Read it when |
|---|---|
| [Getting started](guide/getting-started.md) | You're setting up a hub and your first machine |
| [Using AgentCote](guide/using.md) | You want to understand workspaces, states, status updates and the dashboard |
| [Security and privacy](guide/security.md) | You want to know what the hub can and can't do, and what it stores |
| [Troubleshooting](guide/troubleshooting.md) | Something doesn't work |
| [Deploying to Fly.io](deploy-fly.md) | You want public HTTPS with backups |

## For agents

| Document | Audience |
|---|---|
| [Using AgentCote from a session](agents/using-agentcote.md) | Agents running in a project that reports to AgentCote |
| [Adding a harness](agents/adding-a-harness.md) | Contributors adding support for another harness |
| [AGENTS.md](../AGENTS.md) | Agents changing this repository |
| [llms.txt](../llms.txt) | Machine-readable index of these docs |

## Reference

| Page | Covers |
|---|---|
| [CLI](reference/cli.md) | Every `cote` command and flag |
| [HTTP API](reference/api.md) | The `/api/cote/*` routes, auth and event contract |
| [Configuration](reference/configuration.md) | Environment variables and files for the hub and the CLI |

## Design records

These explain why AgentCote is built the way it is. They are kept for context and may describe plans that have changed since.

| Document | Contents |
|---|---|
| [Design](design.md) | Architecture, alternatives considered, security model, roadmap |
| [User stories](user-stories.md) | Stories with acceptance checks |
| [Test plan](test-plan.md) | Test levels, security suite, failure tests |
| [Spike results](spikes.md) | What the P0 experiments found |
| [Versioning & compatibility](VERSIONING.md) | SemVer 2.0.0 guarantees, release channels, and scope boundary |
| [Changelog](../CHANGELOG.md) | Release history |
