import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { useAuth } from "../lib/auth/hooks";
import { BrandLogo } from "../lib/ui/Branding";
import { Button } from "../lib/ui/Button";
import { ImpersonationBanner } from "../lib/ui/ImpersonationBanner";
import { cn } from "../lib/ui/cn";

const nav = [
  { to: "/me/devices", label: "Devices" },
  { to: "/me/catalog", label: "Releases" },
  { to: "/me/deployments", label: "Deployments" },
];

export function EndUserShell() {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const isAdminPreview = user?.role === "customer_admin";

  async function onLogout() {
    await logout();
    navigate("/login", { replace: true });
  }

  return (
    <div className="flex min-h-screen flex-col">
      <ImpersonationBanner />
      <header className="border-b border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-900">
        <div className="mx-auto flex max-w-6xl items-center justify-between gap-4 px-4 py-3">
          <div className="flex items-center gap-6">
            <BrandLogo />
            <nav className="flex items-center gap-1">
              {nav.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  className={({ isActive }) =>
                    cn(
                      "rounded-md px-3 py-1.5 text-sm",
                      isActive
                        ? "bg-brand text-brand-fg"
                        : "text-slate-700 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800",
                    )
                  }
                >
                  {item.label}
                </NavLink>
              ))}
            </nav>
          </div>
          <div className="flex items-center gap-3">
            <span className="hidden text-xs text-slate-500 sm:inline dark:text-slate-400">
              {user?.email}
            </span>
            {isAdminPreview ? (
              <Button variant="secondary" size="sm" onClick={() => navigate("/devices")}>
                Back to admin
              </Button>
            ) : null}
            <Button variant="secondary" size="sm" onClick={onLogout}>
              Sign out
            </Button>
          </div>
        </div>
      </header>
      {isAdminPreview ? (
        <div className="border-b border-amber-300 bg-amber-50 px-4 py-2 text-xs text-amber-900 dark:border-amber-900 dark:bg-amber-950 dark:text-amber-100">
          You're viewing the end-user portal as an admin. The data shown is scoped to{" "}
          <em>your</em> ownerships. To preview a specific end user, use{" "}
          <strong>Impersonate user</strong> from the header dropdown.
        </div>
      ) : null}
      <main className="mx-auto w-full max-w-6xl flex-1 p-4">
        <Outlet />
      </main>
    </div>
  );
}
