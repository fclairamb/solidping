---
model: sonnet
effort: medium
---

# An oversized or unsupported brand image is refused after the upload, with no way forward

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/138

## Source

An in-app report from production: on the status page editor
(`/d/orgs/:org/status-pages/:id/edit`), a user picked a file in the logo slot,
the dashboard posted it to `POST /api/v1/orgs/:org/status-pages/:id/logo`, and
the upload was refused. The user retried the picker, gave up, and the page still
has no logo. The request took about 0.6 s, which points at a file over the 1 MB
cap (a typical PNG export or photo) rather than at an unsupported type.

The report also noted that the access log could not tell why: the
`HTTP request` line carried no response status. That part is fixed directly on
this branch (`fix: log the response status and size of every HTTP request`):
the line now has `status` and `size`. This spec covers the rest: the upload
itself should not be a dead end.

## Problem

- `web/dash0/src/components/shared/status-page-branding.tsx:74` (`handleFile`)
  uploads whatever file was picked. Types are only filtered through the
  picker's `accept` (bypassable with "All files"); the size is never checked.
  The user pays the full upload, then gets the server's 413/400 message in a
  toast and an inline alert, with nothing that helps them fix the image.
- `web/dash0/src/components/shared/org-profile-card.tsx:249` (`handleFile`, org
  logo) has the same behavior against the same 1 MB cap
  (`server/internal/handlers/orglogo/service.go:48`).
- Favicon slot: same code path, 256 KB cap
  (`server/internal/handlers/statuspageassets/service.go:69`).
- Server edge case: both handlers bound the **whole multipart body** with
  `http.MaxBytesReader(writer, req.Body, maxSize)`
  (`statuspageassets/handler.go:87`, `orglogo/handler.go:54`), where `maxSize`
  is the file cap. The multipart framing (boundary, part headers, file name)
  counts against it, so a file a few hundred bytes under 1 MB is refused with
  "Logo must be 1 MB or smaller". A client-side precheck at exactly the cap
  would let such a file through and the server would still refuse it.

## Why a spec

- A UX decision the reporter didn't settle: downscaling in the browser (target
  dimensions, output format, what to do with SVG/GIF/ICO).
- Over ~4 source files: two upload components, a shared image helper, the
  server body bound, i18n in five locales, tests.

## Proposal

1. **Shared helper** `web/dash0/src/lib/brand-image.ts`:
   - `checkBrandImage(file, { maxBytes, allowedTypes })` returning
     `ok | tooLarge | unsupportedType`, the type taken from `file.type` (with a
     fallback on the extension when `file.type` is empty).
   - `downscaleBrandImage(file, { maxBytes, maxHeight })`: for a raster
     PNG/JPEG/WebP over `maxBytes`, decode with `createImageBitmap`, draw on a
     canvas scaled to at most `maxHeight` px high (keeping the aspect ratio),
     export as WebP (PNG fallback when `canvas.toBlob` cannot encode WebP),
     keep transparency, and return a `File` with the original base name. If the
     result is still over `maxBytes`, return `tooLarge`.
   - SVG, GIF (may be animated) and ICO are never re-encoded: only checked.
2. **Upload slots** (`status-page-branding.tsx` `AssetSlot`, org logo in
   `org-profile-card.tsx`): run check → downscale → upload. An unsupported type
   or a file still too large after downscaling shows the inline error with the
   limit (`branding.tooLarge`, `branding.unsupportedType`, the equivalent keys in
   the org settings namespace) without sending anything. A downscaled upload
   shows a success toast that says the image was resized.
   Limits: logo 1 MB, max 512 px high; favicon 256 KB, max 256 px; org logo
   1 MB, max 512 px high. Keep them next to the existing `*_ACCEPT` constants,
   with a comment pointing at the server constants they mirror.
3. **Server body bound**: bound the body at `maxSize + 64 KB` of multipart
   headroom in both handlers, and keep the per-file check
   (`upload.Size > MaxLogoSize` / `ErrAssetTooLarge`) as the real cap, so a file
   just under the limit is accepted. Add a handler test with a file of exactly
   `MaxLogoSize` bytes (accepted) and `MaxLogoSize + 1` (413).
4. **i18n**: new keys in `en`, `fr`, `de`, `es`, `zh`, passing the locale parity
   tests.
5. **Tests**:
   - Vitest for `brand-image.ts`: type check (incl. empty `file.type`), size
     check, SVG/GIF passed through untouched, downscale path with a mocked
     `createImageBitmap` / canvas.
   - Vitest for `AssetSlot`: an oversized SVG never calls the upload mutation
     and shows `status-page-asset-error-logo`.
   - Playwright (`e2e/`): upload a ~3 MB PNG generated in the test into the
     status page logo slot, for an `acme` org; the preview
     (`status-page-asset-preview-logo`) appears.

## Open questions

1. **Output format of a downscaled raster logo?** Recommended: WebP, PNG when
   the browser cannot encode WebP. Trade-off: WebP is far smaller and keeps
   transparency; PNG is the safer choice for email clients if the org logo is
   later reused in emails (check `email_branding` before settling).
2. **Downscale even when the file is under the cap?** Recommended: no, only
   when over `maxBytes`. Trade-off: an always-resize would normalize huge
   dimensions too, but it silently changes images that already work.

## Resolved open questions

1. Encode a downscaled raster logo as WebP; fall back to PNG when the browser
   cannot encode WebP. (autopilot: recommended answer)
2. Downscale only when the file is over `maxBytes`; leave files under the cap
   untouched. (autopilot: recommended answer)

## Closing the issue

This spec closes fclairamb/solidping-business#138 (private tracker). The
implementing PR body **must** carry
`Closes fclairamb/solidping-business#138`. When the spec is archived to
`specs/done/`, verify the issue is closed and, if the merge did not close it,
close it by hand:

    gh issue close 138 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
