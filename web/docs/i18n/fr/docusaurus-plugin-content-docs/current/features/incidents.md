---
sidebar_position: 2
title: Incidents
---

# Gestion des incidents

SolidPing crée, suit et résout automatiquement des incidents à partir des résultats des contrôles. Cette page explique le fonctionnement du système d'incidents et comment le configurer.

## Fonctionnement des incidents {#how-incidents-work}

```mermaid
flowchart LR
    Fail["Check fails"] --> Confirm["Confirmation period"]
    Confirm --> Created["Incident opens, notifies"]
    Created --> Pass["Check passes"]
    Pass --> Recover["Recovery period"]
    Recover --> Resolved["Incident resolves, notifies"]
```

### Cycle de vie d'un incident {#incident-lifecycle}

1. **Détection** - Un résultat est `down`, `timeout` ou `error`. Le contrôle affiche **Validating**.
2. **Confirmation** - Le contrôle continue d'échouer pendant la période de confirmation (2 minutes par défaut). Avec plusieurs régions, assez de régions doivent échouer (voir [Plusieurs régions](#several-regions)).
3. **Création** - L'incident s'ouvre et `incident.created` est envoyé.
4. **Escalade** - Lorsque l'incident a compté 10 résultats en échec, `incident.escalated` est envoyé.
5. **Rétablissement** - Le contrôle repasse et continue de passer pendant la période de rétablissement (2 minutes par défaut).
6. **Résolution** - L'incident se résout et `incident.resolved` est envoyé.

