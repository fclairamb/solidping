/**
 * Showcase post-processing: the edit.
 *
 * Two sources go in — the `vhs` terminal render from `terminal.ts` and the
 * Playwright take of the dashboard — and one cut comes out, published four
 * ways. The steps:
 *
 *  1. find the recording of the setup-to-first-result flow,
 *  2. detect and trim the dead (frozen) frames at its head and tail,
 *  3. read the cue list the recording wrote alongside it and turn it into a
 *     **camera move** — an ffmpeg `zoompan` that pushes in and back out over
 *     footage that was itself never zoomed,
 *  4. turn the same cue list into a **segment plan** (`segment-plan.ts`):
 *     which stretches play in real time, which — if any — are compressed, and
 *     when each burned-in lower third is on screen,
 *  5. join the terminal segment to the browser one with a short `xfade`, burn
 *     the captions in, and write one **master** at 1280×800,
 *  6. derive everything published from that master: **AV1** (`libsvtav1`,
 *     tiny) and **H.264** (`libx264`, plays everywhere) into
 *     `solidping-docs/static/showcase/`, plus the three stills into
 *     `res/screenshots/` — which is what stops those from being hand-copied,
 *     as they were until spec 2026-09-16-05.
 *
 * The README's moving image is **not** produced here any more. It used to be a
 * GIF, because that is the only format GitHub renders inline from a path in the
 * repo — at the cost of 2.35 MB in every clone, and of showing neither the
 * `docker run` segment nor the camera move, both of which cost more GIF bytes
 * than the whole dashboard take. GitHub does play a real `<video>` when the
 * source is an attachment on its own CDN, so README.md now embeds the H.264 cut
 * uploaded to a GitHub issue. That upload is manual and the URL is pasted into
 * README.md by hand: see `README.md` in this directory, "Refreshing the README
 * video".
 *
 * Raw `.webm` intermediates, vhs frames, cue lists and everything else under
 * `showcase/output/` stay git-ignored.
 *
 * Run via `make showcase` (which runs the terminal render and the Playwright
 * recording first).
 */
import { spawnSync } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  rmSync,
  statSync,
} from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import {
  buildZoompanExpressions,
  isIdentitySeries,
  resolveCues,
  type CueFile,
  type CueSeries,
} from "./crop-window";
import {
  buildLabelWindows,
  buildOverlayPlan,
  buildSegmentPlan,
  buildSpeedFilters,
  buildSpeedTagWindows,
  type LabelSpec,
  type LabelWindow,
  type OverlayWindow,
  type EditSpec,
} from "./segment-plan";
import { renderLabelImages } from "./labels";
import { localeSubdir, parseShowcaseLocale, showcaseCaptions } from "./locale";

const showcaseDir = path.dirname(fileURLToPath(import.meta.url));
const outputDir = path.join(showcaseDir, "output");
const runDir = path.join(outputDir, "run");
const stillsDir = path.join(outputDir, "stills");
const cuesDir = path.join(outputDir, "cues");
const labelsDir = path.join(outputDir, "labels");
const masterFile = path.join(outputDir, "master.mp4");
const terminalSegment = path.join(outputDir, "terminal", "docker-run.mp4");
// The docs site is the fclairamb/solidping-docs repository. Its checkout is
// expected next to this one; SHOWCASE_DOCS_DIR points elsewhere.
const docsRepoDir = process.env.SHOWCASE_DOCS_DIR
  ? path.resolve(process.env.SHOWCASE_DOCS_DIR)
  : path.resolve(showcaseDir, "../../../../solidping-docs");
const publishDir = path.join(docsRepoDir, "static/showcase");
const screenshotsDir = path.resolve(showcaseDir, "../../../res/screenshots");
/**
 * Where a non-English take's cut and stills are published: git-ignored,
 * because this repo embeds English media only. The marketing site copies them
 * from here into its own `static/img/showcase/<locale>/`.
 */
const localizedPublishDir = path.join(outputDir, "published");

/** The language of the take being cut (`SHOWCASE_LOCALE`, default `en`). */
const LOCALE = parseShowcaseLocale(process.env.SHOWCASE_LOCALE);
const CAPTIONS = showcaseCaptions(LOCALE);

/**
 * Stills the docs Tour page embeds, and the name each one takes in
 * `res/screenshots/` — the README's table links those by their own filenames.
 */
const PUBLISHED_STILLS = [
  { still: "01-checks-list.png", readme: "checks-list.png" },
  { still: "02-check-form-filled.png", readme: "check-form.png" },
  { still: "03-check-detail.png", readme: "check-detail.png" },
];

/** The published cut, twice. */
const PUBLISHED_VIDEO_AV1 = "setup-to-first-result.mp4";
const PUBLISHED_VIDEO_H264 = "setup-to-first-result.h264.mp4";

/**
 * The dashboard-only cut, from the checks list onwards (no `docker run`, no
 * first login): the marketing site's /cloud page sells the hosted product, so
 * it plays this one. Never committed here — published to
 * `output/published/<locale>/` for every locale, English included.
 */
const DASHBOARD_VIDEO_AV1 = "dashboard-create-check.mp4";
const DASHBOARD_VIDEO_H264 = "dashboard-create-check.h264.mp4";

