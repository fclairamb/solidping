---
sidebar_position: 26
title: Historique des contrôles
---

# Historique des contrôles

SolidPing conserve un historique de versions de chaque contrôle. Chaque changement de la
définition d'un contrôle enregistre une nouvelle version, quel qu'en soit l'auteur : le
tableau de bord, l'API, `sp apply` ou un import, ou le serveur MCP. Vous pouvez voir ce qui
a changé, qui l'a changé, et remettre une version antérieure.

Ouvrez-le depuis la page du contrôle : **⋯ > History**.

## Ce qui est versionné {#what-is-versioned}

Une version contient la définition du contrôle :

- nom, slug, description, type
- la partie publique de la configuration
- groupe de contrôle
- placement : régions épinglées, ou placement automatique avec son nombre de régions et son pool
- quorum d'échec
- activé
- période
- labels

Il ne contient pas :

- **Les secrets.** Les mots de passe, clés privées, secrets de script et toute clé de
  configuration qu'un type de contrôle déclare secrète ne sont jamais stockés dans une
  version. Une restauration garde les secrets actuels du contrôle.
- **Les valeurs masquées à l'export**, comme le token d'ingestion d'un contrôle heartbeat ou
  email.
- **L'état à l'exécution** : statut, compteurs, planification.
- La liste des régions d'un contrôle placé automatiquement. L'ordonnanceur la déplace de lui-
  même ; la version enregistre plutôt les réglages de placement.

Une écriture qui ne change rien de tout cela (une rotation de secret, une mise à jour de
statut) n'enregistre rien. Une modification unique qui change plusieurs choses, par exemple
le nom et les labels, enregistre une version.

Les contrôles créés avant l'existence de l'historique reçoivent leur première version à leur
prochaine modification, avec l'état qu'ils avaient juste avant.

## Qui a fait le changement {#who-made-the-change}

Chaque version a une origine :

| Origine | Signification |
|---|---|
| `user` | Une session du tableau de bord |
| `api` | Un token d'API |
| `apply` | Un apply ou un import de configuration en code |
| `mcp` | Le serveur MCP |
| `system` | Aucun appelant : tâches en arrière-plan, migrations |
| `ai_generate`, `ai_repair` | Proposé par une IA |

L'utilisateur qui a fait le changement est affiché à côté.

## Diff et restauration {#diff-and-restore}

Sélectionnez une version pour voir ce qu'elle a changé par rapport à la version précédente.
La configuration et les labels sont comparés clé par clé (`config.url`, `labels.env`).

**Restore** applique à nouveau une version antérieure. Elle passe par la même validation
qu'une modification, et est elle-même enregistrée comme nouvelle version avec la raison
`restored vN`.

## Versions proposées {#proposed-versions}

Une version peut aussi être *proposée* au lieu d'être appliquée. Les propositions sont
listées en haut de la page History avec **Approve** et **Reject** :

- **Approve** applique la proposition. Elle est refusée (`409 CONFLICT`) quand le contrôle a
  changé depuis que la proposition a été faite : la proposition avait été construite sur une
  version plus ancienne.
- **Reject** garde la proposition dans l'historique, marquée rejetée. Le contrôle n'est pas
  changé.

## Conservation {#retention}

Les 100 dernières versions appliquées de chaque contrôle sont conservées. Supprimer un
contrôle supprime son historique.

## API {#api}

| Méthode | Chemin | |
|---|---|---|
| `GET` | `/api/v1/orgs/{org}/checks/{uid}/versions` | Versions, de la plus récente à la plus ancienne (`limit` pris en charge) |
| `GET` | `/api/v1/orgs/{org}/checks/{uid}/versions/{n}` | Une version avec son instantané |
| `GET` | `/api/v1/orgs/{org}/checks/{uid}/versions/{n}/diff?against={m}` | Diff de champs, contre la version appliquée précédente par défaut |
| `POST` | `/api/v1/orgs/{org}/checks/{uid}/versions/{n}/restore` | Restaurer une version appliquée |
| `POST` | `/api/v1/orgs/{org}/checks/{uid}/versions/{n}/approve` | Approuver une proposition |
| `POST` | `/api/v1/orgs/{org}/checks/{uid}/versions/{n}/reject` | Rejeter une proposition |

```bash
curl -s -H "Authorization: Bearer $TOKEN" \
  "https://solidping.acme.com/api/v1/orgs/default/checks/api-health/versions"
```

```json
{
  "data": [
    {
      "version": 2,
      "status": "applied",
      "origin": "user",
      "actorUserUid": "0190c3a2-...",
      "actorName": "Alice",
      "createdAt": "2026-10-03T09:12:44Z"
    },
    {
      "version": 1,
      "status": "applied",
      "origin": "apply",
      "actorUserUid": "0190c3a2-...",
      "createdAt": "2026-10-01T16:02:10Z"
    }
  ]
}
```

Chaque nouvelle version au-delà de la première émet aussi un événement `check.updated`
portant le numéro de `version`. `check.created` porte `version: 1`.
