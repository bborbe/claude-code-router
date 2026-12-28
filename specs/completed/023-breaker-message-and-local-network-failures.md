---
status: completed
approved: "2026-12-27T22:10:51Z"
completed: "2026-12-27T22:20:30Z"
branch: fix/network-outage-429
---

## Summary

- A request refused by an open circuit breaker is told that the upstream is unavailable, not that there are too many concurrent requests.
- A failure of the router's own network — a DNS lookup error, or no route to the network — no longer opens the breaker and no longer shrinks the cold-prefill budget.
- The router log names a local network failure separately from an upstream failure.

## Problem

Measured on 2026-12-27 on a laptop router (v0.71.3): while the machine slept, clients retried during short wakes in which the network was not up yet. DNS lookups failed, five consecutive 502s opened the breaker, and 1,940 requests were answered `429 too many concurrent requests, please retry`. The message points at overload; the cause was a missing network. After a real wake the breaker could refuse requests for up to 30 seconds although the network was back.

## Decisions

1. **This spec supersedes one decision of spec 020.** Spec 020 required the breaker's 429 to reuse the shared `limiter429Body` and forbade a second 429 body. The breaker now has its own static body: `upstream is currently unavailable, please retry later`. Everything else spec 020 says about the response stays: HTTP 429, `type: rate_limit_error`, an integer `Retry-After` equal to the open period, the single `writeRateLimited` write path, and no router-made 5xx while the breaker is open.
2. **The body still leaks nothing.** It is a constant and carries no provider name, upstream URL, IP, breaker state or failure count.
3. **Every other router-made 429 keeps `limiter429Body` unchanged**: `queue_timeout`, `host_queue_timeout`, `throttle` and `cold_start`.
4. **The pool's 429 failover recognises both bodies** as router-made, so neither is retried on another member.
5. **Local network failure** means a transport error that is a DNS lookup error, or carries `ENETUNREACH`, `EHOSTUNREACH` or `ENETDOWN`. The client still gets the 502 `upstream unavailable`.
6. **A connect timeout to a resolved address stays an upstream failure** (`dial tcp <ip>: i/o timeout`), as do a refused connection and an upstream 5xx. The error alone cannot tell a sleeping laptop from a dead upstream, and ignoring it would disable the breaker in a real outage.
7. **A local network failure is no evidence about the upstream.** The breaker neither counts it nor resets its count. A half-open probe that ends in one has no verdict: the breaker stays half-open and the next request becomes the probe.
8. **The TTFT backpressure window ignores local network failures**, because they say nothing about the backend's health.
9. **The log line differs**: `[proxy] <method> <path> -> local network error: <err>` instead of `-> upstream error: <err>`.

## Consequence

A permanently misspelled upstream host is a DNS lookup error, and a switched-off machine on the router's own LAN can be reported as `no route to host`. Neither opens the breaker. Clients keep getting the 502 and the log names the error.

## Non-goals

- Preventing failures while the machine sleeps.
- New config fields, metrics or `reason` label values.
- Changing the breaker's open period or threshold.