/**
 * Assets a previous run left behind. Removed on every run: two cuts of the
 * same flow is exactly the rot this pipeline exists to prevent, and the spec
 * that introduced `setup-to-first-result` retired `create-http-check`.
 *
 * The `setup-to-first-result` GIF and MP4 under `res/screenshots/` are on this
 * list because the README stopped embedding them: it now plays the H.264 cut
 * from a GitHub attachment URL, so a copy of the same footage in the repo is
 * 4.3 MB every clone pays for nothing.
 */
const RETIRED = [
  path.join(publishDir, "create-http-check.mp4"),
  path.join(publishDir, "create-http-check.h264.mp4"),
  path.join(screenshotsDir, "create-http-check.gif"),
  path.join(screenshotsDir, "create-http-check.mp4"),
  path.join(screenshotsDir, "setup-to-first-result.gif"),
  path.join(screenshotsDir, "setup-to-first-result.mp4"),
];

/** Published frame size. */
const PUBLISHED_WIDTH = 1280;
const PUBLISHED_HEIGHT = 800;

/**
 * Output frame rate. Forcing CFR is what lets the cue timeline be expressed as
 * `on/FPS` inside the filter: Playwright's screencast is variable-rate, so a
 * frame index would otherwise not map to a wall-clock second.
 */
const OUTPUT_FPS = 25;

/** How long the terminal segment dissolves into the browser one, in seconds. */
const XFADE_S = 0.4;

/**
 * Which take to publish. `make showcase` runs every `*.showcase.ts`, and the
 * SMS opt-in capture records a video too — picking "the newest .webm" would
 * publish that one as the tour video.
 */
const RECORDING_MATCH = "setup-to-first-result";

/** Seconds of context kept around the trimmed region so it doesn't feel abrupt. */
const TRIM_PAD = 0.25;

/** Hand alignment knob for a run whose cue timeline drifted. */
const CUE_OFFSET_S = Number(process.env.SHOWCASE_CUE_OFFSET_MS ?? 0) / 1000;

/**
 * The edit list: what gets compressed, what gets cut, and what plays straight.
 *
 * Every entry is conditional on the take actually containing that gap, so a
 * faster machine or a faster check interval simply means the footage plays in
 * real time and the run log says so.
 *
 * - **The cuts** remove stretches where nothing is on screen to see: two
 *   request round trips (signing in, saving the check), the app hard-reloading
 *   itself after the rotation, and the seconds the pipeline spends provisioning
 *   its org over the API while the dashboard sits still. None of that is the
 *   product, and a jump cut needs no apology.
 * - **The speed-up** is the dwell on the detail page, held for four full check
 *   periods so the plotted results are genuine intervals apart. That one is
 *   *tagged*: it is product footage played faster, and an untagged speed-up
 *   would misrepresent how fast the check reports. The form's floor is a
 *   10-second interval (`globalMinPeriodSeconds` in `check-form.tsx`), so the
 *   honest dwell is ~43 s and this fires on every take.
 */
const EDITS: EditSpec[] = [
  {
    kind: "cut",
    fromLabel: "signing-in",
    toLabel: "rotation",
    minSpanS: 1,
  },
  {
    kind: "cut",
    fromLabel: "rotation-done",
    toLabel: "dashboard",
    minSpanS: 1.2,
  },
  {
    kind: "cut",
    fromLabel: "bootstrap",
    toLabel: "checks-list",
    minSpanS: 1.2,
  },
  {
    kind: "cut",
    fromLabel: "saving",
    toLabel: "detail-page",
    minSpanS: 1,
  },
  {
    kind: "speed",
    fromLabel: "detail-page",
    toLabel: "chart",
    speed: Number(process.env.SHOWCASE_TIMELAPSE_SPEED ?? 4),
    minSpanS: Number(process.env.SHOWCASE_TIMELAPSE_MIN_S ?? 9),
    tag: CAPTIONS.speed(Number(process.env.SHOWCASE_TIMELAPSE_SPEED ?? 4)),
  },
];

/** Where a lower third sits in the frame. */
const LABEL_X = "56";
const LABEL_Y = "H-h-64";
const LABEL_FADE_S = 0.28;

/**
 * Where a speed tag sits: top right, deliberately nowhere near the lower
 * thirds. The two can overlap in time — the results caption starts exactly
 * where the sped-up stretch does — and stacking them in the same corner drew
 * one caption straight over the other.
 */
const TAG_X = "W-w-56";
const TAG_Y = "56";

/** How long each lower third stays up, in seconds. */
const LABEL_HOLD_S = 3.2;

class PipelineError extends Error {}

function fail(message: string): never {
  throw new PipelineError(message);
}

/** Runs a binary, turning a missing executable into an actionable message. */
function run(
  bin: string,
  args: string[],
  what: string,
): { stdout: string; stderr: string } {
  const res = spawnSync(bin, args, { encoding: "utf8", maxBuffer: 64 * 1024 * 1024 });
  if (res.error) {
    const err = res.error as NodeJS.ErrnoException;
    if (err.code === "ENOENT") {
      fail(missingFfmpegMessage(bin));
    }
    fail(`${what} failed to start: ${err.message}`);
  }
  if (res.status !== 0) {
    fail(
      `${what} failed (exit ${res.status}):\n${(res.stderr ?? "").slice(-4000)}`,
    );
  }

  return { stdout: res.stdout ?? "", stderr: res.stderr ?? "" };
}

