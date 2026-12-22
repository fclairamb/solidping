import { createFileRoute, Navigate } from "@tanstack/react-router";

// The Android app's sign-in redirect (server: handlers/auth/app_sign_in.go).
// The app receives this link itself; the page only shows on a phone where the
// link opened in the browser. The code is useless here without the app's
// verifier, so drop it and show the handoff route's failure card.
export const Route = createFileRoute("/auth/app")({
  component: () => <Navigate to="/auth/complete" search={{}} replace />,
});
