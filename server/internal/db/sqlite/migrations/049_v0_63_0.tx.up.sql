-- v0.63.0 — sqlite twin of the Postgres 049_v0_63_0 migration (048 is a Postgres-only index migration).
--
--   SECTION: check-deleted-incident-race   resolve the active incidents an in-flight result opened on a check while it was being deleted (spec 2026-12-03-02)

-- ==========================================================================
-- SECTION: check-deleted-incident-race (spec 2026-12-03-02)
-- ==========================================================================
-- Twin of the Postgres section: resolve every active incident whose check is
-- soft-deleted, as of the check's deletion (never before the incident
-- started), resolution_type 'check_deleted'. Data only, re-runnable.
update incidents
   set state = 2,
       resolved_at = max(
         (select c.deleted_at from checks c where c.uid = incidents.check_uid),
         started_at
       ),
       resolution_type = 'check_deleted',
       updated_at = datetime('now')
 where state = 1
   and deleted_at is null
   and exists (
     select 1 from checks c
      where c.uid = incidents.check_uid
        and c.deleted_at is not null
   );
