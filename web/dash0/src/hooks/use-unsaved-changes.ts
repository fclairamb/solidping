import { useBlocker } from "@tanstack/react-router";

/**
 * Narrow, structural view of the blocker resolver `useBlocker` returns with
 * `withResolver: true` (the full `BlockerResolver` type is not exported by
 * @tanstack/react-router, so the forms only rely on this surface).
 */
export interface UnsavedChangesBlocker {
  status: "blocked" | "idle";
  proceed: (() => void) | undefined;
  reset: (() => void) | undefined;
}

/**
 * Blocks SPA navigation (and, via TanStack Router's own `enableBeforeUnload`
 * default, tab close / reload) while the caller reports unsaved changes.
 *
 * Uses `useBlocker({ shouldBlockFn, withResolver: true })` — the resolver
 * variant of the installed @tanstack/react-router API — so the caller gets a
 * `blocker` it can inspect (`blocker.status === "blocked"`) and resolve
 * (`blocker.proceed()` to leave, `blocker.reset()` to stay). Render the
 * companion `LeaveConfirmDialog` to turn that state into a UI.
 *
 * Notes:
 *  - The hook must run inside the router context (it reads the router's
 *    history); tests mock `useBlocker` accordingly.
 *  - When `dirty` is false the blocker is `disabled`, so nothing is
 *    registered with the history and no `beforeunload` handler exists — a
 *    pristine form never prompts.
 *  - The router re-registers the blocker whenever `shouldBlockFn`'s identity
 *    changes (every render), so the closure always consults the latest
 *    render's dirty value. Forms that navigate right after a successful save
 *    should additionally silence the guard with a saved flag rendered into
 *    `dirty` (see the forms' `savedBypass` state) — the pending-state render
 *    that precedes the post-save navigation carries it.
 */
export function useUnsavedChanges(dirty: boolean): {
  blocker: UnsavedChangesBlocker;
} {
  const blocker = useBlocker({
    shouldBlockFn: () => dirty,
    withResolver: true,
    disabled: !dirty,
  });

  return { blocker };
}
