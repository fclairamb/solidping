/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it } from "vitest";
import i18n, { i18nReady } from "./i18n";

// The static index.html says lang="en". When the app renders another
// language, a stale lang makes the browser offer to auto-translate a page
// that is already in the visitor's language, and the translator's DOM edits
// then crash React reconciliation (removeChild NotFoundError).
describe("<html lang> follows the rendered language", () => {
  afterEach(async () => {
    await i18n.changeLanguage("en");
  });

  it("is the rendered language after a change", async () => {
    await i18nReady;
    await i18n.changeLanguage("es");
    expect(document.documentElement.lang).toBe("es");

    await i18n.changeLanguage("en");
    expect(document.documentElement.lang).toBe("en");
  });

  it("uses the base language for a regional variant", async () => {
    await i18n.changeLanguage("fr-CA");
    expect(document.documentElement.lang).toBe("fr");
  });

  it("maps Simplified Chinese variants to zh", async () => {
    await i18n.changeLanguage("zh-Hans");
    expect(document.documentElement.lang).toBe("zh");

    await i18n.changeLanguage("zh-CN");
    expect(document.documentElement.lang).toBe("zh");
  });

  it("uses the full region tag for a shipped regional variant", async () => {
    await i18n.changeLanguage("pt-BR");
    expect(document.documentElement.lang).toBe("pt-BR");
  });

  it("maps bare pt to pt-PT", async () => {
    await i18n.changeLanguage("pt");
    expect(document.documentElement.lang).toBe("pt-PT");
  });
});
