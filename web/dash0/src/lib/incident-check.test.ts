import { describe, expect, it } from "vitest";
import { lastKnownCheckName, liveCheckUid } from "./incident-check";

const UID = "11111111-1111-4111-8111-111111111111";

describe("liveCheckUid", () => {
  it("returns the uid when the API found the check", () => {
    expect(liveCheckUid({ checkUid: UID, checkName: "API" })).toBe(UID);
    expect(liveCheckUid({ checkUid: UID, checkSlug: "api" })).toBe(UID);
  });

  it("returns nothing for a deleted check, whose uid stays on the incident", () => {
    expect(liveCheckUid({ checkUid: UID })).toBeUndefined();
    expect(liveCheckUid({})).toBeUndefined();
  });
});

describe("lastKnownCheckName", () => {
  it("takes the newest name recorded for that check", () => {
    const events = [
      { payload: { check_uid: UID } },
      { payload: { check_uid: "other", check_name: "Other" } },
      { payload: { check_uid: UID, check_name: "New name" } },
      { payload: { check_uid: UID, check_name: "Old name" } },
    ];
    expect(lastKnownCheckName(events, UID)).toBe("New name");
  });

  it("falls back to the slug when no event has a name", () => {
    const events = [{ payload: { check_uid: UID, check_name: null, check_slug: "api" } }];
    expect(lastKnownCheckName(events, UID)).toBe("api");
  });

  it("returns nothing without a matching event", () => {
    expect(lastKnownCheckName(undefined, UID)).toBeUndefined();
    expect(lastKnownCheckName([{ payload: { check_name: "API" } }], UID)).toBeUndefined();
    expect(lastKnownCheckName([{ payload: { check_name: "API" } }], undefined)).toBeUndefined();
  });
});
