---
sidebar_position: 16
title: Événements
---

# Événements

La page **Events** (`/orgs/:org/events`) est une chronologie chronologique à l'échelle de
l'organisation de ce qui est arrivé à vos contrôles et incidents — chaque membre de l'organisation
peut la voir, pas seulement les admins. Chaque ligne montre quand l'événement s'est produit, ce
qu'il était, qui (ou quoi) l'a déclenché, et un lien vers le contrôle ou l'incident concerné.

## Types d'événements {#event-types}

Le filtre par type restreint la chronologie aux événements opérationnels les plus courants :

| Type | Signification |
|---|---|
| `check.created` | Un contrôle a été ajouté |
| `check.updated` | La configuration d'un contrôle a changé |
| `check.deleted` | Un contrôle a été supprimé |
| `check.history_reset` | Un admin a supprimé l'historique d'un contrôle avant une date |
| `check.sample_unavailable` | Un contrôle d'exemple créé au premier démarrage n'a jamais fonctionné sur ce serveur et a été mis en pause, avec l'erreur |
| `incident.created` | Un nouvel incident s'est ouvert |
| `incident.acknowledged` | Un incident a été acquis |
| `incident.escalated` | Un incident a escaladé à l'étape suivante |
| `incident.resolved` | Un incident a été résolu |

L'événement `incident.escalated` déclenché par une étape de politique d'escalade enregistre ce qui
a été pagé, avec les noms capturés au moment où l'étape a tiré (un renommage ultérieur ne modifie
pas les anciennes lignes) : `step_uid`, `step_position`, `repeat_index`, `policy_uid`,
`policy_name`, `check_name`, `check_slug`, et `targets`, une liste (20 au plus) d'entrées
`{type, uid, name}` où `type` vaut `integration`, `user`, `schedule` (plus
`on_call_user_uid` / `on_call_user_name` une fois résolu) ou `all_admins`. Les cibles écartées par
la sévérité de l'étape ne sont pas listées. La page Events les affiche sous la forme
« Step 2 · Ops Slack, alice », avec les intégrations et les astreintes liées.

Laisser le filtre sur **All Events** montre le flux complet — chaque type d'événement que
l'organisation enregistre, y compris les publications de pages de statut, les changements
d'adhésion et d'intégration, et plus — chacun avec son propre libellé et badge. Les sept entrées du
menu déroulant sont des raccourcis pour le bruit du quotidien, pas la liste complète de ce qui
peut apparaître ici.

Les lignes d'agents de localisation privée (`agent.connected` / `agent.disconnected`) nomment
l'agent sous le libellé — son nom et sa localisation privée, plus la raison de sa déconnexion
(`ping timeout`, `revoked`, `server shutdown` ou `error`) en cas de déconnexion — et la colonne
**Related** lie l'agent à **Organization → Private locations**.

Avant v0.73, les balayages de découverte enregistraient `discovery.scan_started` et
`discovery.scan_canceled` (avec le type et, pour un balayage exécuté depuis une localisation
privée, la localisation), et `discovery.chunk_refused` lorsqu'un agent refusait un morceau d'un
balayage parce que la plage n'était pas autorisée ou que la découverte était désactivée. Les
balayages n'existent plus (voir [Découverte](./discovery.md#coming-from-scans)) : ces événements
ne se produisent plus, et ceux déjà enregistrés restent dans le journal.

La colonne **Actor** nomme l'utilisateur, l'intégration ou le processus système qui a déclenché
l'événement — y compris un acquittement par Slack, Discord ou téléphone, qui n'a aucun utilisateur
du tableau de bord derrière lui.

## En quoi il diffère du journal d'audit {#how-it-differs-from-the-audit-log}

Events et le [journal d'audit](audit-log.md) sont deux vues sur le même enregistrement sous-jacent,
destinées à des publics différents :

- **Events** s'adresse à tout le monde dans l'organisation et se limite à ce que l'on veut voir au
  quotidien : les contrôles et incidents, au premier plan, avec un filtre rapide pour les types les
  plus courants.
- Le **journal d'audit** (Organization → Audit) est la piste de sécurité et de configuration
  réservée aux admins/propriétaires — connexions, adhésion, tokens, intégrations, politiques
  d'escalade et toute autre modification de configuration — avec un filtrage plus riche (acteur,
  cible, IP source) et les champs de provenance (IP client, user agent) que seuls les admins et
  propriétaires sont autorisés à voir.

