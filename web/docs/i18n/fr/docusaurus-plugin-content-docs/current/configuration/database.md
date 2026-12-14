---
sidebar_position: 2
title: Base de données
---

# Configuration de la base de données

SolidPing prend en charge plusieurs moteurs de base de données. PostgreSQL est recommandé en production, tandis que SQLite convient parfaitement aux tests et aux petits déploiements.

## Types de bases de données {#database-types}

| Type | Description | Cas d'usage |
|------|-------------|-------------|
| `postgres` | PostgreSQL externe | Production, multi-instances |
| `sqlite` | Base de données fichier SQLite | Instance unique, déploiements simples |
| `sqlite-memory` | SQLite en mémoire | Tests uniquement |

:::note `postgres-embedded` a été supprimé
Les versions antérieures acceptaient également `postgres-embedded`, un PostgreSQL que
SolidPing téléchargeait et exécutait lui-même. Dimensionné uniquement pour les tests,
il a disparu : le serveur refuse désormais de démarrer avec. Utilisez `sqlite`,
ou un `postgres` externe.
:::

## PostgreSQL (recommandé) {#postgresql-recommended}

PostgreSQL 15+ est recommandé pour les déploiements en production.

### Configuration {#configuration}

```bash
SP_DB_TYPE=postgres
SP_DB_URL=postgresql://user:password@host:port/database?sslmode=disable
```

### Format de la chaîne de connexion {#connection-string-format}

```
postgresql://[user]:[password]@[host]:[port]/[database]?[options]
```

**Options :**
- `sslmode=disable` - Pas de SSL (développement uniquement)
- `sslmode=require` - SSL requis
- `sslmode=verify-full` - Vérification du certificat SSL

### Exemples {#examples}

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

### Socket de domaine Unix {#unix-domain-socket}

Sur une même machine, SolidPing peut joindre PostgreSQL via son socket Unix, sans
écoute TCP ni règle `host` dans `pg_hba.conf`. Laissez le host de l'URL vide et
passez le **répertoire** du socket dans le paramètre `host`, comme avec `psql` :

```bash
SP_DB_URL='postgresql://solidping:password@/solidping?host=/var/run/postgresql&sslmode=disable'
# Non-default port (it names the socket file, .s.PGSQL.<port>)
SP_DB_URL='postgresql://solidping:password@/solidping?host=/var/run/postgresql&port=5433&sslmode=disable'
```

Le fichier socket lui-même (`host=/var/run/postgresql/.s.PGSQL.5432`) est également
accepté. Un host encodé en pourcentage (`@%2Fvar%2Frun%2Fpostgresql/`) ne l'est pas :
utilisez le paramètre `host`. Dans un conteneur, montez le répertoire du socket de
l'hôte (`- /var/run/postgresql:/var/run/postgresql`) et utilisez la même URL.

Un paramètre `host` prime sur un host présent dans l'URL, comme avec `psql` :
`postgresql://u:p@localhost:5432/solidping?host=/var/run/postgresql` se connecte
via le socket (le port, 5432 ici, nomme le fichier socket), et SolidPing l'indique
dans ses logs au démarrage. `pg_hba.conf` associe les connexions par socket à ses
lignes `local`, et non à ses lignes `host`.

:::caution PgBouncer et LISTEN/NOTIFY
SolidPing maintient une session PostgreSQL `LISTEN` par instance d'API pour
 les [mises à jour en direct du tableau de bord](../features/live-updates.md) et le
réveil des tâches. `LISTEN` lie la livraison des notifications à la session de base
de données, donc **PgBouncer en mode transaction-pooling n'est pas pris en charge** —
utilisez le pooling par session ou pointez SolidPing directement vers PostgreSQL.
Avec le pooling par transaction, les mises à jour en direct et la récupération
instantanée des tâches se dégradent en polling.
:::

### Installation de PostgreSQL {#postgresql-setup}

Créez la base de données et l'utilisateur :

```sql
-- Create user
CREATE USER solidping WITH PASSWORD 'your-secure-password';

-- Create database
CREATE DATABASE solidping OWNER solidping;

-- Grant privileges
GRANT ALL PRIVILEGES ON DATABASE solidping TO solidping;
```

### Réglages PostgreSQL recommandés {#recommended-postgresql-settings}

En production, envisagez ces réglages PostgreSQL dans `postgresql.conf` :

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

## SQLite {#sqlite}

SQLite convient aux déploiements sur instance unique ou aux tests.

### Configuration {#configuration-1}

```bash
SP_DB_TYPE=sqlite
SP_DB_DIR=/path/to/data/directory
```

Le fichier de base de données sera créé dans `$SP_DB_DIR/solidping.db`.

### Exemples {#examples-1}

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

### Limitations de SQLite {#sqlite-limitations}

- Un seul écrivain à la fois (les lectures concurrentes sont possibles)
- Ne convient pas aux déploiements distribués
- Taille de base limitée à environ 1 To
- Pas de réplication intégrée

### Quand utiliser SQLite {#when-to-use-sqlite}

- Déploiements sur instance unique
- Développement et tests
- Volume de contrôles faible à moyen (moins de 1000 contrôles/minute)
- Besoins d'infrastructure simples

## Migrations {#migrations}

Les migrations s'exécutent automatiquement au démarrage. Vous pouvez aussi les lancer manuellement :

```bash
./solidping migrate
```

### Commandes de migration {#migration-commands}

```bash
# Run pending migrations
./solidping migrate up

# Rollback last migration
./solidping migrate down

# Check migration status
./solidping migrate status
```

## Sauvegarde et restauration {#backup-and-restore}

### PostgreSQL {#postgresql}

```bash
# Backup
pg_dump -U solidping -h localhost solidping > backup.sql

# Restore
psql -U solidping -h localhost solidping < backup.sql
```

### SQLite {#sqlite-1}

```bash
# Backup (while running - uses SQLite backup API)
sqlite3 /data/solidping.db ".backup '/backup/solidping-$(date +%Y%m%d).db'"

# Simple copy (stop the server first)
cp /data/solidping.db /backup/solidping-backup.db
```

## Dépannage {#troubleshooting}

### Problèmes de connexion {#connection-issues}

```bash
# Test PostgreSQL connection
psql -U solidping -h localhost -d solidping -c "SELECT 1"

# Check if port is open
nc -zv localhost 5432
```

### Erreurs de permissions {#permission-errors}

Pour PostgreSQL :
```sql
GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO solidping;
GRANT ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public TO solidping;
```

Pour SQLite :
```bash
# Ensure the directory is writable
chmod 755 /data
chown solidping:solidping /data
```

### Performances {#performance}

En cas de requêtes lentes :

1. Vérifiez la taille de la base : `SELECT pg_database_size('solidping');`
2. Lancez VACUUM : `VACUUM ANALYZE;`
3. Vérifiez l'absence d'index manquants
4. Revoyez les réglages du pool de connexions
