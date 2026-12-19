---
sidebar_position: 2
title: Database
---

# Database Configuration

SolidPing supports multiple database backends. PostgreSQL is recommended for production, while SQLite is great for testing and small deployments.

## Database Types

| Type | Description | Use Case |
|------|-------------|----------|
| `postgres` | External PostgreSQL | Production, multi-instance |
| `sqlite` | SQLite file database | Single instance, simple deployments |
| `sqlite-memory` | In-memory SQLite | Testing only |

:::note `postgres-embedded` was removed
Earlier versions also accepted `postgres-embedded`, a PostgreSQL that SolidPing
downloaded and ran itself. It was sized for tests only and is gone: the server now
refuses to start with it. Use `sqlite`, or an external `postgres`.
:::

## PostgreSQL (Recommended)

PostgreSQL 15+ is recommended for production deployments.

### Configuration

```bash
SP_DB_TYPE=postgres
SP_DB_URL=postgresql://user:password@host:port/database?sslmode=disable
```

### Connection String Format

```
postgresql://[user]:[password]@[host]:[port]/[database]?[options]
```

**Options:**
- `sslmode=disable` - No SSL (development only)
- `sslmode=require` - Require SSL
- `sslmode=verify-full` - Verify SSL certificate

### Examples

```bash
# Local development
SP_DB_URL=postgresql://solidping:solidping@localhost:5432/solidping?sslmode=disable

# Docker network
SP_DB_URL=postgresql://solidping:password@postgres:5432/solidping?sslmode=disable

# Cloud provider with SSL
SP_DB_URL=postgresql://user:password@db.example.com:5432/solidping?sslmode=require

# With connection pooling
SP_DB_URL=postgresql://user:password@pgbouncer:6432/solidping?sslmode=disable
```

### Unix-domain socket

On a single box, SolidPing can reach PostgreSQL over its Unix socket, with no
TCP listener and no `pg_hba.conf` host rule. Leave the URL host empty and pass
the socket **directory** in the `host` parameter, as with `psql`:

```bash
SP_DB_URL='postgresql://solidping:password@/solidping?host=/var/run/postgresql&sslmode=disable'
# Non-default port (it names the socket file, .s.PGSQL.<port>)
SP_DB_URL='postgresql://solidping:password@/solidping?host=/var/run/postgresql&port=5433&sslmode=disable'
```

The socket file itself (`host=/var/run/postgresql/.s.PGSQL.5432`) is accepted
too. A percent-encoded host (`@%2Fvar%2Frun%2Fpostgresql/`) is not: use the
`host` parameter. In a container, mount the host's socket directory
(`- /var/run/postgresql:/var/run/postgresql`) and use the same URL.

A `host` parameter wins over a host in the URL, as with `psql`:
`postgresql://u:p@localhost:5432/solidping?host=/var/run/postgresql` connects
through the socket (the port, 5432 here, names the socket file), and SolidPing
logs it at startup. `pg_hba.conf` matches socket connections with its `local`
lines, not its `host` lines.

:::caution PgBouncer and LISTEN/NOTIFY
SolidPing keeps one PostgreSQL `LISTEN` session per API instance for
[live dashboard updates](../features/live-updates.md) and job wake-ups.
`LISTEN` binds notification delivery to the database session, so **PgBouncer
in transaction-pooling mode is not supported** — use session pooling or point
SolidPing at PostgreSQL directly. With transaction pooling, live updates and
instant job pickup degrade to polling.
:::

### Read timeout

A query that waits longer than `SP_DB_READ_TIMEOUT` (default `10s`) for Postgres to answer is killed at the socket. The API then answers **503 `SERVICE_BUSY`** with a `Retry-After` header instead of a 500, and the request is not reported as an exception. Raise it if your database legitimately needs longer on large tables:

```bash
SP_DB_READ_TIMEOUT=30s
```

### PostgreSQL Setup

Create the database and user:

```sql
-- Create user
CREATE USER solidping WITH PASSWORD 'your-secure-password';

-- Create database
CREATE DATABASE solidping OWNER solidping;

-- Grant privileges
GRANT ALL PRIVILEGES ON DATABASE solidping TO solidping;
```

### Recommended PostgreSQL Settings

For production, consider these PostgreSQL settings in `postgresql.conf`:

```ini
# Memory
shared_buffers = 256MB
effective_cache_size = 768MB
work_mem = 16MB

# Connections
max_connections = 100

# Write performance
wal_buffers = 16MB
checkpoint_completion_target = 0.9

# Query planning
random_page_cost = 1.1  # For SSDs
```

## SQLite

SQLite is suitable for single-instance deployments or testing.

### Configuration

```bash
SP_DB_TYPE=sqlite
SP_DB_DIR=/path/to/data/directory
```

The database file will be created at `$SP_DB_DIR/solidping.db`.

### Examples

```bash
# Current directory
SP_DB_TYPE=sqlite
SP_DB_DIR=.

# Specific directory
SP_DB_TYPE=sqlite
SP_DB_DIR=/var/lib/solidping

# Docker volume
SP_DB_TYPE=sqlite
SP_DB_DIR=/data
```

### SQLite Limitations

- Single writer at a time (concurrent reads are fine)
- Not suitable for distributed deployments
- Limited to ~1TB database size
- No built-in replication

### When to Use SQLite

- Single-instance deployments
- Development and testing
- Low to medium check volume (under 1000 checks/minute)
- Simple infrastructure requirements

## Migrations

Migrations run automatically on startup. You can also run them manually:

```bash
./solidping migrate
```

### Migration Commands

```bash
# Run pending migrations
./solidping migrate up

# Rollback last migration
./solidping migrate down

# Check migration status
./solidping migrate status
```

## Backup and Restore

### PostgreSQL

```bash
# Backup
pg_dump -U solidping -h localhost solidping > backup.sql

# Restore
psql -U solidping -h localhost solidping < backup.sql
```

### SQLite

```bash
# Backup (while running - uses SQLite backup API)
sqlite3 /data/solidping.db ".backup '/backup/solidping-$(date +%Y%m%d).db'"

# Simple copy (stop the server first)
cp /data/solidping.db /backup/solidping-backup.db
```

## Troubleshooting

### Connection Issues

```bash
# Test PostgreSQL connection
psql -U solidping -h localhost -d solidping -c "SELECT 1"

# Check if port is open
nc -zv localhost 5432
```

### Permission Errors

For PostgreSQL:
```sql
GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO solidping;
GRANT ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public TO solidping;
```

For SQLite:
```bash
# Ensure the directory is writable
chmod 755 /data
chown solidping:solidping /data
```

### Performance

If experiencing slow queries:

1. Check database size: `SELECT pg_database_size('solidping');`
2. Run VACUUM: `VACUUM ANALYZE;`
3. Check for missing indexes
4. Review connection pool settings
