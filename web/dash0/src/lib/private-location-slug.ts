// Mirrors privateRegionSlugRe in server/internal/regions/regions.go.
const PRIVATE_LOCATION_SLUG = /^[a-z][a-z0-9-]{1,29}$/;

/** Whether the server accepts this private location slug. */
export function isValidPrivateLocationSlug(slug: string): boolean {
  return PRIVATE_LOCATION_SLUG.test(slug);
}
