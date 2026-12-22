/** Lifetimes offered for an API token, in days (labels in the account namespace). */
export const TOKEN_EXPIRY_OPTIONS = [
  { labelKey: "tokens.expiry7days", value: "7" },
  { labelKey: "tokens.expiry30days", value: "30" },
  { labelKey: "tokens.expiry90days", value: "90" },
  { labelKey: "tokens.expiry1year", value: "365" },
  { labelKey: "tokens.expiryNone", value: "none" },
];
