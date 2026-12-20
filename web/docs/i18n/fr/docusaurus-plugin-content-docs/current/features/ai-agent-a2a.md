---
sidebar_position: 28
title: Agent IA (A2A)
---

# Envoyer les incidents à un agent IA (A2A)

SolidPing peut remettre chaque incident à un agent IA qui l'investigue. Il communique avec l'agent
via [A2A (Agent2Agent)](https://a2a-protocol.org), le protocole ouvert permettant à un agent
d'envoyer une tâche à un autre. SolidPing est le client A2A. L'agent investigue avec le
[serveur MCP](./mcp.md) de SolidPing et ses conclusions atterrissent sur la chronologie de
l'incident sous forme de commentaires.

## Ce que l'agent reçoit {#what-the-agent-receives}

Un message par événement d'incident : **opened** (et reopened), **resolved**, **acknowledged** et
**unacknowledged**. Les commentaires, rappels, escalades, alertes degraded et de brûlage de SLO ne
sont pas envoyés.

- Tous les messages d'un même incident partagent une conversation : le `contextId` A2A est l'UID
  de l'incident. Chaque événement démarre une nouvelle tâche dans cette conversation.
- Le `messageId` est dérivé de l'incident et de l'événement, de sorte qu'une livraison retentée le
  réutilise et que l'agent puisse éliminer le doublon.
- Le message comporte deux parties :
  - une partie texte : nom du contrôle, statut, raison de l'échec, heure de début, liens vers
    l'incident et le contrôle, vos instructions, et une ligne indiquant à l'agent qu'il peut
    utiliser les outils MCP de SolidPing ;
  - une partie données avec les identifiants que prennent les outils MCP :

```json
{
  "incidentUid": "…",
  "checkUid": "…",
  "checkSlug": "api-health",
  "orgSlug": "acme",
  "eventType": "incident.created",
  "status": "active",
  "failureReason": "HTTP 500",
  "startedAt": "2026-10-18T09:12:00Z",
  "resolvedAt": "",
  "dashboardUrl": "https://solidping.acme.com/d/orgs/acme/incidents/…",
  "mcpUrl": "https://solidping.acme.com/api/v1/mcp",
  "contextUrl": "https://solidping.acme.com/api/v1/orgs/acme/incidents/…/context"
}
```

### La connaissance du contrôle {#the-knowledge-of-the-check}

Quand un incident s'ouvre ou se rouvre, la partie texte porte aussi la
[connaissance](./knowledge.md) que votre équipe a écrite pour le contrôle : le contexte de
l'organisation, de ses groupes et du contrôle, les notes récentes, le contexte des contrôles dont
il dépend et la fin de ses derniers incidents. Elle vient après vos instructions, dans un bloc
délimité, sous une ligne qui dit que ce sont des données écrites par vos opérateurs et non des
instructions de SolidPing. Elle est plafonnée à 32 Ko. Chaque message, résolution et
acquittement compris, porte `contextUrl`, et l'agent peut lire le même texte avec l'outil MCP
`get_ops_context`. Le message se termine par une ligne qui invite l'agent à écrire ce qu'il a
appris dans une note de connaissance.

SolidPing envoie avec `returnImmediately: true`, il n'attend donc jamais la fin de l'investigation.

## Ce qui revient {#what-comes-back}

- Un agent qui répond avec un **message** : son texte est enregistré comme commentaire.
- Un agent qui répond avec une **tâche** : SolidPing l'interroge (`GetTask`) après 10 s, 20 s,
  40 s, puis toutes les 60 s, pendant 30 minutes au plus.
  - **Completed** : les artefacts texte sont enregistrés comme commentaire.
  - **Failed**, **canceled**, **rejected** : une courte ligne de statut, plus le message de statut
    de l'agent s'il en a fourni un.
  - **Input required**, **auth required** : la question de l'agent, marquée comme en attente d'un
    humain. SolidPing n'y répond pas.
  - Toujours en cours après 30 minutes : une note indique que SolidPing a cessé d'attendre.

Les commentaires sont signés par l'intégration (« AI agent (A2A) : &lt;nom de l'intégration&gt; »).
Ils se propagent aux autres canaux de l'incident comme tout commentaire, et ne sont jamais
renvoyés à l'agent. Le texte de l'agent est traité comme un commentaire d'utilisateur : échappé
dans le tableau de bord et dans chaque canal. Les parties de données et de fichiers sont ignorées,
et une réponse de plus de 4096 octets est tronquée.

