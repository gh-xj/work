# Core Beliefs

This is the philosophy of `work`:

1. Record what was done; do not perform it. The agent calls; the tool answers.

2. Trust the file on disk. It is the contract — older than any flag, more public than any CLI option.

3. Never lose what you did not write. A command rewrites the keys it touched; comments, order and keys it does not know stay as they were.

4. Forget between calls. The binary opens, reads, writes, exits; the disk is the truth.

5. Make the work live in the repo. The disk you own is the only authority — no server, no account, no shared database.

6. Treat names as opaque. An actor is a string; a schema that names a runtime borrows its lifetime.

7. Keep facts distinct. `status` is lifecycle, `claimant` is who holds it, `blocked_on` and `ask` are what it waits for; a field that means two things means neither.

8. Declare, then check. `config.yaml` says what an item may hold; a typo fails at write time instead of becoming a new key.

9. Make views questions, not things. A saved view is a saved filter, not a saved answer; the board is rendered, never edited.

10. Build the smallest primitive first. Sugar follows mechanism, not the other way around.

11. Keep every action reversible. A path with no return has a fault at its origin.

`work` will not become a service, an orchestrator, a workflow engine, a team SaaS, or a policy enforcer. Each would invert one of the rules above.

These rules are deliberately few. When a change cannot be squared with one of them, do not amend the rule — name the conflict, and decide which gives.

*Companion docs: [`invariants.md`](invariants.md) for verifiable hard constraints, [`anti-patterns.md`](anti-patterns.md) for explicit refusals, [`AGENTS.md`](../AGENTS.md) for engineering style.*
