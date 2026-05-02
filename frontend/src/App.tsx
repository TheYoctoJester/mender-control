import { Routes, Route, Navigate } from "react-router-dom";
import { LoginPage } from "./pages/LoginPage";
import { AppShell } from "./pages/AppShell";
import { EndUserShell } from "./pages/EndUserShell";
import { DeviceDetailPage } from "./pages/DeviceDetailPage";
import { DevicesPage } from "./pages/DevicesPage";
import { OverviewPage } from "./pages/OverviewPage";
import { UsersPage } from "./pages/UsersPage";
import { AuditPage } from "./pages/AuditPage";
import { SystemConfigPage } from "./pages/SystemConfigPage";
import { MenderBootstrapPage } from "./pages/MenderBootstrapPage";
import { MenderReleasesPage } from "./pages/MenderReleasesPage";
import { ListingsPage } from "./pages/ListingsPage";
import { ChannelsPage } from "./pages/ChannelsPage";
import { ChannelDetailPage } from "./pages/ChannelDetailPage";
import { OrganizationsPage } from "./pages/OrganizationsPage";
import { OrganizationDetailPage } from "./pages/OrganizationDetailPage";
import { DeploymentsPage } from "./pages/DeploymentsPage";
import { DeploymentDetailPage } from "./pages/DeploymentDetailPage";
import { MyDevicesPage } from "./pages/MyDevicesPage";
import { MyDeviceDetailPage } from "./pages/MyDeviceDetailPage";
import { MyListingsPage } from "./pages/MyListingsPage";
import { MyDeploymentsPage } from "./pages/MyDeploymentsPage";
import { MyAuditPage } from "./pages/MyAuditPage";
import { useAuth } from "./lib/auth/hooks";
import { roleHome } from "./lib/auth/routes";
import { useBrandedTitle } from "./lib/ui/useBrandedTitle";
import { useBrandTheme } from "./lib/ui/useBrandTheme";
import type { UserRole } from "./lib/api/types";

function RequireAuth({ children }: { children: React.ReactNode }) {
  const { user, status } = useAuth();
  if (status === "loading") {
    return <div className="flex h-screen items-center justify-center text-slate-400">Loading…</div>;
  }
  if (!user) {
    return <Navigate to="/login" replace />;
  }
  return <>{children}</>;
}

// RequireRole guards a route subtree against users whose role does
// not match. End users sent to /devices land at /me/devices instead
// of staring at a 403-decorated admin page.
function RequireRole({
  allow,
  children,
}: {
  allow: UserRole[];
  children: React.ReactNode;
}) {
  const { user } = useAuth();
  if (!user) {
    // RequireAuth runs above us; this is defensive.
    return <Navigate to="/login" replace />;
  }
  if (!allow.includes(user.role)) {
    return <Navigate to={roleHome(user.role)} replace />;
  }
  return <>{children}</>;
}

function RoleHomeRedirect() {
  const { user } = useAuth();
  return <Navigate to={roleHome(user?.role)} replace />;
}

export function App() {
  useBrandedTitle();
  useBrandTheme();
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />

      {/* Admin shell + admin-only pages. */}
      <Route
        path="/"
        element={
          <RequireAuth>
            <RequireRole allow={["platform_admin"]}>
              <AppShell />
            </RequireRole>
          </RequireAuth>
        }
      >
        <Route index element={<OverviewPage />} />
        <Route path="overview" element={<OverviewPage />} />
        <Route path="devices" element={<DevicesPage />} />
        <Route path="devices/:id" element={<DeviceDetailPage />} />
        <Route path="users" element={<UsersPage />} />
        <Route path="audit" element={<AuditPage />} />
        <Route path="system" element={<SystemConfigPage />} />
        <Route path="system/mender" element={<MenderBootstrapPage />} />
        <Route path="system/mender/releases" element={<MenderReleasesPage />} />
        <Route path="listings" element={<ListingsPage />} />
        <Route path="channels" element={<ChannelsPage />} />
        <Route path="channels/:id" element={<ChannelDetailPage />} />
        <Route path="organizations" element={<OrganizationsPage />} />
        <Route path="organizations/:id" element={<OrganizationDetailPage />} />
        <Route path="deployments" element={<DeploymentsPage />} />
        <Route path="deployments/:id" element={<DeploymentDetailPage mode="admin" />} />
      </Route>

      {/* End-user shell. Admins are also allowed in (the "View as
          end user" affordance) — RequireRole permits both roles. */}
      <Route
        path="/me"
        element={
          <RequireAuth>
            <RequireRole allow={["regular", "platform_admin"]}>
              <EndUserShell />
            </RequireRole>
          </RequireAuth>
        }
      >
        <Route index element={<Navigate to="/me/devices" replace />} />
        <Route path="devices" element={<MyDevicesPage />} />
        <Route path="devices/:id" element={<MyDeviceDetailPage />} />
        <Route path="listings" element={<MyListingsPage />} />
        <Route path="deployments" element={<MyDeploymentsPage />} />
        <Route path="deployments/:id" element={<DeploymentDetailPage mode="me" />} />
        <Route path="audit" element={<MyAuditPage />} />
      </Route>

      {/* Bare "/" and any other path — bounce to whichever home
          fits the user's role. RequireAuth gates first, so an
          anonymous visitor still ends up at /login. */}
      <Route
        path="/"
        element={
          <RequireAuth>
            <RoleHomeRedirect />
          </RequireAuth>
        }
      />
      <Route
        path="*"
        element={
          <RequireAuth>
            <RoleHomeRedirect />
          </RequireAuth>
        }
      />
    </Routes>
  );
}
