import { describe, expect, it } from "vitest";
import { computeTotals } from "./totals";
import type { SlotProviderLoad } from "./types";

function provider(over: Partial<SlotProviderLoad>): SlotProviderLoad {
  return {
    provider: "p",
    dispatched: 0,
    limit: 16,
    queued: 0,
    queue_wait_p95_seconds: 0,
    rejected_5m: 0,
    requests_5m: 0,
    rejection_rate: 0,
    output_tokens_per_second: 0,
    verdict: "good",
    ...over,
  };
}

describe("computeTotals", () => {
  it("sums provider rows only, never adding target rows again", () => {
    const totals = computeTotals([
      provider({
        dispatched: 11,
        limit: 32,
        queued: 2,
        output_tokens_per_second: 1000,
        targets: [
          { index: 0, dispatched: 0, limit: 16, queued: 0, output_tokens_per_second: 0 },
          { index: 2, label: "weekend", dispatched: 11, limit: 16, queued: 2, output_tokens_per_second: 1000 },
        ],
      }),
      provider({ dispatched: 1, limit: 16, queued: 1, output_tokens_per_second: 50 }),
    ]);
    expect(totals.dispatched).toBe(12);
    expect(totals.limit).toBe(48);
    expect(totals.queued).toBe(3);
    expect(totals.output_tokens_per_second).toBe(1050);
  });

  it("renders the total limit uncapped when any provider is uncapped", () => {
    const totals = computeTotals([
      provider({ limit: 16 }),
      provider({ limit: undefined }),
      provider({ limit: 32 }),
    ]);
    expect(totals.limit).toBeNull();
  });

  it("treats a runtime null or non-finite limit as uncapped", () => {
    const nullLimit = provider({ limit: null as unknown as undefined });
    const nonFinite = provider({ limit: Number.POSITIVE_INFINITY });
    expect(computeTotals([provider({}), nullLimit]).limit).toBeNull();
    expect(computeTotals([provider({}), nonFinite]).limit).toBeNull();
  });

  it("stays uncapped once one of several uncapped providers is seen", () => {
    const totals = computeTotals([
      provider({ limit: undefined }),
      provider({ limit: undefined }),
      provider({ limit: 16 }),
    ]);
    expect(totals.limit).toBeNull();
    expect(totals.dispatched).toBe(0);
  });

  it("returns zero totals for no providers", () => {
    expect(computeTotals([])).toEqual({
      dispatched: 0,
      limit: 0,
      queued: 0,
      rejected_5m: 0,
      requests_5m: 0,
      rejection_rate: 0,
      output_tokens_per_second: 0,
    });
  });

  it("computes the 429 rate as sum(rejected) / sum(requests), not a mean of rates", () => {
    const totals = computeTotals([
      provider({ rejected_5m: 1, requests_5m: 100, rejection_rate: 0.01 }),
      provider({ rejected_5m: 9, requests_5m: 900, rejection_rate: 0.01 }),
      provider({ rejected_5m: 0, requests_5m: 0, rejection_rate: 0.5 }),
    ]);
    expect(totals.rejected_5m).toBe(10);
    expect(totals.requests_5m).toBe(1000);
    expect(totals.rejection_rate).toBeCloseTo(0.01, 10);
  });

  it("reports a zero rate when no requests were seen", () => {
    expect(computeTotals([provider({})]).rejection_rate).toBe(0);
  });
});
