# Status Page Tables

Public-facing service-health pages, their layout, their subscribers, and the
human-written updates published on them. See [README.md](README.md) for the full
index.

### status_pages
Public-facing status pages displaying service health to end users.

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| organization_uid | uuid | FK to organizations |
| name | text | Page title displayed to visitors |
| slug | text | URL-friendly identifier, unique per organization |
| description | text | Subtitle or description shown on the page |
| visibility | text | Access control: public or private |
| is_default | boolean | At most one default page per org |
| enabled | boolean | Whether the page is accessible |
| show_availability | boolean | Whether to display uptime percentage |
| show_response_time | boolean | Whether to display response time charts |
| history_period | text | History window rendered: 24h (hourly), 7d, 30d, 90d. Source of truth for bucketing |
| refresh_interval_seconds | integer | How often the public page refreshes itself: 0 (off), 15, 30 (default), 60 or 300. Sets the page reads' Cache-Control max-age (clamped to 15-60 s) and the no-JS snapshot reload (floored at 60 s); TV mode keeps polling when off |
| history_days | integer | Legacy day count (default 90), kept for backward compatibility |
| language | varchar(10) | ISO language code (e.g., en, fr). NULL uses system default |

**Foreign Keys**: `organization_uid` → organizations(uid)

**Indexes**: unique on (organization_uid, slug) where not deleted; unique on (organization_uid) where is_default and not deleted

---

### status_page_sections
Grouping sections within a status page.

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| status_page_uid | uuid | FK to status_pages |
| name | text | Section heading displayed on the page |
| slug | text | URL-friendly identifier, unique per status page |
| position | integer | Display order (lower = higher on page) |

**Foreign Keys**: `status_page_uid` → status_pages(uid)

---

### status_page_resources
Checks displayed within a status page section.

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| section_uid | uuid | FK to status_page_sections |
| check_uid | uuid | FK to checks |
| public_name | text | Override display name (NULL uses check name) |
| explanation | text | Optional description visible on the public page |
| position | integer | Display order within section (lower = higher) |

**Foreign Keys**:
- `section_uid` → status_page_sections(uid)
- `check_uid` → checks(uid)

**Indexes**: unique on (section_uid, check_uid)

---

### status_page_subscriber
Email subscribers to a status page, or to one specific incident on it.
Double opt-in via `confirm_token`; one-click opt-out via `unsubscribe_token`.

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| organization_uid | uuid | FK to organizations |
| status_page_uid | uuid | FK to status_pages |
| email | text | Subscriber address |
| confirmed_at | timestamptz | When the subscription was confirmed (NULL = pending) |
| confirm_token | text | SHA-256 hash of the single-use confirmation token, or the consumed sentinel (globally unique) |
| unsubscribe_token | text | SHA-256 hash of the signed unsubscribe token (globally unique) |
| scope | text | page (all updates) or incident (one incident only) |
| incident_uid | uuid | FK to incidents; set when scope = incident |

**Foreign Keys**:
- `organization_uid` → organizations(uid)
- `status_page_uid` → status_pages(uid)
- `incident_uid` → incidents(uid)

**Indexes**: unique on confirm_token; unique on unsubscribe_token; unique on
(status_page_uid, email, scope, coalesce(incident_uid, '000…0')) where not
deleted — the `coalesce` keeps page-scope rows properly unique.

---

### status_updates
Human-written updates published on a status page — the incident narrative
visitors read.

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| organization_uid | uuid | FK to organizations |
| status_page_uid | uuid | FK to status_pages |
| section_uid | uuid | FK to status_page_sections (optional scope) |
| check_uid | uuid | FK to checks (optional scope) |
| incident_uid | uuid | FK to incidents (optional link) |
| title | text | Update headline |
| body_markdown | text | Update body, Markdown |
| title_i18n / body_i18n | jsonb | Recipe of a machine-written title / body (`{"key", "params"}`); NULL once a person wrote or edited it |
| translations | jsonb | Hand-written text in other languages, `{"fr": {"title", "body"}}`. NULL = none. The literal columns stay the page's own language; editing them never touches it. Validated in the service (supported language, not the page's own, complete entry) |
| link_url | text | Optional "read more" link |
| kind | text | investigating, identified, monitoring, resolved, maintenance, info |
| incident_publication_uid | uuid | FK to incident_publications (optional link) |
| published_at | timestamptz | Publication time (default now) |
| author_uid | uuid | FK to users (author). **NULL = generated by the auto-publish pipeline** — a machine post has no author |

