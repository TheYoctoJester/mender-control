import { useCallback, useEffect, useMemo, useState } from "react";
import { NavLink, Navigate, Outlet, useLocation, useNavigate } from "react-router-dom";
import { useAuth } from "../lib/auth/hooks";
import { useCurrentOrg } from "../lib/org/context";
import { useInboxSummary } from "../lib/queries/inbox";
import { useListUsers } from "../lib/queries/users";
import { isAccessible, roleHome } from "../lib/auth/routes";
import { Cap } from "../lib/auth/capabilities";
import { BrandLogo } from "../lib/ui/Branding";
import { OrgSwitcher } from "./OrgSwitcher";
import { Button } from "../lib/ui/Button";
import { Dialog } from "../lib/ui/Dialog";
import { Field, Select } from "../lib/ui/Input";
import { ImpersonationBanner } from "../lib/ui/ImpersonationBanner";
import {
  Menu,
  MenuContent,
  MenuItem,
  MenuLabel,
  MenuSeparator,
  MenuTrigger,
} from "../lib/ui/Menu";
import { ThemeMenuItems } from "../lib/ui/ThemeMenuItems";
import { cn } from "../lib/ui/cn";
import { ApiError } from "../lib/api/client";

// Admin nav grouped by user task. The sidebar renders sections in
// order; the mobile top-bar flattens them into one wrapping list.
//
// badgeKey signals to the SidebarLink that this entry should
// display a numeric badge sourced from the auth/inbox queries.
// Today only "inbox" is wired; the type widens trivially when we
// add more.
type NavItem = {
  to: string;
  label: string;
  end?: boolean;
  badgeKey?: "inbox";
};
type NavSection = { label: string; items: NavItem[] };

// Platform-admin nav: full system view.
const platformAdminSections: NavSection[] = [
  {
    label: "Fleet",
    items: [
      { to: "/overview", label: "Overview" },
      { to: "/inbox", label: "Inbox", badgeKey: "inbox" },
      { to: "/devices", label: "Devices" },
      { to: "/users", label: "Users" },
      { to: "/organizations", label: "Organizations" },
      { to: "/groups", label: "Groups" },
      { to: "/audit", label: "Audit log" },
    ],
  },
  {
    label: "Releases",
    items: [
      { to: "/channels", label: "Channels" },
      { to: "/listings", label: "Listings" },
      { to: "/system/mender/releases", label: "Mender releases" },
      { to: "/deployments", label: "Deployments" },
    ],
  },
  {
    label: "System",
    items: [
      { to: "/system", label: "System config", end: true },
      { to: "/system/mender", label: "Mender bootstrap", end: true },
    ],
  },
];

// buildSections assembles the sidebar from the caller's capabilities.
// Platform admins get the full system view; everyone else gets a Fleet
// section whose entries appear only for the capabilities `has` reports.
// When the header org switcher has a specific org selected, `has` is
// scoped to that org so the shell reflects what the caller can do
// *there* (e.g. an auditor viewing an audit-only org sees Audit but not
// Devices); with "All organizations" selected it's the union across all
// their orgs. Fails closed to [] when nothing applies.
function buildSections(role: string | undefined, has: (cap: string) => boolean): NavSection[] {
  if (role === "platform_admin") return platformAdminSections;
  const items: NavItem[] = [{ to: "/dashboard", label: "Dashboard" }];
  if (has(Cap.ClaimReview)) items.push({ to: "/inbox", label: "Inbox", badgeKey: "inbox" });
  if (has(Cap.DeviceRead)) items.push({ to: "/devices", label: "Devices" });
  if (has(Cap.GroupRead)) items.push({ to: "/groups", label: "Groups" });
  if (has(Cap.DeploymentRead)) items.push({ to: "/deployments", label: "Deployments" });
  if (has(Cap.AuditRead)) items.push({ to: "/audit", label: "Audit log" });
  // org:read is held by every org role, so this surfaces for anyone who
  // belongs to an org; the list page scopes to the caller's orgs.
  if (has(Cap.OrgRead)) items.push({ to: "/organizations", label: "Organizations" });
  return items.length ? [{ label: "Fleet", items }] : [];
}

