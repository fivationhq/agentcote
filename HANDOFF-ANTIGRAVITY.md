# Handoff: building Agent Hub P0 in Antigravity

This seed is the starting content of the **`agent-hub`** repo. The repo stays private until release,
then becomes public. Everything in it is sanitized: the owner's private notes live in a separate
private repo (`agent-hub-ops`), which must **not** be opened in the same agent session. See
[docs/repo-separation.md](docs/repo-separation.md).

## What's here

| File | Purpose |
|---|---|
| `docs/design.md` | Architecture and decisions (v2, PocketBase) |
| `docs/user-stories.md` | Stories with acceptance checks, onboarding walkthrough, daily use |
| `docs/test-plan.md` | Test levels, the security suite, failure injection, phase-exit checklists |
| `docs/repo-separation.md` | Private vs public repos, guardrails, promotion, going-public checklist |
| `docs/plans/2026-12-13-p0.md` | **The plan to execute:** 14 test-first tasks for P0 (monitor-only) |

## One-time setup (owner, before starting the agent)

1. Create the private GitHub repo `agent-hub`, plus the separate private repo `agent-hub-ops`.
2. Copy this seed folder into the local `agent-hub` checkout, and the `agent-hub-ops` seed into its own checkout.
3. `mkdir -p ~/.config/agent-hub && cp <agent-hub-ops>/private-terms.txt ~/.config/agent-hub/private-terms.txt`
4. In `agent-hub`, set `git config user.email <id>+<user>@users.noreply.github.com`.
5. Install the tools: `brew install go gitleaks flyctl`.
6. Add the repository secret `PRIVATE_TERMS` on GitHub with the same content as the terms file.
7. Open **only** the `agent-hub` folder as the Antigravity project.

## Kickoff prompt (paste into Antigravity)

```
You are implementing docs/plans/2026-12-13-p0.md in this repo. Read, in order:
docs/plans/2026-12-13-p0.md, docs/design.md, docs/test-plan.md, docs/repo-separation.md.

Rules:
1. Execute tasks strictly in order (Task 1 → Task 14). Within a task, follow its steps exactly:
   write the failing test, run it and confirm it FAILS for the stated reason, implement the
   minimum, run it and confirm it PASSES, then commit with the given message. One commit per task
   (or per step where the plan says so). Never skip the "see it fail" step.
2. Respect "Global Constraints" in the plan on every task. In particular: no real names, orgs,
   paths, emails, machine or project names anywhere — use Acme, Globex, Initech, Personal, demo-*,
   example.com. Never weaken or delete a security test to make something pass.
3. Task 1 installs scripts/pre-commit as .git/hooks/pre-commit BEFORE the first commit. Never
   bypass it (no --no-verify). If it flags something, fix the content.
4. Use the names, signatures, file paths and field names in each task's Interfaces block
   exactly. If something in the plan is wrong or impossible (e.g. a PocketBase API differs in the
   pinned version), STOP and write the problem plus your proposed fix in docs/spikes.md under
   "Plan deviations", then continue only if the fix doesn't change an Interfaces block or a security
   rule. Otherwise stop and ask me.
5. STOP and ask me before: any `fly` command that creates or deploys apps (Task 12 Step 5),
   creating GitHub releases or tags, changing repo visibility, or anything that needs credentials.
6. After every task, print: task number, tests run with pass/fail counts, the commit hash, and any
   deviations. After Tasks 3, 5, 8 and 11, stop for an independent review checkpoint.
7. Do not open, read or reference any folder outside this repo.
```

## Review checkpoints (owner)

At the stops after Tasks 3, 5, 8 and 11, get an independent review of that task's diff before
continuing. For example, run Claude Code's `/codex:review` on the repo, or have another model read the
diff against the task's text. Focus on:

| After task | Check |
|---|---|
| 3 | The rule matrix: can any node write anything directly? |
| 5 | Enrollment abuse: code guessing, replay, credentials returned only once |
| 8 | Cross-workspace isolation; server time; payload truncation |
| 11 | Every data value is rendered as text, never HTML; MFA login works on a phone |

## When P0 is done

1. Walk through the **P0 exit checklist** in `docs/test-plan.md` §6.
2. Bring `docs/spikes.md` (results S0–S6) back to planning. P1 and P2 plans depend on those results: the SSE behaviour, `asyncRewake` lifetime, fail-closed hooks, and the Fly edge header.
