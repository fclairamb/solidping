import { createRootRouteWithContext, Link, Outlet, useRouterState } from "@tanstack/react-router";
import type { QueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Toaster } from "@/components/ui/sonner";
import { AnalyticsProvider } from "@/components/shared/analytics-provider";
import { AuroraPanel } from "@/components/ui/aurora-panel";
import { Button } from "@/components/ui/button";
import { Logo } from "@/components/ui/logo";
import { useDocumentTitle } from "@/lib/use-document-title";
import { isOrgPublicRoute } from "@/lib/org-public-routes";

interface AuthContext {
  user: { email: string; name?: string; avatarUrl?: string; roles: string[]; isAdmin: boolean } | null;
  org: string | null;
  organizations: { slug: string; name?: string; role: string }[];
  isAuthenticated: boolean;
  isLoading: boolean;
}

interface RouterContext {
  queryClient: QueryClient;
  auth: AuthContext;
}

export const Route = createRootRouteWithContext<RouterContext>()({
  component: RootLayout,
  notFoundComponent: NotFound,
});

function RootLayout() {
  // The authenticated org shell carries a 48px header + banners on top of the
  // 144px stack, so toasts sit below the header actions there; every other
  // surface (auth pages, 404, standalone routes) has no header, and a 144px
  // gap would push toasts into the middle of the card. The pathname (which
  // includes the app's base path) tells the two shells apart: an /orgs/<slug>/
  // URL that is not one of the org-level public pages renders the header.
  // Reuse isOrgPublicRoute — the same shape test the auth redirect uses.
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const hasShellHeader = /\/orgs\/[^/]+(\/|$)/.test(pathname) && !isOrgPublicRoute(pathname);
  return (
    <>
      <Outlet />
      {/* The offset keeps toasts below the page header actions (spec 2026-10-12-05)
          on org routes; auth/404 pages have no header, so they use the small
          default. */}
      <Toaster
        position="top-right"
        offset={{ top: hasShellHeader ? 144 : 16, right: 16 }}
        mobileOffset={{ top: hasShellHeader ? 144 : 16, left: 16, right: 16 }}
      />
      {/* Renders nothing; loads PostHog only when the server says it is
          configured (spec 2026-08-02-08). */}
      <AnalyticsProvider />
    </>
  );
}

function NotFound() {
  const { t } = useTranslation("common");
  useDocumentTitle(t("notFoundPage.title"));

  return (
    <AuroraPanel className="min-h-screen">
      <div className="flex flex-1 items-center justify-center p-6">
        <div className="glass max-w-md space-y-4 rounded-3xl p-10 text-center">
          <Logo size={28} variant="wordmark" className="text-white" />
          <p className="text-5xl font-bold tracking-tight">404</p>
          <h1 className="text-xl font-semibold">{t("notFoundPage.title")}</h1>
          <p className="text-sm text-white/70">
            {t("notFoundPage.description")}
          </p>
          <Button asChild className="mt-2">
            <Link to="/">{t("notFoundPage.backHome")}</Link>
          </Button>
        </div>
      </div>
    </AuroraPanel>
  );
}
