import { describe, expect, it } from "vitest";
import {
  formatDate,
  formatTimestamp,
  humanizeAutoRejectReason,
  humanizePATState,
} from "./format";

// We pin the timezone via TZ at the test runner level if needed, but
// for these assertions we feed timestamps that survive timezone drift
// because they include explicit offset information; we then verify
// only the date prefix to avoid coupling to the host timezone.

describe("formatTimestamp", () => {
  it("uses YYYY-MM-DD HH:MM:SS layout", () => {
    const out = formatTimestamp("2026-05-01T08:59:23Z");
    // The exact hour depends on the runner's timezone; assert the
    // shape rather than the literal hour.
    expect(out).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/);
  });

  it("preserves the date in UTC even if the runner is in UTC", () => {
    process.env.TZ = "UTC";
    expect(formatTimestamp("2026-05-01T08:59:23Z")).toBe("2026-05-01 08:59:23");
  });

  it("returns the dash placeholder for null, undefined, empty, invalid", () => {
    expect(formatTimestamp(null)).toBe("—");
    expect(formatTimestamp(undefined)).toBe("—");
    expect(formatTimestamp("")).toBe("—");
    expect(formatTimestamp("not-a-date")).toBe("—");
  });

  it("accepts a Date instance", () => {
    process.env.TZ = "UTC";
    const out = formatTimestamp(new Date("2026-05-01T08:59:23Z"));
    expect(out).toBe("2026-05-01 08:59:23");
  });
});

describe("formatDate", () => {
  it("returns just the YYYY-MM-DD part", () => {
    process.env.TZ = "UTC";
    expect(formatDate("2026-05-01T23:00:00Z")).toBe("2026-05-01");
  });

  it("falls back to dash on invalid input", () => {
    expect(formatDate("nope")).toBe("—");
  });
});

describe("humanizeAutoRejectReason", () => {
  it.each([
    ["device_assigned", /admin assigned/i],
    ["device_moved", /reassigned.*organization/i],
    ["member_removed", /removed from the organization/i],
    ["sibling_accepted", /another user.*accepted first/i],
  ])("translates %s into prose", (input, want) => {
    expect(humanizeAutoRejectReason(input)).toMatch(want);
  });

  it("falls through verbatim for unknown reasons", () => {
    // The helper is forward-compatible: a future AutoRejectReason
    // the SPA hasn't been updated for renders as the raw value
    // rather than a vague placeholder, so debugging stays cheap.
    expect(humanizeAutoRejectReason("future_reason_x")).toBe("future_reason_x");
  });
});

describe("humanizePATState", () => {
  it.each([
    ["valid", "valid"],
    ["expiring_soon", "expiring soon"],
    ["expiring_imminent", "expires very soon"],
    ["invalid", "invalid"],
    ["unconfigured", "not configured"],
  ])("translates %s to %s", (input, want) => {
    expect(humanizePATState(input)).toBe(want);
  });

  it("strips underscores for unknown values rather than emitting raw enums", () => {
    // A future PAT state the SPA hasn't been updated for must not
    // surface as e.g. "rotation_failed" with the underscore.
    expect(humanizePATState("rotation_failed")).toBe("rotation failed");
  });
});
