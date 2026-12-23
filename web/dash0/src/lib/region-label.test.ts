import { afterEach, describe, expect, it } from "vitest";

import { localizeFieldError } from "@/hooks/use-check-validation";
import i18n from "@/i18n";
import {
  DEFAULT_REGION_SLUG,
  regionDisplayLabel,
  regionName,
  sortRegionSlugs,
} from "@/lib/region-label";

const REGIONS = [
  { slug: "default", emoji: "🇪🇺", name: "EU1 (default)" },
  { slug: "us-1", emoji: "🇺🇸", name: "US1" },
];

describe("regionDisplayLabel", () => {
  it("renders '{emoji} {name}' for a defined region", () => {
    expect(regionDisplayLabel(REGIONS, "default")).toBe("🇪🇺 EU1 (default)");
    expect(regionDisplayLabel(REGIONS, "us-1")).toBe("🇺🇸 US1");
  });

  it("falls back to the raw slug when the region has no definition", () => {
    expect(regionDisplayLabel(REGIONS, "ap-southeast-9")).toBe("ap-southeast-9");
  });

  it("falls back to the raw slug while definitions are still loading", () => {
    expect(regionDisplayLabel(undefined, "us-1")).toBe("us-1");
  });

  it("localizes the built-in seed region ({slug: 'default', name: 'Default'})", async () => {
    const SEED = { slug: "default", emoji: "📍", name: "Default" };
    // English keeps the short "Default" label the API seeds (the E2E spec pins
    // "📍 Default"); the Portuguese catalogs render it as the UI language.
    expect(regionName(SEED)).toBe("Default");
    expect(regionDisplayLabel([SEED], "default")).toBe("📍 Default");
    try {
      await i18n.changeLanguage("pt-BR");
      expect(regionName(SEED)).toBe("Padrão");
      expect(regionDisplayLabel([SEED], "default")).toBe("📍 Padrão");
      await i18n.changeLanguage("pt-PT");
      expect(regionName(SEED)).toBe("Predefinida");
      await i18n.changeLanguage("ru");
      expect(regionName(SEED)).toBe("По умолчанию");
      expect(regionDisplayLabel([SEED], "default")).toBe("📍 По умолчанию");
      await i18n.changeLanguage("pl");
      expect(regionName(SEED)).toBe("Domyślny");
      expect(regionDisplayLabel([SEED], "default")).toBe("📍 Domyślny");
      await i18n.changeLanguage("ja");
      expect(regionName(SEED)).toBe("デフォルト");
      expect(regionDisplayLabel([SEED], "default")).toBe("📍 デフォルト");
      await i18n.changeLanguage("ko");
      expect(regionName(SEED)).toBe("기본");
      expect(regionDisplayLabel([SEED], "default")).toBe("📍 기본");
      await i18n.changeLanguage("it");
      expect(regionName(SEED)).toBe("Predefinita");
      expect(regionDisplayLabel([SEED], "default")).toBe("📍 Predefinita");
      await i18n.changeLanguage("uk");
      expect(regionName(SEED)).toBe("За замовчуванням");
      expect(regionDisplayLabel([SEED], "default")).toBe("📍 За замовчуванням");
    } finally {
      await i18n.changeLanguage("en");
    }
  });

  it("keeps an operator's own name for a renamed default region", () => {
    const RENAMED = { slug: "default", emoji: "🇪🇺", name: "EU1 (default)" };
    expect(regionName(RENAMED)).toBe("EU1 (default)");
    expect(regionDisplayLabel([RENAMED], "default")).toBe("🇪🇺 EU1 (default)");
  });

  it("exposes the built-in slug constant", () => {
    expect(DEFAULT_REGION_SLUG).toBe("default");
  });
});

