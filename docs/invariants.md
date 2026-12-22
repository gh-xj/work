# Invariants

Facts about `work` that must remain true. Each is grounded in the current
code and checkable without running the binary. Cite by ID in PR review
(e.g. "violates INV-4").

For identity, see [`core-belief.md`](core-belief.md).
For explicit refusals, see [`anti-patterns.md`](anti-patterns.md).

---

## INV-1 &nbsp; `os.Exit` lives only in `cmd/work/main.go`

Every other path returns an `int` through `cliruntime.Execute`; kong's own
exits are captured by `kong.Exit`. This keeps the CLI testable end to end
through `execWriters`.

**Verify** &nbsp; `grep -rn 'os\.Exit' cmd/ internal/` returns exactly one
match, in `cmd/work/main.go`.

---

## INV-2 &nbsp; Every leaf command is a struct with `Run(*CLI) error`

No package-level state. Commands read the store path, actor, JSON mode
and writers from the `CLI` globals.

**Verify** &nbsp; the number of `func (c *XxxCmd) Run(g *CLI) error`
methods in `internal/workcli/` equals the number of `cmd:""` fields on
`CLI` in `root.go`.

---

## INV-3 &nbsp; Record writes are locked and atomic

Every item write goes through `Store.Create` or `Store.Update` (or
`Migrate`), which run under an exclusive `flock` on `.work/.lock` and
write with `writeAtomic` (temp file in the same directory, then rename).
The kernel drops the lock when a process dies; there is no stale-lock
recovery to get wrong.

**Verify** &nbsp; in `internal/work/`, `writeAtomic` is called only from
`Store.save`, `Store.Init` and `Store.Migrate` (and `Store.WriteBoard`, for the derived board), and `save` is reached only
inside `s.locked(...)`. The derived board HTML is also written with `writeAtomic`, from
`Store.WriteBoard` under the same lock (`work board` and the `board.auto`
refresh); the board is output, not a record.

---

## INV-4 &nbsp; Writes are lossless

An item is edited as a `Doc`: keys a command does not touch keep their
original lines byte for byte, including comments, order, quoting and keys
`work` does not know. Item files are never unmarshalled into a struct and
marshalled back.

**Verify** &nbsp; `TestDocUntouchedRoundTrip` and
`TestDocEditKeepsEverythingElse` in `internal/work/doc_test.go`, and
`TestLosslessEditOfHandWrittenFile` in `internal/workcli/cli_test.go`.

---

## INV-5 &nbsp; `--json` output is stamped `schema_version: "v2"`

All JSON leaves through `CLI.emit` in `internal/workcli/root.go`.

**Verify** &nbsp; `grep -rn 'json\.NewEncoder\|json\.Marshal'
internal/workcli/ --include='*.go' --exclude='*_test.go'` matches only
`emit`.

---

## INV-6 &nbsp; Status is exactly `{ready, active, blocked, waiting, watch, done, cancelled}`

`config.yaml` may rename them for display (`statuses:`) but cannot add,
remove or redefine them; `config.validate` rejects `values` on `status`.
`waiting` (parked on something outside, nobody to ask) and `watch` (kept in
sight, nothing to do yet) joined the original five in v0.6; both are open
states, and no command moves an item into them on its own.

**Verify** &nbsp; `var Statuses` in `internal/work/config.go` lists these
seven.

---

## INV-7 &nbsp; `status` is lifecycle only

Who holds an item is `claimant` (+ `claim_until`); what it waits on is
`blocked_on` + `ask`. Commands derive status from these (`claim` moves
`ready` to `active`, `release` restores the recorded `pre_claim_status`
when the item is still `active`, `ask` to `blocked`, `answer` back to
`active`) but never invent a status to mean "claimed" or "in review".

**Verify** &nbsp; every `Doc.Set("status", ...)` in `internal/work/`
writes one of the INV-6 values.

---

## INV-8 &nbsp; Managed keys are written only by `work`

`schema_version`, `id`, `created_at`, `updated_at`, `updated_by`,
`completed_at`, `blocked_since`, `answers`, `pre_claim_status` and `rev`
are refused by `set` and cannot be declared in `config.yaml`. `completed_at`
follows `status=done`; `blocked_since` follows `blocked_on`;
`pre_claim_status` follows a claim that moved the item out of `ready` and
is cleared with the claim; `rev` counts writes and goes up by one on every
`Create`/`Update` (an item from before v0.6 has none and reads as 0).

**Verify** &nbsp; `managedFields` in `internal/work/config.go`;
`Apply` and `Config.validate` reject them; `Store.finish` derives the
stamps.

---

## INV-9 &nbsp; Only declared keys can be set; unknown keys on disk survive

`set` and `new` accept core fields plus those declared under `fields:`.
A key that is in a file but declared nowhere is kept and not validated.

**Verify** &nbsp; `Apply` in `internal/work/apply.go` fails with
`unknown field`; `Validate` skips keys `Config.Field` does not know.

---

## INV-10 &nbsp; One bad file never hides the rest

`Store.Items` returns unreadable files as `LoadError` next to the good
items. Commands print them on stderr and exit 1; `check` reports them as
errors.

**Verify** &nbsp; `TestCheckExitCode` in `internal/workcli/cli_test.go`.

---

## INV-11 &nbsp; Actors are opaque strings

`--actor`/`WORK_ACTOR`, `claimant`, `blocked_on` and `updated_by` are
compared for equality only. Nothing parses a model, runtime or vendor out
of them.

**Verify** &nbsp; review: the only operations on these values are `==`
and copying.

---

## INV-12 &nbsp; Offline

No command touches the network.

**Verify** &nbsp; `grep -rn 'net/http\|net\.Dial' cmd/ internal/` returns
nothing.

---

## INV-13 &nbsp; The event log is append-only and never read back for state

Every `Create`/`Update` appends one JSON line (`ts`, `actor`, `op`, `id`,
`summary`) to `.work/events.jsonl` while holding the store lock, after the
item file is written. Only `work history` reads it; no command decides
anything from it, so deleting it loses history but never state. It is a
record like the items, not a cache (see ANTI-3).

**Verify** &nbsp; `appendEvent` in `internal/work/events.go` is the only
writer and opens with `O_APPEND`; `History` is called only from
`HistoryCmd`.

---

*Companion docs: [`core-belief.md`](core-belief.md) for identity,
[`anti-patterns.md`](anti-patterns.md) for refusals,
[`AGENTS.md`](../AGENTS.md) for engineering style.*

---

## INV-14 &nbsp; Board stages are display-only

`board.stages` derives `stage` while the board renders. It is never written to
an item, and `ls`, `view`, `show`, claims and `--json` do not expose it.
Declaring stages switches the board's group sections to all items and replaces
the done list; removing `board.stages` restores the v0.7.0 layout. A stage
config error fails only `work check` and `work board`, never config loading.

**Verify** &nbsp; `TestBoardStagesAreDisplayOnly` in
`internal/workcli/cli_test.go`; `stageOf` in `internal/work/stages.go` is
called only from `board.go` and `UnmatchedCount`.
