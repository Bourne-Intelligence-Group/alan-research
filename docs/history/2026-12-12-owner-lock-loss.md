# Owner-lock loss: retained counterexample and port (ALN-78)

**Question.** Does the research executor's owner lock keep two live owners of one store apart, and what happens when its premise fails?

**Premise.** Ownership is an advisory `flock` on `path + ".lock"` (`internal/executor/store.go`, `acquire`). It excludes a second owner only while every `Open` locks the same inode. That needs a local filesystem with working `flock` and a lock file that is not unlinked or replaced while held.

## Counterexample (retained, pre-port behavior)

This is alan failure-recovery finding FR-20261205-2. Alan's two-owner witness (ALN-34) recorded it there, and the same witness was run here at research main `2792b0cf` (go1.27.3, linux/amd64) with the ownership check disabled. The schedule:

1. A child process opens the store and captures its run's `Authority`, which is at epoch 2. It is then frozen with `SIGSTOP`.
2. The parent unlinks `owners.sqlite.lock` and calls `Open`. The second owner gets a new lock file and renews the epoch to 3. It commits sequence 1.
3. The child is resumed. Its captured `Authority` is refused with `ErrStale` (the epoch fence works).
4. The child reloads authority from the store and commits. The commit lands: `ok seq=2 epoch=3`. Both owners have now committed, and neither got an error.

Replay stays internally consistent because SQLite serializes the writes. What fails is the single-owner premise that dispatch quiescence (Phase 2B) and operator release (Phase 4E R1) rely on. With the check disabled, the current witness fails with exactly this line:

```
stale_owner_test.go:271: stale owner's reloaded commit: "ok seq=2 epoch=3" (FR-20261205-2 counterexample is back if this is ok)
```

## Change (port of alan ALN-77, commit `953dc5a`, merge `1ffedbf6`)

Before every owned write commits and before `Run` prepares an adapter or external call, the owner compares its open lock file with an `lstat` of the lock path (`os.SameFile`, so device and inode). If the file is missing or is a different file, the write is refused with `ErrOwnershipLost`, and so is every later write: the flag is sticky. The commit sites are `commitOwnedTx`, the two receipt-read commits in `receipt_read.go`, and the standalone admission-log migration, which holds its own lock.

**Status: tested implementation property.** It is detection, not exclusion:

- A loss between the check and the commit or call right after it is seen only at the next check.
- An adapter call reserved before the loss can still be sent. Its result cannot be recorded afterwards, so it stays unknown to the new owner.
- The second owner is not told about the first, and reads are not checked.
- Network filesystems are not refused at `Open`.

Phase 4E R1 therefore still assumes an intact lock file. Detection stops the stale owner from gating or sending anything new after its next check, but not a transport it had already started.

## Evidence

- `TestStaleOwnerWitness` (`internal/executor/stale_owner_test.go`): stalled-owner, where `ErrLocked` holds; unlinked-lock, where the reloaded commit is now `ownership-lost`, twice.
- `TestOwnershipLossRefusesCommit` (unlinked, replaced, renamed-over), `TestOwnershipCheckKeepsIntactLock` and `TestAdmissionLogMigrationRefusesLostLock` (`ownership_lost_test.go`).
- `TestOwnershipLossRefusesDispatch` *(integration)*: after the loss, the adapter is never called and no attempt is reserved.
- With the check disabled, each of these fails. Under the disabled check, the dispatch test's `Run` succeeds and calls the adapter.
