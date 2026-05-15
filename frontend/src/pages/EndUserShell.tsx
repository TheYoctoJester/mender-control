import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { useAuth } from "../lib/auth/hooks";
import { isAdminLike, roleHome } from "../lib/auth/routes";
import { BrandLogo } from "../lib/ui/Branding";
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

// End-user nav. The flat /me/listings view stays routable for
// deep-linking (e.g. from email or chat) but is dropped from the
// sidebar — most users couldn't tell the difference between
// "Releases" (channel-grouped) and "All releases" (flat) and it
// was a recurring "what's the difference?" question on demos.
// MyChannelsPage's empty-channel hint surfaces the alternative
// when relevant.
const sections = [
  {
    label: "Yours",
    items: [
      { to: "/me/dashboard", label: "Dashboard" },
      { to: "/me/devices", label: "Devices" },
      { to: "/me/channels", label: "Releases" },
      { to: "/me/audit", label: "Activity" },
      { to: "/me/deployments", label: "Deployments" },
    ],
  },
  {
    label: "Account",
    items: [{ to: "/me/profile", label: "Profile" }],
  },
];

export function EndUserShell() {
  const { user, adminOrganizationIDs, logout } = useAuth();
  const navigate = useNavigate();
  // An admin viewing /me is "previewing" the end-user portal —
  // both platform admins (whose data here is empty by design) and
  // org admins (who can also enter via "View as end user"). Pin
  // the back-to-admin link to each role's home so the affordance
  // doesn't drop org admins onto a redirect.
  const access = { role: user?.role, adminOrganizationIDs };
  const isAdminPreview = isAdminLike(access);
  const adminHome = roleHome(access);

  async function onLogout() {
    await logout();
    navigate("/login", { replace: true });
  }

  return (
    <div className="flex h-screen flex-col overflow-hidden">
      <ImpersonationBanner />
      <div className="flex flex-1 min-h-0">
        {/* Desktop sidebar — same shape as the admin shell. */}
        <aside className="hidden w-64 shrink-0 flex-col border-r border-slate-200 bg-white md:flex dark:border-slate-800 dark:bg-slate-900">
          <div className="border-b border-slate-200 px-4 py-4 dark:border-slate-800">
            <BrandLogo />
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
                      <SidebarLink to={item.to}>{item.label}</SidebarLink>
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </nav>
          <div className="border-t border-slate-200 p-3 dark:border-slate-800">
            <UserMenu
              email={user?.email}
              isAdminPreview={isAdminPreview}
              onBackToAdmin={() => navigate(adminHome)}
              onLogout={() => void onLogout()}
            />
          </div>
        </aside>

        {/* Main column. Mobile gets a top bar with brand + dropdown
            above a flat wrapping nav strip — same fallback as the
            admin shell's md- breakpoint. */}
        <div className="flex flex-1 flex-col min-h-0 overflow-y-auto">
          <header className="flex items-center justify-between gap-4 border-b border-slate-200 bg-white px-4 py-3 md:hidden dark:border-slate-800 dark:bg-slate-900">
            <BrandLogo />
            <UserMenu
              email={user?.email}
              isAdminPreview={isAdminPreview}
              onBackToAdmin={() => navigate(adminHome)}
              onLogout={() => void onLogout()}
            />
          </header>
          <nav className="flex flex-wrap gap-1 border-b border-slate-200 bg-white px-4 py-2 md:hidden dark:border-slate-800 dark:bg-slate-900">
            {sections.flatMap((s) =>
              s.items.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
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
          {isAdminPreview ? (
            <div className="border-b border-amber-300 bg-amber-50 px-4 py-2 text-xs text-amber-900 dark:border-amber-900 dark:bg-amber-950 dark:text-amber-100">
              You're viewing the end-user portal as an admin. The data shown is scoped to{" "}
              <em>your</em> subscriptions and ownerships. To preview a specific end user,
              use <strong>Impersonate user</strong> from the admin header dropdown.
            </div>
          ) : null}
          <main className="mx-auto w-full max-w-6xl flex-1 p-4">
            <Outlet />
          </main>
        </div>
      </div>
    </div>
  );
}

function SidebarLink({ to, children }: { to: string; children: React.ReactNode }) {
  return (
    <NavLink
      to={to}
      className={({ isActive }) =>
        cn(
          "block rounded-md px-3 py-2 text-sm",
          isActive
            ? "bg-brand text-brand-fg"
            : "text-slate-700 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800",
        )
      }
    >
      {children}
    </NavLink>
  );
}

function UserMenu({
  email,
  isAdminPreview,
  onBackToAdmin,
  onLogout,
}: {
  email: string | undefined;
  isAdminPreview: boolean;
  onBackToAdmin: () => void;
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
        {isAdminPreview ? (
          <>
            <MenuItem onSelect={onBackToAdmin}>Back to admin</MenuItem>
            <MenuSeparator />
          </>
        ) : null}
        <ThemeMenuItems />
        <MenuSeparator />
        <MenuItem destructive onSelect={onLogout}>
          Sign out
        </MenuItem>
      </MenuContent>
    </Menu>
  );
}
