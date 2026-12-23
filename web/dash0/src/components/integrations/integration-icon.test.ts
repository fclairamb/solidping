import { describe, expect, it } from "vitest";
import "@/i18n";
import { CAPABILITIES, type ConnectionType } from "@/api/hooks";
import { integrationLabel } from "./integration-icon";

// Types whose product name is written exactly like the raw type.
const LABEL_IS_TYPE: ConnectionType[] = ["ntfy"];

describe("integrationLabel", () => {
  // CAPABILITIES is a Record over ConnectionType, so it lists every type.
  it.each(Object.keys(CAPABILITIES) as ConnectionType[])(
    "has a label for %s",
    (type) => {
      const label = integrationLabel(type);
      expect(label).toBeTruthy();
      // i18next returns the key when the translation is missing.
      expect(label).not.toMatch(/channelLabels|channels\./);
      if (!LABEL_IS_TYPE.includes(type)) expect(label).not.toBe(type);
    },
  );

  it("names the Telegram bot like the other bots", () => {
    expect(integrationLabel("telegram-bot")).toBe("Telegram (bot)");
    expect(integrationLabel("msteams-bot")).toBe("Teams (bot)");
  });
});
