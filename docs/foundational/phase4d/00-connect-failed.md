# Phase 4D: when a transport error proves a request was not sent

Status: rule, argument and runtime qualification. Base: `alan-research` at `3533b99e` and `alan` at `51891b1`. Tracked as Sprints ALN-54. Implemented in `alan` (`adapters/internal/sendproof`).

## Question

The model adapters report every transport error as an `unknown` outcome. That includes a refused TCP dial, where no request byte left the host. An unknown paid call is never sent again and never resolved, so a tool loop started while its endpoint is down stays stranded forever.

When does a transport error *prove* that the request was not sent? When it does, the adapter can report a known result and still not claim anything it cannot show.

## Rule

An adapter call reports the known disposition `connect_failed` only if all three hold:

1. **The transport is fresh.** It is created for this call, has keep-alives off and has no body rewind (`GetBody = nil`). So `net/http` cannot reuse a connection or silently retry on a new one.
2. **`client.Do` failed with a dial error** (`*net.OpError` with `Op == "dial"`).
3. **No dial on that transport ever returned a connection.** A wrapping `DialContext` records this.

Every other failure stays `unknown`. That includes:
- TLS handshake failure;
- a failed proxy `CONNECT`;
- a reset after connecting;
- any timeout after connecting;
- cancellation.

## Argument

- **No byte can leave without a connection.** With a fresh transport, the request bytes can only be written to a connection that this transport's `DialContext` returned. If no dial returned a connection, nothing was written.
- **A proxy doesn't change this.** The dial is then to the proxy. A refused proxy dial means nothing reached the proxy either.
- **A late connection carries nothing.** A dial that finishes after `Do` has returned is never given this request, because the round trip has already ended. And condition 3 is read after `Do` returns.
- **A dial error alone is not enough.** Without condition 3, an error could follow an earlier successful connection. The rule refuses that case.

**Assumptions.**
- `net/http` writes request bytes only on a connection that it obtained through the configured `DialContext`. This holds for the HTTP/1 and HTTP/2 transports used here.
- The adapter is trusted deployment code that actually uses the wrapping dialer.

**What `connect_failed` does not claim.** It says nothing about the endpoint's state. It only says this request did not reach it. It also does not resend anything. The operation is settled as a known non-success, so the program decides what to do next (the tool loop fails that turn).

## Evidence (alan)

| Case | Expected | Test |
|---|---|---|
| Dial refused | `connect_failed`, no HTTP evidence, `VerifyResponseEvidence` accepts it and rejects it with an HTTP status | `adapters/{anthropic,openai}` `TestTransportFailureClassification/dial_refused` |
| Reset after the request was written | `unknown` | `.../reset_after_write` |
| Timeout after connect | `unknown` | `.../timeout_after_connect` |
| Dial error after an earlier connection; non-dial errors | not proof | `adapters/internal/sendproof` `TestProofNeedsBothConditions` |
| Tool loop with its endpoint down | the run fails with a retained result and no tool call (fails without the fix) | `author` `TestToolLoopEndpointDownFailsInsteadOfStranding` |

## Remaining obligations

- **Research's own OpenAI adapter** (`adapters/openai/openai.go`) has the same everything-is-unknown behaviour. Per the port rule, the fix moves here in a separate PR that cites the alan commit.
- **`openmeteo` is unchanged.** It is a read-only GET, and its unknown handling was not part of this ticket.
