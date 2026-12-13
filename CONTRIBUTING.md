# Contributing to AgentCote

Thanks for helping. AgentCote sits next to people's agent sessions, so we care most about three things: **it must never get in the way of a session, it must not leak data, and its security rules must stay tested.**

## Set up

You need Go 1.27+, Node 22+ and [gitleaks](https://github.com/gitleaks/gitleaks).

```bash
git clone https://github.com/fivationhq/agentcote.git && cd agentcote
cp scripts/pre-commit .git/hooks/pre-commit && chmod +x .git/hooks/pre-commit
mkdir -p ~/.config/agentcote && touch ~/.config/agentcote/private-terms.txt
```

The pre-commit hook runs gitleaks and a **private-terms check**. Put any words that must never appear in a commit in `~/.config/agentcote/private-terms.txt`, one per line: your employer, client and project names, your username, hostnames. The file stays on your machine; the check prints only `file:line`, never the term.

## Run the tests

```bash
(cd server && go test ./...)          # includes the security rule matrix against a real PocketBase
(cd cli && go test ./...)
(cd dashboard && npm ci && node --test)
bash scripts/test-check-private-terms.sh
```

CI runs the same commands on every push and pull request.

## Rules for changes

- **Test first.** Write the failing test, see it fail, then implement.
- **Fictitious data only** in code, tests, docs and commit messages: workspaces `Acme`, `Globex`, `Initech`, `Personal`; projects `demo-*`; `example.com`.
- **Don't loosen a security rule or test** without explaining why in the pull request. Rules are pinned by `server/itest/rules_test.go`.
- **Hooks never block.** Anything on the hook path must exit 0, finish in under 3 seconds with the hub down, and write nothing to stdout except the fixed reminder.
- **Docs change with the code.** If you change a command, flag, route or environment variable, update `docs/reference/` in the same pull request.
- Agents contributing to this repository follow [AGENTS.md](AGENTS.md).

## Commits and pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org/): `feat:`, `fix:`, `docs:`, `test:`, `refactor:`, `chore:`.
- **Sign off every commit** (`git commit -s`) to certify the [Developer Certificate of Origin](https://developercertificate.org/): you wrote the change or have the right to submit it under the project's license.
- Keep pull requests focused. Describe what changed, how you tested it, and any security impact.

## License

AgentCote is licensed under [Apache-2.0](LICENSE). You keep the copyright in your contributions; you license them under Apache-2.0 ("inbound = outbound"). No copyright assignment or CLA is required.

The AgentCote name and logo aren't covered by Apache-2.0; see [docs/assets/README.md](docs/assets/README.md).

The core will stay Apache-2.0. If optional paid services are ever offered, they will be built as separate add-ons and will not change the license of this code.

## Adding a harness

See [docs/agents/adding-a-harness.md](docs/agents/adding-a-harness.md) for the event contract and the steps.

## Security issues

Don't open a public issue. See [SECURITY.md](SECURITY.md).
