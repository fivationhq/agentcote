# `cote console`: design

- **Status:** approved by the owner on 2026-12-19, with sign-in through the browser added at their request. Built on branch `feat/console`. Codex reviewed the first draft; its confirmed findings are worked in.
- **Scope:** one terminal from which the owner sees, answers and steers every session. Opening a session's real terminal and a lead session come later, each with its own design.

## Why

The owner runs many sessions in many terminals and wants a single point of entry. The dashboard nearly does that, but it isn't a terminal.

The parts exist but don't add up to one place: `cote watch` shows sessions and can't act; `cote steer` acts, but needs a session id copied from another command.

## Goals

1. See the sessions the hub knows about, in every workspace, with state, last status and open question.
2. Answer or instruct any of them in one short line, without copying ids.
3. Be told when a session starts to need you, without losing what you are typing.
4. Save no owner login or signing key on the machine.
5. An answer given in the console releases a Claude Code session that is waiting at its question.

## Non-goals

- Showing a session's full output, or opening its terminal.
- Starting sessions, or approving permission prompts from afar.
- An agent that steers other sessions.
- A full-screen interface, colours to configure, or mouse support.

**It has failed if** a message reaches the wrong session or answers the wrong question, or if updates disturb typing.

## What you see

```
$ cote console
Opening your browser to sign in. If nothing opens, use this link on this computer:
  https://cote.example.com/#/console?port=51234&state=...
Check that the page shows the code A1B-2C3.
No browser here? Press Ctrl-C and run: cote console --pair
Signed in as owner@example.com.
Signing passphrase (Enter to skip): 
3 sessions, 1 needs you. Type ? for help.

 1  demo-api     claude-code  workstation-a  NEEDS YOU  2m  Sign webhooks with HMAC-SHA256 or Ed25519?
 2  demo-docs    claude-code  workstation-b  idle       9m  Guide updated
 3  demo-paper   codex        workstation-b  working    6m  Comparing two data splits

> 1
demo-api, Acme, claude-code on workstation-a, needs you for 2m
Question: Sign webhooks with HMAC-SHA256 or Ed25519?
  1) HMAC-SHA256   2) Ed25519
> 1 1
Queued for demo-api: HMAC-SHA256
> 2 Add a troubleshooting section
Queued for demo-docs: Add a troubleshooting section
```

| You type | It does |
|---|---|
| `ls`, or Enter | Shows the list again, sessions that need you first |
| `1` | Shows session 1: workspace, machine, status, question and choices |
| `1 2` | Picks choice 2, if the question has choices. A number that isn't a choice sends nothing |
| `1 some text` | Answers the open question in your words, or sends an instruction if there is none |
| `?`, `quit` | Help; leave |

## Rules

**Messages go where you meant**

- A session keeps its number until the console closes. Numbers are never reused.
- A message is tied to what you were last shown for that session: its project, and its open question or the fact that it had none. The **hub** checks this in the same step that queues the message. If anything has changed, nothing is queued and the console shows the session again.
- An answer never turns into an instruction, or the other way round, because the session moved on.
- A question must have been shown in full, with all its choices, before it can be answered.
- The reply line names the project and repeats what was sent. It says "queued", because the session reads it later.
- A permission prompt can't be answered here. The console says to use the session's own terminal.
- The console doesn't send to a machine whose last reported mode is monitor. It says so, with the command that changes it.
- If the hub doesn't reply in time, the console says the message may have been queued, and never sends it again by itself.

**The login**

- The console saves no login and no signing key. Both stay in memory. You sign in again each time it starts; a login lasts up to 7 days while the console stays open.
- **Sign-in goes through the browser.** The console opens a dashboard page in your default browser. If you are signed in there, you see one question, "Sign in the console on this computer?", and click Approve. If not, you sign in as usual first and then see it.
- The browser passes a one-time code straight to the waiting console on the same computer (`127.0.0.1`). The code works once, for 60 seconds, and only together with a secret that never leaves the console. So a link someone else sends you can't give them your login.
- The terminal and the page show the same short code, and the page says to approve only if it matches and you just started `cote console`. The login it gives is a full owner login.
- Signing in needs `https`, except for a hub on the same computer.
- Over SSH, or with `cote console --pair`, you type a pairing code from Account > Session & Mobile instead, as `cote owner-login` does today.
- It ignores any saved login, so it can't quietly run on an old one.
- A pairing code or passphrase is typed at a prompt, never passed as an argument. The passphrase isn't shown. A wrong passphrase is asked for again; it never falls back to sending unsigned.
- If the hub uses signing and you skip the passphrase, the console says that machines requiring signatures will refuse your messages.
- It needs a real terminal. This prevents accidents in scripts. It is not a security barrier.

This doesn't protect against a hostile program running as your own user. Such a program could change `cote` itself.

**Text from agents is only text**

- Everything that comes from the hub, including choices and error messages, is cleaned of control characters, escape sequences and text-direction characters before printing.

## Answering a session that is waiting

Today an answer is picked up when a turn ends, or while a session is idle. A Claude Code session showing its question dialog is in neither state, so by the code an answer from the dashboard or console waits until someone closes the dialog at that terminal. The README says otherwise ("without walking back to that machine") and needs correcting either way.

Claude Code's documentation gives one way to fix this: a `PreToolUse` hook on `AskUserQuestion` can return the answers itself, and then no dialog is needed.

| Console | What a session does when it asks something |
|---|---|
| Closed | Opens its dialog at once, as today |
| Open | Waits for your answer, up to 10 minutes, then opens its dialog. Closing the console releases it within half a minute |

