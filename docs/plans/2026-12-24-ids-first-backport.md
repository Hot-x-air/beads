# Beads ids-first backport implementation plan

**Goal:** backport upstream beads PR #8535 (ids-first counted list/ready pages) onto v1.4.2 in Hot-x-air/beads and tag v1.4.3 for gc to pin.

**Architecture:** cherry-pick merge commit `5bf9bd7d` from upstream main onto the fork's `release/1.4.2` branch. Keep v1.4.2 schema (0074) and version literal 1.4.2; the GC pin will build live bd with `-X main.Version=1.4.0` so it stays in the 1.4 series and inventory. Resolve the three branch conflicts by keeping v1.4.2 entries plus the new test references that exist.

**Tech Stack:** Go 1.27.5, beads, Dolt sql-server, Bazel test metadata.

**Spec:** Storm approved creating Hot-x-air/beads and cherry-picking #8535 onto v1.4.2 (2026-12-24).

## Global Constraints

- No schema migration beyond v1.4.2.
- Parity must match v1.4.0 for `--include-ephemeral`, zero labels/deps, `--limit 0` vs `--limit 1` order.
- Machine: cachyos; fork is source only until GC pins it.

## Cross-machine dependencies

cachyos only. After tag and merge, gc-deploy builds gc with the fork replace; bd is built from the same fork tag and installed on cachyos.

## Review Focus

- Predicate form still answers unbounded reads above the 200-row probe.
- Wisp-plane rows stay in `--include-ephemeral` and durable rows are not dropped.
- Issues with no labels or dependencies survive LEFT JOINs with empty list fields.
- Ties in sort order have a deterministic ID term so `--limit 1` matches the first row of `--limit 0`.
- `bd list --brief --skip-labels` does not drop assignee, issue type or title.

---

### Task 1: Backport and tag

- [x] Create Hot-x-air/beads fork (Storm approved).
- [x] Create `release/1.4.2` branch from tag v1.4.2.
- [x] Cherry-pick #8535 merge commit and resolve shards/CHANGELOG/Bazel conflicts.
- [ ] Run targeted Go tests for sqlbuild, issueops, domain/db and embedded CLI list policy; build bd.
- [ ] Parity run against a throwaway Dolt fixture using v1.4.0 bd vs fork bd.
- [ ] Push branch, open PR to `release/1.4.2`, merge, tag `v1.4.3`, push tag.

### Task 2: Pin GC and deploy bd

- [ ] Add `replace github.com/steveyegge/beads => github.com/Hot-x-air/beads v1.4.3` to the GC worktree, keeping require/anchors at v1.4.0 so version pin tests pass.
- [ ] Run GC pin tests, compile and targeted tests.
- [ ] Build bd from fork tag with ldflags version 1.4.0, back up old bd, install at `~/.local/bin/bd`, verify version.
- [ ] Merge GC PR to live, let gc-deploy deploy, verify Dolt load and claim latency.
