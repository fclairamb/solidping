// An <input type="datetime-local"> holds a wall-clock time with no zone, and
// `new Date(value)` reads it back as the browser's local time. Filling it from
// `toISOString()` (UTC) shifted every saved date by the UTC offset (#1252).

/** Formats an instant as the browser's local wall-clock, `YYYY-MM-DDTHH:mm`. */
export function toDatetimeLocalValue(date: Date | string = new Date()): string {
  const d = new Date(date);
  const pad = (n: number) => String(n).padStart(2, "0");
  return (
    `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}` +
    `T${pad(d.getHours())}:${pad(d.getMinutes())}`
  );
}
