---
sidebar_position: 6.5
title: Usage Ping
---

# Ping d'utilisation anonyme

:::info Activé par défaut, une variable pour le désactiver

Une version de publication de SolidPing envoie chaque jour un petit document JSON à
`https://usage.solidping.io/v1/solidping/pings`. Définissez
`SP_I_USE_BUT_DONT_WANT_TO_HELP=true` pour l'arrêter. Il n'y a pas d'interrupteur
dans l'interface.

:::

## Pourquoi {#why}

SolidPing est auto-hébergé, donc sans signal personne ne sait combien d'installations
existent, quelles versions elles font tourner, ou quels types de contrôles et
d'intégrations sont utilisés. Ce signal décide de ce qui est construit et de ce qui
est conservé.

## Ce qui est envoyé {#what-is-sent}

```json
{
  "schemaVersion": 1,
  "installUid": "8c1f0e0e-5d0b-4e55-9c0a-2f6f1f0c7a11",
  "date": "2026-12-04T10:00:00Z",
  "version": "0.65.0",
  "context": {
    "commit": "0ae8a29ba",
    "firstVersion": "0.65.0", "firstInstalledAt": "2026-12-03T22:00:00Z",
    "deploymentMode": "self-hosted", "dbType": "sqlite", "runtime": "docker",
    "os": "linux", "arch": "amd64", "cpus": 4, "cpuModel": "...",
    "kernel": "6.8.0-45-generic",
    "memoryTotalBytes": 8323432448, "memoryUsedBytes": 123456789
  },
  "metrics": {
    "users": 3, "orgs": 1, "statusPages": 2,
    "checks": 14, "checksByType": { "http": 10, "tcp": 4 },
    "internalChecksByType": { "checkworker": 1, "jobworker": 1 },
    "integrations": 3, "integrationsByType": { "slack": 1, "email": 2 },
    "archiveEnabled": false,
    "usersByLanguage": { "en": 2, "unset": 1 },
    "activeUsers7d": 2, "activeUsers30d": 3,
    "identitiesByProvider": { "password": 2, "google": 1 },
    "workers": { "total": 2, "active24h": 2, "regions": 2,
      "byKind": { "server": 1, "agent": 1 }, "stale7d": 0,
      "capabilities24h": { "ipv4": 2, "ipv6": 1, "icmp": 2 } },
    "agents": { "byKind": { "org": 1 }, "byStatus": { "active": 1 }, "seen24h": 1,
      "byRuntime24h": { "docker": 1 }, "byWrapper24h": { "none": 1 },
      "byVersion24h": { "current": 1 } },
    "checksEnabled": 13, "checksByPeriod": { "le1m": 10, "le5m": 4 },
    "multiRegionChecks": 2, "checkRunsPerDay": 21600,
    "checksByStatus": { "up": 12, "down": 1, "created": 1 },
    "checksByPlacement": { "pinned": 12, "auto": 2 },
    "checksByOrigin": { "user": 9, "seeded": 5 }, "checksWithoutNotification": 3,
    "incidents7d": 4, "notificationsSent7dByType": { "slack": 6, "email": 3 },
    "notificationsFailed7dByType": { "email": 1 },
    "features": { "checkGroups": 2, "labels": 5, "apiTokens": 1, "...": 0 },
    "overdueJobs": 0, "processUptimeSeconds": 86400
  }
}
```

- `schemaVersion` : version de la charge utile, incrémentée seulement quand un champ
  change de signification.
- `installUid` : un identifiant aléatoire généré au premier démarrage et conservé
  pour toujours. Il n'est dérivé d'aucune donnée de votre machine.
- `date` : moment de construction du ping.
- `version` : la version de SolidPing en cours d'exécution.
- `context` : des faits sur l'installation et son hôte. Le `commit` de la
  construction ; `firstVersion` et `firstInstalledAt` (une installation antérieure à
  cette fonctionnalité rapporte la date de sa plus ancienne organisation et aucune
  première version) ; le mode de déploiement, le type de base de données (`sqlite` ou
  `postgres`), l'environnement d'exécution (`binary`, `docker`, `podman`,
  `kubernetes`) ; le système d'exploitation, l'architecture, le nombre et le modèle
  de CPU, la version du noyau, la mémoire que le processus peut utiliser et celle
  qu'il utilise. Un fait illisible est simplement omis.
