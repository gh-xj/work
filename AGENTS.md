# AGENTS.md — work-cli

Source of `work`, a local-first work tracker for people and agents. Single
Go binary; no service, no database. The on-disk contract is plain YAML
under `.work/`: `config.yaml` plus one file per item in `items/`.

## Philosophy

Read before adding a feature, changing what lands on disk, or arguing for
a richer lifecycle:

- [`docs/core-belief.md`](docs/core-belief.md): what `work` is and isn't.
- [`docs/invariants.md`](docs/invariants.md): verifiable constraints, cite as `violates INV-N`.
- [`docs/anti-patterns.md`](docs/anti-patterns.md): refusals, cite as `matches ANTI-N`.

## Architecture

- `cmd/work/main.go`: entry point, `os.Exit(workcli.Execute(os.Args[1:]))`.
- `internal/workcli/`: CLI surface. `root.go` holds the `CLI` struct
  (global flags `--store`, `--json`, `--actor`, writers), `emit` and
  `execWriters`; `cmds.go` holds the subcommands; `capabilities.go`
  derives `work capabilities` from the `CLI` struct tags; `board.go`
  the board command and `refreshBoard`, which write commands call when
  `board.auto` is set.
- `internal/work/`: the store.
  - `doc.go`: `Doc`, a YAML record that rewrites only the keys it touched.
  - `store.go`: layout, ids, `Create`/`Update`, flock, atomic writes,
    claim conflicts.
  - `apply.go`: `key=value` assignments and `Validate`.
  - `config.go`: `config.yaml` (fields, statuses, rules, views, columns,
    board), core and managed fields.
  - `filter.go`: filters shared by `ls -w`, views, rules and the board.
  - `ops.go`: `Done`, `Claim`, `Release`, `Ask`, `Answer`, `Check`,
    `Migrate`.
  - `brief.go`, `board.go`: read-only renderings.
- `internal/cliruntime/`: kong runner; captures kong exits so nothing
  calls `os.Exit`.
- `internal/appctx/`: exit codes (`0` ok, `1` error, `2` usage) and
  `ResolveExitCode`.
- `internal/log/`: `slog` setup.

## Rules for changes

- **No `os.Exit` outside `cmd/work/main.go`.** Everything returns through
  `cliruntime.Execute`, which is what lets tests run the CLI via
  `execWriters`.
- **Every write goes through `Store.Update` or `Store.Create`.** They
  take the lock, check the claim, apply assignments, stamp managed keys,
  validate, and write atomically. New commands are an `Update` callback,
  not a new write path.
- **Edit records through `Doc`.** Never unmarshal an item into a struct
  and marshal it back; that drops comments and unknown keys.
- **JSON goes through `CLI.emit`**, which stamps `schema_version: "v2"`.
- **The file format is the public contract.** Renaming a core or managed
  key, or changing what a command writes, breaks every store on disk.
  Store-specific keys belong in `config.yaml` `fields:`, not in code.
- **Read errors are per file.** `Store.Items` returns bad files as
  `LoadError`; commands print them and exit 1 but still show the rest.

## Verification

```sh
task ci          # fmt:check + lint + test + build + smoke
task fmt:check   # gofmt -l . must be empty
task lint        # go vet ./...
task test        # go test ./...
task smoke       # drives the built binary against a temp store
```

`internal/workcli/cli_test.go` is the black-box suite: it runs commands
through `execWriters` in a temp dir and reads only stdout, stderr, exit
codes and files. `internal/work/doc_test.go` covers lossless editing.
Any change to flags, output or the file format keeps both suites and
`task smoke` green; if they have to change, call out the contract change.

## Style

- Subcommand structs implement `Run(*CLI) error` and read everything from
  the `CLI` globals; no package-level state.
- Errors that need a specific exit code use `appctx.NewExitError`; don't
  invent exit codes inline.
- One logger: `slog` via `internal/log`.

## Pointers

- Public repo: https://github.com/gh-xj/work
- Releases: tarballs for `darwin`/`linux` × `amd64`/`arm64`.
