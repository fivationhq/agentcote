# Keeping the private work separate from the public repo

The goal: the public repo never contains anything about the owner's work, organizations, projects,
machines or personal data. That holds for every file and every commit in its history. Agents
should be unable to leak such data there, not merely asked not to.

## 1. Repositories

| Repo | Visibility | Contains | Who writes | Becomes |
|---|---|---|---|---|
| **`agentcote`** | **Private until P5 release**, then public | Code, tests, *sanitized* docs (`docs/design.md`, `docs/user-stories.md`, this file), plans | Owner; agents **until** it goes public | The public open-source project |
| **`agentcote-dev`** | Private, permanently | A clone of `agentcote` where agents work **after** release | Agents | Source of promotions to `agentcote` |
| **`agentcote-ops`** | Private, permanently. **Never linked** from the public repos | Private design notes with real names, the private-terms list, real workspace rules, deployment notes (app names, Slack channel IDs), runbooks | Owner; agents in the owner's own workspace | Never public |

Each person's **live configuration** is not in any repo: hub data lives in the hub, and machine
settings live in `~/.config/agentcote/`. `agentcote-ops` holds only notes and templates.

```
             (private, forever)                      (private now → public at P5)
   ┌──────────────────────────┐                     ┌─────────────────────────────┐
   │ agentcote-ops            │   never linked      │ agentcote                   │
   │ real names, rules, terms │ ─ ─ ─ ─ ✕ ─ ─ ─ ─ ▶ │ code + sanitized docs       │
   └──────────────────────────┘                     └──────────────▲──────────────┘
                                                                   │ promotion PR
                                                                   │ (after P5 only;
                                                    ┌──────────────┴──────────────┐
                                                    │ agentcote-dev (private)     │
                                                    │ agents work here after P5   │
                                                    └─────────────────────────────┘
```

**Why not one repo with a private folder?** Git history keeps everything ever committed. Once a
private file is committed anywhere in the history of a repo that later goes public, it is public.

**Why not develop in the public repo after release?** A push to *any* branch of a public repo is
public immediately, before review. Agents therefore push only to the private `agentcote-dev`.

## 2. Phase by phase

| Phase | Where agents work | How code reaches `agentcote` |
|---|---|---|
| **P0–P4** | `agentcote` (private visibility) | Normal commits and PRs, gated by the pre-commit and CI privacy checks |
| **P5 release** | — | Full-history audit (§5), then flip `agentcote` to public |
| **After P5** | `agentcote-dev` | Promotion workflow (§4). Outside contributors open PRs directly on `agentcote`; `agentcote-dev` pulls `main` from `agentcote` (one-way: public → dev) |

## 3. Guardrails (all phases)

| Layer | Guardrail |
|---|---|
| **Content rules** | `AGENTS.md`: no real names, orgs, paths, emails, project or machine names. Use the fixtures `Acme`, `Globex`, `Initech`, `Personal`, `demo-*`, `example.com` |
| **Agent context** | Sessions working on `agentcote*` run in a dedicated hub workspace with **no access** to `agentcote-ops` or any personal knowledge or memory. Don't open `agentcote-ops` in the same agent session |
| **Pre-commit** | `scripts/pre-commit` runs `gitleaks protect --staged` plus `scripts/check-private-terms.sh`, which reads the term list from `~/.config/agentcote/private-terms.txt`. The list is copied from `agentcote-ops/private-terms.txt` and never lives in `agentcote` |
| **CI** | The same checks on every push and PR. The term list comes from the `PRIVATE_TERMS` repository secret (one term per line). Output shows `file:line` only, never the term |
| **Commit identity** | `git config user.email <id>+<user>@users.noreply.github.com` in `agentcote` and `agentcote-dev` |
| **Credentials** | Agents' GitHub token: write access to `agentcote-dev` (and to `agentcote` while it is private). After P5 it has **no** write access to `agentcote` |
| **Repo settings** | `agentcote` after P5: ruleset on `main` requiring a PR, 1 approving review and status checks. Only the owner can merge. Secret scanning and push protection are on |

## 4. Promotion workflow (after P5)

`.github/workflows/promote.yml` in `agentcote-dev` works as follows:
1. It is triggered manually, or by a `promote/*` tag. It runs in a GitHub **environment `public-promotion`** that requires the owner's approval.
2. For the commit range `public/main..HEAD`, it runs gitleaks on the commits plus the private-terms check on **each commit's diff and message**.
3. If the checks pass, it pushes a branch `promote/<short-sha>` to `agentcote` using a deploy key with write access to that repo only, held in the environment's secrets. It then opens a PR.
4. The owner reviews and merges the PR on `agentcote`. Branch protection makes the PR, not the bot, the path to `main`.

If a check fails, nothing is pushed. Fix it in `agentcote-dev` by rewriting the offending commits,
which is safe there because that repo is private, then promote again.

## 5. Going public (P5 checklist)

1. Run `gitleaks detect --log-opts="--all"` on the full history, and `check-private-terms.sh --history`, which greps every blob in `git rev-list --all`.
2. Manually skim `git log --format='%an %ae %s'` for names and emails.
3. If anything is found: **don't** try to scrub the history. Create a **fresh** repo from the current clean tree, so the public history starts at the release commit, and keep the old one private.
4. Review the docs for remaining specifics: screenshots, example paths, hostnames.
5. Flip visibility, then enable the §3 repo settings.
6. Create `agentcote-dev` as a private clone and point agents at it.

## 6. What goes where: quick reference

| Item | Repo |
|---|---|
| Source code, tests, sanitized design and stories, plans, test plan | `agentcote` |
| Design notes with real org and project names; real workspace rules; Slack IDs; Fly app names; incident notes | `agentcote-ops` |
| Private-terms list (source of truth) | `agentcote-ops/private-terms.txt` → copied to `~/.config/agentcote/private-terms.txt` and to the `PRIVATE_TERMS` CI secret |
| Hub URL, node credentials | Machine-local (`~/.config/agentcote/`, Keychain) |
| Hub data (projects, sessions) | The hub's database and backups |
