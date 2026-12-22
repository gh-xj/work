# work

Local-first work tracker. One YAML file per item under `.work/items/`.
Single Go binary; no service, no database, no account.

## Install

```sh
go install github.com/gh-xj/work/cmd/work@latest
```

Pre-built tarballs (`darwin`/`linux`, `amd64`/`arm64`) are attached to each
GitHub release. The CLI does not update itself.

## User setup

Save an actor once for local development, independently of any project store:

```sh
work setup --actor alice
work setup --json              # inspect/reuse the saved actor; no rewrite
```

An actor is an opaque name, not an account. Choose the name you use for work
ownership; setup does not infer a GitHub login, Git author or OS user. It also
accepts `WORK_ACTOR` when no flag is supplied. A new setup needs a non-empty,
single-line actor without control characters and works offline without prompts.

The preference file contains only `actor: alice`. Its default location follows
Go's OS user configuration directory: `$XDG_CONFIG_HOME/work/config.yaml`
(or `$HOME/.config/work/config.yaml`) on Linux, and
`$HOME/Library/Application Support/work/config.yaml` on macOS. Use the global
`--user-config PATH` or `WORK_USER_CONFIG` for another location; an explicit
path is used verbatim, relative to the current directory if not absolute.

Actor precedence for item writes is **`--actor` > non-empty `WORK_ACTOR` >
saved actor > empty**. `--actor=` explicitly suppresses the saved actor. Agents
and wrappers can continue to set their own actor without changing the developer
preference. Without setup, writes still allow an empty actor and claims still
require one, as before. An invalid preference blocks writes that need its actor;
an explicit actor bypasses it. Read-only commands and `init` do not need it.

`require_actor: true` in `config.yaml` makes every write (`new`, `set`, `done`,
`ask`, `answer`, `release`, `--batch`) fail with `work: this store requires an
actor` and append no event when no actor is given. Default off. `work set` on an
open, unclaimed item prints a one-line stderr hint about `work claim` and
`--if-match`.

Setup creates the preference with private permissions and never replaces an
existing file. Repeating setup with the same actor leaves comments and unknown
settings untouched. To change a saved actor, edit that file explicitly or choose
a different `--user-config` path; a conflicting setup reports an error. Setup
never initializes or migrates a store, changes claims, adds hooks, edits shell
profiles or configures Git remotes. Project fields, views and board settings
remain in `.work/config.yaml`.

## Quick start

```sh
work setup --actor alice                     # optional user preference; once per developer
work init                                   # create .work/ in $PWD
work new "Ship the parser" priority=P1 label=api next="write tests"
work set W-0001 link+=https://example.com/pr/1 next=   # empty value deletes
work claim W-0001                           # alice holds it; expires in 4h by default
work ask W-0001 "Merge now?" --to owner --options "merge|wait"
work answer W-0001 1                        # picks "merge", item unblocks
work done W-0001 shipped in v0.4
work ls                                     # open items
work ls -a -w status=done --cols id,result
work view blocked                           # a named view
work brief W-0001                           # item + parents + children, for a hand-off
work check                                  # validate every file; exit 1 on errors
work capabilities --json                    # command/flag surface of this binary
work board                                  # static HTML page, .work/board.html
```