Tout événement que vous voyez sur l'une ou l'autre page provient au final du même point de
terminaison `GET /api/v1/orgs/:org/events` — voir la page [journal d'audit](audit-log.md) pour la
référence complète du filtrage. Les admins peuvent aussi les exporter dans un fichier, ou les
[diffuser vers un SIEM](audit-log.md#streaming-to-a-siem) au fil de leur enregistrement.

## Événements d'incident {#incident-events}

La chronologie propre d'un incident (acquittement, escalade, résolution, commentaires…) est le
même flux d'événements, limité à ce seul incident — voir
[Incident Management → Events](incidents.md#events) pour la vue spécifique aux incidents et son
point de terminaison « Get Incident Events ».

## Flux Atom privé {#private-atom-feed}

La page Events nécessite une session. Pour un lecteur de flux, un mur de NOC ou un hook
d'automatisation, un admin de l'organisation peut créer un **flux Atom privé** des mêmes
événements : **Organization → Settings → Event feeds**, ou
`POST /api/v1/orgs/:org/event-feeds`.

L'URL du flux porte un secret et rien d'autre :

```
https://solidping.acme.com/api/v1/org-feeds/spf_<43 characters>/feed.xml
```

- **L'URL est l'identifiant.** Quiconque la possède peut lire le flux, sans connexion. Le secret
  n'est affiché qu'une fois, à la création ou à la rotation du flux ; SolidPing n'en stocke que le
  SHA-256, il ne peut donc plus l'afficher. Traitez l'URL comme un mot de passe (elle commence par
  `spf_` pour que les scanners de secrets puissent la signaler).
- **Ce qu'il contient** : les 100 événements les plus récents des 30 derniers jours, selon la
  valeur la plus petite, du plus récent au plus ancien, depuis la même requête que la page Events.
  Chaque entrée est titrée avec le libellé de la page Events (dans l'`Accept-Language` du lecteur,
  anglais par défaut) et le contrôle concerné, et renvoie vers l'incident ou le contrôle dans le
  tableau de bord. Les incidents jamais publiés sur une page de statut sont inclus.
- **Périmètre, par flux** : par défaut `incident.*` plus `check.created`,
  `check.updated` et `check.deleted`. Un flux peut aussi porter
  `status_update.*` et `maintenance_window.*`. Les événements de connexion, d'adhésion, de token
  et d'intégration ne sont jamais proposés : ils relèvent du
  [journal d'audit](audit-log.md).
- **Plusieurs flux par organisation** (jusqu'à 10), chacun avec son propre nom, pour qu'un
  consommateur puisse être coupé sans casser les autres. La carte des paramètres montre quand
  chaque flux a été lu pour la dernière fois.
- **Effectuez une rotation** d'un flux pour remplacer son secret, ou **révoquez**-le. Dans les deux
  cas, l'ancienne URL répond `410 Gone`, le signal que les lecteurs de flux comprennent pour
  cesser d'interroger ; une URL inconnue répond de la même manière. La création, la rotation et la
  révocation d'un flux sont écrites dans le journal d'audit (`org.settings_updated`, type de cible
  `event_feed`).
- Le flux est limité en débit par URL et envoyé avec
  `Cache-Control: private, max-age=60` et `X-Robots-Tag: noindex`.

### En quoi il diffère du flux de page de statut {#how-it-differs-from-the-status-page-feed}

Chaque [page de statut](status-pages.md) possède aussi un flux Atom public
(`/api/v1/status-pages/:org/:slug/feed.xml`). Celui-là s'adresse à vos clients : il ne montre que
les mises à jour de statut que vous avez publiées sur cette page, et suit la visibilité de la
page. Le flux d'événements privé s'adresse à votre propre équipe : il montre les événements bruts
d'incidents et de contrôles de toute l'organisation, que quelque chose ait été publié ou non.
