# Phase 5A: invariant inventory

This lists the invariants that constrain moving an open run to another program version. Part 1 has the existing ones, read from `internal/executor` at `cc10badf`. Part 2 has the ones a transition adds. Part 3 lists the ones that cannot be kept. The IDs are the ones the model reports ([`research/programevolution/model.go`](../../../research/programevolution/model.go)) and the [paper](00-paper.md) cites.

## 1. Existing invariants and how a version change touches them

| Invariant | Where it lives | Version-dependent? | What a transition must do |
| --- | --- | --- | --- |
| A run has one content-addressed program | `runs.program_id`, `programs(id, semantics, bytes)`, `loadProgram` rechecks `programHash` (`store.go`) | It *is* the version | Replace "one program" with a version sequence (INV-V1) |
| History rows are append-only, and each row's successor is δ of its predecessor under the run's program | `history`, `validateOrdinaryLedger` (`replay.go`), Theorem 6.6 Part I | δ is per program | Attribute each row to its version, and add the transition as a row kind (INV-R1, INV-R2) |
| An admitted message is valid against the receiver's program: a declared port with that peer, obligation and schema | `authorAdmissionValid` (`author_metadata.go`), called at admission and by Replay (`messages.go`) | Yes: validity is relative to the program at admission | Recheck each admission against the version in force at its position (INV-R3). Every unconsumed admission stays admissible and is still received (INV-M1, INV-O1) |
| A receive's schema is looked up by PC | `p.Author.Receives[s.PC]` (`program.go`, `receive`) | Yes: the PC has no meaning across versions | The migration maps the PC. The destination's schema at the new PC must accept every message still to be received there (INV-M2) |
| An effect result is validated against the current program's declaration of the effect | `program.go`, `receive`, case `adapter` | Yes | The destination declares the effect with the same output schema (INV-E3) |
| An effect intent is committed once per site and never resent automatically; an unknown outcome stays unknown | intents, `adapter_attempts`, `dispatch_gates`, release and adoption (`release.go`, `peer_settlement.go`); `CLAUDE.md` "effects stay honest" | No, but the *site* a destination resumes at is | The transition writes no effect record (INV-E2), and the destination resumes after every site already committed (INV-E1) |
| Reply addressing is data (the request's source subject and generation) | `alan/1i/v1` A2 (Phase 4G); `SourceGenerationBinding` in `receive` | Yes: variable names are the program's | The migration carries the variables that address an owed reply (INV-O2) |
| `ForEach` cursors are keyed by instruction index | `Projection.Cursors`, `collections.go` | Yes | The migration remaps open cursors. Not modeled |
| A retry creates g+1 from the root program | `lifecycle.go`, `INSERT INTO runs` with `root.ProgramID` | Yes | Start on the subject's current version, or on a version the retry decision records (INV-V2) |
| Message admission to a closed run is refused (`target_closed`); a new generation starts with an empty inbox | `messages.go`, Phase 4G facts | No | Unchanged |
| Epoch fencing: owner operations fail `ErrStale` if the epoch moved | `store.go`, `dispatch.go` | No | The transition is an owner operation and is fenced like any commit |
| Admission-log digest chain covers stores, runs, observations and commits | `admission_log` kinds `store, binding, run, observation, commit, format` (`admission.go`) | The chain has no transition kind | Add the transition to whatever chain the store keeps, or Replay cannot see it (INV-R1). Format work, out of scope here |
| Composition binding is computed per program | `boundCompositionProgram` (`messages.go` and others) | Yes | Not modeled; open (paper §9) |
| Template admission adds programs at runtime, content-addressed | `template_admission.go`, Phase 4F | No, it only binds new runs | Reusable as the way to admit a destination version. It does not rebind a run |
| Store-level semantics binding | `metadata.semantics`; each program carries `semantics` | The reducer is per semantics | Source and destination must be supported by the store's binding (assumption of Theorem 5A.1) |

## 2. Invariants a transition adds

Each ID is what the model reports when the invariant fails.

| ID | Invariant | Model violation |
| --- | --- | --- |
| INV-V1 | Each run has a version sequence; each history row, transition and admission is attributed to exactly one version, by commit position | — (structural; see INV-R1, INV-R3) |
| INV-V2 | A retry does not revert a subject to an earlier version than its latest, unless the retry decision says so | `retry_reverts_version` |
| INV-C1 | A transition is validated against the state it is applied to, in the same commit | `applied_on_stale_check` |
| INV-C2 | No step executes on a state whose version and data disagree (no half-recorded transition) | `step_on_unmigrated_state` |
| INV-R1 | Replay attributes each step to the version that executed it | `replay_misattributes_step` |
| INV-R2 | Replay reproduces each transition from retained data: the migration and its host input | `replay_cannot_reproduce` |
| INV-R3 | Replay rechecks each admission against the version that admitted it | `replay_rejects_admission` |
| INV-E1 | The run commits no second intent for a logical effect its generation already committed, unless the destination itself would on a path with the same past | `duplicate_logical_effect` |
| INV-E2 | A transition dispatches nothing, records no result and changes no unknown outcome | holds by construction in the model; argued in Theorem 5A.1(3) |
| INV-E3 | A result is received under the declaration its intent was committed with | `result_schema_changed` |
| INV-E4 | The run never waits for a result of an effect it did not commit, or already received | `awaits_absent_effect` |
| INV-M1 | No message is refused because the upgrade changed what the receiver admits while a peer still sends it | `protocol_refusal` |
| INV-M2 | A message is received under the schema it was admitted under | `message_schema_changed` |
| INV-O1 | Every admitted message is eventually received, unless the run is blocked on an unknown outcome | `stranded_message` |
| INV-O2 | Every consumed request is answered, and no reply is sent without a request | `dropped_reply_obligation`, `reply_without_request` |
| INV-O3 | Every known result is received | `orphaned_result` |

Conditions (A), (R), (C), (Δ), (At) and (V) of Theorem 5A.1 are what preserve these. The [paper](00-paper.md) §5 table shows, for each condition, which invariants fail without it.

## 3. Invariants that cannot be kept

- **Behavioral equivalence of the run.** No condition makes "continue on v2" equivalent to "continue on v1": v2 may request other effects, which is the purpose of an upgrade. What is kept is (A), consistency with v2's own traces, and (R), each peer's protocol. Effects visible to the world change.
- **"One program per run" (`runs.program_id`) together with any transition.** Today's Replay either rejects a valid history or attributes steps to a program that did not run them (witnesses 5.7, 5.7b). INV-V1 replaces it. That is a format change, out of scope for this phase.
- **"A retried generation starts from the root program" together with an upgrade.** The two cannot both hold without silently undoing the upgrade (8.6). INV-V2 replaces the rule for upgraded subjects.
- **An atomic protocol change across stores.** There is no commit that spans two stores (Phase 4H), so INV-C1 cannot be stated over both. Mixed versions are reachable and can persist (8.3). Cross-store protocol changes need a compatible intermediate version (paper §8.3).
- **Upgrading at a position before an effect site the run already passed.** The store cannot distinguish the destination's new intent from a legitimate one, because no existing rule ties logical effects across programs. INV-E1 holds only through (A), never through the effect rules.