Global flags: `--store PATH` (used verbatim; default `.work`, which in a
linked git worktree means the main worktree's `.work`, see
[One store per repository](#one-store-per-repository); env `WORK_STORE`),
`--actor NAME` (env `WORK_ACTOR`, then the saved user actor; recorded as
`updated_by`, used by claims), `--user-config PATH` (env `WORK_USER_CONFIG`), `--json` (machine-readable output, every payload carries
`schema_version: "v2"`).

## Commands

| Command | What it does |
| --- | --- |
| `setup` | save a user-local default actor; accepts global `--actor`, `WORK_ACTOR`, `--user-config`; leaves existing preferences and stores alone |
| `init` | create `.work/` with `config.yaml`, `.gitignore`, `items/`; existing files are left alone |
| `new "<title>" [k=v ...]` | create the next `W-NNNN` with status `ready`; `-q/--quiet` prints only the id (also with `--json`); `--json` has `.item.id` and a top-level `.id`; `--fields=id` projects inside `item`; `--batch` reads JSONL from stdin (below) |
| `set <id> k=v ... [--if-match rev]` | change fields (see assignments below); `--if-match` refuses a stale write; `--batch` reads JSONL from stdin |
| `done <id> [result...] [--evidence x]...` | status `done`, clears any open ask, stores the one-line `result`, appends each `--evidence` (URL, commit, path) to the `evidence` list; refuses a cancelled item |
| `claim <id> [--for 4h]` | make `--actor` the `claimant` for 4h by default (`--for 2d`, `--for 0` never expires); a `ready` item becomes `active`; claiming an item you already hold warns and renews |
| `release <id>` | drop the claim and restore the pre-claim status (claimant only, or `--force`) |
| `ask <id> "<question>" [--to who] [--options "A\|B"]` | status `blocked`, `blocked_on`, `ask`, `ask_options` |
| `answer <id> <text or option number>` | append to `answers`, clear the ask, `blocked` becomes `active` |
| `ls [-w filter]... [-a] [--cols a,b] [--from store]... [--sort keys] [--limit n]` | list open items (`-a` includes done and cancelled); `--sort deadline,priority:desc` (or `--sort=-deadline`) orders by value, empty last |
| `view [name] [--sort keys] [--limit n] [--days n]` | run a named view; without a name, list views. Built in: `ready`, `active`, `blocked`, `waiting`, `watch`, `done`, `all`, and `due` (below) |
| `show <id>` | print the file as it is (`--json`: every key) |
| `brief <id> [--compact]` | Markdown hand-off: the item, its parent chain, open children, links, the raw file; `--compact` drops the raw file and shrinks parents to one line |
| `history <id> [--limit n]` | the logged changes of an item (`ts`, actor, op, summary) from `.work/events.jsonl` |
| `check [--strict] [--git]` | validate every file against `config.yaml`; expired claims, a stale linked-worktree copy and a stale board are warnings; `--strict` makes warnings fail; `--git` also lists untracked or modified `.work` paths. Optional `check:` keys in `config.yaml` (all warning-only): `stale_ready_days`, `stale_active_days`, `stale_blocked_days`, `pairing: warn` (items vs `spaces/W-NNNN` under the store, `spaces_dir` to move it), `actor: warn` (events without an actor) |
| `board [-o path\|-] [--check]` | render a static HTML board (written atomically under the store lock); `--check` writes nothing and exits 1 when the board is older than the latest item or event log modification, or when it is missing |
| `stores` | list the `stores:` registry: name, path, item counts by status, newest `updated_at` (`--json`); registry only, no disk scan |
| `migrate [--dry-run]` | bring a store written by an older version up to date; items and `version` newer than the binary are flagged by `check` ("upgrade work") |
| `version` | build metadata |
| `capabilities` | self-description: name, version, global flags, every command with its args and flags; `--json` for machine-readable output, no store needed |

`--json --fields id,status,deadline` (global) keeps only those keys of each
item in `ls`, `view`, `show` and write results; a key an item lacks is
`null`. It needs `--json`; plain output takes `--cols`.

`set`, `done`, `claim` and `release` accept `--force` to write over someone
else's unexpired claim.

### Statuses and the due view

Statuses are `ready`, `active`, `blocked`, `waiting`, `watch`, `done`,
`cancelled`. `blocked` is parked on a question for someone (`ask`);
`waiting` is parked on something outside with nobody to ask; `watch` is
kept in sight with nothing to do yet. All three are open (shown by `ls`).
Stores that still run an older `work` reject the two new statuses.

`deadline` is a core `date` field. `work view due [--days N]` lists open
items whose `deadline` is overdue or within N days (default 7), earliest
first, overdue ones marked `(overdue)` (`--json` adds `"overdue"`). A date
is due on that calendar day, so it is overdue from the next day. A `due:`
view in `config.yaml` replaces the built-in one.

### Event log

Every write (`new`, `set`, `done`, `claim`, `release`, `ask`, `answer`,
batch lines) appends one JSON line to `.work/events.jsonl`:
`{"ts":"2026-12-16T09:00:00Z","actor":"alice","op":"set","id":"W-0003","summary":"next: a→b; labels +cli"}`.
The log is append-only and informational: items stay the source of truth
and nothing reads the log to decide state. `work history W-0003` prints an
item's lines (`--json` for objects). Writes made before v0.6 are not in it.

### Revisions and concurrent writers

Every write bumps `rev` (a managed integer; a file written before v0.6 has
none and reads as 0). `work set <id> k=v --if-match <rev>` fails with exit 1
and changes nothing if the item is no longer at that rev, so a caller that
read the item earlier cannot overwrite someone else's change; `set --batch`
takes `"if_match": <rev>` per line. New ids are reserved with an `O_EXCL`
placeholder (`items/.W-NNNN.id`) before the item is written, in addition to
the store lock.

### Assignments

```
key=value     set a field; key= deletes it
list=a,b      replace a list
list+=v       add one entry if missing
list-=v       remove one entry
```

`link` and `label` stand for `links` and `labels`. Only declared fields are
accepted, so a typo fails instead of adding a key. Time fields take an
RFC 3339 time or a duration from now (`4h`, `2d`).

Core fields beyond title/status: `priority`, `parent` (a ref, checked), `area`,
`type`, `labels`, `next`, `result`, `links`, and since v0.6 `evidence` (list) and
`next_run` (time, e.g. `next_run=2d`). A store that already declared `evidence`
or `next_run` itself keeps its own type.

### Batch: JSONL on stdin

`new --batch` and `set --batch` read one JSON object per line from stdin
and apply the operations sequentially, so a later line may reference an
item an earlier line created. Blank lines are skipped.

```sh
work new --batch <<'EOF'
{"title": "Ship the parser", "priority": "P1", "labels": ["api", "cli"], "next": "write tests"}
{"title": "Child", "parent": "W-0001"}
EOF
work set --batch <<'EOF'
{"id": "W-0001", "next": "review"}
{"id": "W-0002", "assign": ["label+=cli", "next="]}
{"id": "W-0003", "fields": {"status": "active"}, "force": true}
EOF
```

For `new`, `title` is required and every other top-level key is a field.
For `set`, `id` is required and the other keys are the fields to change;
`fields` (an object) and `assign` (assignment strings as above, or an
object) say the same thing explicitly. Top-level fields apply first, then
`fields`, then `assign`, so `assign` can adjust what the others set.
Values may be strings, numbers, booleans, `null` (deletes the field) or
arrays (replace a list field; entries keep any commas they contain). Only
declared fields are accepted, exactly as with `k=v`. `title`, `id`, `op`,
`fields`, `assign` and `force` are reserved keys, not fields; an `op` key,
if present, must name the command (`"new"` or `"set"`). On `set --batch`,
`--force` applies to every line and a line may also carry `"force": true`.

A line that fails is reported and the remaining lines still run, except a
line over 10MB: the scanner cannot recover from it, so it is reported as
the last result and every line after it is not read, not just the long
one. Plain
output is one `line N: W-NNNN` per success on stdout, one
`line N: error: ...` per failure on stderr, then a summary:

```
line 1: W-0001
batch new: 1 created, 1 failed
```

The exit code is 1 if any line failed, else 0. With `--json` the summary
is one object: `command`, `ok`, `total`, `succeeded`, `failed`, and
`results` with a `line`, `ok` and `id` or `error` per operation. With
`board.auto: true` the board is re-rendered once, after the batch.

### Filters

Used by `ls -w`, views, rules and the board. Every filter must hold.

```
key=a|b    value is a or b (a list: holds a or b)
key=       absent or empty
key!=a|b   neither a nor b
key!=      present and not empty
key~text   contains text, case ignored
key<v  key<=v  key>v  key>=v
           ordering: numbers by value, dates (YYYY-MM-DD) and timestamps
           by time, anything else as text; an absent key never matches
```

Quote `<` and `>` in the shell: `work ls -w 'deadline<2026-12-23'`.

### Other stores

`ls --from ../other-repo/.work` (or `--from name=path`) adds another
store's items read-only, ids printed as `name:W-NNNN`. Without a name, the
directory holding `.work` names it.

## Items

```yaml
schema_version: 1
id: W-0007
title: Ship the parser
status: active            # ready | active | blocked | done | cancelled
priority: P1
claimant: alice
claim_until: 2026-12-16T18:00:00Z
next: wait for review
links:
- https://example.com/pr/1
created_at: 2026-12-14T18:00:00Z
updated_at: 2026-12-14T19:20:00Z
updated_by: alice
```

Core fields: `title` (required), `short`, `description`, `status`, `priority`,
`area`, `type`, `labels`, `parent` (id of an existing item), `claimant`,
`claim_until`, `next`, `blocked_on`, `ask`, `ask_options`, `result`,
`links`.

`short` is a name of a few words. When an item has one, `ls`, `new`/`set`
output, `brief` and the board lead with it and show the id in small type;
on the board every row is an anchor, so `board.html#W-0007` jumps to it. A
store makes it mandatory and stable with a field declaration (below).

Written by `work` only, refused by `set`: `schema_version`, `id`,
`created_at`, `updated_at`, `updated_by`, `completed_at`, `blocked_since`,
`answers`, `pre_claim_status`. `completed_at` follows `status=done`;
`blocked_since` follows `blocked_on`; `pre_claim_status` follows a claim
that moved the item out of `ready`.

Writes are lossless: only the keys a command touches are rewritten. Other
keys, their order, comments and formatting stay byte for byte, so hand
edits and keys from other tools survive.

A claim is `claimant` plus optional `claim_until`. `work claim` expires
after 4h by default; `--for 2d` picks another span and `--for 0` claims
with no expiry (no `claim_until`, never expires). While a claim is
unexpired, writes by another actor fail unless `--force`; `answer` always
goes through. Claiming an item you already hold warns on stderr and
renews the expiry. Claiming a `ready` item makes it `active` and records
`pre_claim_status: ready`; `release` then puts it back to `ready`. An item
claimed from any other status, or whose status moved on while claimed
(blocked, done, cancelled), keeps its status on release.

### Cross-store references

Register other stores under `stores:` in `config.yaml` (a relative path is
relative to the directory that holds this `.work`; `~` works):

```yaml
stores:
  infra: ../infra-repo/.work
```

Then `links` may hold `infra:W-0007`, and every command that takes an id
accepts the prefix: `work show infra:W-0007`, `work set infra:W-0007
next=x`, `work done infra:W-0007`, `work brief infra:W-0007`. `ls --from
infra` takes the registered name. `check` warns (never errors) about
links to an unregistered store or a missing item; `brief` shows each
resolved link's title and status. The registry is optional.

## config.yaml

```yaml
version: 1
fields:                     # extra keys `set` accepts
  epic:
    type: enum              # line | text | enum | list | ref | time | date | number
    values: [api, web]
    labels: {api: API, web: Web}
    required: true
  eta:
    type: time
  deadline:
    type: date              # YYYY-MM-DD; check rejects anything else
  effort:
    type: number            # integer or decimal; compares numerically in -w and --sort
  gate:
    type: line
    label: Gate
  short:                    # a core field; the declaration adds checks
    required: true
    width: 17               # display columns: CJK counts 2, so 8 CJK characters plus the dot
    pattern: '^[^·]+·[^·]+$' # "object·action"
    fixed: true             # changing it later needs --force
statuses:                   # display names only; the seven statuses are fixed
  blocked: Waiting
rules:                      # an item matching when must match require
  - when: [blocked_on=owner]
    require: [ask!=]
    message: waiting on the owner needs an ask
  - when: [status=done]     # severity: warn reports in `check`, never blocks a write
    require: [evidence!=]
    severity: warn
views:                      # saved filters; ready/active/blocked/done/all are built in
  mine: [claimant=alice]
  api: [epic=api]
columns: [id, status, claimant, title]   # default `ls` columns
board:
  title: Team board
  waiting: [blocked_on=owner]           # top section
  waiting_label: Waiting on you
  group_by: epic                        # or a fallback list: [mvp, epic]
  first: [api]                          # group keys shown before the rest
  # only: [api, web]                    # render just these groups, in this order (wins over first)
  # stages:                             # derived display-only "stage", first match wins
  #   - {name: Blocked, when: ["status=blocked"]}
  #   - {name: Going, when: ["status=active"]}
  #   - {name: Later, when: []}         # empty when = catch-all
  columns: [id, status, claimant, next]
  stale_days: 3
  done_days: 7
  out: board.html                       # relative to the store; this is the default
  auto: true                            # re-render after every write command
```

With `board.auto: true`, `new`, `set`, `done`, `claim`, `release`, `ask`,
`answer` and `migrate` re-render the board after writing. A failed
render is reported on stderr and does not fail the write.

`board.stages` derives a display-only `stage` for the board. Stage is
computed while the board renders and never written to an item. Only the
board and `check` (the `fields.stage` conflict, a bad stage filter, and the
unmatched-items warning) see it; a stage config error never stops other
commands from loading the store; `ls`, `view`, `show`, claims and `--json`
output do not. A store with no `board.stages` renders as before, and removing
the key is the whole rollback: no migration, no format change.

Two stores may name the same underlying fields differently and declare
different stages.

`board.stages` is an ordered list of `{name, when}`; `when` takes the filters
of `ls -w`, and an empty or absent `when` matches everything left. The first
stage an item matches wins. Quote a filter that YAML would misread (one
holding `: `, `#`, or starting with `!`, `*`, `&`, `[`, `{`). An item
matching no stage shows as `unmatched`, last, and `work check` warns with the
count; it is never dropped. Declaring a `stage` field under `fields:` as well,
or a stage filter that does not parse, fails `check` and `work board` (naming
both keys, or the stage); `ls`, `view`, `set` and the rest keep working, and
`board.auto` reports `board not refreshed` without failing the write.

**Declaring stages changes the layout.** With `board.stages` non-empty, the
group sections hold all items (open, done and cancelled), whatever `group_by`
is, and the bottom done list is dropped, since done items already sit in their
groups (`only` may exclude some on purpose). `unmatched` and the `check`
warning count all items that match no stage. Cards still head their group as
open items. Without `board.stages` the board is exactly the v0.7.0 layout
(open-only groups plus the done list), even with `only` or a list `group_by`;
removing `board.stages` restores it.

`stage` works in `board.columns` (shows the stage name) and in `group_by`.

`board.group_by` is one field name or a list: an item's group is the first
non-empty value among the listed fields, so `[mvp, epic]` groups by `mvp`
and falls back to `epic`. `group_by: stage` (alone) lists sections in
declaration order, `unmatched` last; in a list, stage keys sort like any
other. An item with no value in any listed field goes in the ungrouped
section as before.

`board.only` is a list of group keys: only those sections render, in that
order. Items in other groups are not shown on the board (the counts and the
waiting section are unaffected), and a listed key with no items renders no
section. If `board.first` is also set, `only` wins and `first` is ignored.

`set`, `new` and `check` validate against this file; a write that breaks a
field type or a rule is refused.

## Layout

```
.work/
  config.yaml
  .gitignore     # .lock, .*.tmp, .W-*.id, board.html
  items/
    W-0001.yaml
```

Writes take an exclusive `flock` on `.work/.lock` and replace files
atomically. A file that fails to parse is skipped and reported (exit 1);
it never hides the other items.

## One store per repository

The store is state, not source, so there is one per repository, not one per
checkout. `work` picks it like this:

1. `--store PATH` or `$WORK_STORE`: used verbatim, git is not asked.
2. Inside a linked `git worktree` (`git rev-parse --git-common-dir` is not
   this checkout's own git dir): the **main worktree's** `.work`.
3. Anywhere else (not a git repo, the main worktree itself, a bare repo, no
   `git` on PATH): `.work` in the current directory, as before v0.7.

When the path is redirected, every command prints one line on stderr,
`work: store /repo/.work (shared by 3 worktrees)`. With `--json`, every
payload gains `store_resolution` (`path`, `source` = `explicit`, `shared`
or `local`, `reason` for local, `main_worktree`, `worktree`, `worktrees`);
existing keys are unchanged. `work init` in a linked worktree initializes
the main worktree's store and creates nothing in the linked one.
`git worktree remove` never touches the store.

**Upward lookup.** With no `--store`/`$WORK_STORE` and no `.work` in the
current directory, `work` uses the nearest ancestor `.work/config.yaml`, never
climbing past the git top level (`source: upward` in `store_resolution`; nothing
extra is printed). `work init` always creates `.work` in the current directory.
Scripts that pass relative paths should still run from the repo root.

**Escape hatch.** `store_scope: repo | worktree` in `config.yaml`
(default `repo`). `worktree` gives each checkout its own `.work`, as in
v0.6. The key has to be read before the store is chosen, so the checkout's
own `.work/config.yaml` is consulted first; if it does not set the key (or
does not exist), the main worktree's config decides. To opt a worktree out,
put `store_scope: worktree` in its own `.work/config.yaml` (run `work init`
there afterwards to create `items/`); to opt the whole repo out, set it in
the main store.

**Forked stores.** A linked worktree of an older checkout may still carry
its own `.work/items`. When the store is shared, `work check` fails and
lists the item ids that exist only in that copy (`forked store: ... has
items W-0002, W-0003 ...`). Copy those files into the shared store (renumber
on a collision) and delete the worktree's `.work`.

**Concurrency.** No new mechanism: one store serves every worktree, and the
store-wide `flock` on `.work/.lock` serializes writes across them. Ids,
claims and `--if-match` revisions therefore agree between worktrees.

**Git.** Do not commit `.work/` items from a worktree: the store is shared
live, a branch-specific copy would diverge from it and look like a fork. `work init` writes
`.work/.gitignore` for the artifacts the code creates (`.lock`,
`.*.tmp` atomic-write temp files, `.W-*.id` id reservations,
`board.html`); if you do not track the store, add `.work/` to the
repository's own ignore file.

## Upgrading an older store

Stores from earlier versions had `inbox/`, `leases/` and `types/`.
`work migrate --dry-run` lists the changes; `work migrate` adds
`schema_version` to items, drops counters from `config.yaml`, turns open
inbox entries into `ready` items (`source_inbox_id` records the origin) and
unexpired leases into `claimant` + `claim_until`, then removes the old
directories (kept if any entry in them cannot be read). It is idempotent;
commit the store before running it so the removal can be undone.

**Do not run v0.3.x against a migrated (or any v0.4-written) store.** It drops
keys it does not know and ignores claims, and nothing in v0.3.x can refuse.
Keep one `work` binary on PATH per machine.

## Philosophy

- [`docs/core-belief.md`](docs/core-belief.md): what `work` is and isn't.
- [`docs/invariants.md`](docs/invariants.md): verifiable hard constraints.
- [`docs/anti-patterns.md`](docs/anti-patterns.md): explicit refusals.

## License

MIT.