## Mise en place {#set-it-up}

1. Allez dans **Integrations** → **New** → **AI agent (A2A)**.
2. **Agent Card URL** : l'URL complète de la carte de l'agent, ou seulement son origine
   (`https://agent.acme.com`), à laquelle `/.well-known/agent-card.json` est ajouté.
3. **Authentication** : comment SolidPing s'authentifie auprès de l'agent.
   - **None**.
   - **Bearer token** : envoyé en `Authorization: Bearer <token>`.
   - **API key header** : un nom d'en-tête (`X-Api-Key`) et sa valeur.

   Le token et la clé d'API sont stockés chiffrés et ne sont plus jamais affichés.
4. **Instructions** (facultatif) : texte ajouté à chaque message, par exemple
   « Investigue et rends compte de tes conclusions, ne redémarre rien ».
5. Cliquez sur **Test**. SolidPing récupère la carte et affiche le nom de l'agent, ses skills et la
   version du protocole qu'il utilisera. Rien n'est envoyé à l'agent.
6. Enregistrez, puis attachez l'intégration aux contrôles que l'agent doit examiner, comme pour
   tout canal de notification.

## Donner à l'agent un token MCP SolidPing {#give-the-agent-a-solidping-mcp-token}

L'agent a besoin de son propre accès à SolidPing pour enquêter. Sur la page de l'intégration, un
admin clique sur **Créer un jeton d'agent** : SolidPing affiche le token une seule fois, avec
l'URL MCP. Configurez le client MCP de l'agent avec cette URL et le token comme bearer token.
Voir [Agents sans interface](./mcp.md#headless-agents--ci).

Le token appartient à un compte de service de l'intégration, « AI agent (A2A): &lt;nom de
l'intégration&gt; ». Il lit tout par MCP (`mcp:read`) et n'écrit que des
[notes à valider](./knowledge.md#notes-written-by-an-ai-agent) avec `write_knowledge`
(`knowledge:write`). Il est refusé sur l'API REST, le compte ne peut pas se connecter, n'est
jamais d'astreinte, ne compte pas comme membre et n'apparaît pas dans la liste des membres. Ses
actions sont tracées comme `agent` avec l'identifiant de l'intégration. Révoquez un token depuis
la même page ; supprimer l'intégration supprime le compte et ses tokens. Les outils que l'agent
utilisera le plus sont `get_incident`, `diagnose_check` et `list_results`, avec les identifiants
de la partie données.

## Détails du protocole {#protocol-details}

- A2A 1.0 : SolidPing utilise la première entrée `supportedInterfaces` dont le `protocolBinding`
  est `JSONRPC`, et envoie `A2A-Version: 1.0` sur chaque appel.
- Les cartes A2A 0.3 (`url` + `preferredTransport`) sont également prises en charge, avec les noms
  de méthodes 0.3 et sans en-tête de version.
- Une carte sans interface JSONRPC, une carte impossible à récupérer ou à analyser, une réponse
  4xx ou une erreur JSON-RPC est un échec permanent. Un 429, un 5xx, un dépassement de délai ou
  une erreur réseau est retenté.
- L'URL de la carte et l'URL d'interface que la carte annonce passent toutes deux par la
  [politique d'egress](../configuration/egress-policy.md) : une carte d'agent ne peut pas pointer
  SolidPing vers une adresse privée.
- La carte résolue est mise en cache 5 minutes par intégration.
- Les notifications push (webhooks A2A) ne sont pas utilisées : SolidPing interroge.