function missingFfmpegMessage(bin: string): string {
  return [
    `The showcase pipeline needs "${bin}", which is not on your PATH.`,
    "",
    "Install ffmpeg (it ships both ffmpeg and ffprobe, with the libsvtav1",
    "AV1 encoder and the libx264 fallback encoder this pipeline uses):",
    "",
    "  macOS         brew install ffmpeg",
    "  Debian/Ubuntu sudo apt-get install -y ffmpeg",
    "  Fedora        sudo dnf install -y ffmpeg",
    "  Arch          sudo pacman -S ffmpeg",
    "",
    "Then re-run `make showcase`.",
  ].join("\n");
}

/**
 * Fails early and clearly if ffmpeg exists but lacks an encoder we need.
 *
 * Note what is deliberately NOT required: `drawtext`. Homebrew's current bottle
 * is built without libfreetype, so the captions are rasterised in the browser
 * and composited with `overlay` instead — see `labels.ts`.
 */
function assertEncoders(): void {
  const { stdout } = run("ffmpeg", ["-hide_banner", "-encoders"], "ffmpeg -encoders");
  const missing = ["libsvtav1", "libx264"].filter((e) => !stdout.includes(e));
  if (missing.length > 0) {
    fail(
      [
        `Your ffmpeg build has no ${missing.join(" and no ")} encoder.`,
        "",
        "The showcase pipeline publishes the recording twice: AV1 (libsvtav1)",
        "for size, and H.264 (libx264) so Safari without an AV1 hardware",
        "decoder still plays it.",
        "",
        "Install an ffmpeg built with both:",
        "",
        "  macOS         brew install ffmpeg",
        "  Debian/Ubuntu sudo apt-get install -y ffmpeg",
        "",
        "Then re-run `make showcase`.",
      ].join("\n"),
    );
  }
}

/** The recording of the flow we publish, newest take first. */
function findRecording(): string {
  if (!existsSync(runDir)) {
    fail(
      `No Playwright output at ${runDir}. Run the recording first — ` +
        "`make showcase` does every step.",
    );
  }
  const found: string[] = [];
  const walk = (dir: string): void => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) walk(full);
      else if (entry.name.endsWith(".webm")) found.push(full);
    }
  };
  walk(runDir);
  if (found.length === 0) {
    fail(
      `No .webm recording found under ${runDir}. Did the showcase run fail ` +
        "before the browser context closed?",
    );
  }
  found.sort((a, b) => statSync(b).mtimeMs - statSync(a).mtimeMs);

  // Playwright names every recording `video.webm` inside a per-test folder, so
  // the take is identified by that folder.
  const match = found.find((file) =>
    path.basename(path.dirname(file)).includes(RECORDING_MATCH),
  );
  if (!match) {
    fail(
      `No recording of the "${RECORDING_MATCH}" flow found under ${runDir} ` +
        `(saw: ${found.map((f) => path.basename(path.dirname(f))).join(", ")}). ` +
        "Publishing another spec's video under the tour's filename would be worse " +
        "than failing, so this stops here.",
    );
  }

  return match;
}

function requireTerminalSegment(): string {
  if (!existsSync(terminalSegment)) {
    fail(
      `No terminal segment at ${path.relative(showcaseDir, terminalSegment)}. ` +
        "It is the first six seconds of the cut — `docker run` to the server " +
        "coming up — and publishing without it would put the viewer back on an " +
        "already-running dashboard, which is exactly what this cut replaced.\n\n" +
        "Render it with:\n\n  bun run showcase/terminal.ts\n\n" +
        "`make showcase` does it as its first step.",
    );
  }

  return terminalSegment;
}

interface VideoInfo {
  duration: number;
  width: number;
  height: number;
}

function probeVideo(file: string): VideoInfo {
  const { stdout } = run(
    "ffprobe",
    [
      "-v",
      "error",
      "-select_streams",
      "v:0",
      "-show_entries",
      "format=duration:stream=width,height",
      "-of",
      "default=noprint_wrappers=1",
      file,
    ],
    "ffprobe",
  );
  const read = (key: string): number => {
    const match = stdout.match(new RegExp(`^${key}=(.+)$`, "m"));

    return match ? Number(match[1]) : NaN;
  };
  const info = {
    duration: read("duration"),
    width: read("width"),
    height: read("height"),
  };
  if (!Number.isFinite(info.duration) || info.duration <= 0) {
    fail(`Could not read a duration from ${file} (ffprobe said "${stdout.trim()}")`);
  }
  if (!Number.isFinite(info.width) || !Number.isFinite(info.height)) {
    fail(`Could not read the frame size of ${file} (ffprobe said "${stdout.trim()}")`);
  }

  return info;
}

interface Freeze {
  start: number;
  end: number | null; // null = the freeze runs to the end of the file
}

/**
 * Uses ffmpeg's `freezedetect` filter to find static stretches. Playwright
 * recordings routinely open on a blank frame and end on a motionless one; those
 * are the "dead frames" we trim.
 */
function detectFreezes(file: string): Freeze[] {
  // freezedetect writes to stderr and the null muxer produces no output file.
  const res = spawnSync(
    "ffmpeg",
    [
      "-hide_banner",
      "-i",
      file,
      "-vf",
      "freezedetect=n=-60dB:d=0.5",
      "-map",
      "0:v:0",
      "-f",
      "null",
      "-",
    ],
    { encoding: "utf8", maxBuffer: 64 * 1024 * 1024 },
  );
  if (res.error) {
    const err = res.error as NodeJS.ErrnoException;
    if (err.code === "ENOENT") fail(missingFfmpegMessage("ffmpeg"));
    fail(`freeze detection failed to start: ${err.message}`);
  }
  const log = `${res.stderr ?? ""}`;
  const freezes: Freeze[] = [];
  for (const line of log.split("\n")) {
    const start = line.match(/freeze_start:\s*([0-9.]+)/);
    if (start) {
      freezes.push({ start: Number(start[1]), end: null });
      continue;
    }
    const end = line.match(/freeze_end:\s*([0-9.]+)/);
    if (end && freezes.length > 0) {
      freezes[freezes.length - 1].end = Number(end[1]);
    }
  }

  return freezes;
}

