# Changelog

## v0.11.1 — 2026-12-23

### Fixed

- In a linked worktree of a repository with a separate git dir, the shared
  store is found through `git config core.worktree`. Set it once:
  `git config core.worktree <main checkout>`.

## v0.11.0 — 2026-12-23

### Added

- `work create`, `work list` and `work finish` are accepted as aliases of
  `new`, `ls` and `done`.
- `work new --quiet` prints only the new id; `new --json` also carries a
  top-level `id`.
- The store is found by walking up from the working directory, stopping at
  the git root.
- `require_actor: true` in `config.yaml` rejects writes with no actor.
  `set` on an unclaimed open item without `--if-match` prints a hint.
- `work check --strict` and `--git`; optional `check.stale_*_days` and
  `check.pairing`; warnings for events with no actor, a stale `.work/items`
  copy in a linked worktree, and a stale board.
- `work board --check` exits non-zero when the board is out of date.

## v0.10.0 — 2026-12-18

### Added

- `work setup --actor NAME`: save a default actor for this user without
  initializing a store. The preference lives in a private file in the OS user
  config directory (`work/config.yaml`), or at `--user-config PATH` /
  `WORK_USER_CONFIG`. Setup never replaces an existing file; repeating it
  with the same actor leaves the file untouched. (#26)
- Actor precedence for writes and claims: `--actor` > non-empty
  `WORK_ACTOR` > saved user actor > empty. `--actor=` suppresses the saved
  actor. Without setup, behavior is unchanged; read-only commands and `init`
  never read the preference.

### Changed

- `install.sh` next steps name current commands (`work setup`, `work new`)
  instead of the removed `inbox add`.

## v0.9.0 — 2026-12-17

### Added

- `work stores [--json]`: list the registered stores (name, resolved path, item
  counts by status, newest `updated_at`, or why a path is unusable) so a new
  agent can find the canonical store. Reads `stores:` only; no scanning.
- `rules[].severity: warn|error` (default `error`). A `warn` rule is reported
  by `work check` as a warning (exit 0) and never blocks `set`/`new`/`done`.
  Adopt `when: [status=done] require: [evidence!=]` or "active needs a
  claimant" on a store with old items without failing `check`.
- Schema skew guard: an item whose `schema_version` is newer than this binary
  supports (now 1) fails `check` and refuses writes with "upgrade work"; a
  `config.yaml` `version` above 1 only makes `check` warn (hand-written
  configs already say `version: 2`). Absent or 1 is unchanged; no format
  change, so no migration.

### Tests

- `TestEveryWritePathLogsAnEvent`: every write path (`new`, `set`, `claim`,
  `release`, `ask`, `answer`, `done`, both `--batch` modes) appends exactly one
  event per item; reads append none. An empty `events.jsonl` means the items
  predate v0.6, not a bypassed path.

## v0.8.0 — 2026-12-16

### Added

- `board.stages`: an ordered list of `{name, when: [filters]}` that derives a
  display-only `stage` for the board. First match wins; an empty `when`
  matches everything left. `stage` works in `board.columns` and as
  `group_by: stage` (sections in declaration order). It is computed at render
  time, never written to an item, and invisible to `ls`, `view`, `show`,
  claims and `--json`.
- Declaring `board.stages` switches the group sections to all items (open,
  done, cancelled), whatever `group_by` is, and replaces the bottom done
  list. Without stages the board is unchanged from v0.7.0.
- Items matching no stage render in a final `unmatched` section; `work check`
  warns with their count.
- `board.group_by` accepts a list (`[mvp, epic]`): the first non-empty value
  wins. A single field name works as before.
- `board.only`: render just the listed groups, in that order. It wins over
  `board.first`.

### Changed

- `work check` and `work board` fail when `fields.stage` and `board.stages`
  are both declared, or when a stage filter does not parse (the error names
  the stage). Loading the config never fails on stages, so every other
  command keeps working; `board.auto` reports `board not refreshed` and does
  not fail the write.

No store format change and no migration; remove `board.stages` / `board.only`
to roll back.

## v0.7.0 — 2026-12-16

### Changed

- One store per repository: in a linked `git worktree` the store is the main
  worktree's `.work` instead of a per-checkout copy, announced on stderr
  (`work: store /repo/.work (shared by N worktrees)`). `--store` /
  `$WORK_STORE`, non-git directories and the main worktree behave as in
  v0.6. `work init` in a linked worktree initializes the main store.

### Added

- `store_scope: repo | worktree` in `config.yaml` (default `repo`);
  `worktree` keeps one store per checkout.
- `--json` payloads gain `store_resolution` (additive).
- `work check` fails with `forked store` when a linked worktree has its own
  `.work/items` holding ids the shared store lacks, and lists them.
- README and skill document resolution, the escape hatch, fork repair,
  cross-worktree concurrency and what to keep out of git. No store format
  change.

## v0.6.0 — 2026-12-16

### Added

- Field types `date` (YYYY-MM-DD) and `number` in `config.yaml`, checked by
  `set`/`new`/`check`; filters `<`, `<=`, `>`, `>=` (numbers by value, dates
  and timestamps by time); `--sort` (`deadline,priority:desc` or
  `--sort=-deadline`) and `--limit` on `ls` and `view`. Existing `line` and
  `text` fields behave as before.
- Global `--fields id,status,deadline` projects `--json` items; `brief
  --compact` for small contexts.
- Core fields `evidence` (list), `next_run` (time) and `deadline` (date);
  `done --evidence <x>` (repeatable). A store that declared any of these
  itself keeps its own type.
- Cross-store references: optional `stores:` registry in `config.yaml`;
  `links` accept `store:W-NNNN`; every id-taking command accepts the
  prefix; `check` warns about dangling cross-store links; `brief` resolves
  them.
- Concurrency: new ids are reserved with an `O_EXCL` placeholder file;
  managed `rev` counter bumped on every write; `set --if-match <rev>` (and
  `"if_match"` in `set --batch`) refuses a stale write.
- Append-only event log `.work/events.jsonl` (ts, actor, op, id, summary)
  and `work history <id> [--limit n]`.
- Statuses `waiting` and `watch` (open states) with built-in views of the
  same names, and `work view due [--days N]` for overdue and soon-due items.

### Changed

- INV-6 now lists seven statuses and ANTI-4 no longer names `waiting`; see
  `docs/invariants.md`. INV-13 documents the event log.
- Every write adds or updates a `rev:` line in the item file; files written
  by v0.5.0 gain it on their next write and still pass `check` unchanged.
- A store containing `status: waiting` or `watch` is rejected by `work`
  older than v0.6.0.
- The `--evidence` flag guard from v0.4 is lifted for `done` (a plain list
  append, not the old typed record).

## v0.5.0 — 2026-12-16

### Added

- `work new --batch` and `work set --batch`: read JSONL operations from
  stdin (one object per line), apply them sequentially, report per-line
  results and a summary (`--json` for a machine-readable summary), keep
  going past failures, and exit 1 if any line failed.
- `work capabilities [--json]`: self-description of the installed binary
  (name, version, global flags, every command with its args and flags),
  derived from the CLI definitions so it cannot drift from the real
  surface. Needs no store.

### Changed

- `work claim` now expires after 4h by default instead of never; pass
  `--for 0` for a claim with no expiry, or `--for <duration>` as before.
- Claiming an item you already hold warns on stderr and renews the expiry.
- `work release` restores the status the item had before it was claimed: a
  `ready` item claimed into `active` goes back to `ready`. The pre-claim
  status is recorded in the managed `pre_claim_status` key; an item whose
  status moved on while claimed (blocked, done, cancelled) keeps it.
- An expired claim does not move the item back to `ready` or any other
  status on its own: `claim`/`release` are still the only paths that change
  status (see `docs/invariants.md` INV-7), so the item stays `active` with
  its stale `claimant` and `claim_until` on disk until someone claims it
  (anyone may, without `--force`), releases it with `--force`, or a hand
  edit clears `claimant`. Since that means it no longer shows under the
  `ready` view, `work ls` now marks a claimant whose `claim_until` has
  passed with `(expired)` so it doesn't read as live work; `work check`
  already warned about this. `--json` output is unchanged — a caller
  compares `claim_until` itself.
- `skills/work-cli/SKILL.md` synced to the v0.5.0 surface: only real
  commands and flags are documented, claim's 4h default and `--batch` are
  included, and a test keeps the skill in step with
  `work capabilities --json`.

## v0.4.0 — 2026-12-15 (breaking)

Store rewrite: lossless writes, declared fields, claims on the item.

### Breaking

- Removed: `inbox add`, `triage accept`, leases (`leases/`), types, scaffold,
  `show --policy`, `version --check`.
- Claims are `claimant` + `claim_until` on the item.
- Statuses are exactly `ready`, `active`, `blocked`, `done`, `cancelled`.
- `set` refuses undeclared keys; declare them under `fields:` in `config.yaml`.
- Ids come from the highest `W-NNNN` file; `config.yaml` no longer has counters.
- A store written or migrated by v0.4 must never be written by v0.3.x: v0.3.x
  drops unknown keys and has no claim handling. Nothing in v0.3.x can refuse
  this, so pin one binary per machine.

### Upgrading a v0.3 store

Commit the store, copy aside `leases/` (often git-ignored), run
`work migrate --dry-run`, then `work migrate`, then `work check`. `migrate`
turns open inbox entries and unexpired leases into items/claims, drops
counters from `config.yaml`, and removes `inbox/`, `leases/` and `types/`
(kept if any entry in them cannot be read). It is idempotent.

### Added

- Lossless YAML writes (comments, quoting, unknown keys survive); atomic
  writes with fsync and file mode kept; `flock` on `.work/.lock`.
- `fields:`, `statuses:`, `rules:`, `views:`, `columns:`, `board:` in
  `config.yaml`; `width`, `pattern`, `fixed` checks; `short` field.
- `set` (`k=v`, `k+=v`, `k-=v`), `release`, `ask`, `answer`, `ls`, `brief`,
  `check`, `board` (static HTML), `show` printing the file as is.
- `ls --from` to read other stores read-only.

### Fixed

- A bad item no longer breaks `view`/`ls` for the whole store.
- A stale lock file no longer blocks writes.
- `done` no longer turns a cancelled item into done, or finishes another
  actor's claimed item.
- Folds main's 04f26d3 (completion-note failure handling): completion notes
  no longer exist, so the failure mode is gone.

### Not carried

- `feat/action-trace-log` (append-only attempt records) is dropped: every
  command it hooks is removed, and an attempts tree beside items would be a
  second record of what `updated_at/updated_by/answers/result` and git
  history already carry (ANTI-3).
