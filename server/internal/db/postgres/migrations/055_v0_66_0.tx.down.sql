-- v0.66.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: teams
drop table if exists team_links;
drop table if exists team_members;
drop table if exists teams;