/**
 * Finds the sync clapper: the moment `beginCueTimeline()` uncovered the page
 * after briefly blacking it out. Returns the source time of the first frame
 * after the black, or `null` when no clapper is in the footage.
 *
 * This is the one landmark both halves of the pipeline can see. Cue times are
 * wall-clock offsets measured in Node; the video has its own zero that
 * Playwright never discloses. Matching them by guesswork (the opening frozen
 * frame) does not survive a run where the first navigation resolved quickly
 * enough that there was no opening freeze — which is most of them.
 */
function detectClapper(file: string, duration: number): number | null {
  const res = spawnSync(
    "ffmpeg",
    [
      "-hide_banner",
      "-i",
      file,
      "-vf",
      "blackdetect=d=0.12:pic_th=0.99:pix_th=0.06",
      "-map",
      "0:v:0",
      "-f",
      "null",
      "-",
    ],
    { encoding: "utf8", maxBuffer: 64 * 1024 * 1024 },
  );
  if (res.error) return null;

  for (const line of `${res.stderr ?? ""}`.split("\n")) {
    const match = line.match(/black_start:\s*([0-9.]+)\s+black_end:\s*([0-9.]+)/);
    if (!match) continue;
    const end = Number(match[2]);
    // The clapper is at the head of the take, and a black stretch running to
    // the very end of the file is something else entirely.
    if (end < Math.min(duration - 1, 20)) return end;
  }

  return null;
}

interface TrimWindow {
  start: number;
  end: number;
  /**
   * Source time the cue timeline's `t = 0` corresponds to — the clapper's last
   * black frame, i.e. exactly when the recording called `beginCueTimeline()`.
   */
  anchor: number;
  /** How the anchor was established, for the run log. */
  anchorSource: "clapper" | "leading freeze" | "start of file";
}

/** Turns the clapper and the detected freezes into a [start, end] window worth keeping. */
function trimWindow(
  freezes: Freeze[],
  duration: number,
  clapper: number | null,
): TrimWindow {
  let start = 0;
  let end = duration;
  let anchor = 0;
  let anchorSource: TrimWindow["anchorSource"] = "start of file";

  if (clapper != null) {
    // Trim exactly at the clapper: everything before it is the black frame we
    // put there on purpose, plus whatever preceded it.
    anchor = clapper;
    anchorSource = "clapper";
    start = clapper;
  } else {
    const leading = freezes.find((f) => f.start <= 0.4);
    if (leading?.end != null && leading.end < duration - 1) {
      anchor = leading.end;
      anchorSource = "leading freeze";
      start = Math.max(0, leading.end - TRIM_PAD);
    }
  }

  const last = freezes[freezes.length - 1];
  if (last && last.start > start + 1) {
    const runsToEnd = last.end == null || last.end >= duration - 0.4;
    if (runsToEnd) {
      end = Math.min(duration, last.start + TRIM_PAD);
    }
  }

  // Never trim into nothing: fall back to the full clip if the maths went odd.
  if (!(end > start + 0.5)) {
    return { start: 0, end: duration, anchor, anchorSource };
  }

  return { start, end, anchor, anchorSource };
}

/**
 * Loads the cue list the recording wrote next to itself, with its times mapped
 * onto the *trimmed* timeline the filter graph will see.
 */
function readCueFile(recording: string): CueFile | null {
  const name = path.basename(path.dirname(recording));
  let file = path.join(cuesDir, `${name}.json`);
  if (!existsSync(file)) {
    // A take recorded before the cue file was named after the test output
    // directory (or by a hand-run spec) still deserves its choreography.
    const candidates = existsSync(cuesDir)
      ? readdirSync(cuesDir).filter((f) => f.endsWith(".json"))
      : [];
    if (candidates.length !== 1) return null;
    file = path.join(cuesDir, candidates[0]);
    console.log(
      `showcase: cue file  ${candidates[0]} does not match the take's name ` +
        `(${name}.json) but is the only one present — using it.`,
    );
  }

  return JSON.parse(readFileSync(file, "utf8")) as CueFile;
}

/** Default ease duration, mirrored from `crop-window.ts`, for the tail maths. */
const DEFAULT_TRANSITION_S = 0.6;

/** Source time at which the last cue's move has finished playing out. */
function lastCueEnd(file: CueFile, window: TrimWindow): number {
  return file.cues.reduce((latest, cue) => {
    const transition = (cue.transitionMs ?? DEFAULT_TRANSITION_S * 1000) / 1000;

    return Math.max(latest, window.anchor + cue.t + transition);
  }, 0);
}

/**
 * Keeps the tail trim from cutting the final camera move in half.
 *
 * The last cue eases back out to the full frame so the looping `<video>` joins
 * cleanly — but during that ease nothing on the *page* moves, which is exactly
 * what `freezedetect` calls a dead tail. Trimming it away leaves the loop
 * jumping from a zoomed frame to a wide one.
 */
