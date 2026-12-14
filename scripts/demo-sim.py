#!/usr/bin/env python3
"""Zero-key AgentCote interactive demo simulator.

Seeds synthetic projects and sessions (Working, Needs you, Idle) using a
revocable headless node token (`Fleet -> Enroll -> Cloud / Headless Token`)
and polls `/api/cote/lease` + `/api/cote/ack` so steering instructions and
question replies clicked in the dashboard visibly deliver and update live.

Usage:
  COTE_HUB_URL=http://127.0.0.1:8090 COTE_NODE_TOKEN=cote_nt_... python3 scripts/demo-sim.py
"""

import argparse
import json
import os
import sys
import time
import urllib.error
import urllib.request


def post_json(base_url, path, token, payload, mode="control"):
    url = base_url.rstrip("/") + path
    data = json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(
        url,
        data=data,
        method="POST",
        headers={
            "Content-Type": "application/json",
            "X-Cote-Node-Token": token,
            "X-Cote-Mode": mode,
            "X-Cote-Version": "v1.0.0-demo",
        },
    )
    with urllib.request.urlopen(req, timeout=5) as resp:
        raw = resp.read().decode("utf-8")
        return resp.status, json.loads(raw) if raw else {}


def wait_for_health(base_url, timeout_sec=30):
    deadline = time.time() + timeout_sec
    url = base_url.rstrip("/") + "/api/health"
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=3) as resp:
                if resp.status == 200:
                    return True
        except Exception:
            time.sleep(1)
    return False


DEMO_SESSIONS = [
    {
        "project_key": "github.com/acme/demo-api",
        "title": "demo-api",
        "goal": "Add webhook signature verification & tests",
        "harness_session_id": "demo-sess-api",
        "events": [
            {"type": "session.start", "payload": {}},
            {
                "type": "status",
                "payload": {
                    "text": "Done: HMAC middleware.\nIn progress: integration suite (14/16 passing)."
                },
            },
        ],
    },
    {
        "project_key": "github.com/acme/demo-paper",
        "title": "demo-paper",
        "goal": "Run ablation study & update results table",
        "harness_session_id": "demo-sess-paper",
        "events": [
            {"type": "session.start", "payload": {}},
            {
                "type": "question",
                "payload": {
                    "text": "Which data split should the evaluation use?",
                    "options": ["Held-out test set", "Validation set"],
                },
            },
        ],
    },
    {
        "project_key": "github.com/acme/demo-docs",
        "title": "demo-docs",
        "goal": "Refresh getting-started guide and CLI examples",
        "harness_session_id": "demo-sess-docs",
        "events": [
            {"type": "session.start", "payload": {}},
            {
                "type": "status",
                "payload": {
                    "text": "Updated getting-started guide and CLI reference; ready for next task."
                },
            },
            {"type": "turn.end", "payload": {}},
        ],
    },
]


def seed_sessions(base_url, token):
    for spec in DEMO_SESSIONS:
        for ev in spec["events"]:
            post_json(
                base_url,
                "/api/cote/ingest",
                token,
                {
                    "project_key": spec["project_key"],
                    "project_title": spec["title"],
                    "project_goal": spec["goal"],
                    "harness_session_id": spec["harness_session_id"],
                    "type": ev["type"],
                    "payload": ev["payload"],
                },
            )
    print(f"[demo-sim] Seeded {len(DEMO_SESSIONS)} synthetic demo sessions on {base_url}", flush=True)


def poll_loop(base_url, token, interval_sec=3):
    print("[demo-sim] Polling for dashboard replies/steering every 3s (Ctrl-C to stop)...", flush=True)
    while True:
        for spec in DEMO_SESSIONS:
            try:
                _, lease = post_json(
                    base_url,
                    "/api/cote/lease",
                    token,
                    {
                        "project_key": spec["project_key"],
                        "harness_session_id": spec["harness_session_id"],
                    },
                )
                msgs = lease.get("messages") or []
                lease_gen = lease.get("lease_gen") or ""
                if msgs and lease_gen:
                    ids = [m["id"] for m in msgs if m.get("id")]
                    post_json(
                        base_url,
                        "/api/cote/ack",
                        token,
                        {"message_ids": ids, "lease_gen": lease_gen},
                    )
                    bodies = "; ".join(str(m.get("body", ""))[:120] for m in msgs)
                    post_json(
                        base_url,
                        "/api/cote/ingest",
                        token,
                        {
                            "project_key": spec["project_key"],
                            "harness_session_id": spec["harness_session_id"],
                            "type": "status",
                            "payload": {
                                "text": f"Received dashboard input: {bodies}\nContinuing demo task."
                            },
                        },
                    )
                    print(f"[demo-sim] Delivered & acked {len(ids)} message(s) for {spec['title']}: {bodies}", flush=True)
            except urllib.error.HTTPError as err:
                if err.code in (401, 403):
                    print(f"[demo-sim] Auth rejected ({err.code}) — token may be revoked.", file=sys.stderr, flush=True)
                    return 1
            except Exception as err:
                print(f"[demo-sim] Transient poll error: {err}", file=sys.stderr, flush=True)
        time.sleep(interval_sec)


def main():
    parser = argparse.ArgumentParser(description="AgentCote zero-key interactive demo simulator")
    parser.add_argument("--url", default=os.environ.get("COTE_HUB_URL", "http://127.0.0.1:8090"))
    parser.add_argument("--token", default=os.environ.get("COTE_NODE_TOKEN", ""))
    parser.add_argument("--once", action="store_true", help="Seed demo sessions and exit without polling")
    args = parser.parse_args()

    if not args.token:
        print(
            "[demo-sim] Waiting: set COTE_NODE_TOKEN (mint a single-workspace token on Fleet -> Enroll) to seed demo sessions.",
            flush=True,
        )
        return 0

    if not wait_for_health(args.url):
        print(f"[demo-sim] Hub at {args.url} did not become healthy in time.", file=sys.stderr, flush=True)
        return 1

    seed_sessions(args.url, args.token)
    if args.once:
        return 0
    return poll_loop(args.url, args.token)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except KeyboardInterrupt:
        sys.exit(0)
