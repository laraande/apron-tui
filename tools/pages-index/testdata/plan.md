# test plan

### Two lanes

- **Screen:** M2.1a, M2.1d, M2.2a, M2.2b.
  Then, in the same lane, **Commands**.
- **Rooms:** M2.2c.

## Increments

| Inc | Scope | Try | Status |
|---|---|---|---|
| **M0.1** | `internal/proto`: codec | CI | done |
| **M2.1** | Reconnect \| recovery | drop wifi | done |
| **M2.2** | Read-only UI — sliced | run it | **now** |
| **M3.x** | Commands <script>alert(1)</script> | each | next |

## Done

### M0

| PR | Inc | What landed | §12 criteria closed |
|---|---|---|---|
| #5 | M0.1 | the codec | decodes |

### M2.1

| PR | Inc | What landed | §12 criteria closed |
|---|---|---|---|
| #31 | M2.1a | backoff | B1 |
| #34 | M2.1d2 | limits "quoted" | I2c |
| #35 | (fix) | a fix | none |
| #36 | (fix, ahead of M2.2) | early | none |

The slice table, kept as it stood when M2.1 was done:

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** backoff | `internal/client` | B1 | done | #31 |
| **d** limits | memory | I2c | done; d1 and d2 | #33, #34 |

### Other work

| PR | What landed |
|---|---|
| #1 | DESIGN revision 3 |
| #26 | `Conventional` Commits & **more** |

## Now: M2.2, the read-only UI

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** render | `internal/render` | goldens | done | #40 |
| **b** welcome + shell | shell | layout | in review; brief `docs/briefs/M2.2b.md`; closes [UX-1] | #42, #45 |
| **c** sidebar | rooms | `Ctrl+K` \| switch | planned | |

## Next

- not a table