function extendForCues(
  window: TrimWindow,
  file: CueFile,
  duration: number,
): TrimWindow {
  const needed = Math.min(duration, lastCueEnd(file, window) + 0.4);
  if (needed <= window.end) return window;

  return { ...window, end: needed };
}

/** Maps cue times onto the trimmed timeline the filter graph will see. */
function shiftCues(file: CueFile, window: TrimWindow): CueFile {
  const shift = window.anchor + CUE_OFFSET_S - window.start;

  return {
    ...file,
    cues: file.cues.map((cue) => ({ ...cue, t: cue.t + shift })),
  };
}

/**
 * The camera move, as a filter chain over the browser take.
 *
 * `zoompan` rather than a `crop` with expression-driven `w`/`h`, because a crop
 * whose output size changes per frame forces a filter-link reconfiguration
 * ffmpeg does not handle reliably mid-stream. See `crop-window.ts` for the
 * coordinate mapping.
 */
function buildCameraFilter(series: CueSeries | null, source: VideoInfo): string {
  const parts = [`fps=${OUTPUT_FPS}`];
  if (series && !isIdentitySeries(series)) {
    const exprs = buildZoompanExpressions(series, `on/${OUTPUT_FPS}`);
    parts.push(
      `zoompan=z='${exprs.zoom}':x='${exprs.x}':y='${exprs.y}':d=1:` +
        `s=${source.width}x${source.height}:fps=${OUTPUT_FPS}`,
    );
  }
  parts.push(
    `scale=${PUBLISHED_WIDTH}:${PUBLISHED_HEIGHT}:flags=lanczos`,
    "setsar=1",
    "format=yuv420p",
  );

  return parts.join(",");
}

/**
 * Both published encodes are 960×600 at 10 fps, which keeps each under 500 KB:
 * the docs column is narrower than 960 px anyway, and the cut is typing and
 * page loads, not motion. Text stays readable down to the terminal logs.
 */
const PUBLISHED_FILTER = ["-vf", "fps=10,scale=960:600:flags=lanczos"];

/** `scm=1` is SVT-AV1's screen-content mode: it halves this cut at equal CRF. */
const AV1_ARGS = [
  ...PUBLISHED_FILTER,
  "-c:v",
  "libsvtav1",
  "-crf",
  "50",
  "-preset",
  "4",
  "-g",
  "600",
  "-svtav1-params",
  "scm=1",
];

/**
 * H.264 tuned for a screen capture: large GOP (almost nothing moves between
 * keyframes), `animation` tuning (flat colour, hard edges — nothing like film
 * grain), and a high enough CRF that the file stays under 500 KB too.
 */
const H264_ARGS = [
  ...PUBLISHED_FILTER,
  "-c:v",
  "libx264",
  "-crf",
  "30",
  "-preset",
  "veryslow",
  "-tune",
  "animation",
  "-g",
  "600",
  "-profile:v",
  "high",
  "-level:v",
  "4.0",
];

/** Near-lossless intermediate: everything published is re-encoded from this. */
const MASTER_ARGS = [
  "-c:v",
  "libx264",
  "-crf",
  "14",
  "-preset",
  "veryfast",
  "-tune",
  "animation",
];

function humanSize(file: string): string {
  const bytes = statSync(file).size;

  return bytes < 1024 * 1024
    ? `${Math.round(bytes / 1024)} KB`
    : `${(bytes / 1024 / 1024).toFixed(2)} MB`;
}

/** Re-encodes the master into a published file. */
function transcode(
  output: string,
  codecArgs: string[],
  what: string,
  trimTo?: number,
  trimFrom?: number,
): void {
  rmSync(output, { force: true });
  run(
    "ffmpeg",
    [
      "-hide_banner",
      "-loglevel",
      "error",
      "-y",
      ...(trimFrom ? ["-ss", trimFrom.toFixed(3)] : []),
      "-i",
      masterFile,
      ...(trimTo ? ["-to", trimTo.toFixed(3)] : []),
      "-an",
      ...codecArgs,
      "-pix_fmt",
      "yuv420p",
      "-movflags",
      "+faststart",
      output,
    ],
    what,
  );
}

/**
 * Publishes a still at the documented 1280×800.
 *
 * The recording screenshots at 2×, so the raw stills are 2560×1600. Spec
 * 2026-09-05-03 decided the published catalog stays at 1×; both sizes are
 * printed so the decision can be re-checked against real numbers rather than
 * re-argued.
 */
function publishStill(src: string, dst: string, compact = false): string {
  // A feature capture publishes many stills, and the docs are embedded in the
  // binary: those are halved, whatever their frame, and reduced to a 256
  // colour palette, which a flat UI survives unchanged at under half the size.
  const filter = compact
    ? "scale=iw/2:ih/2:flags=lanczos,split[full][sample];" +
      "[sample]palettegen=max_colors=256:stats_mode=single[palette];" +
      "[full][palette]paletteuse=dither=sierra2_4a"
    : `scale=${PUBLISHED_WIDTH}:${PUBLISHED_HEIGHT}:flags=lanczos`;
  mkdirSync(path.dirname(dst), { recursive: true });
  rmSync(dst, { force: true });
  run(
    "ffmpeg",
    [
      "-hide_banner",
      "-loglevel",
      "error",
      "-y",
      "-i",
      src,
      "-vf",
      filter,
      dst,
    ],
    `still downscale (${path.basename(src)})`,
  );

  const published = compact
    ? "at half size, 256 colours"
    : `at ${PUBLISHED_WIDTH}×${PUBLISHED_HEIGHT}`;

  return `${humanSize(dst)} ${published}, ` +
    `${humanSize(src)} at source resolution`;
}

