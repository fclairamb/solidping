---
sidebar_position: 7.5
title: Dimensionnement des workers
---

# Dimensionnement des workers

Chaque contrôle s'exécute sur un **runner** : un emplacement dans le pool d'un worker. Un worker
possède `SP_SERVER_CHECK_WORKER_NB` runners (25 par défaut), et `SP_SCHEDULING_FAST_LANE_RESERVED`
d'entre eux (5 par défaut) sont maintenus libres pour les contrôles rapides, afin qu'un contrôle
lent ne les bloque jamais. Les contrôles rapides peuvent utiliser tous les runners, y compris ceux
réservés. Bien dimensionner, c'est donner à chaque région suffisamment de runners pour sa charge,
et pas beaucoup plus.

## Pourquoi c'est important {#why-it-matters}

- **Trop peu de runners, et les contrôles démarrent en retard.** Lorsque plus de contrôles arrivent
  à échéance dans la même seconde qu'il y a de runners libres, les supplémentaires attendent en
  file. Leur délai de démarrage s'allonge, un contrôle toutes les 30 secondes peut en réalité
  s'exécuter toutes les 40, et une indisponibilité est remarquée plus tard qu'elle ne devrait
  l'être.
- **Trop de runners, et le worker peut consommer trop de mémoire.** Un runner inactif ne coûte
  presque rien, mais tous les runners peuvent être occupés en même temps. Un runner occupé garde
  en mémoire un corps de réponse, une poignée de main TLS ou une page de navigateur, jusqu'à
  plusieurs Mo pour les contrôles les plus lourds. Un pool bien plus grand que la charge laisse une
  salve de contrôles lents s'exécuter tous en même temps, et ce pic de mémoire peut pousser le
  worker au-delà de sa limite mémoire, où le système le tue.

## Comment SolidPing dimensionne une région {#how-solidping-sizes-a-region}

Une fois par jour, la revue d'ordonnancement examine chaque région :

1. Elle construit la charge de chaque seconde de l'heure : combien de runners les contrôles de la
   région maintiennent occupés, à partir de la durée habituelle de chaque contrôle.
2. Elle étale les contrôles qui démarrent ensemble, en déplaçant quelques-uns d'eux de quelques
   secondes, afin que les secondes les plus chargées s'allègent.
3. Elle compare la seconde la plus chargée avec les runners des workers actifs de la région, et la
   seconde la plus chargée des seuls contrôles lents avec les runners restants une fois la réserve
   pour les contrôles rapides mise à part.

Le nombre de runners recommandé représente le **double** de la seconde la plus chargée, et le
double du pic des contrôles lents à côté de la réserve des contrôles rapides, afin que la charge
puisse doubler avant de manquer de capacité. Une région n'est marquée que lorsque sa seconde la
plus chargée dépasse **70 %** des runners ; ainsi, une région avec moins de runners que
recommandé mais sous 70 % reste correctement dimensionnée. La région reçoit l'un de ces verdicts :

| Verdict | Quand | Quoi faire |
|---|---|---|
| Besoin de plus de capacité | La seconde la plus chargée utilise plus de 70 % des runners, ou les contrôles lents utilisent plus de 70 % des runners qui leur sont laissés. Un délai de démarrage élevé seul ne compte pas : plus de runners ne le raccourcirait pas | Augmentez `SP_SERVER_CHECK_WORKER_NB` si l'hôte a la mémoire nécessaire, sinon ajoutez un worker |
| Surdimensionné | La région possède plus du double des runners recommandés | Baissez `SP_SERVER_CHECK_WORKER_NB` à la valeur suggérée, ou retirez un worker lorsque les autres peuvent porter la charge seuls |
| Correctement dimensionné | Aucun des cas ci-dessus | Rien |
| Inconnu | Aucun worker actif ne sert la région, ou l'un n'a pas signalé son pool (un agent déporté ou une version plus ancienne) | Vérifiez les workers de la région |

SolidPing ne modifie jamais le pool ni le nombre de workers de lui-même : le pool est lu au
démarrage, et le nombre de workers appartient à ce qui les exécute.

## Où le consulter {#where-to-see-it}

- **Tableau de bord, Server, Capacity** (super admins) : le verdict et le conseil de chaque région,
  ses workers et runners, la seconde la plus chargée face au seuil d'avertissement de 70 %, le
  délai de démarrage, la charge sur l'heure et les secondes les plus chargées. Les chiffres sont
  calculés à l'ouverture de la page et rafraîchis chaque minute.
- **Une bannière** sur chaque page pour les super admins lorsque la dernière revue quotidienne a
  trouvé une région qui a besoin de plus de capacité, ou une région dont les workers peuvent
  perdre un worker entier.
- **Prometheus** : `solidping_region_check_capacity`,
  `solidping_region_check_peak_busy`, `solidping_region_check_load_peak_ratio`
  et `solidping_region_sizing_verdict` (1 besoin de plus, -1 un worker peut partir,
  0 sinon). Alertez sur `solidping_region_sizing_verdict == 1`.
- **API** : `GET /api/mgmt/scheduling/review` (la revue exécutée maintenant, rien d'écrit)
  et `GET /api/mgmt/scheduling/review/last` (les verdicts de la dernière revue quotidienne).

## Réglages {#settings}

| Variable | Défaut | Effet |
|---|---|---|
| `SP_SERVER_CHECK_WORKER_NB` | `25` | Runners de chaque worker. Éditable aussi dans Server, Performance ; la variable d'environnement l'emporte. Lue au démarrage |
| `SP_SCHEDULING_FAST_LANE_RESERVED` | `5` | Runners de chaque worker réservés aux contrôles rapides |
| `SP_SCHEDULING_REVIEW_APPLY_SPREAD` | `true` | `false` fait que la revue quotidienne rapporte les déplacements qu'elle ferait, sans les faire |
| `SP_SCHEDULING_REVIEW_PEAK_RATIO` | `1.5` | Une seconde est encombrée au-delà de ce multiple de la charge moyenne de la région |
| `SP_SCHEDULING_REVIEW_MAX_MOVES_PERCENT` | `2` | Au plus cette part des contrôles déplaçables est déplacée en une revue |
