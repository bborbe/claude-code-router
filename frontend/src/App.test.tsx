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

  it("renders semantic badges, muted zeros and the formatted UTC timestamp", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(JSON.stringify(snapshot), { status: 200 })),
    );
    const { container } = render(<App />);

    await waitFor(() => expect(container.querySelectorAll("tbody tr").length).toBe(4));
    const meta = container.querySelector(".rs-meta");
    expect(meta?.textContent).toContain("Updated (UTC)");
    expect(meta?.textContent).toContain("15 Dec 2026 · 12:00:00");
    expect(meta?.textContent).toContain("300s");

    const badges = Array.from(container.querySelectorAll(".rs-badge")).map(
      (b) => b.className,
    );
    expect(badges[0]).toContain("good");

    // the uncapped row has queued, wait, 429s and tok/s all zero: all muted
    const zeroCells = container.querySelectorAll(
      "tbody tr:nth-child(4) td.rs-muted-value",
    );
    expect(zeroCells.length).toBe(4);
    // nonzero throughput is highlighted
    const rateCells = container.querySelectorAll("tbody tr .rs-rate");
    expect(rateCells.length).toBe(3);
  });

  it("renders a Total footer row summing provider rows only", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(JSON.stringify(snapshot), { status: 200 })),
    );
    const { container } = render(<App />);

    await waitFor(() => expect(container.querySelector("tfoot tr.rs-total")).not.toBeNull());
    const cells = Array.from(container.querySelectorAll("tfoot tr.rs-total td")).map(
      (td) => td.textContent,
    );
    expect(cells[0]).toBe("Total");
    // 16 + 2 dispatched; targets (10 + 6 + 2) are not added again; one provider uncapped
    expect(cells[1]).toContain("18 / ∞");
    expect(cells[2]).toBe("3");
    expect(cells[3]).toBe("—");
    expect(cells[4]).toBe("1 (0.25% of 400)");
    expect(cells[5]).toBe("1800");
    expect(cells[6]).toBe("—");
  });

  it("renders no Total footer when the snapshot has no providers", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(
            JSON.stringify({ ...snapshot, providers: [] }),
            { status: 200 },
          ),
      ),
    );
    const { container } = render(<App />);

    await waitFor(() => expect(container.querySelector(".rs-meta")).not.toBeNull());
    await waitFor(() => expect(container.querySelector("tbody")?.children.length ?? 0).toBe(0));
    expect(container.querySelector("tfoot")).toBeNull();
  });
});
