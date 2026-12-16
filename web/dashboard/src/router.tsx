import { Navigate, Outlet, createBrowserRouter, redirect, useLocation, useParams } from "react-router";
import { AppShell } from "@/components/shell/app-shell";
import { getAuth, isAuthenticated, loadSession } from "@/lib/auth";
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
import { FleetAlertsPage, FleetComparePage, FleetSettingsPage, FleetUpdatesPage } from "@/pages/fleet-pages";
import { LoginPage } from "@/pages/auth-pages";
import { FleetWakePage } from "@/pages/fleet-wake";
import {
  DeviceProcessesPage,
  DeviceStoragePage,
  DeviceNetworkPage,
  DeviceSecurityPage,
  DeviceNotesPage,
} from "@/pages/device-extra";
import { NotFoundPage } from "@/pages/not-found";
import { SpudSplash } from "@/components/kana/spud-loader";

/**
 * The boot splash (SpudSplash) shows while the first route loader runs. Hold that
 * first load for at least SPLASH_MIN_MS so the splash never just flashes. The timer
 * starts when this module loads, so later navigations await an already-settled promise.
 */
const SPLASH_MIN_MS = 1500;
const splashMin = new Promise<void>((resolve) => setTimeout(resolve, SPLASH_MIN_MS));

/** Gate in one place: every app route needs an authenticated session. */
async function guard({ request }: { request: Request }) {
  const [st] = await Promise.all([getAuth().loaded ? getAuth() : loadSession(), splashMin]);
  if (!isAuthenticated(st)) {
    const u = new URL(request.url);
    throw redirect(`/login?next=${encodeURIComponent(u.pathname + u.search)}`);
  }
  return null;
}
async function loginLoader() {
  const [st] = await Promise.all([loadSession(), splashMin]);
  if (isAuthenticated(st)) throw redirect("/");
  return null;
}

const ToDashboard = () => <Navigate to="dashboard" replace />;
const LegacyDevice = () => {
  const { deviceId } = useParams();
  const { search } = useLocation();
  return <Navigate to={`/d/${deviceId}/dashboard${search}`} replace />;
};


export const router = createBrowserRouter([
  { path: "/login", loader: loginLoader, hydrateFallbackElement: <SpudSplash />, element: <LoginPage /> },
  {
    loader: guard,
    hydrateFallbackElement: <SpudSplash />,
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
          { path: "processes", element: <DeviceProcessesPage /> },
          { path: "storage", element: <DeviceStoragePage /> },
          { path: "network", element: <DeviceNetworkPage /> },
          { path: "security", element: <DeviceSecurityPage /> },
          { path: "notes", element: <DeviceNotesPage /> },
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
      { path: "fleet/compare", element: <FleetComparePage /> },
      { path: "fleet/alerts", element: <FleetAlertsPage /> },
      { path: "fleet/updates", element: <FleetUpdatesPage /> },
      { path: "fleet/settings", element: <FleetSettingsPage /> },
      { path: "fleet/wake", element: <FleetWakePage /> },
      // Old SvelteKit routes
      { path: "management/devices", element: <Navigate to="/" replace /> },
      { path: "management/devices/:deviceId", element: <LegacyDevice /> },
      { path: "devices", element: <Navigate to="/" replace /> },
      { path: "settings", element: <Navigate to="/fleet/settings" replace /> },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
]);
