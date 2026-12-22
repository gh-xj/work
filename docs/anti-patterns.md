# Anti-Patterns

Features that look reasonable in a request but invert an invariant or a
belief. Out of scope without an RFC. Cite by ID in PR review (e.g.
"matches ANTI-1").

For identity, see [`core-belief.md`](core-belief.md).
For verifiable constraints, see [`invariants.md`](invariants.md).

---

## ANTI-1 &nbsp; Daemons or long-running processes

**Looks like:** `work daemon`, `work watch`, `work serve`, a poller that
claims work or refreshes the board in the background.

**Why not:** every command must work from a cold disk. A daemon brings
IPC, recovery, "is it up?" failures, and an in-memory truth the file
system cannot see.

**Instead:** drive ticks from `cron`/`launchd`/CI. Keep the board fresh
with `board.auto`, which re-renders inside the write command that changed
the store. Cross-store views use `ls --from`, read-only and on demand.

*Inverts INV-12, belief #4.*

---

## ANTI-2 &nbsp; External service or account dependency

**Looks like:** required Linear/GitHub/Slack tokens, `work login`, a
remote registry of items, a sync server.

**Why not:** the disk you own is the only authority. Once a command needs
a service, offline use stops working and the store stops being
self-contained.

**Instead:** separate tools may read `.work/` or write keys through
`work set`. Centralising the store is not an option.

*Inverts INV-12, belief #5.*

---

## ANTI-3 &nbsp; Caches, indices, or sidecar databases

**Looks like:** `.work/index.db`, `.work/cache/`, an id counter in
`config.yaml`, a "warm start" that skips re-reading YAML.

**Why not:** caches age and indices drift; anything derived and read back
is one race away from a second truth. Older versions kept counters in
`config.yaml`; `migrate` removes them and ids now come from `items/`.

**Instead:** read the files every time. `board.html` is derived output
that nothing reads back; that is the limit.

*Inverts belief #2, belief #4.*

---

## ANTI-4 &nbsp; Coordination or review state in `status`

**Looks like:** a `claimed`, `in_progress`, `reviewing` or `waiting`
status; setting `active` to mean "an agent is on it".

**Why not:** `status` is lifecycle. Once one field encodes two facts,
readers cannot tell them apart.

**Instead:** `claimant` + `claim_until` say who holds it; `blocked_on` +
`ask` say what it waits for; store-specific stages are a declared enum
field (`stage: {type: enum, values: [...]}`) next to `status`.

*Inverts INV-6, INV-7, belief #7.*

---

## ANTI-5 &nbsp; Vendor-coupled identity

**Looks like:** an actor enum of `codex`, `claude`, `gpt`; model names as
identity; parsing `agent:claude:laptop` into parts.

**Why not:** models get renamed and runtimes change shape. A field that
names a runtime inherits its lifetime, and a new runtime should not need
a `work` release.

**Instead:** `--actor` is an opaque string. Conventions such as
`alice@laptop` or `agent:review` are documentation, not parsed.

*Inverts INV-11, belief #6.*

---

## ANTI-6 &nbsp; Workflow or transition graphs

**Looks like:** `config.yaml` declaring "ready may move to done only via
review", required comments on transitions, per-team status sets.

**Why not:** `work` is not a workflow engine. Validating transitions means
auditing and versioning them, which serves a different audience.

**Instead:** `rules:` check the state an item is in (`when` / `require`
over its fields), never the path it took. Richer workflow lives outside
`work` and calls `work set`.

*Inverts INV-6, belief #10.*

---

## ANTI-7 &nbsp; Hooks that execute code

**Looks like:** `.work/hooks/before-claim.sh`, an `after_create` script, a
webhook on `done`.

**Why not:** running user code on state changes makes `work` an execution
environment with sandboxing, retries and a security surface.

**Instead:** wrap the CLI. A script that runs `work done` and then
notifies is the caller's code, not the tracker's.

*Inverts INV-12, belief #1.*

---

## ANTI-8 &nbsp; State that changes by itself

**Looks like:** claims that delete themselves on expiry, items that go
`cancelled` after N days idle, auto-escalating priority.

**Why not:** a file should change only when someone ran a command. Silent
time-based edits make history unexplainable and are not reversible by the
person who never saw them happen.

**Instead:** report, don't act. An expired claim stops blocking writes and
`check` warns about it; the board marks stale items. A person or a
scheduled job decides and runs `work set`.

*Inverts belief #1, belief #11.*

---

## ANTI-9 &nbsp; Rewriting what was not touched

**Looks like:** loading an item into a struct and saving it back,
normalising key order or quoting on every write, dropping keys the CLI
does not know.

**Why not:** people and other tools edit these files. A write that
reformats or drops their keys destroys information and produces noisy
diffs.

**Instead:** edit through `Doc`, which rewrites only the touched keys.

*Inverts INV-4, belief #3.*

---

*Companion docs: [`core-belief.md`](core-belief.md) for identity,
[`invariants.md`](invariants.md) for verifiable constraints,
[`AGENTS.md`](../AGENTS.md) for engineering style.*