- Only in control mode. In monitor mode hooks never wait, as today.
- The hub counts a console as open while it keeps asking for the list, so a crash or lost network releases the sessions too.
- If the hub can't be reached, the dialog opens at once. If the connection drops during the wait, it opens within about ten seconds.
- The answer passes the same signature check as any other message. While a session waits, a background listener can't take its answer.
- A call that asks several questions together opens its dialog at once. The console says to answer it there and refuses an answer. Today only the first of them reaches the hub, so the hook also reports how many there are.
- Permission prompts are not touched.

**Tested** on 2026-12-19 with Claude Code 2.1.353, in interactive sessions with a hook that waited 20 seconds:

| Case | Result |
|---|---|
| The hook returns one of the choices | Claude continues with it. No dialog |
| The hook returns other text | Accepted as the answer. No dialog |
| The hook returns nothing | The normal dialog opens |
| Esc during the wait | The question is declined and the turn ends. The terminal works normally. The dialog does not open |
| `PostToolUse` | Runs after a hook answer and after a dialog answer, not after Esc. `Stop` runs after Esc |

During the wait the terminal shows only that a hook is running, not the question. The hook therefore sets a status line: "Waiting for an answer in cote console. Esc skips the question."

## Existing problems the review found

Each is fixed in its own commit, before the console.

| Today | Fix |
|---|---|
| The hub queues an answer even if its question is closed, unknown or belongs to another session | The optional check above. Older CLIs and dashboards don't send it and work as before. The dashboard starts sending it too |
| When a session has two open requests, the hub and the dashboard each show an arbitrary one | Both show the newest |
| The session that receives an answer isn't told which question it answers | The hub sends the question's text along, and the session sees it marked as its own earlier question |
| After you answer a question at its own terminal, the hub still shows it as open until the turn ends | Claude Code reports that the question is done |
| `cote ls` and `cote watch` print agent text with control codes included | Same cleaning as the console |
| `cote owner-login` and `cote trust --unlock-passphrase` save the login and signing key where any program you run can read them, so an agent with a shell can steer other sessions as you | Both warn about it. New `cote owner-login --clear` deletes both, without touching the pinned key or the rule that messages must be signed. The security guide says it plainly |

The last one isn't fully closed while a saved login exists. Removing saved logins would break `cote steer` in scripts, so that waits for a major version.

## Limits

- Releasing a waiting question works for Claude Code only. For Antigravity the console says the answer is read later.
- **Codex sessions are seen only when the agent runs a `cote` command.** They never show an open question, and they read messages only when the agent runs `cote inbox`. Several Codex sessions on one machine can appear as one, so the console can't always aim at a particular Codex terminal.
- The signature covers the answer and the session, but not the question. A hub that was broken into could attach a signed answer to another question in the same session. This is so today too; fixing it needs a new signature version.
- A question longer than 2000 characters must be answered in its own terminal.
- A session in a folder whose local rule says monitor shows as controllable, because the hub only knows the machine's mode. Its message waits, then expires after 24 hours.
- The hub returns at most 500 sessions.

## Approaches

| | A. Console (chosen) | B. Lead session | C. Real terminals |
|---|---|---|---|
| How | One command over the hub's owner routes | An agent steers the others | Sessions run in a terminal manager |
| Good | Small, works for desktop apps, no tokens | Plain-language summaries | Full output |
| Bad | No full output | Needs a limited permission; costs tokens; spreads bad instructions | Only sessions started that way |

Inside A, the choice was a **line prompt** over a full-screen view. A line prompt keeps the terminal's own scrolling, search and copy, and is far less code.

## How it's built

- **CLI:** one new file for the command, reusing the session list, signing and message code behind `cote watch` and `cote steer`. All HTTP stays in `coteclient`.
- **One new dependency, `golang.org/x/term`,** from the Go project. It hides the passphrase and keeps the line you are typing intact while updates print above it. Doing that by hand on three systems isn't worth it.
- **Updates:** asks the hub for the list every 5 seconds, like `cote watch`, and prints a line only when a session starts to need you.
- **Hub:** `GET /api/cote/sessions` also returns each session's last status, to the owner only. `POST /api/cote/message` accepts the expected project and question, and replies 409 when they no longer match. No migration.
- **Sign-in:** two hub routes (approve, redeem) next to the existing pairing code, one dashboard page, and a listener on `127.0.0.1` that closes after one use.
- **Older hubs:** the session list says whether the hub supports the check. If it doesn't, the console asks you to upgrade the hub and stops, because it can't send safely.

## Tests

- Numbers stay put when sessions come, go and change order.
- The hub queues nothing when the question was answered elsewhere, was replaced, or the session moved to another project; also when two answers arrive at once.
- A message from an older CLI still works.
- With a console open, a waiting question gets its answer and no dialog. With none open, in monitor mode, or with the hub unreachable, the dialog opens at once.
- Monitor mode, permission prompts, and numbers that aren't a choice send nothing.
- A timeout doesn't cause a second message.
- After a full run, no login or key is in the credential store or any file, and an existing saved login wasn't used.
- A sign-in code works once, not after 60 seconds, and not without the console's secret. A reply with the wrong state is ignored.
- Opening the link while signed out leads back to the question after sign-in.
- A wrong passphrase sends nothing.
- `cote owner-login --clear` removes the login and key, keeps the signature rule, and reports a failure.
- Escape sequences in every displayed field never reach the output, for `console`, `ls` and `watch`.
- The hub gives the last status to the owner and not to a machine's login.

## Left to the builder

Column widths, exact wording, and how long texts are cut.

## Later

1. `open <n>`: go to a session's real terminal over your own SSH, for sessions started through `cote`.
2. Asking a session to wrap up, and showing when a message was read.
3. Better reporting from Codex, if its hooks allow it.
4. Task cards aimed at one session, then a limited permission for a lead session.
