---
model: opus
effort: medium
---

# An archive-served raw result list reads up to 775 storage files per request, and again for every cursor page

## Problem

Found by the security scan of 2026-12-07 (finding BH1).

Severity: Low (cost and load amplification, bounded per request, own org only). Who can trigger it: any member of an org, viewer included, on a deployment where the operator turned on `archive.enabled`. The results list is a read route on `orgGroup` (`server/internal/app/server.go:1619-1623`). On SaaS any user can create an org and be its member.

How a request reaches the archive:
- `listFromArchive` (`server/internal/handlers/results/archive.go:68-110`) serves a raw list from the archive when it targets exactly one check and `periodStartAfter` is older than the raw band (`archiveWindow`, `archive.go:46-63`).
- The gates are a 31-day window (`archive.MaxWindow`, `server/internal/archive/reader.go:21`) and a 10 000-result count read from the rollups (`archive.MaxResults`, `reader.go:23`). Both bound the bytes read, not the number of storage calls. A check with a 5-minute interval over 31 days (~8 900 results) passes them.

The fan-out:
- `Reader.Rows` (`reader.go:59-69`) reads `windowFileIDs(checkUID, from, until)` (`reader.go:128-144`): one day file plus 24 hour files for every UTC day of the window. That is 775 storage reads for a 31-day window, run 8 at a time (`readConcurrency`, `reader.go:25`, `readFiles` `reader.go:148-177`).
- Most of these reads are wasted. Once a day is compacted, `archiveDay` merges its hour files into the day file and deletes them (`server/internal/archive/archiver.go:157-205`). So for every compacted day the 24 hour reads are guaranteed misses (`readFile` turns `ErrFileNotFound` into no rows, `archiver.go:233-239`). On S3 each miss is still a billed GET.
- `Rows` is called over the whole `[from, until)` window (`mergedWindowRows`, `archive.go:161-169`), including the part still in the raw band, which the database serves anyway (`archive.go:184-199`).
- The cursor is applied after the full merge (`applyCursor`, `archive.go:232`). Paging through one window at the default page size re-reads all 775 files for every page.

Impact:
- Each call to the list endpoint costs up to 775 object-store requests. A viewer can loop on it, within the per-IP rate limit (MaxConcurrent 20).
- The operator pays the request bill, and the storage backend takes the load.
- A legitimate client paging through an archived month in dash0 triggers the same cost.
- No cross-org data is reachable: paths are built from the org UUID and an org-resolved check UID.

## Proposal

1. Read only the archived part of the window. In `mergedWindowRows` (`archive.go:161-169`), call `s.archive.Rows` on `[from, min(until, bound))`, not `[from, until)`. Rows at or after `bound` come from the database (`archive.go:184-199`).
2. Skip the hour files of compacted days. In `windowFileIDs` / `readFiles` (`reader.go:128-177`), read the day file first. Read a day's hour files only when the day has no day file (the day is not compacted yet). This is the inverse of `archiveDay` (`archiver.go:157-205`). A day file and hour files can briefly coexist: the day file is written, then the hour prefix is deleted. In that case, reading both and merging (as today) stays correct. Never skip the day file.
   - Optional, if it is simpler: hour files can only exist for days that are not compacted yet. Read hour files only for days at or after the oldest day the compaction has not reached. Pick whichever is simpler and correct, and say which in the PR.
3. Stop re-reading the window for every page. Either:
   - cap the storage reads per request: one page reads only the days it needs, walking days from the cursor's position; or
   - keep a small, short-lived (≤60 s) per-process cache of the decoded rows of one `(orgUID, checkUID, fileID)`, bounded in entries and bytes.

   Recommended: the day walk. It also bounds memory, and it fits the existing cursor (`CursorTimestamp`/`CursorUID`).
4. Add a hard ceiling on the files one request may read (for example `maxFilesPerRequest`, a constant next to `readConcurrency`), checked before any storage call. Return the same `TooManyResultsError` / window error the endpoint already returns. Then a later change to the layout cannot bring back a 775× fan-out silently.

## Tests

- `server/internal/archive/reader_test.go`: with a counting fake `FileStorage`, a 31-day window whose days are all compacted (day files only) reads 31 files, not 775. It fails before the fix (775 reads). Positive control: a day that is not compacted (hour files only, no day file) still returns its rows. A day with both a day file and leftover hour files returns the union, with no duplicates.
- `server/internal/handlers/results/service_archive_test.go`:
  - A window that straddles `bound` makes no storage read for the hours at or after `bound`. Counting fake: before the fix it reads those hour files.
  - Paging through an archived window with a small `size` returns every result exactly once, in order. The test asserts the per-page read count: bounded with the day walk, or a single read of the window per cache lifetime with the cache. Before the fix every page reads all files.
- The ceiling: a request whose file count would exceed `maxFilesPerRequest` gets the error before any storage call (the counting fake sees zero reads). Positive control: a request just under the ceiling succeeds.

## To verify

- Whether `bound` from `archiveWindow` is the exact first instant the database still holds raw rows, so that cutting the archive read at `bound` loses no row of the boundary hour (`uptimebar.RawTierStart`, `archive.go:58`).
- Whether any other reader of `Reader.Rows` relies on it reading the full window.

## Outcome

Reduced after review (2026-12-07) to the smallest change that removes the
fan-out, to keep the list behaviour unchanged:

- The rollup query the window already runs for the 10,000-result count also
  declares the files that exist (`archive.Files`): hour files from hour
  rollups, day files from day and month rollups, when `archived` is true or
  null. `Reader.Rows` reads only those. This covers Proposal 2 for days and
  hours alike and makes Proposal 1 moot: the part of the window the database
  serves has no rollup yet, so no file of it is read.
- Proposal 3 (day walk or cache) was dropped: with only existing files read,
  a page costs at most one read per compacted day and per uncompacted hour of
  the window, bounded by the 31-day window and the 10,000-result count. The
  database part now reads `size+1` rows after the cursor instead of 10,001.
- Proposal 4 (a file ceiling) was dropped: the 31-day window already bounds a
  request to 32 day files and 745 hour files, and a lower ceiling would refuse
  valid windows on deployments with a long hour retention.
- One behaviour change: an archive file with no rollup row covering it (written
  by hand, or whose rollups were deleted) is no longer listed.
