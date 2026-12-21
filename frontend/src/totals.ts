import type { SlotProviderLoad } from "./types";

// SlotTotals is the router-wide footer row of the /slots table. It sums the
// provider rows only: target rows are subsets of their provider and are
// never added again. Limit is null when any provider is uncapped.
export interface SlotTotals {
  dispatched: number;
  limit: number | null;
  queued: number;
  rejected_5m: number;
  requests_5m: number;
  rejection_rate: number;
  output_tokens_per_second: number;
}

export function computeTotals(providers: SlotProviderLoad[]): SlotTotals {
  let dispatched = 0;
  let limit: number | null = 0;
  let queued = 0;
  let rejected = 0;
  let requests = 0;
  let tokens = 0;
  for (const p of providers) {
    dispatched += p.dispatched;
    queued += p.queued;
    rejected += p.rejected_5m;
    requests += p.requests_5m;
    tokens += p.output_tokens_per_second;
    if (
      limit === null ||
      p.limit === null ||
      p.limit === undefined ||
      !Number.isFinite(p.limit)
    ) {
      limit = null;
    } else {
      limit += p.limit;
    }
  }
  return {
    dispatched,
    limit,
    queued,
    rejected_5m: rejected,
    requests_5m: requests,
    rejection_rate: requests > 0 ? rejected / requests : 0,
    output_tokens_per_second: tokens,
  };
}
