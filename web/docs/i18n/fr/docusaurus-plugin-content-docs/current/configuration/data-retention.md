---
sidebar_position: 7
title: Conservation des données
---

# Conservation des données

SolidPing ne conserve pas chaque résultat de contrôle pour toujours. Les résultats sont
progressivement **agrégés** en résumés plus grossiers par une tâche d'agrégation en
arrière-plan, et les lignes plus fines sont supprimées une fois résumées. Cette page
explique ce qui est conservé, pendant combien de temps, et comment l'ajuster.

## Comment vieillissent les résultats {#how-results-age}

Chaque exécution de contrôle est d'abord stockée comme résultat **brut** — le statut exact,
le temps de réponse et la sortie de diagnostic de cette exécution unique. À mesure que les
résultats vieillissent, ils sont agrégés à travers trois niveaux de résumé :

| Niveau | Une ligne couvre | Ce qu'elle contient |
|------|----------------|------------------|
| `raw` | une seule exécution de contrôle | statut, temps de réponse, sortie de diagnostic complète |
| `hour` | une heure | comptages succès/total, temps de réponse min/moy/max/p95, sortie de diagnostic commune |
| `day` | un jour | mêmes champs de résumé, par jour |
| `month` | un mois | mêmes champs de résumé, par mois — **conservé pour toujours** |

Chaque agrégation **supprime les lignes qu'elle a résumées** : dès qu'une heure de résultats
bruts devient un résumé horaire, les exécutions individuelles (y compris les parties de
leur sortie de diagnostic qui ont varié) disparaissent. Les chiffres de disponibilité ne sont pas affectés — les résumés
portent des comptages exacts succès/total — mais le détail par exécution n'existe que dans le
niveau brut.

*Depuis la v0.74*, un résumé garde la sortie de diagnostic qui n'a pas changé : chaque champ
de sortie dont la valeur est la même dans tous les résultats couverts. Le résumé d'un seul
résultat garde toute sa sortie. Cela comprend l'adresse et le user agent de l'appelant d'un
heartbeat s'ils n'ont jamais changé. Les résumés écrits par une version plus ancienne n'ont
pas de sortie, et un résumé ultérieur qui en inclut un n'en a pas non plus.

Les résumés mensuels ne sont jamais supprimés, donc la disponibilité à long terme (une
fenêtre de 365 jours ou année à ce jour) dispose toujours de données, quels que soient les
réglages de conservation ci-dessous.

### Ce que cela signifie dans le tableau de bord {#what-this-means-in-the-dashboard}

- Les **graphiques de temps de réponse** ne montrent des points de données individuels que
  dans la fenêtre brute ; les plages plus anciennes montrent des moyennes horaires/journalières.
- Les **barres de disponibilité des pages de statut et des badges** ont besoin de lignes
  horaires ou journalières pour leurs graduations par heure/par jour. Les graduations plus
  anciennes que l'horizon du niveau journalier s'affichent comme « pas de données ». La
  conservation journalière par défaut (13 mois) couvre une barre de 90 jours et une de
  365 jours ; la réduire raccourcit la profondeur des barres journalières.
- Les **pourcentages de disponibilité** (détail du contrôle, `365d`, `ytd`) lisent tous les
  niveaux, y compris les résumés mensuels, donc ils restent exacts au-delà des horizons
  ci-dessus.

## Valeurs par défaut {#defaults}

| Réglage | Défaut | Signification |
|---------|---------|---------|
| Conservation brute | `24` heures | Détail par exécution pendant environ un jour |
| Conservation horaire | `7` jours | Résumés horaires pendant environ une semaine |
| Conservation journalière | `13` mois | Résumés journaliers pendant une année glissante complète |

Une valeur de `N` conserve la période en cours plus les `N − 1` périodes terminées ; les
périodes plus anciennes sont agrégées au prochain passage de la tâche d'agrégation.

Le défaut journalier était de `2` mois avant la v0.65. Un déploiement existant qui conservait
ce défaut reçoit la nouvelle valeur à la mise à niveau, mais les jours déjà agrégés en
résumés mensuels restent mensuels : le détail journalière se reconstruit à partir de la mise
à niveau.

## Configuration {#configuration}

Chaque niveau peut être défini de deux façons. Une variable d'environnement prime sur le
réglage du tableau de bord — si la variable d'env est définie, les modifications dans l'UI
n'ont aucun effet.

**Variables d'environnement :**

```bash
SP_PERFORMANCE_AGGREGATION_RETENTION_RAW_HOURS=24
SP_PERFORMANCE_AGGREGATION_RETENTION_HOUR_DAYS=7
SP_PERFORMANCE_AGGREGATION_RETENTION_DAY_MONTHS=13
```

**Tableau de bord :** en tant qu'administrateur serveur, ouvrez **Serveur → Agrégation** et
modifiez les trois valeurs là (stockées comme paramètres système
`performance.aggregation_retention_raw_hours`, `…_hour_days`, `…_day_months`).

Les valeurs doivent être des **nombres entiers ≥ 1** ; tout le reste est rejeté. Les
changements s'appliquent au prochain passage de la tâche d'agrégation — sans redémarrage.