Voir [Confirmation et rétablissement](#thresholds) pour les réglages et une chronologie concrète.

## États d'un incident {#incident-states}

| État | Description |
|-------|-------------|
| `active` | L'incident est en cours, le contrôle est en échec |
| `resolved` | Le contrôle s'est rétabli, l'incident est clos |

## Numéro d'incident (`#42`) {#incident-number-42}

Chaque incident porte aussi un numéro court, **par organisation**, à la manière des
issues GitHub, exposé comme `number` dans l'API. Il est attribué à l'ouverture de
l'incident, ordonné par organisation, et **jamais réutilisé** — un incident supprimé garde son
numéro, si bien que `#42` identifie un incident pour toujours.

Il existe parce que personne ne tape un UUID de 36 caractères dans un chat sur un téléphone.
Le même `#42` est affiché dans la liste et l'en-tête d'incident du tableau de bord, dans les
en-têtes d'alerte Slack, et dans les alertes Telegram — où c'est ce que vous retapez en
`/ack #42` (voir [Telegram](../configuration/telegram.md#in-chat-commands)).

## Groupes de contrôles dans les incidents {#group-incidents-correlated-outages}

**Chaque incident appartient à exactement un contrôle.** Un contrôle qui fait partie d'un
groupe de contrôles ne fait pas exception : lorsqu'il échoue, il ouvre son propre incident,
notifie ses propres canaux, et peut être acquitté, mis en snooze et résolu seul.

Cela compte lorsqu'un groupe couvre des environnements. Si le membre prod et le membre
staging d'un groupe « RabbitMQ » tombent tous deux, ce sont deux incidents — parce que ce sont
deux pannes, avec des urgences différentes, et les fusionner permettrait à un micro-incident
staging d'absorber un page de production.

Le groupement fait quand même le travail attendu de lui, simplement au moment de l'affichage :

- **Dans le tableau de bord**, les incidents actifs sont listés sous un en-tête de
  groupe — *« RabbitMQ — 2/6 down »* — avec les incidents des membres en dessous, pour qu'une panne
  couvrant un groupe se lise comme une seule chose.
- **Sur une page de statut**, un groupe publié comme un seul composant produit un
  seul incident public, quel que soit le nombre de contrôles membres en échec. Les membres
  suivants ajoutent une mise à jour « also affecting … » à cette entrée plutôt que d'en ouvrir une
  seconde, et l'entrée publique reste ouverte jusqu'à ce que le **dernier** membre se
  rétablisse.
- **Le rollup de dépendances** fonctionne normalement : pointez vos contrôles dépendants vers le
  contrôle groupé dont ils dépendent réellement et leurs incidents se rollup sous lui,
  pagant une seule fois pour la cause racine.

:::note Changé en v0.18.0
Les versions antérieures fusionnaient les échecs d'un groupe en un seul *incident de groupe*
possédé par le premier membre qui échouait. Les incidents de groupe existants sont conservés et
s'affichent toujours ; les nouveaux ne sont plus créés. L'ancien comportement cachait les échecs
des membres suivants sur leurs propres pages de contrôle, leur faisait hériter de l'état d'un
incident déjà escaladé, et empêchait un contrôle groupé d'agir comme parent de rollup de
dépendances.
:::

## Acquittement, Snooze et Résolution {#acknowledge-snooze-resolve}

Les incidents peuvent être gérés directement depuis le tableau de bord ou l'API :

| Action | Effet |
|--------|--------|
| **Acknowledge** | Enregistre qui a acquitté et quand. Arrête la [politique d'escalade](/features/on-call) : ses étapes en attente sont annulées et personne d'autre n'est pagé. Arrête les [rappels](#reminders). Publie une notice « acknowledged » sur les canaux du contrôle. Les canaux reçoivent quand même plus tard `incident.escalated`, `incident.reopened` et `incident.resolved`. |
| **Unacknowledge** | Efface l'acquittement, reprend une politique d'escalade interrompue là où elle s'était arrêtée, et publie une notice sur les canaux du contrôle. |
| **Snooze** | Définit une heure de fin (`until` ou une `duration`, max 7 jours) et acquitte l'incident si personne ne l'avait fait, sans publier de notice. Aucune étape d'escalade ne page qui que ce soit avant l'heure de fin, même si l'incident est désacquitté entre-temps. Les notifications de canaux ne sont pas silenciées : `incident.escalated`, `incident.reopened` et `incident.resolved` sont toujours envoyés. |
| **Unsnooze** | Efface l'heure de fin. Un snooze s'efface aussi de lui-même dans la minute qui suit son heure de fin. Ni l'un ni l'autre ne redémarre la politique d'escalade : l'incident reste acquitté jusqu'à ce que quelqu'un le désacquitte. |
| **Resolve** | Ferme l'incident avec une résolution `manual`, annule les étapes d'escalade en attente, et envoie `incident.resolved` aux canaux du contrôle. |

L'auto-résolution (le contrôle se rétablissant de lui-même) enregistre une résolution `auto` à la place.

Supprimer un contrôle résout ses incidents ouverts avec une résolution `check_deleted`,
quel que soit le chemin (tableau de bord, API, MCP, chat-ops, suppression de toute
l'organisation). Leurs étapes d'escalade en attente s'arrêtent. Une suppression d'un seul contrôle
envoie une notification de résolution par incident, formulée « check deleted » plutôt que
« recovered ». Supprimer une organisation n'en envoie aucune. Les incidents de
page de statut d'un contrôle supprimé sont résolus aussi, quel que soit le réglage d'auto-résolution de la page (voir
[Pages de statut](./status-pages.md#resolving)).

Désactiver un contrôle ne touche pas ses incidents ouverts par défaut : un contrôle désactivé
n'exécute plus de sondes, donc rien ne les auto-résoudrait jamais. Pour les fermer dans la
même action, envoyez `resolveOpenIncidents: true` avec `enabled: false` sur le
`PATCH` du contrôle (le tableau de bord le demande, coché par défaut, lorsque le contrôle a un incident
ouvert). Ils se résolvent avec une résolution `check_disabled`, enregistrent qui a désactivé
le contrôle, arrêtent leurs étapes d'escalade en attente, et envoient chacun une
notification de résolution, formulée « check disabled » plutôt que « recovered ».
`resolveOpenIncidents` sans `enabled: false` est une `VALIDATION_ERROR`.

*Depuis la v0.77*, sélectionnez plusieurs contrôles dans la liste et utilisez **Désactiver** ou
**Activer** dans la barre de sélection pour les modifier tous en une fois. Avant la confirmation,
la fenêtre liste les contrôles qui resteront inchangés et pourquoi, et propose de
résoudre les incidents ouverts des contrôles qu'elle désactive.

L'acquittement n'est pas réservé au tableau de bord : les alertes Slack et Telegram portent
toutes deux un bouton **Acknowledge**, et Telegram accepte en plus `/ack #42`. Chaque chemin
passe par le même appel de service, si bien qu'ils sont tous idempotents et annulent tous
l'escalade en attente.

## Commentaires {#comments}

Les intervenants peuvent ajouter des **commentaires** en texte libre à un incident depuis le tableau de bord ou l'API.
Chaque commentaire est ajouté à la timeline de l'incident comme un événement `incident.comment`
append-only écrit par l'utilisateur appelant, si bien que le commentaire courant d'une panne — ce qui a
été essayé, ce qui a été trouvé, qui a pris le relais — vit à côté des événements automatisés.

```bash
curl -X POST http://localhost:4000/api/v1/orgs/default/incidents/{uid}/comments \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"comment":"Restarted the upstream pool, watching recovery."}'
```

### Où va un commentaire {#where-a-comment-goes}

Un commentaire n'est pas réservé au tableau de bord. Il est disséqué via la même chaîne de
notification que les événements du cycle de vie, si bien que tous ceux qui suivent l'incident
sur un canal de chat le voient :

- **Slack** le publie comme une réponse dans le thread existant de l'incident.
- **Discord, Microsoft Teams, Mattermost, Google Chat, ntfy, Matrix, Pushover,
  web push, webhooks et e-mail** le délivrent dans leur forme de message habituelle. Les récepteurs webhook
  reçoivent un objet `data.comment` supplémentaire (`text`, `authorName`, `source`)
  uniquement sur les livraisons `incident.comment`.
- **Twilio (SMS et voix) et PagerDuty sont exclus.** Pager le téléphone de quelqu'un pour
  chaque note d'opérateur est du bruit avec une vraie facture attachée, et l'API Events v2
  de PagerDuty n'a pas de concept de note/annotation — un appel `trigger`
  ré-ouvrirait un incident déjà résolu au lieu de simplement l'annoter.

Chaque livraison produit la ligne d'audit `incident_notifications` habituelle, si bien que la carte
**Notifications** de la page d'incident montre qui a été prévenu et si la livraison est arrivée.

Deux limites à connaître :

- **Un commentaire ne fait jamais écho vers l'endroit d'où il vient.** Une réponse capturée depuis
  un thread Slack n'est pas republiée dans ce même workspace, sinon le bot répéterait
  les mots de l'auteur dans le thread où il vient de les taper.
- **La v1 atteint uniquement les canaux attachés au contrôle.** Les personnes pagées
  individuellement via une [politique d'escalade](/features/on-call) — un contact Telegram ou SMS
  dans une rotation — ne reçoivent pas les commentaires. Attachez un canal au contrôle si la
  discussion doit leur parvenir.

### Commenter depuis le chat {#commenting-from-chat}

Les deux bots de chat peuvent ajouter un commentaire sans ouvrir le tableau de bord :

- Slack : `/comment [#42] <texte>` — voir
  [Commandes slash Slack](/configuration/notifications#slash-commands).
- Telegram : `/comment [#42] <texte>` — voir
  [Commandes dans le chat Telegram](/configuration/telegram#in-chat-commands).

Dans les deux cas, l'incident est résolu d'abord depuis un `#42` explicite, puis depuis
l'unique incident actif non ambigu, et sinon le bot liste les
candidats plutôt que de deviner.

Slack a en plus un réglage par intégration
[`comment_ingestion`](/configuration/notifications#capturing-thread-replies-comment_ingestion).
Il vaut par défaut `explicit` : les réponses de thread simples ne sont **pas** capturées,
si bien que seul un `/comment` délibéré devient du contenu permanent de la timeline de l'incident.

## Fenêtres de maintenance {#maintenance-windows}

Pendant une [fenêtre de maintenance](/features/maintenance-windows) active, le traitement des incidents est suspendu pour les contrôles concernés — les échecs ne créent pas d'incidents et ne déclenchent pas de notifications. Utilisez cela pour silencier les alertes pendant des déploiements ou mises à niveau planifiés.

## Pas de données (contrôles périmés) {#no-data-stale-checks}

Un contrôle dont le plus récent résultat réel, toutes régions confondues, date de plus de
`max(3 × period, 5 min)` affiche **No data** (statut `stale`). Il n'est ni up ni down :
quoi que ce soit qui l'a arrêté — une région éteinte, un ordonnanceur bloqué, un blocage de base de
données — le tableau de bord, les pages de statut et les badges cessent de prétendre qu'il est sain.

- Pas de données n'ouvre, ne résout et ne notifie jamais un incident.
- Un incident ouvert **reste ouvert**. Sa timeline reçoit « monitoring interrupted »
  puis, au retour des résultats, « monitoring resumed ».
- Après un trou, la confirmation et le rétablissement repartent d'une preuve fraîche : le premier
  échec attend à nouveau une période de confirmation complète, et le premier succès exige une
  période de rétablissement complète avant de résoudre quoi que ce soit.
- Un contrôle qui rapporte encore d'au moins une région est toujours contrôlé : il
  conserve son statut et la page du contrôle liste les régions silencieuses.
- Les contrôles désactivés, les contrôles internes et les contrôles dans une fenêtre de
  maintenance active ne deviennent jamais périmés. Un résultat arrivant pendant une fenêtre l'efface quand même.

## Pannes de région {#region-outages}

Quand une région SolidPing perd tous ses workers pendant plus de 5 minutes, elle est
signalée **offline**. C'est notre panne, pas celle de votre cible, si bien qu'elle n'ouvre jamais
d'incident sur vos contrôles.

- Chaque propriétaire et admin d'une organisation ayant un contrôle qui s'exécute **uniquement**
  depuis cette région reçoit un e-mail listant ces contrôles, et un événement `region.offline`.
  Un second e-mail et un événement `region.recovered` suivent quand la région est
  revenue. Rien n'est envoyé entre-temps.
- Un contrôle qui s'exécute aussi depuis une autre région continue de s'y exécuter. Aucun
  e-mail n'est envoyé pour lui.
- La page du contrôle et la liste des contrôles montrent une bannière tant que la région est
  offline, et le formulaire du contrôle la signale avant que vous épingliez un contrôle dessus.
- `GET /api/v1/orgs/{org}/regions` rapporte `status` (`online` ou `offline`) et
  `offlineSince` pour chaque région cloud.

## Confirmation et rétablissement {#thresholds}

Chaque contrôle définit quand un incident s'ouvre et se résout avec deux périodes de
temps réel :

- **Période de confirmation** : combien de temps le contrôle doit continuer d'échouer avant que
  l'incident ne s'ouvre. Un résultat passant la réinitialise.
- **Période de rétablissement** : combien de temps le contrôle doit continuer de passer avant que
  l'incident ne se résolve. Un résultat en échec la réinitialise.

L'incident s'ouvre (ou se résout) au premier résultat qui arrive une fois la période
écoulée. `0` ouvre l'incident au premier résultat en échec, ou le résout au premier
résultat passant. Un résultat `warning` ne démarre ni ne réinitialise aucune des deux périodes.

| Tableau de bord (**Suivi des incidents**) | API | Config as code | Défaut |
|---|---|---|---|
| Confirmation Period | `confirmationPeriodSeconds` | `confirmationPeriod` | `120` (2 minutes) |
| Recovery Period | `recoveryPeriodSeconds` | `recoveryPeriod` | `120` (2 minutes) |
| Regions that must fail | `failQuorum` | `failQuorum` | `default` |

Les deux périodes acceptent 0 à 2592000 secondes (30 jours). Une longue période de confirmation (une semaine, un mois) est la façon d'empêcher un contrôle bruyant et peu critique d'ouvrir des incidents : l'horloge se réinitialise au premier succès, donc un contrôle qui n'échoue qu'occasionnellement n'en ouvre jamais, tandis qu'un contrôle qui échoue continûment en ouvre toujours. L'API prend des secondes,
le config as code une durée telle que `90s` ou `2m`.

**L'escalade** reste un compte. `incident.escalated` est envoyé une seule fois, lorsque
l'incident a compté 10 résultats en échec (le résultat qui l'a ouvert est le
premier). L'export le porte comme `escalationThreshold`, mais ni l'API
ni le tableau de bord ne peuvent le changer (voir [Config as code](./config-as-code.md)).
Pour le paging avec étapes et délais, utilisez une [politique d'escalade](/features/on-call).

### Plusieurs régions {#several-regions}

Avec plusieurs régions, **Regions that must fail** (`failQuorum`) définit combien de
régions doivent être en échec, pendant toute la période de confirmation, avant que l'incident
ne s'ouvre. Par défaut c'est toutes les régions pour 1 ou 2 régions, et une majorité à partir de
3 régions. Voir
[Confirmer à travers les régions](./region-placement.md#confirming-across-regions-failquorum).

Lorsque certaines régions échouent mais moins que cela, le contrôle affiche **Regional issue**
(statut `warning`) et nomme les régions en échec :

- Aucun incident ne s'ouvre et rien n'est envoyé.
- Pour l'incident, cela compte comme un passage : cela redémarre une confirmation en
  cours, et laisse courir la période de rétablissement d'un incident ouvert.
- La disponibilité baisse quand même. Le % de disponibilité est la part des résultats qui étaient `up` ou
  `warning`, sur les résultats de toutes les régions, et les résultats de la région en échec sont
  stockés comme échecs. Avec 1 région sur 3 en échec pendant une heure, cette heure lit
  environ 67 %.

### Backoff anti-flapping {#flap-backoff}

Un contrôle qui tombe sans cesse et revient doit rester up plus longtemps avant que son
incident ne se résolve. Chaque panne qui démarre dans la fenêtre de flapping de la
précédente multiplie la période de rétablissement par le facteur de backoff, jusqu'au
multiplicateur de rétablissement maximal, et jamais au-delà de 30 minutes. Avec les défauts et
des pannes espacées de moins de 6 heures, la 2e panne exige 4 minutes de résultats passants, la 3e
8 minutes, la 4e et suivantes 16 minutes.

Une rechute peu après une résolution peut aussi ré-ouvrir l'incident précédent
(`incident.reopened`) au lieu d'en ouvrir un nouveau. Cette fenêtre est le multiplicateur de
cooldown de ré-ouverture × la période du contrôle, maintenue entre 2 et 30 minutes.

| Tableau de bord (**Flapping**) | API | Config as code | Défaut |
|---|---|---|---|
| Flapping Window (seconds) | `flappingWindowSeconds` | `flappingWindow` | `21600` (6 heures). `0` désactive le backoff |
| Backoff Factor | `flapBackoffFactor` | `flapBackoffFactor` | `2`. `1` désactive le backoff |
| Max Recovery Multiplier | `maxRecoveryMultiplier` | `maxRecoveryMultiplier` | `8` |
| Reopen Cooldown Multiplier | `reopenCooldownMultiplier` | `reopenCooldownMultiplier` | `5`. `0` ouvre toujours un nouvel incident |

## Incidents dégradés {#degraded}

Un contrôle qui est up mais échoue de temps en temps, ou répond lentement, ouvre un
incident **degraded** (ambre) au lieu d'une panne. Par défaut il s'ouvre après
5 échecs sur les 60 dernières sondes, ou 3 sondes lentes sur les 6 dernières lorsqu'un seuil de
lenteur est défini. Les deux règles se règlent par contrôle. Aucun incident dégradé ne s'ouvre tant que
le contrôle a une panne ouverte, et les sondes d'une panne déjà résolue
ne sont pas comptées.

Un incident dégradé se résout de lui-même une fois que la règle a été fausse pendant autant de
sondes consécutives que sa fenêtre. Toute résolution, manuelle ou automatique, redémarre le
compte : les sondes d'avant ne comptent plus, si bien qu'un nouvel incident dégradé exige
de nouveaux échecs après la résolution. Résoudre à la main n'entraîne pas de ré-ouverture à
la prochaine évaluation.

Les incidents dégradés ne comptent pas dans la disponibilité du contrôle : la colonne
**Outages** de la table de disponibilité ne compte que les pannes.

## Analyses des incidents {#insights}

Le bouton **Insights** dans l'en-tête de la liste des incidents ouvre une page qui répond aux questions qu'une équipe se pose après quelques semaines d'astreinte. Choisissez une fenêtre de 7, 30 ou 90 jours. Elle couvre les incidents actifs pendant la période : ceux qui ont commencé dedans, et ceux qui ont commencé plus tôt et étaient encore ouverts ou se sont résolus dedans. Seules les pannes de contrôles comptent : les alertes de burn SLO et les incidents dégradés sont laissés de côté.

- **Contrôles les plus défaillants** : les 20 contrôles avec le plus d'incidents actifs dans la fenêtre (ex æquo départagés par l'indisponibilité), avec leur indisponibilité, leurs rechutes et leur dernier incident. L'indisponibilité est le temps réel des incidents, borné à la fenêtre ; un incident ouvert compte jusqu'à maintenant.
- **Temps d'acquittement** : le temps entre le début de l'épisode courant de l'incident et son acquittement. Lorsqu'un incident se ré-ouvre, l'acquittement est effacé, si bien que le temps est mesuré depuis la ré-ouverture. Il est toujours montré avec « N of M acknowledged », parce que la plupart des incidents se rétablissent avant que quiconque les acquitte et le temps seul vous flatterait. Les incidents rollup sous une cause racine (personne n'a été pagé) n'en font pas partie.
- **Temps de résolution** : le temps entre le début et la résolution des incidents qui ont été auto-rétablis ou résolus manuellement. Les clôtures qui ne disent rien du rétablissement (expiré, escaladé, contrôle désactivé, contrôle supprimé) sont comptées sous « Other » et laissées hors de la médiane.

Chaque durée est une **médiane** et un **p90** (rang le plus proche), jamais une moyenne, si bien qu'une panne de six heures ne déforme pas l'image. Sans données, la carte montre un tiret, pas zéro. Les mêmes nombres sont disponibles via `GET /api/v1/orgs/{org}/incidents/insights?period=30d`. Au plus 5 000 incidents sont lus ; la réponse porte alors `truncated: true`.

## Mes alertes {#my-alerts}

**Mes alertes** (barre latérale) est l'historique de chaque fois que SolidPing
*vous* a alerté pour un incident, avec le canal utilisé et si le message a été
remis. Cette page ne configure rien. Pour changer *comment* vous êtes alerté
(e-mail, push, message direct Slack...), ouvrez **Compte > Notifications** ;
chaque page renvoie vers l'autre.

## Événements de notification {#notification-events}

| Événement | Quand | Description |
|-------|------|-------------|
| `incident.created` | Période de confirmation écoulée | Alerte initiale |
| `incident.escalated` | 10e résultat en échec de l'incident | Panne prolongée, envoyé une fois |
| `incident.reopened` | Rechute dans le cooldown de ré-ouverture | Même incident, actif à nouveau |
| `incident.resolved` | Période de rétablissement écoulée, ou résolution manuelle | Service rétabli |
| `incident.reminder` | À chaque intervalle de rappel tant qu'ouvert et non acquitté | Toujours down, personne ne l'a pris. Désactivé par défaut, voir [Rappels](#reminders) |

### Rappels {#reminders}

Une alerte manquée à 3 h du matin reste manquée jusqu'à ce que l'incident se résolve, sauf
si les rappels sont activés. Avec un intervalle défini, un incident ouvert que personne n'a
acquitté est renvoyé aux canaux du contrôle, comme `incident.reminder` :
« Still down after 1 h 15 min, not acknowledged (reminder 3) », avec le
bouton Acknowledge là où l'alerte en a un. Slack le publie sous le thread de
l'alerte et le montre aussi dans le canal.

| Tableau de bord | API | Défaut |
|---|---|---|
| Formulaire du contrôle, **Incident tracking** > **Remind while unacknowledged** | `reminderIntervalSeconds` sur le contrôle | `null` : le défaut de l'organisation |
| **Organization** > **Settings** > **Incident reminders** | `reminderIntervalSeconds` dans les réglages de l'org | `0` : désactivé |

- Valeurs autorisées : `0` (désactivé) ou 900 à 86400 secondes (15 minutes à 24 heures).
  Une valeur `0` sur un contrôle désactive les rappels même lorsque le défaut de
  l'organisation est activé.
- Il n'y a pas de plafond sur le compte. Acquitter, mettre en snooze ou résoudre
  l'incident les arrête. Supprimer le contrôle aussi.
- Désacquitter les redémarre, le prochain un intervalle après le désacquittement.
- Le snooze acquitte l'incident, si bien que les rappels reviennent après un snooze
  seulement si l'acquittement a été retiré. Ils redémarrent alors un intervalle après la fin
  du snooze.
- Un incident ré-ouvert démarre une nouvelle série : une rechute efface
  l'acquittement.
- Tant que le contrôle est en pause ou dans une fenêtre de maintenance, les rappels sont
  sautés et reprennent d'eux-mêmes ensuite.
- Les canaux SMS (Twilio) et PagerDuty ne reçoivent jamais de rappels. Les cibles de
  politique d'escalade non plus : une politique a ses propres réglages de répétition.
- Les incidents dégradés et de burn SLO n'envoient jamais de rappels.
- Changer l'intervalle s'applique à partir du prochain rappel.

### Exemple de flux de notification {#notification-flow-example}

Un contrôle épinglé à une région, avec une période d'une minute et les réglages par défaut :

| Heure | Résultat | Ce qui se passe |
|---|---|---|
| 10:00 | échec | Le contrôle affiche **Validating**. La période de confirmation démarre. |
| 10:01 | échec | Toujours en validation : 1 des 2 minutes écoulées. |
| 10:02 | échec | 2 minutes écoulées. Le contrôle est **Down**, l'incident s'ouvre et `incident.created` est envoyé. La politique d'escalade, s'il y en a une, démarre. |
| 10:03 à 10:10 | échecs | Chaque résultat en échec ajoute 1 au compte d'échecs de l'incident. |
| 10:11 | échec | 10e résultat en échec de l'incident : `incident.escalated` est envoyé. |
| 10:20 | passe | Le contrôle affiche **Up**. L'incident reste ouvert et la période de rétablissement démarre. |
| 10:21 | passe | 1 des 2 minutes écoulées. |
| 10:22 | passe | 2 minutes écoulées. L'incident se résout et `incident.resolved` est envoyé. |

Un résultat en échec à 10:21 aurait réinitialisé la période de rétablissement. Un résultat
passant à 10:01 aurait réinitialisé la confirmation.

## Vérifications, incidents, publications et mises à jour {#communicate}

La page d'un incident a un bloc **Communiquer** parce que quatre notions aux
noms proches évoluent séparément, volontairement. Lire la page de statut ne dit
pas laquelle toucher.

| État | Ce que c'est | Qui le fait évoluer | Ce que voient les clients |
|---|---|---|---|
| **Vérification** | L'état en direct de la sonde : en ligne, hors service ou dégradé. | Les sondes, à chaque exécution. | Le point du composant sur la page de statut suit la vérification, jamais l'incident. |
| **Incident** | Votre suivi interne : actif, pris en charge, en pause, résolu. | La vérification (ouvre, récupère, rouvre) et votre équipe (prise en charge, pause, résolution). | Rien. La prise en charge est interne. |
| **Publication** | L'entrée publique de l'incident sur une page de statut : investigation, identifié, surveillance, résolu. | Vous (ou la publication automatique), par des mises à jour sur son fil. | La carte d'incident actif, avec son fil de mises à jour. |
| **Mise à jour** | Un message ajouté à un fil de publication, sans modification possible. | Vous, avec **Poster une mise à jour**. | Le texte, dans la carte d'incident tant que la publication est ouverte, puis dans « Mises à jour récentes » une fois résolue. |

Le bloc montre les trois états côte à côte, suggère la prochaine action
(publier, poster une mise à jour, résoudre la publication, résoudre l'incident)
et n'a qu'un seul bouton **Poster une mise à jour**, qui écrit dans le fil de la
publication. Les avis indépendants restent disponibles dans **Mises à jour et
avis**.

- Résoudre l'incident alors qu'une publication est ouverte propose de résoudre
  aussi la publication (coché par défaut). La page de statut continue
  d'afficher le composant en panne tant que la vérification n'est pas repassée,
  et si elle échoue de nouveau, le même incident se rouvre.
- Résoudre une publication propose de résoudre aussi l'incident lié.
- La page publique s'actualise seule, à l'intervalle réglé sur la page (30 s par
  défaut) : inutile de la recharger à la main.

Voir [Page, publication, mise à jour](status-pages.md#page-publication-update) et
[Résolution](status-pages.md#resolving) côté page de statut.

## Détails d'un incident {#incident-details}

Chaque incident inclut :

- **UID** - Identifiant unique
- **Check** - Détails du contrôle associé
- **Status** - État courant (actif/résolu)
- **Started At** - Quand l'incident a été créé
- **Resolved At** - Quand l'incident a été résolu (le cas échéant)
- **Failure Count** - Nombre de résultats en échec comptés depuis l'ouverture de l'incident
- **Events** - Timeline des changements d'état

## Événements {#events}

Chaque changement d'état d'incident (création, acquittement, escalade, résolution,
commentaires…) est enregistré comme un événement, consultable dans la timeline propre à cet
incident et dans le flux d'événements de l'organisation. Voir [Événements](events.md) pour le
catalogue complet des événements, et l'endpoint « Get Incident Events » ci-dessous pour les
événements de cet incident spécifiquement.

## Endpoints API {#api-endpoints}

### Lister les incidents {#list-incidents}

```bash
GET /api/v1/orgs/{org}/incidents
```

Paramètres de requête (tous optionnels, camelCase) :
- `state` - Séparés par des virgules : `active`, `resolved`, `acked` (actifs et acquittés), `snoozed` (actifs et en snooze). Les autres valeurs sont ignorées
- `checkUid` - UIDs ou slugs de contrôles, séparés par des virgules
- `checkGroupUid` - Incidents des contrôles de ce groupe de contrôles
- `memberCheckUid` - Incidents impliquant ce contrôle, seul ou comme membre d'un groupe de contrôles
- `kind` - Séparés par des virgules : `check` (panne), `degraded` (intermittence ou latence), `slo_burn` (brûlage du budget d'erreur SLO). Absent signifie tous les types. Toute autre valeur renvoie `400 VALIDATION_ERROR`
- `since` / `until` - Horodatages RFC 3339. Filtre sur l'heure de début de l'incident : `since` est inclusif, `until` est exclusif
- `with` - Champs optionnels séparés par des virgules : `check` (ajoute le contrôle) et `members` (ajoute les membres du groupe de contrôles). Aucun n'est inclus par défaut
- `limit` - Résultats par page. Défaut `20`, maximum `100`. `size` est toujours accepté comme alias
- `cursor` - Curseur opaque pour récupérer la page suivante. Passez la valeur `pagination.cursor` de la réponse précédente. Il est vide lorsqu'il n'y a plus de résultats

La réponse est `{ "data": [...], "pagination": { "total", "cursor", "size" } }`.

### Obtenir les détails d'un incident {#get-incident-details}

```bash
GET /api/v1/orgs/{org}/incidents/{uid}
```

### Obtenir les événements d'un incident {#get-incident-events}

```bash
GET /api/v1/orgs/{org}/incidents/{uid}/events
```

## Bonnes pratiques {#best-practices}

### Réduire la fatigue d'alerte {#reduce-alert-fatigue}

1. **Allongez la période de confirmation** - Définissez `confirmationPeriodSeconds` à `300` pour une cible avec de courts micro-arrêts
2. **Gardez le backoff anti-flapping activé** - Un contrôle qui bat de l'aile exige ensuite un rétablissement plus long à chaque fois, au lieu de pager encore et encore
3. **Groupez les contrôles liés** - Utilisez des tags ou des conventions de nommage pour organiser les contrôles

### Escalade efficace {#effective-escalation}

1. **Utilisez une politique d'escalade** - Ses étapes et délais sont à vous de définir, contrairement à la notification `incident.escalated` fixe à 10 résultats
2. **Configurez les notifications d'escalade** - Routez les escalades vers des canaux différents (par ex. PagerDuty)
3. **Revoyez la fréquence des escalades** - S'il y a trop d'escalades, investigatez les causes racines

### Réponse aux incidents {#incident-response}

1. **Acquittez les incidents** - Acquitter arrête la politique d'escalade de pager la personne suivante
2. **Documentez les résolutions** - Ajoutez des notes sur ce qui a causé l'incident et comment il a été résolu
3. **Revoyez l'historique des incidents** - Utilisez les données d'incident pour identifier les problèmes récurrents

## Exemple de configuration {#example-configuration}

Dans un fichier [config as code](./config-as-code.md) :

```yaml
version: 2
organization: default
checks:
  - name: Production API
    slug: production-api
    type: http
    period: 30s
    config:
      url: https://api.acme.com/health
    confirmationPeriod: 1m   # Open after 1 minute of failures
    recoveryPeriod: 5m       # Resolve after 5 minutes of passing results

  - name: Background Worker
    slug: background-worker
    type: tcp
    period: 1m
    config:
      url: tcp://worker.internal:8080
    confirmationPeriod: 5m   # More tolerance for the worker
    recoveryPeriod: 0s       # Resolve on the first passing result
```

## Métriques {#metrics}

SolidPing suit les métriques d'incident :

- **Incident Count** - Nombre d'incidents dans le temps
- **Availability** - Part des résultats qui étaient `up` ou `warning`, sur les résultats de toutes les régions

## Déclarer un incident depuis le tableau de bord {#declaring-an-incident-from-the-dashboard}

Tout problème n'est pas détecté par un contrôle. Sur la page des incidents, le bouton **Declare incident** (masqué aux viewers) ouvre un formulaire avec un titre (150 caractères au plus), une sévérité (critical, major ou minor, défaut major), une description optionnelle (3000 caractères au plus) et deux multi-sélections optionnelles, **Checks** et **Check groups**, pour ce qu'il affecte. Choisissez-en autant que nécessaire, 50 au plus au total ; une cible choisie est montrée comme une puce que vous pouvez retirer avant de déclarer.

Une fois déclaré, vous arrivez sur la page de l'incident, où il affiche « Declared by a person ».

### Modifier ce qu'un incident couvre {#changing-what-an-incident-covers}

La page d'incident d'un incident déclaré a un bloc **Covers** listant ses contrôles et groupes de contrôles, chacun un lien vers sa page (« No check or group » lorsqu'il n'en a aucun). Tant que l'incident est ouvert, et sauf si vous êtes viewer, chaque cible a un bouton de retrait et les deux mêmes sélecteurs permettent d'en ajouter ; chaque changement apparaît dans le journal d'événements de l'incident (« Alice added API, removed Checkout »). Une fois l'incident résolu, la liste est en lecture seule.

Les incidents automatiques des contrôles couverts qui sont attachés à l'incident déclaré sont listés sur la même page, avec leur contrôle, leur état et leur début. La page propre d'un contrôle couvert liste les incidents déclarés le couvrant, marqués « Declared by a person », et la liste des incidents montre la première cible d'un incident déclaré suivie de « +N » lorsqu'il en couvre plusieurs.

### Plusieurs contrôles et groupes dans un seul incident {#declared-targets}

Une panne touche souvent plusieurs contrôles. Un incident déclaré peut couvrir n'importe quel nombre de contrôles et de groupes de contrôles (50 au plus), si bien que la panne est un seul incident au lieu d'un par contrôle. Via l'API, `POST /api/v1/orgs/{org}/incidents` prend `checks` et `checkGroups`, des listes d'UIDs ou de slugs (les anciens champs uniques `check` et `checkGroup` fonctionnent toujours et sont fusionnés). Les cibles peuvent être ajoutées (`POST /incidents/{uid}/targets`) et retirées (`DELETE /incidents/{uid}/targets/{targetUid}`) tant que l'incident est ouvert, jamais après sa résolution. Chaque changement est un événement `incident.targets_changed` dans la timeline.

Une cible de groupe couvre les contrôles du groupe tels qu'ils sont au moment où cela compte : un contrôle ajouté au groupe plus tard est couvert aussi.

Ce qui advient des incidents propres des contrôles couverts :

- Un contrôle couvert qui échoue ouvre toujours son propre incident, si bien que son historique et sa disponibilité sont inchangés. Cet incident est attaché au déclaré (`causedByIncidentUid`) et ne page pas (`pagingSuppressed`), exactement comme un enfant de [rollup de dépendances](check-dependencies.md).
- Les incidents de contrôles couverts qui étaient déjà ouverts au moment de la déclaration de l'incident, ou de l'ajout de la cible, sont attachés aussi. Ils avaient déjà pagé ; les attacher arrête leurs rappels et les étapes d'escalade restantes.
- Lorsque l'incident déclaré se résout, chaque incident attaché est ré-évalué : un contrôle rétabli est détaché silencieusement, un contrôle encore en échec page alors.
- Un incident déjà rollup sous un contrôle parent en échec garde ce parent.

Cela s'applique aussi à un incident déclaré avec un seul contrôle : déclarer un incident sur un contrôle signifie que vous êtes dessus, si bien que les échecs propres de ce contrôle cessent de pager jusqu'à ce que vous le résolviez.

Les notifications vont à l'union des canaux des contrôles couverts, chaque canal une fois (une cible de groupe apporte les canaux de ses contrôles) ; sans aucun, aux canaux par défaut de l'organisation. Elles nomment les contrôles et groupes couverts. L'escalade suit la politique de la cible unique, ou la politique par défaut de l'organisation lorsqu'il y en a plusieurs.

Supprimer un contrôle ou un groupe couvert le retire des incidents ouverts qui le couvrent ; l'incident reste ouvert. Désactiver un contrôle ne change rien. Un incident déclaré avec plusieurs cibles n'est pas publié automatiquement aux pages de statut : publiez-le à la main.

`GET /api/v1/orgs/{org}/incidents?checkUid=` liste aussi les incidents déclarés couvrant ce contrôle, directement ou via son groupe.
