---
sidebar_position: 8
title: Mises à jour en direct du tableau de bord
---

# Mises à jour en direct du tableau de bord

Le tableau de bord se met à jour en temps réel : changements de statut de contrôles, nouveaux
incidents, résultats frais et progression des tâches de fond apparaissent en quelques secondes —
sans rafraîchissement manuel, sans polling agressif.

## Comment ça fonctionne {#how-it-works}

Le serveur pousse des **événements d'indication** (hints) sur un WebSocket
(`GET /api/v1/orgs/:org/events/ws`). Les hints ne portent aucune donnée — seulement quel genre de
ressource a changé et pour quel périmètre. Une connexion ne reçoit **rien tant qu'elle ne
s'abonne pas** : le tableau de bord s'abonne aux périmètres qui intéressent la page courante (par
exemple la collection de contrôles de l'organisation sur le tableau de bord, un contrôle précis sur
sa page de détail) et invalide les caches correspondants quand un hint arrive, en refetchant via
l'API REST normale.

Comme les hints sont indicatifs, la livraison est volontairement au mieux : un hint manqué est
corrigé par le hint suivant, par un polling de secours paresseux (toutes les quelques minutes tant
qu'un périmètre est actif), ou par une resynchronisation complète de chaque périmètre abonné après
une reconnexion. Si le socket ne peut pas se connecter du tout, le tableau de bord retombe
silencieusement sur ses intervalles de polling habituels.

Sur les déploiements multi-répliques, les hints voyagent via PostgreSQL `LISTEN`/`NOTIFY`, donc un
résultat ingéré par une réplique d'API atteint les tableaux de bord connectés à toutes les autres
répliques. Chaque réplique détient exactement **une** session LISTEN, quel que soit le nombre
d'onglets de tableau de bord ou d'abonnements ouverts. Les déploiements SQLite sur nœud unique ont
le même comportement via des canaux internes au processus.

Chaque client décide ce qu'un hint vaut la peine de refetcher. La **liste des contrôles** du
tableau de bord se rafraîchit immédiatement sur une transition de statut (`checks`), mais pas à
chaque résultat individuel (`results`) — une organisation active écrit des résultats en continu, et
refetcher toute la liste à chaque résultat coûte bien plus que ça ne rapporte. Le détail par
exécution sur cette page (la cellule de latence, « last checked ») se rafraîchit plutôt via le
polling propre de la page toutes les 10 secondes, tandis que les vues dérivées des résultats
(historique des résultats d'un contrôle et graphiques de disponibilité) se rafraîchissent toujours
directement sur le hint `results`.

Les genres à fort volume (results, jobs) sont regroupés côté serveur à environ un hint par
organisation par seconde par instance au plus ; les transitions de statut et les événements de
cycle de vie des incidents sont poussés immédiatement. Une fenêtre de flush qui accumule des hints
pour plus de 64 contrôles distincts dans une organisation réduit la liste à un joker — chaque
observateur des contrôles de cette organisation refetch une fois, ce qui est de toute façon ce
qu'exigerait une véritable panne de masse.

## Modèle d'abonnement {#subscription-model}

| Message | But |
|---|---|
| `{"type":"subscribe","entity":"check","uid":"<uuid>"}` | Observer un contrôle (pages de détail). |
| `{"type":"subscribe","entity":"checks"}` | Observer la collection de contrôles de l'organisation : adhésion + statut/résultats de tout contrôle. |
| `{"type":"subscribe","entity":"incidents"}` / `"events"` / `"jobs"` | Observer la collection de niveau organisation correspondante. |
| `{"type":"unsubscribe","entity":...,"uid":...}` | Abandonner un abonnement. |

`check` (apparié à un uid) est le seul périmètre par entité ; `checks`,
`incidents`, `events` et `jobs` sont des périmètres de collection d'organisation — l'organisation
est implicite par la connexion, il n'y a donc pas d'uid séparé à passer. S'abonner à `checks`
couvre aussi les résultats par contrôle et les transitions de statut de toute l'organisation ;
s'abonner à un `check` précis réduit cela à une seule entité, ce que veut une page de détail de
contrôle plutôt que de refetcher à l'activité de chaque autre contrôle.

Le serveur répond :

| Message | Signification |
|---|---|
| `{"type":"hello","protocol":2}` | Authentification acceptée. |
| `{"type":"subscribed","entity":...,"uid":...}` | Accusé d'abonnement (les abonnements dupliqués sont idempotents — toujours acquittés, jamais une erreur). |
| `{"type":"update","entity":"check","uid":"...","kinds":["results"]}` | Le contrôle abonné a changé ; `kinds` restreint quelles racines de requête invalider (vide/manquant = « tout »). |
| `{"type":"update","entity":"checks"}` (etc.) | La collection abonnée a changé. |
| `{"type":"resync"}` | Trou dans le transport du bus : invalider une fois chaque périmètre actuellement abonné. |
| `{"type":"error","code":"...","title":"...","entity":...,"uid":...}` | Échec par message (`NOT_FOUND`, `VALIDATION_ERROR`, `CONCURRENCY_LIMITED`). Le socket reste ouvert. |

Les types de messages serveur→client inconnus doivent être ignorés par le client (compatibilité
descendante) ; un type client→serveur inconnu reçoit une réponse `error`.

## Poignée de main {#handshake}

L'authentification se fait au **niveau HTTP, avant l'upgrade WebSocket** — de la même manière que
tout autre point de terminaison authentifié. La requête d'upgrade est authentifiée depuis chacun de
ces transports (tous pris en charge, la première correspondance gagne) :

1. **En-tête `Authorization: Bearer <jwt>`** (CLI, tests, `curl`/`websocat`).
2. **`Sec-WebSocket-Protocol: bearer.<jwt>, solidping.v2`** — le transport du
   tableau de bord. Les navigateurs ne peuvent pas définir d'en-tête `Authorization` sur un upgrade
   WebSocket, donc le token voyage dans une entrée de sous-protocole préfixée `bearer.`
   (proposée aux côtés de l'entrée simple `solidping.v2`, que le serveur négocie en retour). Cela
   utilise le même token que les appels REST, donc les deux ne peuvent jamais être en désaccord.
3. **Cookie `access_token`** (secours pour les clients à cookie). Notez que les cookies sont
   partagés entre les ports d'un hôte, donc une autre application sur le même domaine peut masquer
   ce cookie — c'est pourquoi le tableau de bord utilise le sous-protocole.

Les tokens ne vont jamais dans l'URL, et il n'y a **pas de message `auth` in-band** — un token
fourni autrement est ignoré. Un en-tête `Authorization` présent mais mal formé est rejeté sans
retomber sur les autres transports.

Si le token est **manquant, invalide ou expiré**, le serveur répond avec un **HTTP `401`** normal
et n'upgrade pas. Un client à authentification explicite (en-tête) lit ce statut directement. Un
navigateur ne peut pas lire le statut d'un upgrade échoué — il ne voit qu'un générique `1006` —
donc le tableau de bord traite tout échec antérieur au `hello` comme une coupure retentable,
rafraîchit son token et se reconnecte.

Une fois authentifié, le serveur répond `hello`. Les vérifications de périmètre d'organisation et
de fonctionnalité désactivée s'exécutent encore *après* l'upgrade et sont signalées comme codes de
fermeture (voir ci-dessous), car ce sont les états terminaux qu'un navigateur doit réagir
différemment et ne peut lire que comme codes de fermeture WebSocket.

## Codes de fermeture {#close-codes}

Les échecs d'upgrade WebSocket sont invisibles pour le JS du navigateur (seulement un générique
`1006`), donc les conditions terminales sont signalées en acceptant le socket puis en le fermant
avec un code applicatif :

| Code | Condition | Réaction du client |
|---|---|---|
| `4401` | Le token d'accès a expiré *en cours de connexion* (un token manquant/invalide à la connexion est un HTTP `401` avant l'upgrade, pas ce code) | Reconnecter avec backoff et un token frais. |
| `4403` | Authentifié mais pas membre de cette organisation | Arrêter définitivement ; retomber sur le polling. |
| `4404` | `SP_REALTIME_ENABLED=false` | Arrêter définitivement ; retomber sur le polling. |
| `1012` | Arrêt du serveur / hub fermé | Reconnecter avec backoff. |

Keepalive : un ping au niveau transport toutes les `SP_REALTIME_PING_INTERVAL` (défaut
25 s) avec un délai de pong — un pair mort est détecté et récolté même s'il n'écrit jamais rien
lui-même.

## Configuration {#configuration}

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_REALTIME_ENABLED` | `true` | Active le WebSocket de hints en direct. Quand `false`, le socket est toujours accepté (les navigateurs ne voient pas un upgrade refusé) mais fermé immédiatement `4404`, et le tableau de bord continue le polling. |
| `SP_REALTIME_FLUSH_INTERVAL` | `1s` | Fenêtre de regroupement pour les hints à fort volume (par organisation, par instance). |
| `SP_REALTIME_PING_INTERVAL` | `25s` | Intervalle du keep-alive par ping au niveau transport. |
| `SP_REALTIME_MAX_CONNECTIONS` | `1000` | Connexions concurrentes maximales par instance (0 = illimité). |
| `SP_REALTIME_MAX_SUBSCRIPTIONS_PER_CONNECTION` | `512` | Périmètres maximum auxquels une seule connexion peut s'abonner (0 = illimité). |

## Consommer le socket vous-même {#consuming-the-socket-yourself}

Le point de terminaison est un WebSocket simple et fonctionne avec
[websocat](https://github.com/vi/websocat) :

```bash
websocat -H="Authorization: Bearer $TOKEN" \
  'wss://your-instance/api/v1/orgs/default/events/ws'
```

Puis abonnez-vous à ce qui vous intéresse :

```json
{"type":"subscribe","entity":"checks"}
```

```text
{"type":"hello","protocol":2}
{"type":"subscribed","entity":"checks"}
{"type":"update","entity":"checks","kinds":["results"]}
```

Depuis le JavaScript du navigateur, passez le token via la liste de sous-protocoles plutôt qu'un
en-tête : `new WebSocket(url, ["bearer." + token, "solidping.v2"])`. Les clients qui préfèrent un
cookie peuvent envoyer `Cookie: access_token=<jwt>` à la place de l'en-tête
`Authorization`. Un token manquant ou invalide est rejeté avec un HTTP
`401` avant l'upgrade ; il n'y a pas de message `auth` in-band.

Le serveur ferme la connexion lorsque votre token d'accès expire — reconnectez-vous avec un token
frais et réabonnez-vous aux périmètres qui vous importaient. Un token d'accès personnel (`pat_...`)
fonctionne aussi sur tous les transports, pour l'organisation à laquelle il appartient, et garde la
connexion ouverte tant qu'il est valide : il convient mieux qu'un token de session à un client qui reste connecté. Les hints ne portent aucun historique,
donc se reconnecter, se réabonner et refetch une fois est toujours correct.

## Suivre les événements depuis un programme {#follow-events-from-a-program}

Un script, un pont ou un agent IA qui suit les alertes d'une organisation doit répondre à « que
s'est-il passé depuis la dernière chose que j'ai vue ? » après chaque redémarrage. Utilisez deux
pièces :

1. **Réveil** : le WebSocket ci-dessus, ou l'intégration ntfy, vous dit que quelque chose a changé.
2. **Rattrapage** : `order=asc` avec un `cursor` renvoie ce que vous avez manqué, du plus ancien au
   plus récent.

```bash
# First run: from the oldest event (add since=<timestamp> to start later).
curl -H "Authorization: Bearer $TOKEN" \
  'https://your-instance/api/v1/orgs/default/events?order=asc&limit=100'

# Next runs: pass the cursor you stored after the previous page.
curl -H "Authorization: Bearer $TOKEN" \
  "https://your-instance/api/v1/orgs/default/events?order=asc&limit=100&cursor=$CURSOR"
```

Règles :

- Avec `order=asc`, la réponse porte **toujours** `pagination.cursor`, même sur la dernière page.
  Une page vide renvoie le curseur que vous avez envoyé. Stockez-le après chaque page.
- Le curseur est opaque. Renvoyez-le verbatim.
- Les lignes de moins de 5 secondes sont retenues, pour qu'une ligne qui se commit légèrement en
  désordre ne soit jamais sautée. Vous voyez un événement avec au plus 5 s de retard.
- `GET /incidents?order=asc&cursor=` liste les incidents **nouveaux**. Les changements sur les
  incidents existants (acquittement, résolution, réouverture) sont des événements : suivez
  `GET /events?type=incident&order=asc` pour le cycle de vie complet.
- L'outil MCP `list_incidents` prend les mêmes `cursor` et `order`.

## Notes opérationnelles {#operational-notes}

### PgBouncer et poolers de connexions {#pgbouncer-and-connection-poolers}

Le listener temps réel repose sur `LISTEN` de PostgreSQL, qui lie la livraison des notifications à
une session de base de données précise. **PgBouncer en mode transaction-pooling n'est pas pris en
charge pour le listener temps réel** — la session LISTEN doit être une connexion directe en mode
session. Pointez `SP_DB_URL` directement vers la base, ou utilisez le session pooling pour le pool
de SolidPing.

Tout le reste se dégrade gracieusement : si le listener ne peut pas maintenir sa session, les
tableaux de bord retombent sur le polling.

### Métriques {#metrics}

Le point de terminaison `/metrics` expose :

| Métrique | Type | Description |
|--------|------|-------------|
| `solidping_realtime_connections` | gauge | Connexions temps réel actuellement ouvertes |
| `solidping_realtime_subscriptions` | gauge | Abonnements de périmètre actifs actuellement, toutes connexions confondues |
| `solidping_realtime_hints_published_total` | counter | Événements hint publiés sur le bus |
| `solidping_realtime_hints_coalesced_total` | counter | Publications de hints absorbées par le regroupeur |
| `solidping_realtime_hints_delivered_total` | counter | Livraisons de hints aux abonnés connectés |
| `solidping_realtime_messages_received_total` | counter (label `type`) | Messages client→serveur traités, par type |
