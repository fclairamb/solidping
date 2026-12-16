---
sidebar_position: 22
title: Couverture de la supervision
---

# Couverture de la supervision {#monitoring-coverage}

*Depuis la v0.70.*

Un check qui n'alerte personne échoue en silence : pas de politique d'escalade,
une politique dont la seule étape cible un planning où il n'y a personne, un
membre qu'aucune politique n'appelle jamais. Le rapport de couverture de la
supervision répond à « lesquels de mes checks n'alerteraient personne ? » pour
toute l'organisation, et dit combien de temps des checks sont restés désactivés
sur une période. Les auditeurs demandent la même chose (SOC 2 CC7.2,
ISO 27001 A.5.24 et A.8.16).

Ouvrez-le depuis **Organisation > Conformité**, sous la carte du
[dossier de preuves](./evidence-pack.md). Le choix de période en haut de la
page pilote les deux : le changer recharge le rapport. Seuls les propriétaires
et les administrateurs de l'organisation peuvent le lire ; un autre membre voit
« Accès refusé ».

![La section Couverture de la supervision de la page Conformité](/img/features/monitoring-coverage.webp)

## Instantané et période {#snapshot-and-period}

Le routage des checks, les trous des politiques d'escalade et les membres
décrivent la configuration **telle qu'elle est maintenant**, un instantané pris
à la lecture du rapport, comme `inventory.csv` du dossier de preuves. Seuls les
checks désactivés couvrent la **période** choisie.

## Les quatre sections {#the-four-sections}

Quatre tuiles résument le rapport ; une tuile est verte quand son compte est à
zéro. Quand tous les comptes sont à zéro, la page le dit en une phrase. Chaque
liste en dessous est ouverte quand elle contient des constats, relie chaque
constat à la page qui le corrige, et montre ses 50 premières lignes derrière un
bouton **Tout afficher**.

### Checks qui n'alertent personne {#checks-that-alert-nobody}

Pour chaque check actif, `routing` vaut :

| Valeur | Sens |
|---|---|
| `paged` | La politique effective a au moins une étape qui atteint une personne (voir plus bas) |
| `channel_only` | Aucune politique effective n'atteint une personne, mais le check a au moins un canal actif : un canal partagé reçoit l'alerte, personne n'est appelé, rien n'escalade |
| `none` | Ni l'un ni l'autre : un incident sur ce check n'alerte personne |

