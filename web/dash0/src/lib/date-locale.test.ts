import { format } from "date-fns";
import { describe, expect, it } from "vitest";
import { de, enUS, es, fr, ja, ko, pl, it as dateFnsIt, ptBR, pt, ru, uk as dateFnsUk, zhCN } from "date-fns/locale";
import { dateFnsLocale } from "./date-locale";

describe("dateFnsLocale", () => {
  it("maps supported languages", () => {
    expect(dateFnsLocale("fr")).toBe(fr);
    expect(dateFnsLocale("de")).toBe(de);
    expect(dateFnsLocale("es")).toBe(es);
    expect(dateFnsLocale("zh")).toBe(zhCN);
    expect(dateFnsLocale("ru")).toBe(ru);
    expect(dateFnsLocale("pl")).toBe(pl);
    expect(dateFnsLocale("ja")).toBe(ja);
    expect(dateFnsLocale("ko")).toBe(ko);
    expect(dateFnsLocale("it")).toBe(dateFnsIt);
    expect(dateFnsLocale("uk")).toBe(dateFnsUk);
    expect(dateFnsLocale("en")).toBe(enUS);
    expect(dateFnsLocale("fr-CA")).toBe(fr);
    expect(dateFnsLocale("pt-BR")).toBe(ptBR);
    expect(dateFnsLocale("pt-PT")).toBe(pt);
    expect(dateFnsLocale("pt")).toBe(pt);
    expect(dateFnsLocale("pt-AO")).toBe(pt);
    expect(dateFnsLocale("PT_BR")).toBe(ptBR);
  });

  it("falls back to enUS", () => {
    expect(dateFnsLocale("xx")).toBe(enUS);
    expect(dateFnsLocale(undefined)).toBe(enUS);
  });

  it("prints localized month names", () => {
    const d = new Date(2026, 10, 17, 20, 48, 32);
    expect(format(d, "MMM d, HH:mm:ss", { locale: dateFnsLocale("fr") })).toContain("nov.");
    expect(format(d, "MMM d, HH:mm:ss", { locale: dateFnsLocale("en") })).toContain("Nov");
  });
});
