// api.ts — the only module that talks to the backend.
import type { SlotLoadSnapshot } from "./types";

export const SLOTS_URL = "/api/slots";

export async function fetchSlots(signal?: AbortSignal): Promise<SlotLoadSnapshot> {
  const response = await fetch(SLOTS_URL, { signal, cache: "no-store" });
  if (!response.ok) {
    throw new Error(`GET ${SLOTS_URL} failed: ${response.status}`);
  }
  return (await response.json()) as SlotLoadSnapshot;
}