Une politique dont les étapes n'atteignent qu'une intégration donne aussi
`channel_only`. La politique effective est celle du check, puis celle de son
groupe, puis celle par défaut de l'organisation ; une politique supprimée est
ignorée. La raison d'un check qui n'appelle personne est `no_policy` (aucun
niveau ne désigne une politique vivante), `policy_reaches_nobody` (la politique
effective n'atteint personne) ou `policy_reaches_no_person` (elle n'atteint
qu'une intégration).

La liste montre les checks `none`. En dessous, **Checks qui ne postent que dans
un canal** liste les checks `channel_only` avec leurs canaux : un canal est
prévenu, personne n'est appelé. Quand l'organisation n'a aucune politique
d'escalade, un encadré le dit au-dessus de la liste, avec un lien pour en créer
une.

Les checks désactivés ne sont pas listés ici : ils sont dans la dernière
section.

### Trous des politiques d'escalade {#escalation-policy-gaps}

Pour chaque politique vivante, une liste de trous, chacun avec son étape
(numérotée à partir de 1 ; `0` pour toute la politique) et un type :

| Type | Quand |
|---|---|
| `no_steps` | La politique n'a aucune étape |
| `empty_step` | Une étape n'a aucune cible |
| `user_gone` | Une cible `user` dont l'utilisateur est supprimé ou n'est plus membre de l'organisation |
| `schedule_gone` | Une cible `schedule` dont le planning est supprimé |
| `schedule_empty` | Un planning dont la liste ne compte aucun membre vivant |
| `schedule_not_started` | Un planning dont le `start_at` est dans le futur |
| `integration_off` | Une cible `connection` dont l'intégration est supprimée ou désactivée |
| `severity_skips_people` | Une étape dont la sévérité n'a aucun canal de personne, avec des cibles de personnes |

En plus, par politique : `reachesPerson` (au moins une étape atteint un membre
vivant), `reachesAnyone` (une personne ou une intégration active), `usedBy`
(`checks`, `groups`, `orgDefault`), et `unused` quand rien ne l'utilise. Les
politiques inutilisées sont listées à la fin, en grisé.

Un planning d'astreinte est une rotation qui désigne toujours quelqu'un une
fois qu'elle a commencé et qu'elle a une liste vivante : elle n'a pas de trou
dans le temps. Les trous sont `schedule_empty`, `schedule_not_started` et
`schedule_gone`, rapportés à l'instant présent.

### Membres qu'aucune politique n'atteint {#members-no-policy-reaches}

Pour chaque membre : `coveredBy` (`org_default`, `some_checks`, `none`), les
types de canaux (jamais un numéro de téléphone ni un identifiant de chat) et
`emailFallbackOnly`. `unreached` est vrai quand `coveredBy` vaut `none` ;
`hasUnusedMethods` signale un membre non atteint qui a configuré un canal
personnel en plus de l'e-mail, qu'aucune politique n'utilise jamais. La liste
montre les membres non atteints avec leurs canaux et un badge **E-mail
uniquement**, et renvoie vers la configuration de leurs appels.

### Checks désactivés sur la période {#checks-disabled-in-the-period}

Pour chaque check désactivé à un moment de la période : le temps total d'arrêt,
un badge **Toujours désactivé** quand c'est le cas, et chaque intervalle avec
qui l'a désactivé et qui l'a réactivé (un e-mail, ou l'origine du changement
quand il n'y a pas d'utilisateur). Un intervalle commencé avant la période est
coupé à son début, et l'auteur de la désactivation n'est alors pas connu.

Deux limites :

- Seules 100 versions sont gardées par check. Quand la plus ancienne version
  gardée est dans la période, la ligne indique « L'historique avant le *date*
  n'est pas disponible » (`historyTruncated`, `historyStartsAt`) et le temps
  avant cette version n'est pas compté.
- Un check supprimé pendant la période n'est pas listé : ses versions partent
  avec lui.

Une fenêtre de maintenance n'est pas une « désactivation » : elle est dans
`changes.csv` du dossier de preuves.

## API {#api}

```bash
curl -H "Authorization: Bearer $TOKEN" \
  "https://solidping.example.com/api/v1/orgs/acme/monitoring-coverage?from=2026-07-01&to=2026-10-01&timezone=Europe/Paris"
```

- `from` (inclus) et `to` (exclu) sont des horodatages RFC 3339 ou des dates
  simples lues dans `timezone` (UTC par défaut), à 366 jours d'écart au plus ;
  `to` est ramené à maintenant. Par défaut, les 90 derniers jours.
- `section=checks|policies|members|disabledChecks` renvoie la période, le
  résumé et cette seule liste.
- `format=csv` renvoie tout le rapport sous forme de `coverage.csv`, octet pour
  octet le fichier du dossier de preuves pour la même période. Le bouton
  **Télécharger le CSV** de la page l'utilise.
- Lire le rapport n'est pas un événement d'audit. Les non-administrateurs
  reçoivent `403`.

## Colonnes du CSV {#csv-columns}

`coverage.csv` a une ligne par constat :
`kind`, `subject_uid`, `subject_name`, `status`, `detail`, `from`, `to`,
`seconds`, `actor`.

| `kind` | Lignes | `status` |
|---|---|---|
| `check_routing` | Une par check actif, tous les checks pour qu'un auditeur puisse échantillonner dans la liste complète | `paged`, `channel_only`, `none` |
| `policy_gap` | Une par trou ; une politique sans trou a une ligne | le type du trou, ou `ok` |
| `member` | Une par membre | `covered`, `unreached` |
| `check_disabled` | Une par intervalle de désactivation, avec `from`, `to`, `seconds` et l'`actor` qui l'a désactivé | `disabled` |

Les horodatages sont en UTC, RFC 3339, et toute cellule qu'un tableur pourrait
lire comme une formule est neutralisée.
