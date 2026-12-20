import { render, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import type { SlotLoadSnapshot } from "./types";

const snapshot: SlotLoadSnapshot = {
  generated_at: "2026-12-15T12:00:00Z",
  window_seconds: 300,
  providers: [
    {
      provider: "seibert-vllm-default",
      dispatched: 16,
      limit: 16,
      queued: 3,
      utilization: 1,
      queue_wait_p95_seconds: 0.5,
      rejected_5m: 1,
      requests_5m: 400,
      rejection_rate: 0.0025,
      output_tokens_per_second: 1800,
      verdict: "good",
      targets: [
        {
          index: 0,
          label: "day",
          dispatched: 10,
          limit: 8,
          queued: 1,
          output_tokens_per_second: 900,
        },
        {
          index: 1,
          label: "night",
          dispatched: 6,
          limit: 8,
          queued: 2,
          output_tokens_per_second: 900,
        },
      ],
    },
    {
      provider: "uncapped",
      dispatched: 2,
      queued: 0,
      queue_wait_p95_seconds: 0,
      rejected_5m: 0,
      requests_5m: 0,
      rejection_rate: 0,
      output_tokens_per_second: 0,
      verdict: "good",
      targets: [
        {
          index: 0,
          dispatched: 2,
          queued: 0,
          output_tokens_per_second: 0,
        },
      ],
    },
  ],
};

describe("App", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("renders one row per provider plus sub-rows for multi-target providers", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(JSON.stringify(snapshot), { status: 200 })),
    );
    const { container } = render(<App />);

    await waitFor(() => expect(container.querySelectorAll("tbody tr").length).toBe(4));
    const rows = Array.from(container.querySelectorAll("tbody tr")).map((tr) =>
      tr.textContent,
    );
    expect(rows[0]).toContain("seibert-vllm-default");
    expect(rows[0]).toContain("16 / 16");
    expect(rows[0]).toContain("good");
    expect(rows[1]).toContain("#0 day");
    expect(rows[1]).toContain("10 / 8");
    expect(rows[1]).toContain("900");
    expect(rows[2]).toContain("#1 night");
    expect(rows[2]).toContain("6 / 8");
    // single-target provider keeps exactly one row, even if a target is present
    expect(rows[3]).toContain("uncapped");
    expect(rows[3]).toContain("2 / ∞");
  });
});
