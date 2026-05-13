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

// humanizeAuditSubject maps an audit row's subject_type into a
// label fit for end-user surfaces. The wire form persists slice-6
// "catalog_entry" alongside the slice-8.1 "listing" rename
// (audit rows are append-only — see internal/domain/audit/model.go);
// the SPA collapses both to "listing" so users don't see the
// implementation history. Unknown values pass through verbatim.
export function humanizeAuditSubject(type: string): string {
  switch (type) {
    case "user":
      return "user";
    case "device":
      return "device";
    case "deployment":
      return "deployment";
    case "catalog_entry":
    case "listing":
      return "listing";
    case "channel":
      return "channel";
    case "organization":
      return "organization";
    case "pat":
      return "Mender connection";
    case "system":
      return "system config";
    default:
      return type;
  }
}

// humanizeAuditAction maps an audit action code (e.g. "user.login_failed")
// into a human-readable label. The vocabulary lives in
// internal/domain/audit/model.go; keep the most common ones
// explicit so end-user copy stays readable, and fall back to a
// title-cased form for the long tail and any future codes the
// SPA hasn't been updated for.
export function humanizeAuditAction(action: string): string {
  switch (action) {
    case "user.login":
      return "Signed in";
    case "user.login_failed":
      return "Failed sign-in attempt";
    case "user.logout":
      return "Signed out";
    case "user.create":
      return "User created";
    case "user.update":
      return "User updated";
    case "user.disable":
      return "User disabled";
    case "user.enable":
      return "User enabled";
    case "user.password_reset":
      return "Password reset";
    case "claim.create":
      return "Device claim submitted";
    case "claim.cancel":
      return "Device claim cancelled";
    case "claim.accept":
      return "Device claim accepted";
    case "claim.reject":
      return "Device claim rejected";
    case "claim.auto_reject":
      return "Device claim auto-rejected";
    case "claim.key_regenerate":
      return "Device claim key regenerated";
    case "ownership.assign":
      return "Device assigned";
    case "ownership.unassign":
      return "Device unassigned";
    case "ownership.reassign":
      return "Device reassigned";
    case "deployment.create":
      return "Deployment started";
    case "deployment.abort":
      return "Deployment aborted";
    case "device.event_received":
      return "Device event received";
    case "listing.artifact_download":
      return "Artifact downloaded";
    case "listing.create":
      return "Listing created";
    case "listing.update":
      return "Listing updated";
    case "listing.delete":
      return "Listing deleted";
    case "channel.create":
      return "Channel created";
    case "channel.update":
      return "Channel updated";
    case "channel.delete":
      return "Channel deleted";
    case "channel.listing.attach":
      return "Listing attached to channel";
    case "channel.listing.detach":
      return "Listing detached from channel";
    case "channel.subscriber.add":
      return "Subscribed to channel";
    case "channel.subscriber.remove":
      return "Unsubscribed from channel";
    case "channel.org_subscriber.add":
      return "Organization subscribed to channel";
    case "channel.org_subscriber.remove":
      return "Organization unsubscribed from channel";
    case "organization.create":
      return "Organization created";
    case "organization.update":
      return "Organization updated";
    case "organization.delete":
      return "Organization deleted";
    case "organization.member.add":
      return "Added to organization";
    case "organization.member.remove":
      return "Removed from organization";
    case "organization.member.role_change":
      return "Organization role changed";
    case "system.config_change":
      return "System config changed";
    case "pat.configure":
      return "Mender connection configured";
    case "impersonation.start":
      return "Impersonation started";
    case "impersonation.stop":
      return "Impersonation stopped";
    default: {
      // Generic fallback: drop the dotted prefix and replace
      // underscores with spaces, capitalising the first letter.
      // Keeps a future "foo.bar_baz_qux" readable as "Bar baz qux"
      // until someone adds it explicitly above.
      const tail = action.includes(".") ? action.slice(action.indexOf(".") + 1) : action;
      const prose = tail.replace(/_/g, " ");
      return prose ? prose.charAt(0).toUpperCase() + prose.slice(1) : action;
    }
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
