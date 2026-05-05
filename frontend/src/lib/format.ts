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
    case "claimant_disabled":
      return "Your account was disabled, so the claim was withdrawn.";
    default:
      return reason;
  }
}

// humanizeUserRole maps the UserRole enum into a label safe for
// table cells, pills, and sentences. The raw enum values
// ("platform_admin", "regular") are internal vocabulary; users
// should read "Platform admin" / "Regular".
export function humanizeUserRole(role: string): string {
  switch (role) {
    case "platform_admin":
      return "Platform admin";
    case "regular":
      return "Regular";
    default:
      return role;
  }
}

// humanizeUserStatus maps the UserStatus enum to capitalised words.
// Mirrors humanizeUserRole; both exist so labels can be touched up
// in one place if the underlying enum ever expands.
export function humanizeUserStatus(status: string): string {
  switch (status) {
    case "active":
      return "Active";
    case "disabled":
      return "Disabled";
    default:
      return status;
  }
}

// humanizeOrgMemberRole maps the per-organization role enum
// (admin/member) into capitalised labels.
export function humanizeOrgMemberRole(role: string): string {
  switch (role) {
    case "admin":
      return "Admin";
    case "member":
      return "Member";
    default:
      return role;
  }
}

// humanizePATState renders the wire enum used by
// /api/v1/system/config's mender.pat_state field. The
// "expiring_imminent" value reads ungrammatically as "expiring
// imminent" if naively underscore-stripped; this hand-maps the
// known values and falls back to a stripped form for anything
// new the SPA hasn't been updated for.
export function humanizePATState(state: string): string {
  switch (state) {
    case "valid":
      return "valid";
    case "expiring_soon":
      return "expiring soon";
    case "expiring_imminent":
      return "expires very soon";
    case "invalid":
      return "invalid";
    case "unconfigured":
      return "not configured";
    default:
      return state.replace(/_/g, " ");
  }
}
