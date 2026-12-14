# Position note: multiple hosts and the single-writer limit

Status: position note, no code. Base `alan-research` at `2ddbf3a4`, `alan` at `283ade1`. Tracked as Sprints ALN-67. [AGENTS.md](../../AGENTS.md) §3 asks that distributed infrastructure wait for a concrete research question. This note looks for that question before anyone builds anything.

## What "one host" means today

Every claim in this repository and in `alan` is for one active executor per store, on one host, on a local filesystem ([Phase 1D durability contract](phase1d/01-durability-contract.md); alan `README.md` Guarantees and limits; alan `SECURITY.md`, which lists network filesystems and multiple concurrent writers as outside the fault model). The code enforces it in two layers:

1. **Exclusion.** `Open` takes an exclusive, non-blocking `flock` on a `<store>.lock` sidecar. It refuses a symlink or a lock file with more than one link, and a second owner gets `ErrLocked` (`acquire` in `internal/executor/store.go`).
2. **Fencing.** After validating the ledger, `Open` increments the epoch of every open run in the same transaction. Owner operations check the epoch when they commit and fail with `ErrStale` if it moved (`store.go`, `dispatch.go`). So a process that lost ownership cannot commit, provided that SQLite transactions on the store are atomic.

The manuscript states the matching hypothesis: **(W) trusted single writer** for Theorem 6.6 Part I, weakened to **(W_d)** for the digest formats 100–109. Its revision note says explicitly that it claims nothing about multiple hosts.

One cross-store hazard is already closed. Two stores that used the same subject names once produced colliding external operation keys. Every store now retains a random 256-bit namespace that enters every key (manuscript §4.3 item 3; [decisions](05-decisions.md), "cross-store operation-key limitation").

## Three things "multi-host" can mean

### 1. One store, shared by several hosts over a network filesystem

**Position: unsupported, and not a research question.** Both layers above depend on the filesystem:
- On Linux, NFS clients have emulated `flock` with whole-file `fcntl` byte-range locks since 2.6.12, and earlier kernels did not lock over NFS at all. SMB did not propagate `flock` until Linux 5.5 ([flock(2)](https://man7.org/linux/man-pages/man2/flock.2.html), checked 2026-12-11). Whether exclusion holds therefore depends on kernel, protocol and server.
- Fencing needs atomic SQLite transactions. SQLite's own guidance is that exclusive locks "have been known to operate incorrectly for some network filesystems. This has led to database corruption", and that remote use is "at the user's risk" ([SQLite over a network](https://www.sqlite.org/useovernet.html), checked 2026-12-11).

A shared store would need a different storage engine, not a new semantics. Nothing about ALAN's model would be learned from it.

### 2. Several hosts, each owning its own store, cooperating

**Position: this is the research question, and it can be studied on one machine.** For ALAN, a second host is a second store whose state the first cannot read. Everything one store does to another is then an external effect:
- A message to an agent in another store is an intent in the sender's store and an admission in the receiver's.
- The send can be unknown in exactly the W3 sense (§6.3): the receiver may have admitted it while the sender holds no receipt.
- The receiver's admission is a deduplication point. It must key on the sender's namespace-scoped operation identity, not on payload equality (§6.6 on execution-scoped keys).

So the existing effect protocol (intent, gate, receipt, unknown, no automatic resend) should already be the right semantics for cross-store messages. That is a conjecture. What has not been tested is ALAN on both ends:
- the remote endpoint is another ALAN store, not the controlled counter service of Phase 1D (`cmd/alan-resource`);
- crashes can hit either store at any cut;
- a consistent cut across two stores is needed to say what "the composite state" is. The per-store causal argument (§6.7, Proposition 6.8) does not give one ([03-runtime-boundary.md](03-runtime-boundary.md), causally consistent cuts).

Two stores in two processes on one host exercise all of this. Separate machines add only latency and partitions, and a partition is indistinguishable from an unknown outcome to the sender.

### 3. Failover: moving one store's ownership to another host

**Position: engineering, with one research-shaped piece.** Replicating a store and electing a new owner is a lease-and-consensus problem with known solutions (Burrows 2006; Schneider 1990). ALAN should not build it. The research-shaped piece is that epochs already act as fencing tokens inside the store, but external endpoints never see them. An old owner partitioned away cannot commit to the store, yet it may still be holding a connection to an endpoint. Whether an epoch should travel with each effect request, so that endpoints can refuse stale owners, is a question about the effect protocol. It is open, and it is out of scope until a failover experiment needs it.

## Recommendation

1. Keep "one active executor per store, local filesystem" as a stated limit in both repositories. The current wording is accurate and needs no change.
2. Do not build replication, consensus, a shared-store mode or a service layer.
3. **Next experiment (ALN-68): two ALAN stores on one host, one agent in each, a message from A to B carried as an ordinary effect whose adapter admits into B.** Questions:
   - Does B admit each of A's operations at most once across every crash cut of either process?
   - Does A keep the outcome unknown, without resending, when B admitted but A lost the receipt?
   - What must A retain so that a later reconciliation, which reads B's admission, settles the outcome honestly?
   - Is there a cut of the two stores that both replays can agree on?

   The experiment can falsify the conjecture in section 2 without any distributed infrastructure. A falsifying cut is itself a result.

## Result (ALN-68)

The experiment is recorded in [Phase 4H](phase4h/00-contract.md). The conjecture in section 2 held for safety at every tested cut. It is narrowed for settlement: reading B's admission settles an unknown send only once a profile can adopt it, and B's absence settles nothing without a key fence at B. [Phase 4I](phase4i/00-contract.md) (ALN-82) supplies the fence and tests it over TCP with partitions, held requests and lost replies. Those faults reduced to unknown outcomes that the bounded model already covers, which supports, but does not prove, the claim of section 2 that separate machines add no new safety case.

## What this note does not claim

- That the effect protocol is sufficient for cross-store messages. That is the conjecture the experiment tests.
- Anything about Byzantine or adversarial hosts, which (W) and (W_d) already exclude.
- That separate machines add nothing. Clock skew and partitions are real, but this note argues they reduce to cases (unknown outcomes, missing receipts) that a one-host, two-store experiment already reaches. The argument is informal.
