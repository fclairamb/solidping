-- v0.66.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: status-page-aggregates
drop table if exists status_page_resource_members;
delete from status_page_resources where selector is not null;
alter table status_page_resources drop constraint if exists status_page_resources_target_check;
alter table status_page_resources add constraint status_page_resources_target_check
  check ((check_uid is not null and check_group_uid is null)
      or (check_uid is null and check_group_uid is not null));
alter table status_page_resources drop column if exists selector;