## Autres données conservées {#other-retained-data}

Les résultats de surveillance ne sont pas la seule chose que SolidPing garde à horloge.

| Données | Conservation par défaut | Réglage |
|---|---|---|
| Événements d'audit | 365 jours (`0` conserve pour toujours) | `SP_AUDIT_RETENTION_DAYS` / `audit.retention_days` |
| Événements d'audit, rétention la plus longue qu'un propriétaire d'organisation peut choisir (depuis la v0.70) | 1095 jours | `SP_AUDIT_RETENTION_MAX_DAYS` / `audit.retention_max_days` |
| Conversations et messages de la boîte de réception support (fermées uniquement) | 365 jours | `SP_SUPPORT_RETENTION_DAYS` / `support.retention_days` |

La [boîte de réception support](../features/support-inbox.md) est celle qui stocke des
**données personnelles** — du texte libre écrit par des personnes identifiables, arrivant de
numéros de téléphone joignables publiquement. Seules les conversations **fermées** sont
purgées, et le balayage emporte leurs messages avec elles. Mettre la valeur à `0` garde
tout, ce qui est l'interrupteur à utiliser sous une mesure légale de conservation.

Si vous publiez une politique de confidentialité pour votre instance, sa table de
conservation a besoin d'une ligne pour ce stockage : capturer sans le texte de politique
correspondant met ce que vous publiez en conflit avec ce que votre service fait.

## Augmentez la conservation avant d'en avoir besoin {#raise-retention-before-you-need-it}

:::caution Les agrégations sont irréversibles
Augmenter une valeur de conservation ne **restaure** pas l'historique déjà agrégé — les
lignes plus fines ont été supprimées au moment du résumé. Si vous voulez 90 jours de barres
journalières sur votre page de statut au T3, la conservation journalière doit déjà être
augmentée au T2.
:::

Inversement, **réduire** une valeur rend plus de données éligibles à l'agrégation, si bien
que l'historique granulaire se rétracte au nouvel horizon en quelques passages d'agrégation.

## Conserver les lignes supprimées {#keeping-the-deleted-rows}

Les lignes agrégées ont disparu de la base de données pour de bon. Pour les garder pour une
analyse hors de SolidPing, définissez `SP_ARCHIVE_ENABLED=true` : avant de les supprimer, la
tâche d'agrégation les écrit comme fichiers Vortex dans le stockage de fichiers. Voir
[Archive des résultats](/configuration/result-archive).

## Réinitialiser l'historique d'un contrôle {#resetting-the-history-of-a-check}

Un contrôle mal configuré au départ échoue à ses premières exécutions, et ces échecs abaissent
sa disponibilité sur les SLO, les badges et les pages de statut. Un admin d'organisation peut
supprimer l'historique d'un contrôle **avant une date** : sur la page du contrôle, ouvrez le
menu et choisissez **Réinitialiser l'historique**, ou appelez
`DELETE /api/v1/orgs/{org}/checks/{checkUid}/results?before=<RFC3339>`.

- Les résultats du contrôle avant la date partent, bruts et agrégés. Une ligne de résumé ne
  peut pas être scindée : quand la date tombe à l'intérieur d'un résumé horaire, journalier
  ou mensuel, tout le résumé part et la date se déplace à sa fin. Le tableau de bord affiche
  cette date effective dans la confirmation, et l'API la renvoie comme `effectiveBefore`
  (`?dryRun=true` la renvoie sans rien supprimer).
- Avec l'[archive des résultats](/configuration/result-archive) active, les fichiers d'archive
  des heures et jours supprimés partent aussi.
- Les incidents du contrôle résolus avant la date partent, avec leurs publications de page de
  statut. Un incident encore ouvert, ou résolu après la date, reste.
- Le statut actuel du contrôle n'est pas touché.
- Les SLO, badges et pages de statut lisent les mêmes résultats, donc ils suivent. Les pages
  publiques se mettent à jour quand leur cache HTTP expire.
- Un événement `check.history_reset` enregistre l'utilisateur et la date dans le
  [journal d'audit](/features/audit-log). La réinitialisation ne le supprime pas.

Seul le début de l'historique peut être supprimé, jamais une plage au milieu : une panne ne
peut pas en être découpée. Une purge complète est une réinitialisation avec la date fixée à
maintenant.

## Choisir les valeurs {#choosing-values}

La conservation est le principal levier sur la taille de la base de données : les lignes
brutes dominent le stockage (un contrôle d'une minute écrit 1 440 lignes par jour et par
région), les lignes horaires coûtent 24 par jour, les lignes journalières 1 par jour, les
lignes mensuelles sont négligeables.

- **Configurations avec beaucoup de débogage** (vous inspectez souvent les échecs
  individuels) : augmentez la conservation brute à `48`–`72` heures.
- **Pages de statut avec barres de 90 jours** : augmentez la conservation journalière à
  `4` mois ou plus pour que chaque graduation ait des données.
- **Petites bases de données / fort volume de contrôles** : gardez les défauts, ou réduisez
  la conservation brute — les résumés préservent l'exactitude de la disponibilité pour une
  fraction du stockage.
