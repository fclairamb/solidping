# Runtime memory snapshot

`GET /api/mgmt/memory`

Returns a JSON snapshot of runtime memory (heap / stack / goroutines / GC and the runtime/metrics memory classes), the process RSS breakdown from /proc (anon / file / shmem split, peak, threads, smaps_rollup Pss), the container's own cgroup accounting, the derived off-heap gap, suspect-subsystem cardinalities (DEK cache, rate-limit entries, event listeners) and build facts (cgo, SQLite driver, Go version). Linux-only sections report `present: false` on other platforms rather than failing. Super-admin only; the raw pprof surface stays on the localhost-bound profiler server.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `gc` | query | string | no | Force a GC and return free pages to the OS before sampling, giving the *live floor* instead of the steady state. Reported back as `sample.mode = floor`; the two modes are different measurements and must not be compared with each other. Opt-in because the forced collection is a real pause. One of: `1`, `true`, `yes`. |

## Responses

### 200

Memory snapshot

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | MemorySnapshot | yes |  |
| `data.runtime` | MemoryRuntime | no | runtime.MemStats / goroutine slice of the memory snapshot. |
| `data.runtime.heapAllocBytes` | integer (int64) | no |  |
| `data.runtime.heapInuseBytes` | integer (int64) | no |  |
| `data.runtime.heapObjects` | integer (int64) | no |  |
| `data.runtime.stackInuseBytes` | integer (int64) | no |  |
| `data.runtime.sysBytes` | integer (int64) | no |  |
| `data.runtime.numGoroutine` | integer | no |  |
| `data.runtime.numGc` | integer (int64) | no |  |
| `data.runtime.gcPauseTotalNs` | integer (int64) | no |  |
| `data.runtime.nextGcBytes` | integer (int64) | no |  |
| `data.runtime.gcCpuFraction` | number (double) | no |  |
| `data.runtime.goMemLimitBytes` | integer (int64) | no | Effective GOMEMLIMIT soft cap; 0 means unlimited. |
| `data.runtime.goMaxProcs` | integer | no |  |
| `data.runtime.classes` | MemoryRuntimeClasses | no | The runtime/metrics `/memory/classes/*` breakdown plus `/gc/heap/live`. Unlike MemStats it accounts for every byte the runtime obtained from the OS, which is what makes the off-heap subtraction meaningful. |
| `data.runtime.classes.totalBytes` | integer (int64) | no |  |
| `data.runtime.classes.heapObjectsBytes` | integer (int64) | no |  |
| `data.runtime.classes.heapUnusedBytes` | integer (int64) | no |  |
| `data.runtime.classes.heapFreeBytes` | integer (int64) | no |  |
| `data.runtime.classes.heapReleasedBytes` | integer (int64) | no |  |
| `data.runtime.classes.osStacksBytes` | integer (int64) | no |  |
| `data.runtime.classes.metadataBytes` | integer (int64) | no |  |
| `data.runtime.classes.otherBytes` | integer (int64) | no |  |
| `data.runtime.classes.profilingBucketsBytes` | integer (int64) | no |  |
| `data.runtime.classes.heapLiveBytes` | integer (int64) | no |  |
| `data.process` | MemoryProcess | no | OS-level process memory. |
| `data.process.rssBytes` | integer (int64) | no | process_resident_memory_bytes — anon + file + shmem, unsplit. |
| `data.process.status` | MemoryProcStatus | no | /proc/self/status. Linux-only; `present` is false everywhere else and the values are then meaningless zeros. |
| `data.process.status.present` | boolean | no |  |
| `data.process.status.rssAnonBytes` | integer (int64) | no | Resident anonymous memory — the only RSS component an OOM kill can be caused by. |
| `data.process.status.rssFileBytes` | integer (int64) | no | Resident file-backed memory (mapped binary/rodata), reclaimable. |
| `data.process.status.rssShmemBytes` | integer (int64) | no |  |
| `data.process.status.vmHwmBytes` | integer (int64) | no | Peak resident set size since process start (VmHWM). |
| `data.process.status.threads` | integer | no | OS threads; each costs an anonymous stack the Go heap profiler does not show. |
| `data.process.smaps` | MemorySmapsRollup | no | /proc/self/smaps_rollup. Linux-only. |
| `data.process.smaps.present` | boolean | no |  |
| `data.process.smaps.pssBytes` | integer (int64) | no |  |
| `data.process.smaps.privateDirtyBytes` | integer (int64) | no |  |
| `data.process.smaps.privateCleanBytes` | integer (int64) | no |  |
| `data.process.smaps.sharedCleanBytes` | integer (int64) | no | Dominated by the binary's mapped text/rodata — moves with binary size, not with the heap. |
| `data.cgroup` | MemoryCgroup | no | The container's own memory accounting, read from inside the process (the image is distroless, so nothing else can read it). Absent outside a container. |
| `data.cgroup.present` | boolean | no |  |
| `data.cgroup.version` | integer | no | 2 for the unified hierarchy, 1 for the legacy controller, 0 when absent. |
| `data.cgroup.currentBytes` | integer (int64) | no |  |
| `data.cgroup.peakBytes` | integer (int64) | no |  |
| `data.cgroup.maxBytes` | integer (int64) | no | Hard limit; 0 means unlimited. |
| `data.cgroup.anonBytes` | integer (int64) | no |  |
| `data.cgroup.fileBytes` | integer (int64) | no |  |
| `data.cgroup.fileMappedBytes` | integer (int64) | no |  |
| `data.cgroup.kernelBytes` | integer (int64) | no |  |
| `data.cgroup.slabBytes` | integer (int64) | no |  |
| `data.cgroup.sockBytes` | integer (int64) | no |  |
| `data.cgroup.shmemBytes` | integer (int64) | no |  |
| `data.cgroup.unreclaimableBytes` | integer (int64) | no | anon + kernel — what the kernel cannot reclaim, and therefore what an OOM kill is decided on. The primary metric of the memory bench harness. |
| `data.derived` | MemoryDerived | no |  |
| `data.derived.offHeapBytes` | integer (int64) | no | RssAnon − (runtime total − heap released): resident anonymous memory the Go runtime does not account for (a cgo allocator's arena, foreign mmaps). Signed — a small negative value means the runtime holds address space that is not resident. |
| `data.derived.offHeapKnown` | boolean | no | False when RssAnon was unavailable; offHeapBytes is then meaningless rather than zero. |
| `data.derived.goResidentBytes` | integer (int64) | no | (runtime total − heap released), the subtrahend above. |
| `data.subsystems` | MemorySubsystems | no | Cardinalities of the suspect subsystems. |
| `data.subsystems.dekCacheEntries` | integer | no |  |
| `data.subsystems.rateLimitEntries` | integer | no |  |
| `data.subsystems.eventListeners` | integer | no |  |
| `data.build` | MemoryBuild | no | Build facts relevant to off-heap accounting. |
| `data.build.cgoEnabled` | boolean | no |  |
| `data.build.sqliteDriver` | string | no |  |
| `data.build.goVersion` | string | no |  |
| `data.sample` | MemorySample | no | How this reading was taken, so two numbers are never compared across modes. |
| `data.sample.mode` | string | no | One of: `steady`, `floor`. |
| `data.sample.gcForced` | boolean | no |  |
| `data.sample.takenAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
