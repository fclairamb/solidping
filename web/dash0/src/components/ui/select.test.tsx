import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./select";

// The Radix trigger must pass id, aria-label and aria-labelledby straight
// through to the rendered combobox button — callers rely on it to give every
// `role="combobox"` an accessible name that identifies the field, not just the
// current value.
describe("SelectTrigger prop forwarding", () => {
  it("forwards aria-label to the combobox", () => {
    const html = renderToStaticMarkup(
      <Select>
        <SelectTrigger aria-label="Check period" data-testid="check-period-select">
          <SelectValue placeholder="Pick one" />
        </SelectTrigger>
      </Select>,
    );
    expect(html).toContain('role="combobox"');
    expect(html).toContain('aria-label="Check period"');
    expect(html).toContain('data-testid="check-period-select"');
  });

  it("forwards id and aria-labelledby to the combobox", () => {
    const html = renderToStaticMarkup(
      <Select>
        <SelectTrigger id="check-reminder-interval" aria-labelledby="check-reminder-interval-label">
          <SelectValue placeholder="Pick one" />
        </SelectTrigger>
      </Select>,
    );
    expect(html).toContain('id="check-reminder-interval"');
    expect(html).toContain('aria-labelledby="check-reminder-interval-label"');
  });

  it("renders items so the closed trigger still names the field via the label", () => {
    const html = renderToStaticMarkup(
      <Select defaultValue="30">
        <SelectTrigger id="check-reminder-interval" aria-label="Reminder interval">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="30">30 minutes</SelectItem>
        </SelectContent>
      </Select>,
    );
    expect(html).toContain('aria-label="Reminder interval"');
  });
});
