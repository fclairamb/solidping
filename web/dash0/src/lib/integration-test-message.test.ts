import { describe, expect, test } from "vitest";
import type { TFunction } from "i18next";
import en from "@/locales/en/integrations.json";
import { integrationErrorMessage } from "./integration-test-message";

const t = ((key: string) => {
  const [group, leaf] = key.split(".");
  return (en as unknown as Record<string, Record<string, string>>)[group][leaf];
}) as unknown as TFunction;

describe("integrationErrorMessage", () => {
  test("every code of the API has a sentence", () => {
    for (const code of [
      "TELEGRAM_CHAT_IS_BOT",
      "TELEGRAM_CHAT_NOT_FOUND",
      "TELEGRAM_BOT_BLOCKED",
      "TELEGRAM_UNAUTHORIZED",
      "TELEGRAM_RATE_LIMITED",
      "TELEGRAM_UNREACHABLE",
      "TELEGRAM_WEBHOOK_ACTIVE",
    ]) {
      expect(integrationErrorMessage(code, t)).toBeTruthy();
    }
  });

  test("an unknown code, or none, has none", () => {
    expect(integrationErrorMessage(undefined, t)).toBeUndefined();
    expect(integrationErrorMessage("SOMETHING_ELSE", t)).toBeUndefined();
    expect(integrationErrorMessage("toString", t)).toBeUndefined();
  });
});