/**
 * Publishes the stills of a feature capture: every `<feature>-*.png` of the
 * stills directory goes to `solidping-docs/static/showcase/<feature>/`, without the
 * prefix, at half the 2× size it was captured at and on a 256 colour palette.
 * Half rather than 1280×800, because a feature capture also films the phone
 * layout.
 *
 * `--feature-stills <feature>`, e.g. `make showcase-mqtt-listening`. English
 * only: like the Tour page's stills, the docs embed one language.
 */
function publishFeatureStills(feature: string): void {
  const prefix = `${feature}-`;
  const stills = existsSync(stillsDir)
    ? readdirSync(stillsDir)
        .filter((name) => name.startsWith(prefix) && name.endsWith(".png"))
        .sort()
    : [];
  if (stills.length === 0) {
    fail(
      `No ${prefix}*.png under ${stillsDir}: record the capture first ` +
        `(showcase/specs/${feature}.showcase.ts).`,
    );
  }
  const dst = path.join(publishDir, feature);
  rmSync(dst, { recursive: true, force: true });
  for (const name of stills) {
    const to = path.join(dst, name.slice(prefix.length));
    const report = publishStill(path.join(stillsDir, name), to, true);
    console.log(
      `showcase: wrote      ${path.relative(process.cwd(), to)} (${report})`,
    );
  }
}

/** The captions, in order. */
function labelSpecs(): LabelSpec[] {
  return [
    { atCue: null, text: CAPTIONS.run, holdS: LABEL_HOLD_S },
    { atCue: "login", text: CAPTIONS.login, holdS: LABEL_HOLD_S },
    { atCue: "checks-list", text: CAPTIONS.check, holdS: LABEL_HOLD_S },
    {
      atCue: "detail-page",
      text: CAPTIONS.results,
      holdS: LABEL_HOLD_S,
    },
  ];
}

/**
 * Publishes the three stills of the take recorded in `SHOWCASE_LOCALE`.
 * English goes to the usual committed paths; any other locale to
 * `output/published/<locale>/`. On its own (`--stills-only`, i.e.
 * `make showcase-stills`) it needs no terminal segment and cuts nothing.
 */
function publishStillsOnly(): void {
  const locale = LOCALE;
  const sub = localeSubdir(locale);
  const src = path.join(stillsDir, sub);
  const dst = sub ? path.join(localizedPublishDir, sub) : publishDir;
  const missing: string[] = [];
  for (const { still } of PUBLISHED_STILLS) {
    const from = path.join(src, still);
    if (!existsSync(from)) {
      missing.push(still);
      continue;
    }
    const to = path.join(dst, still);
    console.log(
      `showcase: wrote      ${path.relative(process.cwd(), to)} (${publishStill(from, to)})`,
    );
  }
  if (missing.length > 0) {
    fail(
      `The ${locale} take did not produce these still frames: ${missing.join(", ")}. ` +
        `Expected them under ${src}.`,
    );
  }
}

