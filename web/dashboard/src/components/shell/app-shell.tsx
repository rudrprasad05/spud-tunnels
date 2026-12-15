import { useEffect, useState } from "react";
import { Link, Navigate, Outlet, useLocation } from "react-router";
import { isAuthenticated, useAuth } from "@/lib/auth";
import { Menu, Search } from "lucide-react";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { Button } from "@/components/ui/button";
import { SidebarContent } from "@/components/shell/sidebar";
import { AlertsBell } from "@/components/shell/alerts-bell";
import { Banners } from "@/components/shell/banners";
import { CommandPalette } from "@/components/shell/command-palette";
import { DirtyGuardProvider } from "@/components/kana/dirty-guard";
import { useCurrentDevice } from "@/hooks/use-device";
import { DEVICE_PAGES, FLEET_PAGES, setLastDevice } from "@/lib/nav";

function Breadcrumbs() {
  const loc = useLocation();
  const { id, device } = useCurrentDevice();
  const crumbs: { label: string; to?: string }[] = [{ label: "Fleet", to: "/" }];
  if (id) {
    crumbs.push({ label: device?.name ?? id });
    const page = DEVICE_PAGES.find((p) => loc.pathname.endsWith(`/${p.slug}`));
    if (page) crumbs.push({ label: page.label });
  } else {
    const f = FLEET_PAGES.find((p) => p.path === loc.pathname);
    if (f) crumbs.push({ label: f.label });
  }
  return (
    <nav aria-label="Breadcrumb" className="min-w-0 flex-1">
      <ol className="flex min-w-0 items-center gap-1.5 text-[13px] text-muted-foreground">
        {crumbs.map((c, i) => (
          <li
            key={i}
            className="flex min-w-0 items-center gap-1.5"
            aria-current={i === crumbs.length - 1 ? "page" : undefined}
          >
            {i > 0 ? <span aria-hidden>/</span> : null}
            {c.to && i < crumbs.length - 1 ? (
              <Link to={c.to} className="truncate hover:text-foreground">
                {c.label}
              </Link>
            ) : (
              <span className={i === crumbs.length - 1 ? "truncate font-medium text-foreground" : "truncate"}>
                {c.label}
              </span>
            )}
          </li>
        ))}
      </ol>
    </nav>
  );
}

export function AppShell() {
  const [drawer, setDrawer] = useState(false);
  const [palette, setPalette] = useState(false);
  const { id } = useCurrentDevice();
  const loc = useLocation();
  const auth = useAuth();
  useEffect(() => {
    if (id) setLastDevice(id);
  }, [id]);
  useEffect(() => {
    document.getElementById("main")?.scrollTo?.(0, 0);
    window.scrollTo(0, 0);
  }, [loc.pathname]);

  if (auth.loaded && !isAuthenticated(auth))
    return <Navigate to={`/login?next=${encodeURIComponent(loc.pathname + loc.search)}`} replace />;
  return (
    <DirtyGuardProvider>
      <a
        href="#main"
        className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-[80] focus:rounded-md focus:bg-card focus:px-3 focus:py-2"
      >
        Skip to content
      </a>
      <aside
        aria-label="Sidebar"
        className="fixed inset-y-0 left-0 z-30 hidden w-sidebar border-r bg-card lg:block"
      >
        <SidebarContent />
      </aside>
      <Sheet open={drawer} onOpenChange={setDrawer}>
        <SheetContent side="left" className="gap-0 p-0">
          <SheetTitle className="sr-only">Navigation</SheetTitle>
          <SheetDescription className="sr-only">Device switcher and page navigation</SheetDescription>
          <SidebarContent onNavigate={() => setDrawer(false)} />
        </SheetContent>
      </Sheet>
      <div className="flex min-h-screen flex-col lg:pl-sidebar">
        <header className="sticky top-0 z-20 flex h-topbar shrink-0 items-center gap-2 border-b bg-background/95 px-3 backdrop-blur md:px-6">
          <Button
            variant="ghost"
            size="icon"
            className="lg:hidden"
            aria-label="Open navigation"
            onClick={() => setDrawer(true)}
          >
            <Menu />
          </Button>
          <Breadcrumbs />
          <Button
            variant="outline"
            size="sm"
            onClick={() => setPalette(true)}
            aria-label="Open command palette"
            className="justify-start text-muted-foreground sm:min-w-44"
          >
            <Search />
            <span className="hidden sm:inline">Search</span>
            <kbd className="figures ml-auto hidden rounded border bg-muted px-1.5 text-[10px] sm:inline">⌘K</kbd>
          </Button>
          <AlertsBell />
        </header>
        <Banners />
        <main id="main" tabIndex={-1} className="flex-1 outline-none">
          <Outlet />
        </main>
      </div>
      <CommandPalette open={palette} onOpenChange={setPalette} />
    </DirtyGuardProvider>
  );
}
