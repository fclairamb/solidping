---
model: sonnet
effort: high
pr: vendor-status-more-formats
automerge: false
---

# vendor-status cannot read the Google Cloud and AWS status pages

## Problem

The two status pages users ask for first are bespoke, and both are organised by
product × region instead of a flat component list (probed 2026-11-28):

- **Google Cloud**, `https://status.cloud.google.com`:
  - `/incidents.json` (~290 KB, history included): array of
    `{id, begin, end, external_desc, severity, status_impact, service_name,
    affected_products[{title,id}], currently_affected_locations[{title,id}],
    most_recent_update{text,status}, uri}`. An incident is open when `end` is
    absent. `status_impact`: `SERVICE_INFORMATION`, `SERVICE_DISRUPTION`,
    `SERVICE_OUTAGE`.
  - `/products.json`: `{"products":[{"title":"Cloud Run","id":"…"}]}`.
- **AWS**, `https://health.aws.amazon.com/public/currentevents`: JSON encoded in
  **UTF-16 with a BOM** (`Content-Type: application/json;charset=utf-16`), array
  of current events `{date, arn, region_name, status, service, service_name,
  summary, event_log[{summary,message,status,timestamp}]}`. `service` is
  `<service>-<region>` (`ec2-us-east-1`). An empty array means no open event.

Both documents list problems, not components: a product that is absent is healthy.

## Proposal

1. **`google-cloud`**: the page is the product list. Components are products
   (id = product id, from `products.json`, fetched by the components lookup only).
   A run reads `incidents.json` once, keeps the open incidents, and a product is
   down / warning / up from the worst open incident that lists it:
   `SERVICE_OUTAGE` → down; `SERVICE_DISRUPTION` → warning;
   `SERVICE_INFORMATION` → up.
   - Region filter: a component id may be `<productId>@<location id>`
     (`…@europe-west1`); the incident then counts only if
     `currently_affected_locations` lists that location or `global`.
   - No component selected: worst open incident of the whole page.
   - A selected product id that no incident mentions is **up**, not "missing":
     the missing-component rule (`checker.go`, `componentsStatus`) cannot apply
     to a problem list. Validate the id shape instead.
   - Raise the body cap for this format if the HTTP checker's default is below
     the document size, with an explicit constant and a comment.
2. **`aws`**: same model. Component id = the `service` key (`ec2-us-east-1`), or
   a bare region (`us-east-1`) to watch every service of a region. Event `status`:
   1 informational → up; 2 degradation → warning; 3 disruption → down. Decode by
   the BOM / `charset` (UTF-16 → UTF-8) before `json.Unmarshal`.
3. Detection is by host: `status.cloud.google.com` and `health.aws.amazon.com`
   (and `status.aws.amazon.com`, which redirects there). No probing.
4. Component picker: Google Cloud lists `products.json`. AWS has no public
   service catalog in this feed: the form lets the user type the id and the docs
   explain the `<service>-<region>` shape with examples.
5. Catalog (`catalog/catalog.json`): add both vendors with their format.

## How a format is added (same for every spec of this group)

The Uptime.com format (#1099) is the model: `server/internal/checkers/checkvendorstatus/uptimecom.go` (reader that
converts the host's document into the internal `summary`, so `judge` in
`checker.go` is reused), `server/internal/checkers/checkvendorstatus/detect.go:67` (`detect`: first run only, the result
is saved on the check through `Result.ConfigPatch`), `server/internal/checkers/checkvendorstatus/config/config.go:24-48`
(`Format*` constants, `pageSlug`).

For each format below:
- a `Format<Name>` constant accepted by `Validate()`, a `SchemaNotes` mention, the
  regenerated schema (`go generate ./internal/checkers/schemas/...`);
- one reader file and one fixture in `testdata/` (vendor named `acme`, never a real one);
- one detection rule in `detect`, tried after the existing ones, cheapest first,
  and never more requests than needed once `format` is saved (one per run, unless
  stated);
- `errUnsupported` (`detect.go:16`) lists the new host;
- the components lookup (`ListComponents`, `summary.go`) lists its leaf components;
- an unreadable or unrecognised document is `StatusError`, never `StatusDown`; an
  unknown status value is `StatusError`;
- docs `web/docs/docs/features/check-types.md`, `CHANGELOG.md`.

If several specs of this group add detection rules, keep `detect` a table of
`{format, probe}` entries rather than a growing if-chain.

## Tests

- `googlecloud_test.go`: no open incident → up; open outage on a watched product
  → down with `external_desc` and `uri` in the message; open incident on another
  product → up; region suffix matches / does not match / incident is `global`;
  a closed incident (with `end`) is ignored (positive control: the same incident
  without `end` is not); malformed document → error, not down.
- `aws_test.go`: UTF-16 BE and LE fixtures with BOM both decode; empty array →
  up; event on a watched service → mapped status; bare-region id matches every
  service of that region and no other region; unknown `status` → error.
- `config/validate_test.go`: component id shapes for both formats.
- `handlers/checktypes`: Google Cloud lookup returns products.
- `slow_test.go` (`slowtests`): both live documents parse.

## To verify

- AWS event `status` values and their meaning (observed: `"3"`, as a string at
  the top level and a number in `event_log`).
- Whether the HTTP checker enforces a response size cap below ~300 KB.
- Google Cloud `severity` (`low` / `medium` / `high`) vs `status_impact`: which
  one the public page uses for its icons.

## Open questions

- A watched product that no open incident mentions is reported up, with no check
  that the product id still exists. Recommended: accept it; the alternative
  (reading `products.json` at every run) doubles the requests for a rare rename.
- Azure is not in this spec (RSS only, see the feed spec of this group). OK?
  Recommended: yes.

## Resolved open questions

- A watched product that no open incident mentions is reported up, without checking that the product id still exists (no products.json read per run). (autopilot: recommended answer)
- Azure stays out of this spec; it is covered by the RSS/Atom feed spec of this group. (autopilot: recommended answer)
