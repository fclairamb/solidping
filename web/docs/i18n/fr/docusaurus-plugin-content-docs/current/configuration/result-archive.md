---
sidebar_position: 11.5
title: Archive des résultats
---

# Archive des résultats

La tâche d'agrégation compresse les anciens résultats en résumés horaires, quotidiens et
mensuels et supprime les lignes plus fines (voir [Rétention des données](/configuration/data-retention)).
L'archive des résultats conserve quand même ces lignes plus fines : avant qu'une
compaction ne les supprime, SolidPing les écrit sous forme de fichiers [Vortex](https://vortex.dev) dans le
[stockage de fichiers](/configuration/file-storage). Les fichiers sont destinés aux outils
externes (DuckDB, Spark, un notebook), et SolidPing les relit lui-même : le
tableau de bord et l'API affichent à partir d'eux les résultats individuels d'une période
passée (voir [Lire les résultats archivés](#reading-archived-results)).

L'archive est **désactivée par défaut**. Lorsqu'elle est désactivée, rien ne change.

## Activation {#enabling-it}

| Variable | Clé de config | Défaut | Description |
|---|---|---|---|
| `SP_ARCHIVE_ENABLED` | `archive.enabled` | `false` | Archiver les lignes supprimées par une compaction |

Il n'y a aucun autre réglage : l'archive va vers le backend configuré par
`SP_FILESTORAGE_*`, répertoire local ou bucket S3, sous la même racine ou
le même préfixe que les autres blobs.

## Organisation {#layout}

| Compaction | Fichier | Contenu |
|---|---|---|
| brut vers heure | `<orgUid>/archives/<checkUid>/<YYYY-MM-DD>/<HH>.vortex` | Les résultats bruts de cette heure (temporaire) |
| heure vers jour | `<orgUid>/archives/<checkUid>/<YYYY-MM-DD>.vortex` | Chaque résultat brut de ce jour (long terme) |
| jour vers mois | aucun | Les résumés mensuels restent dans la base de données |

Les fichiers horaires sont temporaires. Lorsque le jour est compacté, SolidPing fusionne les
fichiers horaires du jour dans le fichier journalier et les supprime : une fois un jour compacté,
il ne reste pour lui que `<YYYY-MM-DD>.vortex`.

L'archive ne contient jamais que des résultats individuels, jamais un résumé. Une heure
compactée avant que l'archive ne soit activée est absente du fichier journalier, et
un jour compacté avant ne reçoit aucun fichier journalier.

Les dates et les heures sont en UTC. Sur S3, les clés commencent par `SP_FILESTORAGE_S3_PREFIX`
lorsqu'il est défini. Toutes les régions d'un contrôle partagent un même fichier : la région est une
colonne. Un fichier réécrit après un résultat tardif conserve ses premières
lignes : il est relu et fusionné par `uid`.

## Lire les résultats archivés {#reading-archived-results}

Avec l'archive activée, les résultats supprimés par une compaction restent lisibles :

- Une page de résultat (`/results/<uid>`) d'un résultat compacté montre le
  résultat d'origine, avec sa sortie, au lieu du résumé horaire qui l'a remplacé.
- Sur une page de contrôle, zoomez sur une période passée : le bouton **Afficher
  les N résultats individuels** (au-dessus du graphique et au-dessus de la table des
  résultats) les charge dans la table, et le graphique les dessine comme points individuels au
  lieu de points de rollup. Jusqu'à 3 000 résultats (deux jours d'un contrôle à 1 minute), ils se
  chargent sans clic. Le graphique montre d'abord ses points de rollup et bascule sur les
  résultats individuels une fois qu'ils sont chargés. L'API fait de même :
  `GET /results?periodType=raw` avec un `periodStartAfter` plus ancien que la
  rétention brute et exactement un `checkUid` lit l'archive, et la fenêtre de
  la réponse rapporte `"source": "archive"`.

Deux limites gardent une requête petite, toutes deux vérifiées avant la lecture de tout fichier :

- une fenêtre de plus de **31 jours** est refusée (`400 VALIDATION_ERROR`) ;
- une fenêtre contenant plus de **10 000 résultats** est refusée
  (`400 TOO_MANY_RESULTS`). Le tableau de bord dit alors « N results in this range.
  Zoom in to under 10,000 to see them one by one. »

Une requête ne lit que les fichiers d'archive que les rollups de la fenêtre
indiquent exister : un fichier par jour compacté, plus un par heure pas encore compactée
dans son jour. Un mois de jours compactés représente environ 31 lectures.

Les périodes compactées pendant que l'archive était désactivée, ou dont les fichiers ont été
supprimés du stockage, n'ont pas de détail : le tableau de bord dit « No detail archived for this
period. » et une page de résultat retombe sur le résumé, comme avant. Les lignes de
rollup portent un champ `archived` dans l'API (`true`, `false`, ou absent pour les lignes
compactées avant qu'il existe).

## Colonnes {#columns}

`uid`, `check_uid`, `region`, `period_type`, `period_start`, `worker_uid`,
`status`, `duration`, `metrics`, `output`, `maintenance`, `created_at`.

`period_type` vaut toujours `raw`. Les horodatages sont en microsecondes, UTC. `metrics`
et `output` sont du texte JSON. Les lignes sont triées par `period_start`.

Les fichiers écrits par les v0.55 et v0.56 portent aussi les colonnes de résumé (`period_end`,
`total_checks`, `successful_checks`, `maintenance_checks`,
`maintenance_successful_checks`, `duration_min`, `duration_max`,
`duration_p95`, `duration_p50`, `duration_avg`), toujours vides sur un résultat.
Leurs fichiers journaliers peuvent aussi contenir des lignes de résumé horaire (`period_type` = `hour`) :
filtrez sur `period_type = 'raw'` en les lisant. Une fusion ultérieure dans un tel
fichier journalier supprime ces lignes.

## Lorsque le stockage échoue {#when-the-storage-fails}

L'archive échoue de manière sûre : si un fichier ne peut pas être écrit, relu pour la
fusion, ou (pour un jour) que les fichiers horaires ne peuvent pas être supprimés, la compaction de ce
bucket est annulée et ses lignes restent dans la base de données jusqu'à ce qu'une exécution ultérieure
réussisse. Rien n'est supprimé sans être archivé. La table des résultats grossit
entre-temps, surveillez donc ces métriques :

| Métrique | Labels | Signification |
|---|---|---|
| `solidping_archive_rows_total` | `tier` | Lignes archivées |
| `solidping_archive_bytes_total` | `tier` | Octets de fichiers d'archive écrits |
| `solidping_archive_failures_total` | `tier` | Archivages échoués (la compaction a conservé les lignes) |

## Suppression d'une organisation {#deleting-an-organization}

Supprimer une organisation supprime aussi ses fichiers d'archive.
