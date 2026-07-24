import { Routes, Route, Navigate } from "react-router-dom";
import { LoginPage } from "./pages/LoginPage";
import { AcceptInvitePage } from "./pages/AcceptInvitePage";
import { AppShell } from "./pages/AppShell";
import { EndUserShell } from "./pages/EndUserShell";
import { DeviceDetailPage } from "./pages/DeviceDetailPage";
import { DashboardPage } from "./pages/DashboardPage";
import { DevicesPage } from "./pages/DevicesPage";
import { MyDashboardPage } from "./pages/MyDashboardPage";
import { OverviewPage } from "./pages/OverviewPage";
import { UsersPage } from "./pages/UsersPage";
import { UserDetailPage } from "./pages/UserDetailPage";
import { AuditPage } from "./pages/AuditPage";
import { SystemConfigPage } from "./pages/SystemConfigPage";
import { MenderBootstrapPage } from "./pages/MenderBootstrapPage";
import { MenderReleasesPage } from "./pages/MenderReleasesPage";
import { ListingsPage } from "./pages/ListingsPage";
import { ListingDetailPage } from "./pages/ListingDetailPage";
import { ChannelsPage } from "./pages/ChannelsPage";
import { ChannelDetailPage } from "./pages/ChannelDetailPage";
import { OrganizationsPage } from "./pages/OrganizationsPage";
import { OrganizationDetailPage } from "./pages/OrganizationDetailPage";
import { GroupsPage } from "./pages/GroupsPage";
import { GroupDetailPage } from "./pages/GroupDetailPage";
import { InboxPage } from "./pages/InboxPage";
import { DeploymentsPage } from "./pages/DeploymentsPage";
import { DeploymentDetailPage } from "./pages/DeploymentDetailPage";
import { MyDevicesPage } from "./pages/MyDevicesPage";
import { MyDeviceDetailPage } from "./pages/MyDeviceDetailPage";
import { MyChannelsPage } from "./pages/MyChannelsPage";
import { MyListingsPage } from "./pages/MyListingsPage";
import { MyListingDetailPage } from "./pages/MyListingDetailPage";
import { MyDeploymentsPage } from "./pages/MyDeploymentsPage";
import { MyAuditPage } from "./pages/MyAuditPage";
import { MyProfilePage } from "./pages/MyProfilePage";
import { useAuth } from "./lib/auth/hooks";
import { isAdminLike, roleHome } from "./lib/auth/routes";
import { useBrandedTitle } from "./lib/ui/useBrandedTitle";
import { useBrandTheme } from "./lib/ui/useBrandTheme";
import { useEffect } from "react";
import { installThemeSync } from "./lib/ui/theme";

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

// RequireAdminLike gates the admin shell on platform admin OR
// org-admin status. Plain regular users with no admin orgs are
// bounced to their /me/devices home rather than staring at a 403-
// decorated admin page.
function RequireAdminLike({ children }: { children: React.ReactNode }) {
  const { user, adminOrganizationIDs } = useAuth();
  if (!user) {
    return <Navigate to="/login" replace />;
  }
  const access = { role: user.role, adminOrganizationIDs };
  if (!isAdminLike(access)) {
    return <Navigate to={roleHome(access)} replace />;
  }
  return <>{children}</>;
}

// RequireAuthAny gates the end-user shell on any authenticated
// user. Admin-like callers can also visit /me/* (the "View as end
// user" affordance); only the unauthenticated case is bounced.
function RequireAuthAny({ children }: { children: React.ReactNode }) {
  const { user } = useAuth();
  if (!user) {
    return <Navigate to="/login" replace />;
  }
  return <>{children}</>;
}

function RoleHomeRedirect() {
  const { user, adminOrganizationIDs } = useAuth();
  if (!user) return <Navigate to="/login" replace />;
  return <Navigate to={roleHome({ role: user.role, adminOrganizationIDs })} replace />;
}

export function App() {
  useBrandedTitle();
  useBrandTheme();
  // Subscribe to OS prefers-color-scheme changes so an "Auto"
  // override repaints when the system flips. Idempotent.
  useEffect(() => installThemeSync(), []);
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      {/* Public, token-authenticated invitation acceptance. */}
      <Route path="/invite/:token" element={<AcceptInvitePage />} />

      {/* Admin shell + admin-only pages. */}
      <Route
        path="/"
        element={
          <RequireAuth>
            <RequireAdminLike>
              <AppShell />
            </RequireAdminLike>
          </RequireAuth>
        }
      >
        <Route index element={<OverviewPage />} />
        <Route path="overview" element={<OverviewPage />} />
        <Route path="dashboard" element={<DashboardPage />} />
        <Route path="devices" element={<DevicesPage />} />
        <Route path="devices/:id" element={<DeviceDetailPage />} />
        <Route path="users" element={<UsersPage />} />
        <Route path="users/:id" element={<UserDetailPage />} />
        <Route path="audit" element={<AuditPage />} />
        <Route path="system" element={<SystemConfigPage />} />
        <Route path="system/mender" element={<MenderBootstrapPage />} />
        <Route path="system/mender/releases" element={<MenderReleasesPage />} />
        <Route path="listings" element={<ListingsPage />} />
        <Route path="listings/:id" element={<ListingDetailPage />} />
        <Route path="channels" element={<ChannelsPage />} />
        <Route path="channels/:id" element={<ChannelDetailPage />} />
        <Route path="organizations" element={<OrganizationsPage />} />
        <Route path="organizations/:id" element={<OrganizationDetailPage />} />
        <Route path="groups" element={<GroupsPage />} />
        <Route path="groups/:id" element={<GroupDetailPage />} />
        <Route path="inbox" element={<InboxPage />} />
        <Route path="deployments" element={<DeploymentsPage />} />
        <Route path="deployments/:id" element={<DeploymentDetailPage mode="admin" />} />
      </Route>

      {/* End-user shell. Admins (platform or org) are also allowed
          in via the "View as end user" affordance. */}
      <Route
        path="/me"
        element={
          <RequireAuth>
            <RequireAuthAny>
              <EndUserShell />
            </RequireAuthAny>
          </RequireAuth>
        }
      >
        <Route index element={<Navigate to="/me/dashboard" replace />} />
        <Route path="dashboard" element={<MyDashboardPage />} />
        <Route path="devices" element={<MyDevicesPage />} />
        <Route path="devices/:id" element={<MyDeviceDetailPage />} />
        <Route path="listings" element={<MyListingsPage />} />
        <Route path="listings/:id" element={<MyListingDetailPage />} />
        <Route path="channels" element={<MyChannelsPage />} />
        <Route path="deployments" element={<MyDeploymentsPage />} />
        <Route path="deployments/:id" element={<DeploymentDetailPage mode="me" />} />
        <Route path="audit" element={<MyAuditPage />} />
        <Route path="profile" element={<MyProfilePage />} />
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
