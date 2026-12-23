import { createFileRoute, Navigate } from "@tanstack/react-router";
import { useAuth } from "@/contexts/AuthContext";
import { agentApprovalReturnTo } from "@/lib/login-destination";

/**
 * Org-less link that approves a small device (an ESP32 board) by its code. The
 * device builds it as `{server}/d/agent?code=XXXX-XXXX-XXXX` and shows it as a
 * button and a link to copy. It only fills the code in: the visitor still chooses
 * the location and approves. Signed-out visitors go through /login first, like
 * on the /device route.
 */
export const Route = createFileRoute("/agent")({
  validateSearch: (search: Record<string, unknown>): { code?: string } => ({
    code: typeof search.code === "string" ? search.code : undefined,
  }),
  component: AgentApprovalRedirect,
});

function AgentApprovalRedirect() {
  const { org, isAuthenticated, isLoading } = useAuth();
  const { code } = Route.useSearch();

  if (isLoading) {
    return null;
  }

  const returnTo = agentApprovalReturnTo(import.meta.env.VITE_BASE_URL || "", code);

  if (!isAuthenticated) {
    return <Navigate to="/login" search={{ returnTo }} replace />;
  }

  if (!org) {
    return <Navigate to="/no-org" search={{ membershipPending: undefined, returnTo }} replace />;
  }

  return (
    <Navigate
      to="/orgs/$org/organization/private-locations/register"
      params={{ org }}
      search={{ deviceCode: code }}
      replace
    />
  );
}