- `metrics` : combien d'utilisateurs, d'organisations, de pages de statut, de
  contrôles et d'intégrations existent (les supprimés ne sont pas comptés), et combien
  de contrôles et d'intégrations de chaque type intégré. Un type qui n'est pas intégré
  (un plugin peut nommer les siens) est sommé sous `other`. Chaque processus worker
  crée des contrôles internes pour enregistrer ses propres statistiques : ils ne
  figurent pas dans `checks` mais dans `internalChecksByType` (`checkworker`,
  `jobworker`). `archiveEnabled` indique si l'archive des résultats est active. Le
  reste sont aussi des comptages :
  - Utilisateurs par langue choisie (`unset` quand ils n'en ont jamais choisi),
    utilisateurs actifs sur les 7 et 30 derniers jours, et leur façon de se
    connecter : `password` pour un mot de passe local, puis identités liées par type
    de fournisseur (`google`, `oidc`, `ldap`...).
  - Workers : combien, combien ont été vus dans les dernières 24 heures, combien
    n'ont pas été vus depuis 7 jours, combien de régions distinctes ils couvrent,
    combien appartiennent à un processus serveur ou à un agent déporté, et combien de
    ceux vus dans les dernières 24 heures peuvent utiliser IPv4, IPv6, ICMP, un
    navigateur ou la découverte LAN. Les noms de régions et de workers ne sont pas
    envoyés.
  - Agents par type (`org`, `system`) et par statut (`active`, `revoked`), et combien
    ont été vus dans les dernières 24 heures. Pour ceux-là, le runtime qu'ils ont
    rapporté (`docker`, `kubernetes`...), si une application enveloppe leur binaire
    (`android`, `none`, `other`), et s'ils exécutent la version du serveur
    (`current`, `other`, `unknown`). La version elle-même n'est pas envoyée.
  - Contrôles activés, contrôles par période (jusqu'à 30 secondes, 1 minute,
    5 minutes, plus long), contrôles exécutés depuis plus d'une région, et nombre
    attendu d'exécutions de contrôles par jour.
  - Contrôles par statut (`up`, `down`, `stale`...), par placement (`pinned`,
    `auto`), par origine (`user` quand un utilisateur les a créés, `seeded` pour les
    contrôles d'exemple d'une nouvelle installation et les contrôles antérieurs à
    cette information), et les contrôles activés qui ne notifieraient personne.
  - Incidents démarrés dans les 7 derniers jours, et notifications envoyées et
    échouées dans les 7 derniers jours par type de canal.
  - Combien de groupes de contrôles, libellés, fenêtres de maintenance, politiques
    d'escalade, astreintes, SLO, dépendances de contrôles, abonnés de pages de statut,
    domaines personnalisés vérifiés et jetons d'accès personnels existent.
  - Tâches en attente retardées de plus de 5 minutes, et temps de disponibilité du
    serveur en secondes.

## Ce qui n'est jamais envoyé {#what-is-never-sent}

Rien de ce qu'un utilisateur a tapé : aucun nom, slug, URL, nom d'hôte, adresse
e-mail, libellé, configuration de contrôle ni réglage d'intégration, et aucun
résultat de contrôle. Seuls des comptages, des versions et des faits sur l'hôte
quittent l'instance.

## JSON Schema {#json-schema}

La charge utile est décrite par un
[JSON Schema](https://github.com/solidping/solidping/blob/main/server/internal/usage/schema/usage-ping.v1.schema.json),
avec un
[exemple](https://github.com/solidping/solidping/blob/main/server/internal/usage/schema/usage-ping.v1.sample.json)
qui le valide. Ses objets sont fermés : un champ absent du schéma n'est pas envoyé.
Un test construit un vrai rapport et le valide contre le schéma, donc les deux ne
peuvent pas diverger.

## Ce que fait le récepteur {#what-the-receiver-does}

Le récepteur est open source :
[github.com/solidping/install-pings](https://github.com/solidping/install-pings).
Il hache l'adresse IP de l'émetteur avec une clé qui change chaque jour et ne stocke
jamais l'adresse elle-même.

Si le récepteur est injoignable ou refuse le ping, SolidPing reste silencieux :
aucune relance, aucune alerte, la prochaine tentative a lieu 24 heures plus tard.

## Lire votre propre charge utile {#read-your-own-payload}

Un super admin peut lire le document exact qui serait envoyé, avec le calendrier et
le résultat du dernier ping :

```bash
curl -H "Authorization: Bearer $TOKEN" https://your-solidping/api/v1/system/usage
```

La réponse contient `enabled`, `disabledReason`, `endpoint`, `nextPingAt`,
`lastSentAt`, `lastStatus` et `payload`. La charge utile est renvoyée même quand le
ping est désactivé, pour que vous puissiez voir ce que vous refusez.

Le premier ping part 12 heures après la création de l'identifiant d'installation,
puis toutes les 24 heures.

## Désactiver {#opt-out}

```bash
SP_I_USE_BUT_DONT_WANT_TO_HELP=true
```

Les valeurs acceptées suivent la syntaxe booléenne de Go (`true`, `1`, ...). Une
valeur qui n'est pas un booléen désactive aussi le ping. Le ping est également
désactivé dans les modes d'exécution `test` et `demo` et dans les builds de
développement. `SP_USAGE_URL` change le récepteur, par exemple pour pointer vers le
vôtre.
