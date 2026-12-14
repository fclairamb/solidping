---
sidebar_position: 27
title: Exécuter maintenant
---

# Exécuter maintenant

Après avoir corrigé une panne, vous n'avez pas à attendre la prochaine période. « Run now »
(Exécuter maintenant) exécute un contrôle une fois, immédiatement, dans chaque région.

## Depuis le tableau de bord {#from-the-dashboard}

Ouvrez le contrôle et cliquez sur **Run now** dans l'en-tête de la page. Le bouton affiche un
indicateur d'activité jusqu'à ce qu'un résultat frais soit arrivé pour chaque région, puis une
notification affiche le nouveau statut. Si rien n'arrive dans les 2 minutes, il vous indique
qu'il attend toujours. Les lecteurs ne voient pas le bouton.

## Depuis l'API {#from-the-api}

```bash
curl -X POST -H "Authorization: Bearer $TOKEN" \
  https://your-host/api/v1/orgs/default/checks/$CHECK_UID/run-now
```

```json
{
  "requestedAt": "2026-10-04T10:15:00.123456Z",
  "regions": [
    { "region": "eu", "status": "queued" },
    { "region": "us", "status": "queued" }
  ]
}
```

Chaque région est `queued`. Une région inactive exécute le contrôle immédiatement. Une région
en cours d'exécution (ou d'exécution multi-étapes) exécute à nouveau dès que cette exécution
se termine : l'exécution en cours a démarré avant votre requête, elle n'est donc pas la
réponse.

Un résultat avec un `periodStart` égal ou postérieur à `requestedAt` est la réponse.

## Effet sur les incidents {#what-it-does-to-incidents}

Le résultat est un résultat normal. Il peut ouvrir ou résoudre un incident comme n'importe
quelle exécution planifiée, et les périodes de confirmation et de récupération s'appliquent
toujours.

La prochaine exécution planifiée conserve sa période habituelle.

## Limites {#limits}

| Type de contrôle | Par contrôle | Par organisation |
|---|---|---|
| La plupart des types | 3 par minute | 60 par heure |
| `browser`, `js`, `rdp`, `vnc` | 1 par minute | 20 par heure |

Une requête compte une fois dans ces limites, quel que soit le nombre de régions.

Une requête refusée répond `429` avec un en-tête `Retry-After`. Un contrôle désactivé répond
`409`.

## Depuis MCP {#from-mcp}

L'outil `run_check` prend un UID ou un slug de contrôle et renvoie la même réponse. Il exige
le scope `mcp` (pas `mcp:read`).

Un contrôle nouvellement créé s'exécute déjà immédiatement, sans requête nécessaire.