export function AppShell() {
  const { user, can, orgCapabilities, logout, impersonate } = useAuth();
  const { currentOrgID } = useCurrentOrg();
  const navigate = useNavigate();
  const location = useLocation();
  const [impersonateOpen, setImpersonateOpen] = useState(false);

  // Nav reflects the selected org when the switcher names one, else the
  // union across all the caller's orgs ("All organizations").
  const has = useCallback(
    (cap: string) => (currentOrgID ? can(cap, currentOrgID) : can(cap)),
    [can, currentOrgID],
  );
  const sections = useMemo(() => buildSections(user?.role, has), [user?.role, has]);

  // Inbox badge counter — polls every 30s. Drives the small
  // amber pill on the Inbox sidebar entry. Backed by a separate
  // summary endpoint so the polling is cheap.
  const inbox = useInboxSummary();
  const badgeFor = (key: NavItem["badgeKey"]): number | undefined => {
    if (key === "inbox") return inbox.data?.pending_claims_count;
    return undefined;
  };

  // Path guard: an admin-like caller (operator, org admin) reaches the
  // shell but must not open a page their capabilities don't cover — an
  // operator hitting /users, say. Bounce those to the role-correct home
  // instead of rendering a 403-decorated page. Platform admins clear
  // every check; RequireAdminLike already handled the plain-regular case.
  // Kept below every hook call so the early return can't skip a hook.
  const access = { role: user?.role, orgCapabilities };
  const guardHome = roleHome(access);
  if (user && !isAccessible(location.pathname, access) && location.pathname !== guardHome) {
    return <Navigate to={guardHome} replace />;
  }

  async function onLogout() {
    await logout();
    navigate("/login", { replace: true });
  }

  async function onImpersonate(userID: string) {
    const acted = await impersonate(userID);
    setImpersonateOpen(false);
    navigate(
      roleHome({
        role: acted.user.role,
        orgCapabilities: acted.orgCapabilities,
      }),
      { replace: true },
    );
  }

  return (
    <div className="flex h-dvh flex-col overflow-hidden">
      <ImpersonationBanner />
      <div className="flex flex-1 min-h-0">
        {/* Desktop sidebar. Hidden on small viewports; the top bar
            below carries a flat nav strip in its place. */}
        <aside className="hidden w-64 shrink-0 flex-col border-r border-slate-200 bg-white md:flex dark:border-slate-800 dark:bg-slate-900">
          <div className="border-b border-slate-200 px-4 py-4 dark:border-slate-800">
            <BrandLogo />
            <div className="mt-3">
              <OrgSwitcher />
            </div>
          </div>
          <nav className="flex-1 overflow-y-auto px-3 py-4">
            {sections.map((section) => (
              <div key={section.label} className="mb-4">
                <div className="px-2 pb-1 text-[0.65rem] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400">
                  {section.label}
                </div>
                <ul className="flex flex-col gap-0.5">
                  {section.items.map((item) => (
                    <li key={item.to}>
                      <SidebarLink
                        to={item.to}
                        end={item.end}
                        badgeCount={badgeFor(item.badgeKey)}
                      >
                        {item.label}
                      </SidebarLink>
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </nav>
          <div className="border-t border-slate-200 p-3 dark:border-slate-800">
            <UserMenu
              email={user?.email}
              onViewAsEndUser={() => navigate("/me/devices")}
              onImpersonate={() => setImpersonateOpen(true)}
              onLogout={() => void onLogout()}
            />
          </div>
        </aside>

        {/* Main column. On mobile the sidebar collapses into a top
            strip with brand + user dropdown above a flat nav. */}
        <div className="flex flex-1 flex-col min-h-0 overflow-y-auto">
          <header className="flex items-center justify-between gap-4 border-b border-slate-200 bg-white px-4 py-3 md:hidden dark:border-slate-800 dark:bg-slate-900">
            <BrandLogo />
            <OrgSwitcher />
            <UserMenu
              email={user?.email}
              onViewAsEndUser={() => navigate("/me/devices")}
              onImpersonate={() => setImpersonateOpen(true)}
              onLogout={() => void onLogout()}
            />
          </header>
          <nav className="flex flex-wrap gap-1 border-b border-slate-200 bg-white px-4 py-2 md:hidden dark:border-slate-800 dark:bg-slate-900">
            {sections.flatMap((s) =>
              s.items.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  className={({ isActive }) =>
                    cn(
                      "rounded-md px-2 py-1 text-xs",
                      isActive
                        ? "bg-brand text-brand-fg"
                        : "text-slate-700 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800",
                    )
                  }
                >
                  {item.label}
                </NavLink>
              )),
            )}
          </nav>
          <main className="mx-auto w-full max-w-6xl flex-1 p-4">
            <Outlet />
          </main>
        </div>
      </div>
      <ImpersonateDialog
        open={impersonateOpen}
        onClose={() => setImpersonateOpen(false)}
        onSelect={onImpersonate}
      />
    </div>
  );
}

function SidebarLink({
  to,
  end,
  children,
  badgeCount,
}: {
  to: string;
  end?: boolean;
  children: React.ReactNode;
  badgeCount?: number;
}) {
  return (
    <NavLink
      to={to}
      end={end}
      className={({ isActive }) =>
        cn(
          "flex items-center justify-between rounded-md px-3 py-2 text-sm",
          isActive
            ? "bg-brand text-brand-fg"
            : "text-slate-700 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800",
        )
      }
    >
      <span>{children}</span>
      {badgeCount && badgeCount > 0 ? (
        <span className="ml-2 inline-flex min-w-[1.25rem] items-center justify-center rounded-full bg-amber-500 px-1.5 py-0.5 text-[0.65rem] font-semibold text-white">
          {badgeCount > 99 ? "99+" : badgeCount}
        </span>
      ) : null}
    </NavLink>
  );
}

function UserMenu({
  email,
  onViewAsEndUser,
  onImpersonate,
  onLogout,
}: {
  email: string | undefined;
  onViewAsEndUser: () => void;
  onImpersonate: () => void;
  onLogout: () => void;
}) {
  return (
    <Menu>
      <MenuTrigger asChild>
        <button
          type="button"
          className="flex w-full items-center justify-between gap-1 rounded-md px-2 py-1.5 text-xs text-slate-600 hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-500 dark:text-slate-300 dark:hover:bg-slate-800"
        >
          <span className="truncate">{email}</span>
          <span aria-hidden className="shrink-0 text-slate-400">
            ▾
          </span>
        </button>
      </MenuTrigger>
      <MenuContent>
        <MenuLabel>Signed in</MenuLabel>
        <MenuItem onSelect={onViewAsEndUser}>View as end user</MenuItem>
        <MenuItem onSelect={onImpersonate}>Impersonate user…</MenuItem>
        <MenuSeparator />
        <ThemeMenuItems />
        <MenuSeparator />
        <MenuItem destructive onSelect={onLogout}>
          Sign out
        </MenuItem>
      </MenuContent>
    </Menu>
  );
}

function ImpersonateDialog({
  open,
  onClose,
  onSelect,
}: {
  open: boolean;
  onClose: () => void;
  onSelect: (userID: string) => Promise<void>;
}) {
  const users = useListUsers({ role: "regular", page_size: 200 });
  const [selected, setSelected] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Reset form state when the dialog reopens.
  useEffect(() => {
    if (open) {
      setSelected("");
      setError(null);
    }
  }, [open]);

  const options = useMemo(() => users.data?.items ?? [], [users.data?.items]);

  async function onSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!selected) {
      setError("Pick an end user.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await onSelect(selected);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not impersonate.");
      } else {
        setError("Could not impersonate. Network error?");
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="Impersonate user"
      description="Act as the chosen end user. Every API call thereafter behaves as if they had logged in directly. Use the banner at the top of the page to stop."
    >
      <form className="flex flex-col gap-3" onSubmit={onSubmit} noValidate>
        <Field label="End user" htmlFor="im-user">
          <Select id="im-user" value={selected} onChange={(e) => setSelected(e.target.value)}>
            <option value="">Select an end user…</option>
            {options.map((u) => (
              <option key={u.id} value={u.id}>
                {u.email} — {u.display_name}
              </option>
            ))}
          </Select>
        </Field>
        {error ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={busy || !options.length}>
            {busy ? "Starting…" : "Start impersonating"}
          </Button>
        </div>
        {!options.length && !users.isLoading ? (
          <p className="text-xs text-slate-500 dark:text-slate-400">
            No end users yet. Create one on the Users page first.
          </p>
        ) : null}
      </form>
    </Dialog>
  );
}
