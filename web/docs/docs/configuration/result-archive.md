---
sidebar_position: 11.5
title: Result Archive
---

# Result Archive

The aggregation job rolls old results up into hourly, daily and monthly
summaries and deletes the finer rows (see [Data Retention](/configuration/data-retention)).
The result archive keeps those finer rows anyway: before a compaction deletes
them, SolidPing writes them as [Vortex](https://vortex.dev) files in the
[file storage](/configuration/file-storage). The files are meant for external
tools (DuckDB, Spark, a notebook), and SolidPing reads them back itself: the
dashboard and the API show the individual results of a past period from them
(see [Reading archived results](#reading-archived-results)).

The archive is **off by default**. When it is off, nothing changes.

## Enabling it

| Variable | Config key | Default | Description |
|---|---|---|---|
| `SP_ARCHIVE_ENABLED` | `archive.enabled` | `false` | Archive the rows a compaction deletes |

There is no other setting: the archive goes to the backend configured by
`SP_FILESTORAGE_*`, local directory or S3 bucket, under the same root or
prefix as the other blobs.

## Layout

| Compaction | File | Contents |
|---|---|---|
| raw to hour | `<orgUid>/archives/<checkUid>/<YYYY-MM-DD>/<HH>.vortex` | The raw results of that hour (temporary) |
| hour to day | `<orgUid>/archives/<checkUid>/<YYYY-MM-DD>.vortex` | Every raw result of that day (long-term) |
| day to month | none | Monthly summaries stay in the database |

The hour files are temporary. When the day is compacted, SolidPing merges the
day's hour files into the day file and deletes them: once a day is compacted,
only `<YYYY-MM-DD>.vortex` remains for it.

The archive only ever holds individual results, never a summary. An hour
compacted before the archive was switched on is absent from the day file, and
a day compacted before it gets no day file at all.

Dates and hours are in UTC. On S3 the keys start with `SP_FILESTORAGE_S3_PREFIX`
when it is set. All the regions of a check share one file: the region is a
column. A file that is written again after a late result keeps its first
rows: it is read back and merged by `uid`.

## Reading archived results

With the archive on, results a compaction deleted stay readable:

- A result page (`/results/<uid>`) of a compacted result shows the original
  result, with its output, instead of the hourly summary that replaced it.
- On a check page, zoom on a past period: the **Show the N individual
  results** button (above the chart and above the results table) loads them
  into the table, and the chart draws them as individual points instead of
  rollup points. Up to 3,000 results (two days of a 1-minute check) they load
  without a click. The chart shows its rollup points first and switches to
  the individual results once they are loaded. The API does the same:
  `GET /results?periodType=raw` with a `periodStartAfter` older than the raw
  retention and exactly one `checkUid` reads the archive, and the response
  window reports `"source": "archive"`.

Two limits keep a request small, both checked before any file is read:

- a window longer than **31 days** is refused (`400 VALIDATION_ERROR`);
- a window holding more than **10,000 results** is refused
  (`400 TOO_MANY_RESULTS`). The dashboard then says "N results in this range.
  Zoom in to under 10,000 to see them one by one."
- a window that would read more than **400 archive files** is refused
  (`400 TOO_MANY_RESULTS`). A compacted day is one file, so this only happens
  when many hours of the window are not compacted into their day yet (a long
  hour retention): narrow the window.

Each page reads only the days it needs, walking back from the newest, and
only the files that can hold rows: the day file of each day, and the hour
files of the hours not compacted into their day yet.

Periods compacted while the archive was off, or whose files were deleted from
the storage, have no detail: the dashboard says "No detail archived for this
period." and a result page falls back to the summary, as before. Rollup rows
carry an `archived` field in the API (`true`, `false`, or absent for rows
compacted before it existed).

## Columns

`uid`, `check_uid`, `region`, `period_type`, `period_start`, `worker_uid`,
`status`, `duration`, `metrics`, `output`, `maintenance`, `created_at`.

`period_type` is always `raw`. Timestamps are in microseconds, UTC. `metrics`
and `output` are JSON text. Rows are sorted by `period_start`.

Files written by v0.55 and v0.56 also have the summary columns (`period_end`,
`total_checks`, `successful_checks`, `maintenance_checks`,
`maintenance_successful_checks`, `duration_min`, `duration_max`,
`duration_p95`, `duration_p50`, `duration_avg`), always empty on a result.
Their day files can also hold hourly summary rows (`period_type` = `hour`):
filter on `period_type = 'raw'` when reading them. A later merge into such a
day file drops those rows.

## When the storage fails

The archive fails closed: if a file cannot be written, read back for the merge,
or (for a day) the hour files cannot be deleted, the compaction of that
bucket is rolled back and its rows stay in the database until a later run
succeeds. Nothing is deleted without being archived. The results table grows
in the meantime, so watch these metrics:

| Metric | Labels | Meaning |
|---|---|---|
| `solidping_archive_rows_total` | `tier` | Rows archived |
| `solidping_archive_bytes_total` | `tier` | Bytes of archive files written |
| `solidping_archive_failures_total` | `tier` | Failed archives (compaction kept the rows) |

## Deleting an organization

Deleting an organization deletes its archive files too.
