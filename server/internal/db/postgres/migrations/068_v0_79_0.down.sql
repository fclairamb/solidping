create index concurrently if not exists idx_checks_freshness
  on checks ((coalesce(last_result_at, created_at)))
  where deleted_at is null and enabled and not internal and status <> 10;
