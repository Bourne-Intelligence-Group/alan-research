# ALAN

![ALAN](docs/img/alan_logo_light.png "ALAN")

**Agentic Lambda Abstraction Network** is an experimental framework for building agents whose work can be retained, recovered and replayed. Programs compose recursively: a coordinator or supervisor is an ordinary program that receives observations, makes decisions in its own state, and commits effect intents through the same interpreter as other programs.

The repository contains a runnable **single-host Go executor** and an independent bounded semantic model. The executor persists versioned programs, residual computation, observations, intents and lifecycle outcomes in SQLite. The provisional public `author` package compiles named finite steps into retained programs; the `runtime` facade uses the same executor.

This repository contains the monograph, models, experiments and qualification records. The [claim ledger](docs/claim-ledger.md) gives the evidence status of each formal claim in the monograph. Research programs import packages such as `github.com/JakeFAU/alan-research/author`. The application library has a separate Go module and repository. [Research repository](https://github.com/Bourne-Intelligence-Group/alan-research) · [Go runtime library](https://github.com/Bourne-Intelligence-Group/alan)

Historical transcripts and citations keep the repository names, commit IDs and package paths recorded when the experiments ran. For a pre-split GitHub link that names `JakeFAU/alan`, use `Bourne-Intelligence-Group/alan-research` with the same commit, path or pull request number. To reproduce a source-bound result, check out its recorded commit in this repository or use the source archive named in its runbook. The runtime extraction started at [research commit `003dc9c4`](https://github.com/Bourne-Intelligence-Group/alan-research/commit/003dc9c45ac9b0c1f48565632f5be80f0f05beed). On 2026-12-10 both repositories moved to the `Bourne-Intelligence-Group` organization, and GitHub redirects the old `JakeFAU/...` URLs. Links in this README and the monograph use the organization's URLs; archived evidence keeps the URLs it recorded. This repository keeps the Go module path `github.com/JakeFAU/alan-research`, because archived evidence records it and Go resolves it through GitHub's redirect, which holds only while no new repository takes the old name. The standalone runtime changed its module path to `github.com/Bourne-Intelligence-Group/alan` before its first tag.

Run the research tests from a full Git checkout. They read frozen programs, journals and SQLite stores under `docs/foundational`. The `docs/go.mod` boundary identifies those archives as separate from the root Go module. Go also applies a 500 MiB limit to the intermediate Git archive, which the complete research tree exceeds.

To import research packages from another Go module, use `go get github.com/JakeFAU/alan-research/runtime@go-module`. The `go-module` branch contains exactly the files Go distributes from the research commit named in its commit message, preserving their bytes and modes. For each new snapshot, verify that file set, test a fresh consumer and keep the previous distribution tip as a parent so the branch advances by fast-forward. Application developers can install the standalone runtime directly with `go get github.com/Bourne-Intelligence-Group/alan/runtime`.

For a fix that affects both implementations, land it with a regression test in the repository where it was discovered. Port the change in a separate reviewed pull request that cites the originating commit and runs the receiving repository's tests. If the change affects a research claim, qualify the new source separately and retain the original evidence.

ALAN makes each stage of the work explicit:

- **Plan:** compose named, finite steps into retained programs.
- **Execute:** advance eligible work and commit effect intents through the executor.
- **Record:** retain observations, intents and lifecycle outcomes in SQLite.
- **Replay:** verify historical computation without dispatching effects.

This is an early implementation with a provisional API. It is not production-ready. The evidence assistant uses a direct OpenAI Responses adapter. Its [live gate passed](docs/foundational/phase1f/evidence/live-phase1e/report.md) with recorded usage, citations and offline replay. A bounded investigation application composes evidence helpers, synthesis and ordinary review; answer quality is evaluated separately from durability.

## Quick start

Use Go **1.27.5** with CGO enabled, a C compiler and a local Unix filesystem. The module declares Go 1.27.3. Its sole Go dependency, `github.com/mattn/go-sqlite3 v1.14.52`, bundles SQLite 3.53.4. The [v1.14.53 qualification](docs/sqlite-binding-1.14.53.md) records the storage tests and why the research repository retains v1.14.52.

From the repository root:

```sh
export GOTOOLCHAIN=local
alan_demo_dir=$(mktemp -d)
go build -buildvcs=false -o "$alan_demo_dir/alan" ./cmd/alan
go build -buildvcs=false -o "$alan_demo_dir/alan-resource" ./cmd/alan-resource

"$alan_demo_dir/alan" init --db "$alan_demo_dir/nested.sqlite" --demo nested
"$alan_demo_dir/alan" run --db "$alan_demo_dir/nested.sqlite"
"$alan_demo_dir/alan" inspect --db "$alan_demo_dir/nested.sqlite"
"$alan_demo_dir/alan" replay --db "$alan_demo_dir/nested.sqlite"
```

The ordinary topology is `outer coordinator -> inner supervisor -> worker`. The first worker run fails on explicit input. Inner spends one retry, requests a new worker generation, consumes the retained decision, and sends the successor success input. Outer receives inner's public terminal outcome. Both worker generations use the same program artifact.

`init` refuses to overwrite a store. `run` reopens existing records and advances eligible computation and delivery automatically. Physical recovery renews activation epochs; it does not reset a supervisory budget or create a new logical generation. Only an accepted lifecycle Retry does that. `inspect` shows the retained records; `replay` verifies historical computation without dispatching effects.

To exercise ordinary retry-budget exhaustion:

```sh
"$alan_demo_dir/alan" init --db "$alan_demo_dir/exhausted.sqlite" --demo nested \
  --retry-budget 1 --successor-input fail
"$alan_demo_dir/alan" run --db "$alan_demo_dir/exhausted.sqlite"
"$alan_demo_dir/alan" inspect --db "$alan_demo_dir/exhausted.sqlite"
```

A successful command exit means that invocation completed. The program can still have failed, or the runner can be quiescent with runs waiting for input or unknown external outcomes. Inspect the report and logical outcomes.

## Authoring in Go

![Author](docs/img/alan_mascot_working.png "ALAN's blue lambda mascot working beside books labeled Plan, Execute, Record and Replay")

The [external consumer](author/testdata/consumer.go) defines a caller and two instances of one ordinary helper using named values, ports, branches and outcomes. It imports only `author`, `runtime` and `schema`. It writes no raw instruction arrays, numeric program counters or SQL. Its test runs creation, recovery and replay in separate processes; recovery loads the retained artifact without recompiling definitions.

```sh
GOTOOLCHAIN=local go test -count=1 -tags integration \
  -run TestExternalConsumerCompileRunReopenReplay -v ./author
```

Artifacts retain compiler/semantic versions, schemas, templates and author-facing position names. The legacy schema3 data model is a closed record of strings, integers and booleans. The complete composition profiles also support bounded typed record lists, snapshot iteration and invocation of retained templates. Repetition is explicitly bounded; custom Go callbacks do not execute inside deterministic reduction. See the [authoring/effect contract](docs/foundational/phase1e/01-authoring-effects-contract.md) for scope and recovery boundaries.

## Bounded work collections

[`compose.New`](compose/collection.go) builds an ordinary reusable collection from an item template. Work arrives after initialization as an ordered typed list; each accepted item gets its own invocation and original result operation. The same collector runs directly or inside an ordinary wrapper. The [worktree example](examples/worktree/README.md) and [Phase1G runbook](docs/foundational/phase1g/04-runbook.md) show the deterministic CLI and controlled evidence leaf.

The default profile bounds input to 8 items, depth 3, 32 invocations, 64 created runs, 96 effect reservations and physical capacity 1 or 2. Recovery retains these shared charges. Unknown work stays pending and is not automatically repeated. Schema4 adds the invocation profile; schema3 and legacy artifacts remain supported without migration. Qualification uses independent item/budget checks, acknowledged process kills and fresh-process recovery; see the [report](docs/foundational/phase1g/evidence/task4/report.md) for source identities, exact schedules and review status.

## Bounded adaptive rounds

The ordinary [`examples/adaptive`](examples/adaptive/README.md) component derives each ordered successor frontier from the previous round's actual returned outcomes. One retained `ForEach` controls at most three rounds and eight accepted leaf items; the same artifact works directly or through an ordinary wrapper. No new runtime primitive is required. Work- and round-limit stops retain the full unperformed frontier, while unknown required results block the barrier and remain spent.

Scalar observations select zero, one or two children. The effectful profile directly reuses the existing evidence helper and branches on its returned disposition; it accepts questions up to 512 UTF-8 bytes and leaves full answers/citations in original retained outcomes. Root budgets, fixed provisioning cost and actual dynamic charges remain separate. The [Phase1H runbook](docs/foundational/phase1h/04-runbook.md) gives pure/controlled direct and nested CLI examples, paired observations, inspection/recovery and explicit limitations. The [qualification](docs/foundational/phase1h/02-qualification.md) and [review](docs/foundational/phase1h/03-review.md) records identify tested source, preserved failures and approval scope; finite tests are not a general recovery or distributed-systems proof.

## Evidence assistant

The reusable [`examples/evidence`](examples/evidence) helper composes an ordinary planner/synthesizer with a retrieval worker. A caller uses its declared request/result port. Planning selects lookup, clarification or insufficient evidence; lookup commits separately; synthesis receives the question and retained evidence. Ordinary branches reject invalid responses, wrong tools and citations that differ from the retained document/version/snippet/start/end. This checks citation provenance, not the truth of every answer sentence.

```sh
go build -buildvcs=false -o "$alan_demo_dir/alan-evidence" ./cmd/alan-evidence
# Set MODEL to an explicitly selected available OpenAI model ID.
"$alan_demo_dir/alan-evidence" init --db "$alan_demo_dir/evidence.sqlite" \
  --question 'How does WAL work?' --model "$MODEL"
# Set OPENAI_API_KEY in the runtime environment before this opt-in paid call.
"$alan_demo_dir/alan-evidence" run --db "$alan_demo_dir/evidence.sqlite"
"$alan_demo_dir/alan-evidence" inspect --db "$alan_demo_dir/evidence.sqlite"
"$alan_demo_dir/alan-evidence" replay --db "$alan_demo_dir/evidence.sqlite"
```

`init` snapshots the bundled nonsensitive corpus, or one explicitly selected `--corpus` file. `run`/`recover` load retained artifacts, corpus bytes and selected configuration. Default per-question ceilings are three model requests and two lookups; the normal path uses two and one. An unknown provider outcome remains unknown across recovery and is not automatically repeated. Replay needs no credential, live registry or source corpus file. See the [application runbook](docs/foundational/phase1e/04-application-runbook.md) for all limits, controlled results and reusable composition.

Controlled HTTP and subprocess tests do not spend money:

```sh
GOTOOLCHAIN=local go test -count=1 -tags integration ./examples/evidence ./cmd/alan-evidence
```

## Bounded investigation

[`examples/investigation`](examples/investigation) is a public-API consumer: it plans two evidence subquestions, sends both to ordinary evidence helpers, synthesizes their results, and asks a separate ordinary reviewer whether to accept, revise or stop. One explicitly authorized revision can gather two more results while retaining earlier evidence. The same component runs directly or inside an ordinary report application that chooses `publish` or `needs_attention` from its public result.

```sh
go build -buildvcs=false -o "$alan_demo_dir/alan-investigate" ./cmd/alan-investigate
"$alan_demo_dir/alan-investigate" init --db "$alan_demo_dir/investigation.sqlite" \
  --question 'For Cedar agent 3.2 in C17, which kernels are supported and what triggers rollback?' \
  --corpus-manifest docs/foundational/phase1f/evaluation/corpus/manifest.json \
  --model "$MODEL" --nested --max-revisions 1 \
  --max-output-tokens 4096 --max-response-bytes 65536 --request-timeout 120s
# Opt-in paid work: configure OPENAI_API_KEY and authorize the spending limit first.
"$alan_demo_dir/alan-investigate" run --db "$alan_demo_dir/investigation.sqlite"
"$alan_demo_dir/alan-investigate" inspect --db "$alan_demo_dir/investigation.sqlite"
"$alan_demo_dir/alan-investigate" recover --db "$alan_demo_dir/investigation.sqlite"
"$alan_demo_dir/alan-investigate" replay --db "$alan_demo_dir/investigation.sqlite"
```

The ceiling is 13 model requests and four lookups with one revision; `--max-revisions 0` permits at most seven and two. `--baseline` uses the simple one-question evidence helper with the shared query-prompt correction with the same corpus. Revision helpers can exclude exact initial citation spans through an optional public request; this does not guarantee complete evidence. Unknown provider outcomes keep their original identities and can block completion; restart does not turn them into new revision requests. Unused statically provisioned helpers may remain waiting. The [runbook](docs/foundational/phase1f/04-runbook.md) includes a spending-controlled qualification command, public component contracts, and inspection guidance.

The [development findings](docs/foundational/phase1f/development-findings.md) retain failed queries and missed evidence. Mechanically valid citations and a reviewer's approval do not establish answer completeness. The [measured evaluation](docs/foundational/phase1f/evaluation-results.md) found 2/4 strict heldout quality successes for investigation versus 1/4 for the simple helper, at higher cost and latency; four synthetic cases do not establish general superiority. All 33 live replay checks passed, with $0.59 estimated token charges across the complete live study. The [Phase1F qualification](docs/foundational/phase1f/02-qualification.md) retains source snapshots, independent reviews and failures.

## External resource example

The fake counter resource is a separate executable with its own durable SQLite store. Start it in a second terminal, using the same `alan_demo_dir` path:

```sh
"$alan_demo_dir/alan-resource" --db "$alan_demo_dir/resource.sqlite" \
  --token local-resource --listen 127.0.0.1:8791
```

Then run the client in the first terminal:

```sh
"$alan_demo_dir/alan" init --db "$alan_demo_dir/external.sqlite" --demo external \
  --endpoint http://127.0.0.1:8791/apply --profile idempotent
"$alan_demo_dir/alan" run --db "$alan_demo_dir/external.sqlite" \
  --max-in-flight 2 --external-timeout 2s
"$alan_demo_dir/alan" inspect --db "$alan_demo_dir/external.sqlite"
"$alan_demo_dir/alan" replay --db "$alan_demo_dir/external.sqlite"
```

The client adds five and waits for its correlated receipt; a separate ordinary peer can progress independently. External transport has bounded concurrency. Additional work stays in the durable intent ledger, and a held external request does not own the scheduler. The [dispatch contract](docs/foundational/phase1d1/01-dispatch-contract.md) defines limits, cancellation, worker ownership and late evidence; its qualification uses explicit hold/progress/release handshakes.

An idempotent reattempt uses the original immutable operation key and parameters. An uncertain non-idempotent attempt is retained as Unknown and is not automatically resent. Computation recovery does not establish exactly-once business effects. Each newly initialized executor store now receives a durable random namespace, so independent stores use different operation keys even when their local execution IDs match. Reopening or renaming a store preserves its keys; copying it preserves the same namespace and is not an independent fork. Concurrent use of copies is unsupported. A new namespace separates runtime operations, not repeated business tasks.

## CLI and execution boundaries

| Command | Purpose |
| --- | --- |
| `init --db PATH --demo nested\|external` | Provision a static example |
| `init --db PATH --provision FILE` | Provision programs, subjects, routes and grants from JSON |
| `run --db PATH` | Recover the store and automatically advance work |
| `input --db PATH --request FILE` | Admit a typed ordinary input while the store has no active executor |
| `inspect --db PATH` | Read a consistent snapshot of retained records |
| `replay --db PATH` | Verify projections and regenerated intent descriptors without live dispatch |

Run budgets default to 10,000 local commits and 10,000 dispatch operations; adjust with `--max-steps` and `--max-dispatch`. `--max-in-flight` bounds external transport (default 2), independently of those budgets. `--external-timeout` bounds an individual request (default 2s). Explicit CLI limits must be positive. Byte limits for programs, projections, observations and generated intent arrays are separate operational settings.

The store uses SQLite WAL and synchronous=FULL, verifies effective settings, and holds a local advisory lock to exclude a second active executor. Individual transactions cover execution commit, admission, authorization, lifecycle decision and outcome settlement. A workflow and its external mutation are never one transaction. Static observation permission does not confer lifecycle authority. Logical CancelRun remains distinct from permanent RetireSubject and from stopping the executor process. The research executor supports `Retry`, `CancelRun`, `AbandonRun`, and `RetireSubject`. Retirement sets a tombstone at the current ownership revision. Authorization checks both fields. The separately maintained ALAN runtime implements request-bound delegation and revocation in opt-in formats 13–16. The `research/authorityservice` package studies that authority boundary in a finite model.

## Tests and research

Pull requests and pushes to `main` have bounded [CI checks](docs/ci.md).
The same guide describes opt-in full qualification and manually triggered
semantic version releases pinned to validated research commits.

```sh
GOTOOLCHAIN=local go test -count=1 -timeout=60m $(go list ./... | grep -v '/examples/adaptive$')
GOTOOLCHAIN=local go test -count=1 -timeout=180m ./examples/adaptive
GOTOOLCHAIN=local go test -count=1 -timeout=60m -tags integration $(go list -tags integration ./... | grep -v '/examples/adaptive$')
GOTOOLCHAIN=local go test -count=1 -timeout=180m -tags integration ./examples/adaptive
GOTOOLCHAIN=local go test -count=1 -timeout=600m -race -tags integration ./...
GOTOOLCHAIN=local go -C examples/worktree/consumer test -count=1 -timeout=240s ./...
GOTOOLCHAIN=local go -C examples/worktree/consumer test -count=1 -timeout=240s -race ./...
GOTOOLCHAIN=local go -C examples/worktree/consumer vet ./...
GOTOOLCHAIN=local go -C examples/worktree/consumer mod verify
GOTOOLCHAIN=local go -C examples/adaptive/consumer test -count=1 -timeout=15m ./...
GOTOOLCHAIN=local go -C examples/adaptive/consumer test -count=1 -timeout=60m -race ./...
GOTOOLCHAIN=local go -C examples/adaptive/consumer vet ./...
GOTOOLCHAIN=local go -C examples/adaptive/consumer mod verify
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go vet -tags integration ./...
go mod verify
gofmt -l author schema runtime effects adapters cmd internal research examples
```

`examples/adaptive` runs separately with a 180-minute watchdog because on GitHub's ubuntu-24.04 runners it alone takes more than 60 minutes; every other root package keeps 60 minutes ([CI](docs/ci.md#full-qualification)). The root integration tag includes the legacy author external-consumer, application, provider and process qualification gates. The Phase1G worktree and Phase1H adaptive consumers are separate modules; root `./...` does not cover either. The listed worktree consumer commands use the qualified 240s watchdog; the listed adaptive consumer commands use 15m normally and 60m with race. The [Phase1G runbook](docs/foundational/phase1g/04-runbook.md) gives archive reproduction and evidence details. Process tests require loopback sockets, child processes and SIGKILL permission. The race suite builds actual child executables with race instrumentation. Tests cover persistence, message correlation, ordinary supervision, replay, independent progress, retained unknown outcomes and acknowledged process-crash boundaries. Deliberately faulty variants and historical counterexamples remain part of qualification.

| Location | Contents |
| --- | --- |
| `author`, `schema`, `runtime` | Provisional compiler, scalar and bounded typed-list schemas, and public executor facade |
| `effects`, `adapters/openai`, `adapters/lookup` | Retained effect protocol, Responses provider and corpus lookup |
| `examples/evidence`, `cmd/alan-evidence` | Ordinary reusable evidence composition and CLI |
| `examples/investigation`, `cmd/alan-investigate` | Bounded investigation, ordinary review/revision and nested report |
| `compose`, `examples/worktree`, `cmd/alan-compose` | Bounded retained-template collections, separate-module consumer and CLI |
| `cmd/alan` | Executor CLI |
| `internal/executor` | Finite interpreter, SQLite authority, scheduler, messaging, lifecycle, external protocol, inspection and replay |
| `cmd/alan-resource`, `internal/fixture` | Separate durable counter endpoint |
| `internal/durabletest`, `internal/investigationtest`, `internal/boundary` | Process controller, independent record checks and observation-only test barriers |
| `research/semantics` | Test-only bounded model, searches, negative controls and selected runtime comparisons |
| `research/twoagent` | Independent Phase 3A model of interrupted delegation and durable result custody |
| `research/toolchoice` | Phase 4A executable witnesses for a bounded loop in which a model proposes the next tool call |
| `research/structuredtools` | Phase 4L executable witnesses for a tool argument that is a bounded list of records, its per-argument history, and the byte-bound sizing rule that keeps an append from stranding the loop |
| `research/structuredresults` | Phase 4M executable witnesses for tool results with scalar fields and bounded lists: what the model sees, the stale-result counterexample and the per-turn reset that removes it, invalid results, restarts after every step and sizing |
| `research/unknowncontinuation` | Phase 4E bounded model of continuing a tool loop after an unknown tool outcome (operator release) |
| `research/toolchoice` (`release_test.go`) | Phase 4E runtime witnesses: release, run fence, gating-owner and before-gate refusals (store format 120) |
| `research/dynamicspawn` | Phase 4F bounded model of spawning agents from templates admitted at run time. The executor implements it as template admission (`author.Admit`, `author.InvokeTemplate`, `alan/1k/v1`, store formats 122 and 123); witnesses in `author/admission_test.go` |
| `research/supervisedwait` | Phase 4G bounded models of retried supervisors and of detecting reciprocal waits. The executor implements them as `author.Definition.FollowGenerations` (`alan/1i/v1`) and `runtime.BlockedRuns` |
| `research/twostore` | Phase 4H experiment: two stores on one host, each message an ordinary effect admitted by the other store, with a process crash matrix and a read-only reconciler |
| `research/peerfence` | Phase 4I bounded model: settling an unknown cross-store send under loss, duplication, delay and crashes; eleven designs, the selected one is fence-if-absent plus adoption |
| `research/crosshost` | Phase 4I experiment: two stores over TCP through a fault-injecting proxy, a fence realised as a refused admission, settlement policies compared over seeded fault schedules |
| `research/settlement` | Phase 4J bounded models: which assumptions of cross-store settlement are necessary for safety and which only for settlement, receiver and sender rollback, adoption semantics, partition indistinguishability, and reclamation policies for fences and admissions |
| `research/templatesynthesis` | Phase 4K experiments on the research executor: model-written bundles, parser differentials in canonicalizing a proposal (with a stdlib Python cross-check), adapter-side compilation of a typed spec with interruption cuts, and the cost of re-admitting identical bytes |
| `research/mutualobligations` | Independent Phase 3B.1 model of reciprocal custody and service-dependent completion |
| `research/authorityservice` | Phase 3B.2 extension with rooted authority, reciprocal service and independent retained-chain validation |
| `docs/foundational` | Architecture decisions, contracts, qualification records, review findings and source snapshots |

Start with the [foundations](docs/foundational/01-foundations.md), [composition](docs/foundational/02-composition.md), [runtime boundary](docs/foundational/03-runtime-boundary.md), and [decisions](docs/foundational/05-decisions.md). The retained phase packages distinguish [finite semantics](docs/foundational/phase1/02-qualification.md), [nested composition](docs/foundational/phase1b/02-qualification.md), [ordinary supervision](docs/foundational/phase1c/02-qualification.md), and [first durable execution](docs/foundational/phase1d/02-qualification.md). Phase 1D.1's [qualification](docs/foundational/phase1d1/02-qualification.md), [contract](docs/foundational/phase1d1/01-dispatch-contract.md) and [runbook](docs/foundational/phase1d1/04-runbook.md) document the asynchronous dispatch repair and reproduction commands. Original evidence keeps its original source identity; current-source regression is reported separately. The [Phase 1E qualification](docs/foundational/phase1e/02-qualification.md) records the authoring API, controlled model/tool application, recovery and replay, independent reviews, and complete reproducible source package.

The [Phase 3 research program](docs/foundational/phase3/README.md) asks which interaction contracts let two individually durable agents form a correct system. Its [first slice](docs/foundational/phase3a/00-charter.md) attacks result custody across one caller interruption with an independent finite model. It does not extend the single-host runtime or establish arbitrary-agent composition.

The [reciprocal-obligation slice](docs/foundational/phase3b/03-results.md) asks what changes when each agent owes the other a result. It separates preservation of authentic receipts from the service needed for both results to be consumed. A [public same-Store fixture](examples/communication/mutual) checks the corresponding request-order obstruction without adding runtime operations.

The [authority-attenuation slice](docs/foundational/phase3b2/03-results.md) tests whether that service remains authorized when the two agents hold different permissions. It distinguishes explicit delegation, ambient borrowing, and scope mixing, with separate authority-safety and completion results and a bounded [same-Store effect fixture](examples/communication/authority).

## Current limits

This profile supports one host, one active executor per store, a statically retained template catalogue/grants and one program counter per run. The [multi-host position note](docs/foundational/multi-host-position.md) explains why the next step there is an experiment with two stores on one host, not distributed infrastructure. That [experiment](docs/foundational/phase4h/00-contract.md) found the effect protocol safe across store boundaries (at most one admission, no resend, no invented receipt at every tested cut), but an unknown cross-store send cannot yet be settled: absence at the peer is not final without a key fence, and no profile adopts the peer's admission. [Phase 4I](docs/foundational/phase4i/00-contract.md) shows that a fence-if-absent at the receiver, written in the admission's own key slot, makes every answer final; it is model-checked with adoption, and tested over TCP with partitions without it. Adoption in the sender is not implemented, so an unknown send that the receiver admitted still stays unknown. [Phase 4J](docs/foundational/phase4j/00-report.md) separates the assumptions that safety needs from those only settlement needs, and shows in bounded models that the receiver's records can be reclaimed only after both the message lifetime (or a compact exclusion) and the sender's durable settlement; it changes no runtime behavior. [Run-time template admission](docs/foundational/phase4f/00-contract.md) (formats 122 and 123) and [replies to a retried requester's generation](docs/foundational/phase4g/00-contract.md) (`alan/1i/v1`) are implemented on the research executor. [Phase 4K](docs/foundational/phase4k/00-report.md) shows that a model cannot usefully write an admission bundle itself, and that the working path today is for the model capability's adapter to compile a typed spec with an operator-written instantiator; it changes no runtime behavior. An [operator release](docs/foundational/phase4e/00-contract.md#implementation-aln-55) of a settled unknown adapter await, with a run fence against byte-identical repeats, exists only on the ordinary line with `Provision.UnknownRelease` (formats 120 and 121); it never records a result and never re-sends the call. The complete composition profiles support bounded data-dependent creation from those retained templates, typed lists and snapshot iteration under shared root limits. New composition stores default to profile v2 (formats 17 and 18), which allows admitted descendants to finish after local root success. Existing v1 stores (formats 4 and 5) keep their original closure policy on reopen and replay. The first additional valid receipt rejected for settlement promotes formats 3, 4, 5, 17 and 18 atomically to formats 6, 7, 8, 19 and 20, respectively. Inspection exposes the exact rejected descriptors in `receipt_conflicts`. Replay reports their per-operation join in `ReceiptEvidence`. The original program, key and settlement identity survive that transition. Schema-1 and intermediate schema-2 stores are rejected before activation; their retained source archives reproduce the original behavior. Since Phase 2E Task 3, `Create` writes the admission-log counterparts of 3, 4, 5, 17 and 18 (formats 100–104, promoting to 105–109); they were qualified at Phase 2E Task 5 ([record](docs/foundational/phase2e/03-qualification.md)), under the hypotheses stated there. An existing store in 3–8 or 17–20 converts only through the explicit `MigrateAdmissionLog` call or `alan migrate --db path`, never on open ([Task 4 record](docs/foundational/phase2e/task4-implementation.md)). Apart from that migration, no general schema or program migration, history compaction, distributed fencing, ownership transfer, general delegation, fresh-supervisor child reassociation or managed provider deployment is supplied. Histories grow and startup/replay scan them. Local provenance and storage synchronization assumptions are explicit.

Finite model searches and process-kill tests are evidence for their declared cases. They are not proofs of unbounded fairness, eventual recovery, arbitrary-depth equivalence, power-loss durability or safe repetition of arbitrary business work.

Licensed under [Apache-2.0](LICENSE).