describe("localizeFieldError placement rules", () => {
  afterEach(async () => {
    await i18n.changeLanguage("en");
  });

  it("translates a placement finding by its rule", async () => {
    await i18n.changeLanguage("pt-BR");
    const field = {
      name: "regions",
      message: "english",
      code: "INVALID_CONFIG",
      rule: "noEligibleRegion",
    };
    expect(localizeFieldError(field).message).toBe(
      "Nenhuma região de nuvem pode executar este monitor automaticamente (verifique o pool de regiões e as capacidades das regiões), por isso ele não pode ser posicionado.",
    );
  });

  it("uses the English catalog string in the default locale", () => {
    const field = {
      name: "regions",
      message: "english",
      code: "INVALID_CONFIG",
      rule: "noEligibleRegion",
    };
    expect(localizeFieldError(field).message).toBe(
      'No cloud region can run this check automatically (check the region pool and the regions\' capabilities), so it cannot be placed.',
    );
  });

  it("keeps the server message for an unknown rule", () => {
    const field = {
      name: "regions",
      message: "some future server wording",
      code: "INVALID_CONFIG",
      rule: "someNewRule",
    };
    expect(localizeFieldError(field).message).toBe("some future server wording");
  });
});

describe("sortRegionSlugs", () => {
  const MIXED_REGIONS = [
    { slug: "default", emoji: "🇪🇺", name: "EU1 (default)" },
    { slug: "us-1", emoji: "🇺🇸", name: "US1" },
    { slug: "@acmetech/s3ns-paris", emoji: "🇫🇷", name: "S3NS Paris prod", private: true },
    { slug: "@acmetech/aws-lyon", emoji: "🇫🇷", name: "AWS Lyon", private: true },
  ];

  it("puts standard regions before custom/private regions", () => {
    expect(
      sortRegionSlugs(MIXED_REGIONS, ["@acmetech/s3ns-paris", "default"]),
    ).toEqual(["default", "@acmetech/s3ns-paris"]);
  });

  it("no longer lets an @-prefixed slug jump the queue via plain string sort", () => {
    // Plain Array.prototype.sort() would put '@acmetech/s3ns-paris' before
    // 'default' and 'us-1' because '@' < ASCII letters. The canonical order
    // must keep standard regions first regardless of slug spelling.
    const slugs = ["@acmetech/s3ns-paris", "us-1", "default"];
    expect(sortRegionSlugs(MIXED_REGIONS, slugs)).toEqual([
      "default",
      "us-1",
      "@acmetech/s3ns-paris",
    ]);
  });

  it("sorts alphabetically by display name within each group, case-insensitively", () => {
    const standard = [
      { slug: "zebra", emoji: "🏳️", name: "alpha region" },
      { slug: "alpha", emoji: "🏳️", name: "Zebra Region" },
    ];
    expect(sortRegionSlugs(standard, ["alpha", "zebra"])).toEqual([
      "zebra",
      "alpha",
    ]);

    expect(
      sortRegionSlugs(MIXED_REGIONS, [
        "@acmetech/s3ns-paris",
        "@acmetech/aws-lyon",
      ]),
    ).toEqual(["@acmetech/aws-lyon", "@acmetech/s3ns-paris"]);
  });

  it("groups slugs with no matching definition after defined customs, sorted by raw slug", () => {
    expect(
      sortRegionSlugs(MIXED_REGIONS, [
        "zz-unknown",
        "@acmetech/s3ns-paris",
        "default",
        "aa-unknown",
      ]),
    ).toEqual([
      "default",
      "@acmetech/s3ns-paris",
      "aa-unknown",
      "zz-unknown",
    ]);
  });

  it("returns an empty array for an empty input without touching the source array", () => {
    expect(sortRegionSlugs(MIXED_REGIONS, [])).toEqual([]);
  });

  it("works when no region definitions are available yet (all slugs unknown, sorted by slug)", () => {
    expect(sortRegionSlugs(undefined, ["b-slug", "a-slug"])).toEqual([
      "a-slug",
      "b-slug",
    ]);
  });
});
