import { Navigate, Outlet, createBrowserRouter, redirect, useLocation, useParams } from "react-router";
import { AppShell } from "@/components/shell/app-shell";
import { getSession, requiresLogin } from "@/lib/auth";
import { FleetOverviewPage } from "@/pages/fleet-overview";
import { DeviceDashboardPage } from "@/pages/device-dashboard";
import { DeviceMetricsPage } from "@/pages/device-metrics";
import { DeviceLogsPage } from "@/pages/device-logs";
import { DeviceDockerPage } from "@/pages/device-docker";
import { DeviceServicesPage } from "@/pages/device-services";
import { DeviceOsPage } from "@/pages/device-os";
import { DeviceUpdatesPage } from "@/pages/device-updates";
import { DeviceLinksPage } from "@/pages/device-links";
import { DeviceDiagnosticsPage } from "@/pages/device-diagnostics";
import { DeviceSettingsPage } from "@/pages/device-settings";
import { FleetAlertsPage, FleetSettingsPage, FleetUpdatesPage } from "@/pages/fleet-pages";
import { EnrollTotpPage, LoginPage } from "@/pages/auth-pages";
import { NotFoundPage } from "@/pages/not-found";

/** Gate in one place: flipping GATING_ENABLED in lib/auth.ts turns it on without touching pages. */
function guard({ request }: { request: Request }) {
  if (requiresLogin(getSession())) {
    const u = new URL(request.url);
    throw redirect(`/login?next=${encodeURIComponent(u.pathname + u.search)}`);
  }
  return null;
}

const ToDashboard = () => <Navigate to="dashboard" replace />;
const LegacyDevice = () => {
  const { deviceId } = useParams();
  const { search } = useLocation();
  return <Navigate to={`/d/${deviceId}/dashboard${search}`} replace />;
};

export const router = createBrowserRouter([
  { path: "/login", element: <LoginPage /> },
  { path: "/enroll-totp", element: <EnrollTotpPage /> },
  {
    loader: guard,
    element: <AppShell />,
    children: [
      { index: true, element: <FleetOverviewPage /> },
      {
        path: "d/:deviceId",
        element: <Outlet />,
        children: [
          { index: true, element: <ToDashboard /> },
          { path: "dashboard", element: <DeviceDashboardPage /> },
          { path: "metrics", element: <DeviceMetricsPage /> },
          { path: "logs", element: <DeviceLogsPage /> },
          { path: "docker", element: <DeviceDockerPage /> },
          { path: "services", element: <DeviceServicesPage /> },
          { path: "os", element: <DeviceOsPage /> },
          { path: "updates", element: <DeviceUpdatesPage /> },
          { path: "links", element: <DeviceLinksPage /> },
          { path: "diagnostics", element: <DeviceDiagnosticsPage /> },
          { path: "settings", element: <DeviceSettingsPage /> },
        ],
      },
      { path: "fleet/alerts", element: <FleetAlertsPage /> },
      { path: "fleet/updates", element: <FleetUpdatesPage /> },
      { path: "fleet/settings", element: <FleetSettingsPage /> },
      // Old SvelteKit routes
      { path: "management/devices", element: <Navigate to="/" replace /> },
      { path: "management/devices/:deviceId", element: <LegacyDevice /> },
      { path: "devices", element: <Navigate to="/" replace /> },
      { path: "settings", element: <Navigate to="/fleet/settings" replace /> },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
]);