**Foreign Keys**:
- `organization_uid` → organizations(uid)
- `status_page_uid` → status_pages(uid)
- `section_uid` → status_page_sections(uid)
- `check_uid` → checks(uid)
- `incident_uid` → incidents(uid)
- `incident_publication_uid` → incident_publications(uid)
- `author_uid` → users(uid)

**Indexes**: (organization_uid, status_page_uid, published_at desc) where not deleted

---

### incident_publications
The publication overlay (spec 2026-08-19-08): "this incident is visible on this
status page, under this customer-readable title, in this state".

It exists because the operational `incidents` row is **not safe to show a
customer**: it carries ack/snooze metadata, a title auto-generated from the
check slug, and probe diagnostics in `details`. Rather than rename or split
`incidents`, this table sits on top of it and carries only public facts. That
separation is the security boundary of the feature — there is no column here a
probe's output could be written into.

| Column | Type | Description |
|--------|------|-------------|
| uid | uuid PK | Primary key |
| organization_uid | uuid | FK to organizations |
| incident_uid | uuid | FK to incidents. **NULL = hand-authored**, tracks nothing |
| status_page_uid | uuid | FK to status_pages |
| public_title | text | Customer-readable title, templated at creation, freely editable |
| public_title_i18n | jsonb | Recipe of a templated title; NULL once a person retitled it |
| translations | jsonb | Hand-written title in other languages, `{"fr": {"title"}}`. NULL = none. A retitle never touches it |
| public_state | text | investigating, identified, monitoring, resolved |
| severity | text | minor, major, critical. Display-only badge; NULL = no badge |
| auto_created | boolean | Minted by the auto-publish pipeline. Gates group **consolidation** only; auto-resolve and relapse reopen key on `incident_uid` |
| human_touched_at | timestamptz | First manual edit / manual update. Drives the `if_untouched` auto-resolve policy. Publishing an incident onto a page does **not** set it |
| published_at | timestamptz | When it became public |
| resolved_at | timestamptz | When it was closed |
| notify_window_start | timestamptz | Storm-cap window start. **Internal, never public** |
| notify_window_count | integer | Subscriber fan-out waves sent inside that window |

**Foreign Keys**:
- `organization_uid` → organizations(uid)
- `incident_uid` → incidents(uid)
- `status_page_uid` → status_pages(uid)

**Indexes**:
- UNIQUE (incident_uid, status_page_uid) where incident_uid is not null and not deleted — this is what makes the debounce job idempotent: a concurrent job fire and a manual publish race into the same row instead of minting two public incidents. Hand-authored rows (incident_uid NULL) are exempt.
- (status_page_uid, published_at desc) where not deleted
- (incident_uid) where incident_uid is not null and not deleted

**Retention guard**: an incident row referenced by a live publication must
never be deleted, or a public status page loses the incident it is narrating.
`db.Service.CountIncidentPublicationsForIncident` is the primitive any future
incident reaper must consult first. (There is no incident deletion path in the
codebase today.)

---

### status_pages (auto-publish columns)

| Column | Type | Description |
|--------|------|-------------|
| auto_publish | boolean | Publish incidents automatically. DDL default **false**, so existing installations do not start leaking internal blips on upgrade; new pages opt in through `models.NewStatusPage` |
| auto_publish_delay_seconds | integer | Debounce, default 60. 0 publishes immediately |
| auto_resolve | text | always / if_untouched / never. Applies to every publication **linked** to the resolving incident, hand-published ones included; free-form entries (no `incident_uid`) are never touched. The relapse **reopen** path uses the same scope, so a linked entry auto-resolve closed is the one a relapse reopens |

### status_page_resources (auto-publish override)

| Column | Type | Description |
|--------|------|-------------|
| auto_publish | boolean NULL | Per-resource override. **NULL = inherit the page**, which is NOT the same as an explicit false |
