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
    },
  ],
};

describe("App", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("renders one row per provider with its verdict", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(JSON.stringify(snapshot), { status: 200 })),
    );
    const { container } = render(<App />);

    await waitFor(() => expect(container.querySelectorAll("tbody tr").length).toBe(2));
    const rows = Array.from(container.querySelectorAll("tbody tr")).map((tr) =>
      tr.textContent,
    );
    expect(rows[0]).toContain("seibert-vllm-default");
    expect(rows[0]).toContain("16 / 16");
    expect(rows[0]).toContain("good");
    expect(rows[1]).toContain("2 / ∞");
  });
});
