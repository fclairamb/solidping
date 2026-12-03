-- v0.63.0 — postgres migration.
--
--   SECTION: check-deleted-incident-race   resolve the active incidents an in-flight result opened on a check while it was being deleted (spec 2026-12-03-02)

-- ==========================================================================
-- SECTION: check-deleted-incident-race (spec 2026-12-03-02)
-- ==========================================================================
-- The guard that kept an in-flight result from opening an incident on a
-- deleted check read deleted_at before the insert, so a DeleteCheck committing
-- in between left an active incident on a deleted check that nothing would
-- ever resolve. The open now locks the check row; this closes the orphans that
-- race already left, as of the check's deletion (never before the incident
-- started). Data only, no notification is sent. Re-runnable: a second run
-- finds no active orphan.
update incidents i
   set state = 2,
       resolved_at = greatest(c.deleted_at, i.started_at),
       resolution_type = 'check_deleted',
       updated_at = now()
  from checks c
 where c.uid = i.check_uid
   and c.deleted_at is not null
   and i.state = 1
   and i.deleted_at is null;