async function main(): Promise<void> {
  if (process.argv.includes("--stills-only")) {
    publishStillsOnly();
    return;
  }
  const featureFlag = process.argv.indexOf("--feature-stills");
  if (featureFlag !== -1) {
    const feature = process.argv[featureFlag + 1];
    if (!feature || !/^[a-z0-9-]+$/.test(feature)) {
      fail("--feature-stills needs the name of a capture, e.g. mqtt-listening.");
    }
    publishFeatureStills(feature);
    return;
  }
  assertEncoders();

  const terminal = requireTerminalSegment();
  const terminalInfo = probeVideo(terminal);

  const recording = findRecording();
  const source = probeVideo(recording);
  const clapper = detectClapper(recording, source.duration);
  const rawCues = readCueFile(recording);
  let window = trimWindow(detectFreezes(recording), source.duration, clapper);
  if (rawCues) window = extendForCues(window, rawCues, source.duration);

  console.log(
    `showcase: terminal   ${path.relative(showcaseDir, terminal)} ` +
      `(${terminalInfo.duration.toFixed(2)}s, ${terminalInfo.width}×${terminalInfo.height})`,
  );
  console.log(
    `showcase: source     ${path.relative(showcaseDir, recording)} ` +
      `(${source.duration.toFixed(2)}s, ${source.width}×${source.height})`,
  );
  console.log(
    `showcase: trimmed to ${window.start.toFixed(2)}s → ${window.end.toFixed(2)}s ` +
      `(${(window.end - window.start).toFixed(2)}s kept)`,
  );

  const cues = rawCues ? shiftCues(rawCues, window) : null;
  const series = cues
    ? resolveCues(cues, { width: source.width, height: source.height })
    : null;
  if (series) {
    console.log(
      `showcase: cues       ${series.keys.length} points, ` +
        `max zoom ${Math.max(...series.keys.map((k) => k.zoom)).toFixed(2)}× ` +
        `(anchor ${window.anchor.toFixed(2)}s from the ${window.anchorSource}` +
        `${CUE_OFFSET_S ? `, offset ${CUE_OFFSET_S.toFixed(3)}s` : ""})`,
    );
  } else {
    fail(
      `No cue file found for this take (expected one under ${cuesDir}). The ` +
        "burned-in captions are anchored to cues, so a cut cannot be assembled " +
        "without one — check that the recording reached its writeCues() call.",
    );
  }

  if (window.anchorSource !== "clapper") {
    console.warn(
      "showcase: WARNING   no sync clapper found in the footage, so the cue " +
        `timeline was anchored on the ${window.anchorSource} instead. The zooms ` +
        "are probably early or late; check a few frames and nudge with " +
        "SHOWCASE_CUE_OFFSET_MS.",
    );
  }

  // ---- the edit -----------------------------------------------------------

  const planCues = (cues as CueFile).cues.map((cue) => ({
    t: cue.t,
    label: cue.label,
  }));
  const browserDuration = window.end - window.start;
  const plan = buildSegmentPlan({
    cues: planCues,
    sourceDuration: browserDuration,
    edits: EDITS,
  });
  for (const note of plan.notes) {
    console.log(`showcase: edit       ${note}`);
  }

  const offsetS = Math.max(0, terminalInfo.duration - XFADE_S);
  const outputDuration = offsetS + plan.outputDuration;
  const lowerThirds: LabelWindow[] = buildLabelWindows({
    plan,
    cues: planCues,
    labels: labelSpecs(),
    offsetS,
    outputDuration,
  });
  const speedTags: LabelWindow[] = buildSpeedTagWindows(plan, offsetS);
  const captions = [...lowerThirds, ...speedTags];

  const images = await renderLabelImages(
    captions.map((caption) => caption.text),
    labelsDir,
  );
  const place = (caption: LabelWindow, x: string, y: string): OverlayWindow => {
    const image = images.get(caption.text);
    if (!image) fail(`No caption image was rendered for "${caption.text}".`);

    return { ...caption, file: image.file, x, y };
  };
  const overlayWindows: OverlayWindow[] = [
    ...lowerThirds.map((caption) => place(caption, LABEL_X, LABEL_Y)),
    ...speedTags.map((caption) => place(caption, TAG_X, TAG_Y)),
  ];

  // ---- the master ---------------------------------------------------------
  //
  // One, now. There used to be a second, stripped one feeding the README GIF:
  // measured on this cut at 800 px / 6 fps, the terminal segment costs ~55 KB
  // per GIF frame (a scrolling log changes every pixel of every frame) against
  // ~3 KB for the dashboard, and the camera move nearly doubles the rest for
  // the same reason, which put the full cut at 6 MB even at 5 fps and 96
  // colours. Embedding a real video instead of a GIF is what retired that
  // trade-off: H.264 is unbothered by either, so the README now shows the same
  // master everything else derives from.

  const speed = buildSpeedFilters(plan, {
    inLabel: "cam",
    outLabel: "browser",
    fps: OUTPUT_FPS,
  });

  /** Assembles one master and returns its measured duration. */
  const assemble = (opts: {
    output: string;
    camera: boolean;
    terminal: boolean;
    captions: OverlayWindow[];
    what: string;
  }): number => {
    // With no terminal segment in front, the browser take starts at zero, so
    // every caption slides back by the offset the join would have added.
    const shift = opts.terminal ? 0 : -offsetS;
    const shifted = opts.captions
      .map((caption) => ({
        ...caption,
        start: caption.start + shift,
        end: caption.end + shift,
      }))
      .filter((caption) => caption.end > 0)
      .map((caption) => ({ ...caption, start: Math.max(0, caption.start) }));

    const firstInput = opts.terminal ? 2 : 1;
    const overlay = buildOverlayPlan(shifted, {
      firstInput,
      baseLabel: opts.terminal ? "joined" : "browsertb",
      outLabel: "cut",
      fadeS: LABEL_FADE_S,
      fps: OUTPUT_FPS,
    });

    // `settb=AVTB` on both sides of the xfade is load-bearing: `trim`/`setpts`
    // leave the browser branch on ffmpeg's microsecond timebase while the
    // terminal branch keeps 1/25 from `fps`, and xfade refuses two inputs whose
    // timebases disagree ("First input link main timebase do not match").
    const graph = [
      `[0:v]${buildCameraFilter(opts.camera ? series : null, source)}[cam]`,
      ...(speed ?? ["[cam]null[browser]"]),
      "[browser]settb=AVTB,setsar=1,format=yuv420p[browsertb]",
      ...(opts.terminal
        ? [
            `[1:v]fps=${OUTPUT_FPS},scale=${PUBLISHED_WIDTH}:${PUBLISHED_HEIGHT}:` +
              "force_original_aspect_ratio=decrease," +
              `pad=${PUBLISHED_WIDTH}:${PUBLISHED_HEIGHT}:(ow-iw)/2:(oh-ih)/2,` +
              "setsar=1,format=yuv420p,settb=AVTB[terminal]",
            `[terminal][browsertb]xfade=transition=fade:duration=${XFADE_S}:` +
              `offset=${offsetS.toFixed(3)}[joined]`,
          ]
        : []),
      ...overlay.filters,
    ].join(";");

    rmSync(opts.output, { force: true });
    run(
      "ffmpeg",
      [
        "-hide_banner", "-loglevel", "error", "-y",
        "-ss", window.start.toFixed(3),
        "-to", window.end.toFixed(3),
        "-i", recording,
        ...(opts.terminal ? ["-i", terminal] : []),
        ...overlay.inputs.flatMap((input) => [
          "-loop", "1",
          "-t", input.durationS.toFixed(3),
          "-i", input.file,
        ]),
        "-filter_complex", graph,
        "-map", "[cut]",
        "-an",
        ...MASTER_ARGS,
        "-pix_fmt", "yuv420p",
        opts.output,
      ],
      opts.what,
    );

    return probeVideo(opts.output).duration;
  };

  mkdirSync(outputDir, { recursive: true });

  const masterDuration = assemble({
    output: masterFile,
    camera: true,
    terminal: true,
    captions: overlayWindows,
    what: "master assembly",
  });
  console.log(
    `showcase: master     ${path.relative(showcaseDir, masterFile)} ` +
      `(${masterDuration.toFixed(2)}s = ${terminalInfo.duration.toFixed(2)}s ` +
      `terminal + ${plan.outputDuration.toFixed(2)}s browser − ` +
      `${XFADE_S.toFixed(2)}s crossfade)`,
  );
  console.log(
    `showcase: captions   ${captions
      .map((c) => `"${c.text}" ${c.start.toFixed(1)}–${c.end.toFixed(1)}s`)
      .join(", ")}`,
  );

  // ---- everything published derives from that master ----------------------

  // A localized cut is published next to its stills, outside the repo's
  // committed (English-only) media.
  const sub = localeSubdir(LOCALE);
  const videoDir = sub ? path.join(localizedPublishDir, sub) : publishDir;
  mkdirSync(videoDir, { recursive: true });

  const av1Out = path.join(videoDir, PUBLISHED_VIDEO_AV1);
  transcode(av1Out, AV1_ARGS, "AV1 re-encode (libsvtav1)");
  console.log(
    `showcase: wrote      ${path.relative(process.cwd(), av1Out)} (${humanSize(av1Out)}, AV1)`,
  );

  const h264Out = path.join(videoDir, PUBLISHED_VIDEO_H264);
  transcode(h264Out, H264_ARGS, "H.264 re-encode (libx264)");
  console.log(
    `showcase: wrote      ${path.relative(process.cwd(), h264Out)} (${humanSize(h264Out)}, H.264)`,
  );

  // The dashboard-only cut starts where the "First check" caption does, on the
  // checks list.
  const firstCheck = lowerThirds.find((c) => c.text === CAPTIONS.check);
  if (!firstCheck) fail(`No "${CAPTIONS.check}" caption to start the dashboard cut at.`);
  const dashboardDir = path.join(localizedPublishDir, LOCALE);
  mkdirSync(dashboardDir, { recursive: true });
  for (const [file, args, codec] of [
    [DASHBOARD_VIDEO_AV1, AV1_ARGS, "AV1"],
    [DASHBOARD_VIDEO_H264, H264_ARGS, "H.264"],
  ] as const) {
    const out = path.join(dashboardDir, file);
    transcode(out, [...args], `dashboard cut (${codec})`, undefined, firstCheck.start);
    console.log(
      `showcase: wrote      ${path.relative(process.cwd(), out)} (${humanSize(out)}, ${codec}, dashboard only)`,
    );
  }

  if (sub) {
    publishStillsOnly();
    console.log(
      `showcase: done. The ${LOCALE} cut and stills are in ` +
        `${path.relative(process.cwd(), videoDir)}; copy them into the website's ` +
        `static/img/showcase/${sub}/.`,
    );
    return;
  }

  mkdirSync(screenshotsDir, { recursive: true });

  const missing: string[] = [];
  for (const { still, readme } of PUBLISHED_STILLS) {
    const src = path.join(stillsDir, still);
    if (!existsSync(src)) {
      missing.push(still);
      continue;
    }
    const dst = path.join(publishDir, still);
    console.log(
      `showcase: wrote      ${path.relative(process.cwd(), dst)} (${publishStill(src, dst)})`,
    );
    const readmeDst = path.join(screenshotsDir, readme);
    publishStill(src, readmeDst);
    console.log(
      `showcase: wrote      ${path.relative(process.cwd(), readmeDst)} (${humanSize(readmeDst)})`,
    );
  }
  if (missing.length > 0) {
    fail(
      `The recording did not produce these still frames: ${missing.join(", ")}. ` +
        `Expected them under ${stillsDir} — check the showcase spec's still() calls.`,
    );
  }

  for (const retired of RETIRED) {
    if (existsSync(retired)) {
      rmSync(retired, { force: true });
      console.log(
        `showcase: removed    ${path.relative(process.cwd(), retired)} (retired cut)`,
      );
    }
  }

  console.log(
    `showcase: done. Commit the assets under ${publishDir} (solidping-docs ` +
      "repository) and res/screenshots/.",
  );
  // Repo-relative, not cwd-relative: `make showcase-cut` runs this from
  // web/dash0, and "../docs/static/showcase/…" is not a path anyone can paste.
  const repoRoot = path.resolve(showcaseDir, "../../..");
  console.log(
    "showcase: README     the video README.md embeds is NOT written by this " +
      `script. To refresh it, upload ${path.relative(repoRoot, h264Out)} to a ` +
      "GitHub issue comment, POST the comment, and paste the resulting " +
      "github.com/user-attachments/assets/… URL into README.md — see " +
      'web/dash0/showcase/README.md, "Refreshing the README video".',
  );
}

main().catch((err: unknown) => {
  if (err instanceof PipelineError) {
    console.error(`\nshowcase: ${err.message}\n`);
    process.exit(1);
  }
  throw err;
});
