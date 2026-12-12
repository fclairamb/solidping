import { describe, expect, test } from "bun:test";
import {
  DEFAULT_REFRESH_MS,
  capToPageInterval,
  pageRefetchInterval,
} from "./refresh-interval";

describe("pageRefetchInterval", () => {
  test("30 s until the first payload", () => {
    expect(pageRefetchInterval(undefined)).toBe(DEFAULT_REFRESH_MS);
  });

  test("follows the page's value", () => {
    expect(pageRefetchInterval(15)).toBe(15_000);
    expect(pageRefetchInterval(300)).toBe(300_000);
  });

  test("0 turns polling off", () => {
    expect(pageRefetchInterval(0)).toBe(false);
  });

  test("an explicit override wins", () => {
    expect(pageRefetchInterval(15, 5_000)).toBe(5_000);
    expect(pageRefetchInterval(0, 5_000)).toBe(5_000);
  });
});

describe("capToPageInterval", () => {
  test("takes the smaller of the two", () => {
    expect(capToPageInterval(30_000, 15)).toBe(15_000);
    expect(capToPageInterval(15_000, 60)).toBe(15_000);
  });

  test("0 and unknown leave the adaptive value", () => {
    expect(capToPageInterval(30_000, 0)).toBe(30_000);
    expect(capToPageInterval(30_000, undefined)).toBe(30_000);
  });
});
