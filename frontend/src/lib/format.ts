// Centralised timestamp formatting. Every user-visible timestamp
// renders as "YYYY-MM-DD HH:MM:SS" in the browser's local timezone,
// 24-hour clock, no AM/PM, no locale-dependent ordering.
//
// We use the sv-SE locale because its default DateTimeFormat output
// matches the desired layout almost verbatim ("2026-05-01 08:59:23"),
// which keeps this helper free of manual zero-padding.

const tsFormatter = new Intl.DateTimeFormat("sv-SE", {
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hour12: false,
});

const dateFormatter = new Intl.DateTimeFormat("sv-SE", {
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
});

// Falls back to "—" on invalid input so callers do not need to gate
// every use site behind a null check; bad timestamps simply render as
// the standard placeholder.
export function formatTimestamp(input: string | Date | null | undefined): string {
  if (input === null || input === undefined || input === "") return "—";
  const d = typeof input === "string" ? new Date(input) : input;
  if (Number.isNaN(d.getTime())) return "—";
  return tsFormatter.format(d);
}

export function formatDate(input: string | Date | null | undefined): string {
  if (input === null || input === undefined || input === "") return "—";
  const d = typeof input === "string" ? new Date(input) : input;
  if (Number.isNaN(d.getTime())) return "—";
  return dateFormatter.format(d);
}

// humanizeAutoRejectReason maps the AutoRejectReason enum strings
// emitted by the slice-12 cascade triggers (kept in sync with
// internal/domain/claim/model.go) into user-facing prose. Anything
// unrecognised falls through verbatim — defensive against a future
// reason value the SPA hasn't been updated to know about.
export function humanizeAutoRejectReason(reason: string): string {
  switch (reason) {
    case "device_assigned":
      return "An admin assigned the device to another user directly.";
    case "device_moved":
      return "The device was reassigned to a different organization.";
    case "member_removed":
      return "You were removed from the organization the device belongs to.";
    case "sibling_accepted":
      return "Another user's claim on this device was accepted first.";
    default:
      return reason;
  }
}
