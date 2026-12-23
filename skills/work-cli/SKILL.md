---
name: work-cli
description: "Use when operating a repo-local `.work/` tracker with the `work` CLI (v0.4+): init a store, create, set, claim, release, ask/answer, finish, list, view, show, brief and check items, render the board, migrate an older store, or inspect the CLI surface with capabilities. Do not use for changing the work CLI implementation or redesigning the `.work/` convention."
---

# Work CLI (v0.6+)

`work` is a local-first tracker: one YAML file per item in `.work/items/`,
plus `.work/config.yaml`. There is no service and no network access.

When the installed version is unknown, or a command here fails, ask the
binary what it supports instead of guessing:

```sh
work capabilities --json   # name, version, global flags, every command
work --help                # same surface, human-readable
work ls --help             # flags for one command
```

Trust `work capabilities --json` over this file: it is derived from the
binary itself, so it describes the version actually installed.

## Global flags

These apply to every command and may come before or after it.

| Flag | Meaning |
| --- | --- |
| `--store PATH` | store directory, used verbatim (default `.work`; in a linked git worktree the main worktree's `.work`; env `WORK_STORE`) |
| `--actor NAME` | who is acting; overrides `WORK_ACTOR` and the saved user actor; recorded as `updated_by`, used by claims |
| `--user-config PATH` | user preference file (env `WORK_USER_CONFIG`; default OS user config directory/work/config.yaml) |
| `--json` | machine-readable output; every payload carries `schema_version: "v2"` |
| `-v`, `--verbose` | debug logs |
| `--no-color` | disable colorized output |
| `--version` | print version and exit |
| `-h`, `--help` | context-sensitive help |

## One store per git repository

All worktrees of a repo share the main worktree's `.work` (v0.7+). A
redirect prints `work: store /repo/.work (shared by N worktrees)` on stderr
and `--json` adds `store_resolution`. `work init` in a linked worktree
initializes the main store and creates nothing locally. Claims, ids and
`--if-match` work across worktrees; the store `flock` serializes writes.
`--store`/`$WORK_STORE` bypass git. From a subdirectory with no `.work`, `work` walks up to the nearest `.work/config.yaml` (not past the git root). `store_scope: worktree` in `config.yaml`
(checked in the worktree's own `.work/config.yaml` first, then the main
store's) restores one store per checkout. If a linked worktree still has
its own `.work/items`, `work check` fails with `forked store` and lists the
ids missing from the shared store: copy them over, then delete that
`.work`. Do not commit store items from a worktree; `.work/.gitignore`
already covers `.lock`, `.*.tmp`, `.W-*.id` and `board.html`.

## Rules

- Select an actor on writes: `--actor <name>` overrides `WORK_ACTOR`, then
  the saved user preference. Agents use their assigned actor explicitly so
  they do not inherit the developer's identity or claims. With
  `require_actor: true` in `config.yaml`, a write with no actor fails.
- Write through `work new` / `work set` / `work done` and the other write
  commands below. Do not hand-edit item files unless `work` cannot express
  the change; run `work check` afterwards.
- `set` and `new` only accept declared fields: core fields plus keys
  declared under `fields:` in `.work/config.yaml`. An unknown key fails
  and lists the known ones, so look at `config.yaml` first.
- `status` is lifecycle only: `ready`, `active`, `blocked`, `waiting`,
  `watch`, `done`, `cancelled`. Who holds an item is `claimant` (with optional
  `claim_until`); what it waits on is `blocked_on` + `ask`.
- A claim held by someone else refuses your write while it is unexpired.
  Do not use `--force` unless the claimant is gone and the owner agreed.
- Never run a v0.3.x `work` against a store that v0.4 has written or
  migrated: it drops keys it does not know and has no claim handling.

## Commands

### Set up and inspect the CLI

```sh
work setup --actor alice     # optional developer default; no store needed
work setup --json            # reuse/inspect saved actor without rewriting
work init                    # create .work/ (config.yaml, .gitignore, items/)
work version                 # build metadata; also: work --version
work --json version          # same, as JSON
work capabilities            # command and flag surface, human-readable
work capabilities --json     # same, as JSON; needs no store
```

`work init` leaves existing files alone. `work setup` is offline and
noninteractive: a new preference needs `--actor` or `WORK_ACTOR`, never an
inferred account. The default user file is `~/.config/work/config.yaml` on
Linux (`XDG_CONFIG_HOME` wins) or `~/Library/Application Support/work/config.yaml`
on macOS. `--user-config PATH` / `WORK_USER_CONFIG` select another file.
Setup creates a private file containing `actor`, never replaces one, and leaves
stores and shell profiles alone. A conflicting actor requires an explicit file
edit or another path. `--actor=` suppresses the saved actor; without setup the
old empty-actor behavior remains, and claims still need an actor.

### Create and change items

```sh
work new "Ship the parser" priority=P1 label=api next="write tests"
work set W-0001 next="wait for review" link+=https://example.com/pr/1
work set W-0001 next=        # empty value deletes the key
work done W-0001 shipped in v0.4
```

- `work new "<title>" [key=value ...]` creates the next `W-NNNN` with
  status `ready` and prints the new id.
- `work set <id> key=value ...` changes fields (assignments below).
- `work done <id> [result...]` sets status `done`, clears any open ask,
  and stores the trailing words as the one-line `result`. It is
  positional text, not a flag. `work done` refuses a cancelled item;
  reopen one with `work set W-0001 status=active`.
- `work set`, `work done`, `work claim` and `work release` accept
  `--force` to write over someone else's unexpired claim.
- `work new --batch` and `work set --batch` take JSONL on stdin instead
  of one call per item (see Batch below).

Assignments, for `work new` and `work set`:

```
key=value     set a field; key= deletes it
list=a,b      replace a list
list+=v       add one entry if missing
list-=v       remove one entry
```

`link` and `label` stand for `links` and `labels`. Time fields take an
RFC 3339 time or a duration from now (`4h`, `2d`).

Built-in fields include `priority`, `parent`, `evidence` (list) and
`next_run` (time). `work done <id> "result" --evidence <url-or-commit>`
(repeatable) appends to `evidence`.

### Statuses and due dates

Statuses: `ready`, `active`, `blocked` (waiting for a person's answer, via
`ask`), `waiting` (parked on something external), `watch` (kept in sight),
`done`, `cancelled`. `deadline` is a built-in date field (YYYY-MM-DD).
`work view due [--days N]` shows open items overdue or due within N days
(default 7), earliest first; overdue rows are marked `(overdue)`.
`work view waiting` and `work view watch` list the parked ones.

### History

Every write appends a line to `.work/events.jsonl` (ts, actor, op, id,
summary). `work history <id> [--limit n]` prints an item's changes, oldest
first (`--json` for objects). It is a log, not state: read the item for
the truth.

### Avoiding lost updates

Each item has a managed `rev` that every write increments. When you read
an item, change it later, and others may write meanwhile, pass the rev you
read: `work set W-0001 next=x --if-match 4` fails (exit 1, nothing written)
if the item moved on. In `set --batch` use `"if_match": 4` on the line.

### Batch: many items at once

```sh
work new --batch <<'EOF'
{"title": "Ship it", "priority": "P1", "labels": ["api"]}
{"title": "Child", "parent": "W-0001"}
EOF
work set --batch <<'EOF'
{"id": "W-0001", "next": "review"}
{"id": "W-0002", "fields": {"status": "active"}, "force": true}
EOF
```

- One JSON object per line; `new` needs `title`, `set` needs `id`, every
  other top-level key is a field (or use `fields`/`assign` explicitly).
  Lines run in order, so a later line can reference an item an earlier
  line created.
- A failing line is reported and the rest still run (exit 1 if any line
  failed) — except a line over 10MB, which stops the batch for good; any
  line after it is never read.
- `--json` prints one summary object (`total`, `succeeded`, `failed`,
  `results`); otherwise one `line N: W-NNNN` or `line N: error: ...` per
  line, then a summary line.

### Claim, ask, answer

```sh
export WORK_ACTOR=alice
work claim W-0001             # alice becomes claimant for 4h; ready -> active
work claim W-0001 --for 0     # no expiry; same actor re-claiming just renews
work release W-0001           # drop the claim; restores the pre-claim status
work ask W-0001 "Merge now?" --to owner --options "merge|wait"
work answer W-0001 1         # picks "merge"; blocked -> active
work answer W-0001 merge after the release
```

- `work claim <id> [--for 4h] [--force]` makes `--actor` the `claimant`;
  `--for` takes a duration such as `4h` or `2d`, defaults to `4h`, and
  `--for 0` claims with no expiry. Claiming an item you already hold warns
  on stderr and renews the expiry instead of failing. An expired claim
  does not resurrect the item or hide it: it stays `active` with the
  stale claim still on disk — anyone may claim it without `--force` — and
  `work ls` marks it `(expired)` since the `ready` view no longer shows
  it; `work check` also warns.
- `work release <id> [--force]` drops the claim (claimant only, unless
  `--force`) and restores the status the item had before it was claimed
  (`pre_claim_status`), unless the status moved on while claimed (blocked,
  done, cancelled), which release leaves alone.
- `work ask <id> "<question>" [--to who] [--options "A|B"]` sets status
  `blocked` and records `blocked_on`, `ask` and `ask_options`. `--to`
  defaults to `owner`.
- `work answer <id> <text or option number>` appends to `answers`,
  clears the ask, and moves `blocked` back to `active`. Answering always
  goes through, even under someone else's claim.

### List, view, show, brief, check

```sh
work ls                                  # open items
work ls --where status=ready --where priority=P1
work ls -a -w status=done --cols id,result
work ls --from ../other-repo/.work       # also read another store
work ls --from other=../other-repo/.work
work view                                # list views
work view blocked                        # run a named view
work view blocked --cols id,claimant,title
work show W-0001                         # the item file, as it is
work --json show W-0001                  # every key, as JSON
work brief W-0001                        # hand-off summary for an agent
work check [--strict] [--git]            # validate every file; --strict fails on warnings
work board --check                       # exit non-zero if the board is out of date
work --json ls --where status=blocked    # machine-readable listing
work --json --fields id,status,deadline ls   # only those keys per item (missing = null)
work brief W-0001 --compact              # short hand-off: no raw file, parents on one line
```

- `work ls [-w|--where filter]... [-a|--all] [--cols a,b] [--from store]... [--sort keys] [--limit n]`
  lists open items; `-a` includes done and cancelled. `--sort deadline,priority:desc`
  (or `--sort=-deadline`) orders by value (numbers, dates), empty values
  last; `--limit n` keeps the first n after sorting. `--cols` picks the
  printed columns. `--from` adds another store read-only (`path/to/.work`
  or `name=path`); its ids print as `name:W-NNNN`.
- `work view [name] [--cols a,b] [--sort keys] [--limit n] [--days n]` runs a named view from `config.yaml`;
  `ready`, `active`, `blocked`, `waiting`, `watch`, `done`, `all` and `due` are built in. Without a
  name it lists the views.
- `work show <id>` prints the file unchanged; with `--json`, every key.
- `work brief <id> [--compact]` prints a Markdown hand-off: the item, its
  parent chain, open children, links and the raw file; `--compact` drops
  the raw file and shows each parent on one line, for small contexts.
- `--fields a,b` (global, needs `--json`) projects each item to those
  keys in `ls`, `view`, `show` and write results; absent keys are `null`.
- `work check` validates every file against `config.yaml` and exits 1 on
  errors; expired claims are warnings.

Filters, for `work ls --where`, views, rules and the board. Every filter
must hold:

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

`config.yaml` may register stores (`stores: {infra: ../infra-repo/.work}`).
Then `links` accept `infra:W-0007`, and show/set/done/claim/release/ask/
answer/brief accept the same prefix (`work show infra:W-0007`,
`work set infra:W-0007 next=x`); `ls --from infra` takes the name.
`work stores [--json]` lists the registry: name, resolved path, item counts by
status and newest `updated_at`; a path with no store here shows an error note.
It reads only the registry, never scans for stores.
`check` only warns about links that do not resolve.

### Board and migrate

```sh
work board                   # static HTML, .work/board.html by default
work board -o board.html     # write the HTML here
work board -o -              # write the HTML to stdout
work migrate --dry-run       # report what would change, write nothing
work migrate                 # bring an older store up to date
```

- `work board [-o|--out path|-]` renders a static HTML board. The
  default path comes from `board.out` in `config.yaml`, relative to the
  store, else `board.html` in the store.
- `board.stages` (ordered `{name, when: [filters]}`, first match wins, empty
  `when` catches the rest) derives a display-only `stage` at render time. Use
  it as a `board.columns` entry or `group_by: stage` (sections in declaration
  order). It is never written to an item and `ls`, `view`, `show`, claims and
  JSON never show it. Declaring stages switches the group sections to ALL
  items (open, done, cancelled) and replaces the bottom done list. Items
  matching no stage (any status) render as `unmatched` (last) and `work check`
  warns with the count. A `fields.stage` plus `board.stages`, or a bad stage
  filter, fails only `work check` and `work board` (other commands still
  work). Rollback: remove `board.stages` to restore the v0.7.0 layout
  (open-only groups plus the done list).
- `board.group_by` takes a field or a fallback list (`[mvp, epic]`: first
  non-empty value). `board.only: [keys]` renders just those groups in that
  order and wins over `board.first`.
- `work migrate [--dry-run]` upgrades a store written by an older
  version. Commit the store first, run `work migrate --dry-run` and read
  the list, then `work migrate`, then `work check`. From then on only
  v0.4+ may write that store. The repo README covers what migration
  converts and removes.

`work create`, `work list` and `work finish` are aliases of `new`, `ls` and
`done`.

## Daily loop

```sh
work capabilities --json         # confirm the installed surface
work ls                          # open items; -w 'key=a|b' to filter, -a for all
work new "title" epic=api        # prints the new id; -q for the id only; --json has .item.id and .id
work claim W-0007                # you become claimant for 4h; ready -> active
work set W-0007 next="..." link+=https://... label+=x
work ask W-0007 "Ship it?" --options "ship|wait"   # blocks on owner
work answer W-0007 1             # records the answer, back to active
work done W-0007 "one-line result"
work release W-0007              # drop a claim without finishing; back to pre-claim status
work brief W-0007                # hand-off summary for another agent
work check                       # exit 1 on any invalid file
work board                       # static HTML
```

- A claim held by someone else refuses your write; do not use `--force`
  unless the claimant is gone and the owner agreed. Claims expire after
  4h by default (`--for 2d` for longer, `--for 0` for no expiry);
  claiming an item you already hold warns and renews the expiry.
- `done` refuses a cancelled item. Reopen it with `set status=active`.
- Filters: `key=a|b`, `key=` (empty), `key!=a`, `key~text`.
- Creating or changing many items at once: `work new --batch` / `work set
  --batch` read one JSON object per line from stdin instead of one call
  per item (see Batch below).

Do not change `cmd/work`, `internal/work` or `internal/workcli` from this
skill; those live in `gh-xj/work`.
