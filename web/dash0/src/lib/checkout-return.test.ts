import { describe, expect, it } from "vitest";
import { withoutCheckoutSessionToken } from "./checkout-return";

const USAGE = "https://solidping.example/d/orgs/acme/organization/usage";

describe("withoutCheckoutSessionToken", () => {
  it("removes the token and keeps the other params and the fragment", () => {
    expect(
      withoutCheckoutSessionToken(`${USAGE}?upgraded=1&customer_session_token=cst_abc#plan`),
    ).toBe("/d/orgs/acme/organization/usage?upgraded=1#plan");
  });

  it("leaves no dangling question mark when the token was the only param", () => {
    expect(withoutCheckoutSessionToken(`${USAGE}?customer_session_token=cst_abc`)).toBe(
      "/d/orgs/acme/organization/usage",
    );
  });

  it("returns null when there is nothing to remove", () => {
    expect(withoutCheckoutSessionToken(`${USAGE}?upgraded=1`)).toBeNull();
  });
});
