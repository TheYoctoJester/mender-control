import { useEffect, useMemo, useState } from "react";
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { useAuth } from "../lib/auth/hooks";
import { useListUsers } from "../lib/queries/users";
import { roleHome } from "../lib/auth/routes";
import { BrandLogo } from "../lib/ui/Branding";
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
import { cn } from "../lib/ui/cn";
import { ApiError } from "../lib/api/client";

const nav = [
  { to: "/devices", label: "Devices" },
  { to: "/users", label: "Users" },
  { to: "/catalog", label: "Catalog" },
  { to: "/deployments", label: "Deployments" },
  { to: "/audit", label: "Audit log" },
  { to: "/system", label: "System config" },
  { to: "/system/mender", label: "Mender bootstrap" },
  { to: "/system/mender/releases", label: "Mender releases" },
];

export function AppShell() {
  const { user, logout, impersonate } = useAuth();
  const navigate = useNavigate();
  const [impersonateOpen, setImpersonateOpen] = useState(false);

  async function onLogout() {
    await logout();
    navigate("/login", { replace: true });
  }

  async function onImpersonate(userID: string) {
    const acted = await impersonate(userID);
    setImpersonateOpen(false);
    navigate(roleHome(acted.role), { replace: true });
  }

  return (
    <div className="flex min-h-screen flex-col">
      <ImpersonationBanner />
      <header className="border-b border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-900">
        <div className="mx-auto flex max-w-6xl items-center justify-between gap-4 px-4 py-3">
          <div className="flex items-center gap-6">
            <BrandLogo />
            <nav className="hidden items-center gap-1 md:flex">
              {nav.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.to === "/system"}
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
            <Menu>
              <MenuTrigger asChild>
                <button
                  type="button"
                  className="flex items-center gap-1 rounded-md px-2 py-1 text-xs text-slate-600 hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-500 dark:text-slate-300 dark:hover:bg-slate-800"
                >
                  <span className="max-w-[14rem] truncate">{user?.email}</span>
                  <span aria-hidden className="text-slate-400">
                    ▾
                  </span>
                </button>
              </MenuTrigger>
              <MenuContent>
                <MenuLabel>Signed in</MenuLabel>
                <MenuItem onSelect={() => navigate("/me/devices")}>
                  View as end user
                </MenuItem>
                <MenuItem onSelect={() => setImpersonateOpen(true)}>
                  Impersonate user…
                </MenuItem>
                <MenuSeparator />
                <MenuItem destructive onSelect={() => void onLogout()}>
                  Sign out
                </MenuItem>
              </MenuContent>
            </Menu>
          </div>
        </div>
        <nav className="mx-auto flex max-w-6xl flex-wrap gap-1 px-4 pb-2 md:hidden">
          {nav.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.to === "/system"}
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
          ))}
        </nav>
      </header>
      <main className="mx-auto w-full max-w-6xl flex-1 p-4">
        <Outlet />
      </main>
      <ImpersonateDialog
        open={impersonateOpen}
        onClose={() => setImpersonateOpen(false)}
        onSelect={onImpersonate}
      />
    </div>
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
  const users = useListUsers({ role: "end_user", page_size: 200 });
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
