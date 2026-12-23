# Phase 5C: decision record

Status: proposal. No format, API, runtime or manuscript change is made or authorized here. On 2026-12-23 at 13:35 UTC the maintainer chose D1(a) as a design only, with no code. The design is [02-production-design.md](02-production-design.md). It replaces the sketch in §2 where the two differ.

## 1. Conclusion

A store may resend an unknown effect by itself, under the provider's idempotency key, if rules K1 to K9 of [the paper](00-paper.md) hold and the provider, the network and the host clock behave as declared. The rules can be enforced and checked by Replay. The declaration cannot be checked by ALAN at all.

This would change a standing rule: "never automatically re-send an ordinary effect whose outcome is unknown". The rule would keep its force for every effect that is not declared. For a declared one it would become "resend only the same bytes, under the same key, inside the declared window, and never conclude more than the provider said".

## 2. Proposed design

**For authors.** An opt-in per capability, off by default:

```go
Keyed{Window: 24 * time.Hour, Lifetime: 5 * time.Minute, Scope: "stripe:acct_1", Sends: 5}
```

- `Window` is what the provider documents. `Lifetime` is the longest that a request may still be on its way, a paused host included. Neither has a default.
- `Create` refuses a declaration where `Lifetime` is not smaller than `Window`.
- The documentation has to say that a clock set back by hand can cause a duplicate, and advise a `Window` smaller than the provider's to leave a margin.

**For adapters.** An adapter that supports it says which kind of answer it got: applied, failed for good, a stored error, or a refusal of this request. The store decides what that settles (K5, K6). It sends the retained bytes, and on a transport that never repeats a request by itself.

**In the store.** The records of paper §8, in a new format line. No number is assigned here.

**For whoever runs the host.** `Run` resends what is due, with increasing pauses, up to `Sends` times. When the window closes the effect stays unknown, and a person releases it as today. `status` shows the sends, the answers that settled nothing, and when the window closes.

**Until then.** An adapter can pass `Request.Key` to the provider as now, and nothing is resent. It should use a fresh transport per call without kept-alive connections, because Go's client otherwise repeats a request that carries the header (paper §3).

## 3. Decisions for the maintainer

**D1. Should ALAN resend at all?**
- *(a) By itself, for declared capabilities (recommended), design first.* A run could then recover from a lost answer without a person, where the provider has keys. The guarantee then rests on the declaration, the network and the clock.
- *(b) Only when a person asks for it.* The same rules and records, and nothing goes out unattended. It keeps today's sentence almost word for word, but a run still waits for a person.
- *(c) No.* The study stands, and the rule stays as it is.

**D2. What if the clock is the weak point for someone?** Under (a), a host whose clock cannot be trusted should not declare a window. Recommended: say so in the documentation, and add no clock check that only appears to help (paper §5, reading 6).

**D3. The manuscript paragraph in §4.** Held until it is approved.

## 4. Proposed manuscript paragraph (held for review)

> **Finite key retention (Phase 5C).** The idempotent profile of §6.2 keeps every applied key for ever. Deployed endpoints forget keys after a stated period $W$. Resending an unresolved effect is then sound only under further rules and assumptions. If every send repeats the first one's key, bytes and scope, is recorded before it leaves, and is committed at a reading $r$ with $r+L<r_0+W$, where $r_0$ is the reading of the first send and $L$ bounds the time from commit to arrival, then an endpoint that records key and effect atomically applies the effect at most once. An answer that refuses one request settles nothing once a second send exists, and a stored error settles nothing at all. The bound on lateness and the clock are necessary: with finite retention and unbounded delay no resending rule is safe, and executions with equal stores and equal readings can differ in whether the key is still held. An endpoint that enforces an absolute deadline carried by the request needs neither. Replay checks that each resend was permitted. It cannot check the endpoint's conduct. The evidence is a prose argument and bounded exploration of one effect with at most three sends and three owners. The executor implements none of this for adapters, and its raw idempotent profile has no window.

## 5. Deferred findings

| Finding | Class | Reconsider when |
| --- | --- | --- |
| `alan`'s docs advise passing `Request.Key` as an idempotency key. An author's adapter that does so with Go's default client can have its request repeated silently and misread the answer to the repeat (paper §3). A sentence in `docs/first-agent.md` and `docs/tool-loop.md` would cover it | P2 (ALN-152) | The next documentation change in `alan` |
| The raw idempotent profile resends with no window and no record. Loopback fixtures only | P3 | The profile is ever pointed at a real endpoint |

## 6. Disposition

**COMPLETE** for the research question. A design, any implementation, format numbers and the manuscript paragraph wait for the maintainer.
