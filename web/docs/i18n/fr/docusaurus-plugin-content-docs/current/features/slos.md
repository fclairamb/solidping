---
sidebar_position: 17
title: SLO et rapports de disponibilité
---

# SLO et rapports de disponibilité

Un **SLO** (objectif de niveau de service) transforme « est-ce en ligne ? » en « est-ce en ligne
*assez* ? ». Vous fixez une cible — disons 99,9 % mensuel — et SolidPing suit la part du
**budget d'erreur** du mois qu'il vous reste, la vitesse à laquelle vous le dépensez, et quand il
sera épuisé au rythme actuel.

Un **rapport de disponibilité** est la même information expédiée selon un calendrier, pour que les
personnes qui n'ouvrent jamais un tableau de bord la voient quand même.

## Créer un objectif {#creating-an-objective}

Le formulaire demande d'abord ce que l'objectif mesure, puis comment le nommer :

1. **Portée** : un check ou un groupe de checks.
2. **Cible** : le pourcentage à atteindre sur un mois. Une phrase sous le champ
   la reformule en clair, par exemple « Ce check doit être en ligne 99,9 % du
   mois : environ 43 min d'indisponibilité tolérées. »
3. **Nom** : le nom sous lequel l'objectif est listé.
4. **Fuseau horaire** et les interrupteurs de maintenance et d'activation.
5. **Avancé** : l'identifiant, utilisé dans les URL. Il est dérivé du nom tant
   que vous ne le modifiez pas, et la plupart des objectifs n'en ont jamais besoin.

## Comment l'atteinte est mesurée {#how-attainment-is-measured}

L'atteinte est le **ratio de sondes** : contrôles réussis divisés par contrôles comptabilisables
sur la fenêtre. C'est exactement le nombre que vos pages de statut et badges affichent déjà, donc
un objectif ne peut jamais les contredire.

Quelques conséquences à connaître :

- Un résultat `warning` compte comme **up** — la cible est atteignable, il y a simplement quelque
  chose à signaler. Cela correspond à toutes les autres surfaces de disponibilité.
- Une fenêtre **sans aucun résultat** rapporte *no data*, pas 100 %. « Nous ne regardions pas »
  n'est pas la même affirmation que « tout allait bien », et la représenter comme un mois parfait
  serait la chose la plus dangereuse que cette page puisse faire.
- Les incidents confirmés sont affichés à côté comme contexte (« 3 incidents, le plus long 42
  min »). Ils ne sont jamais le nombre d'atteinte.

## Fenêtres {#windows}

Les fenêtres sont des **mois civils dans le fuseau horaire propre de l'objectif**. Cela correspond
à la manière dont les contrats sont rédigés (« 99,9 % mensuel »), et cela signifie qu'un mois
contenant une transition d'heure d'été est honnêtement plus court ou plus long d'une heure — le
budget suit l'horloge, pas un nominal de 30 × 24 h.

Rien n'est stocké par fenêtre. L'atteinte, le budget et l'historique sont recalculés à partir des
agrégats mensuels à chaque consultation, et ces agrégats sont conservés pour toujours — donc un
objectif créé aujourd'hui connaît déjà l'année dernière.

## Budget d'erreur {#error-budget}

| Champ | Signification |
|---|---|
| **Budget** | `(1 − cible) × temps supervisé` sur toute la fenêtre. Une cible de 99,9 % mensuel sur un mois de 30 jours achète environ 43 minutes. |
| **Consommé** | La part d'échec appliquée au temps déjà écoulé. |
| **Restant** | Budget moins consommé. Négatif lorsque vous avez trop dépensé. |
| **Taux de brûlage** | Taux d'erreur observé ÷ taux d'erreur autorisé. `1.0` dépense le budget exactement sur la fenêtre ; `2.0` le dépense en la moitié de la fenêtre. |
| **Épuisement projeté** | Quand le budget restant s'épuisera au taux de brûlage actuel. Vide lorsque le budget n'est pas dépensé, est déjà épuisé, ou survivrait à la fenêtre. |

Le badge de statut le résume :

| Badge | Signification |
|---|---|
| **Healthy** | Il reste du budget et il est dépensé à un rythme au plus égal à ce que la cible autorise. |
| **At risk** | Il reste du budget, mais le taux de brûlage est supérieur à 1 — à ce rythme vous violerez la cible avant la fin de la fenêtre. |
| **Breached** | Le budget de la fenêtre est dépensé. |
| **No data** | La fenêtre ne porte aucune sonde comptabilisable. |

## Burn-down {#burn-down}

La page de détail de l'objective trace le **burn-down du budget d'erreur** pour la fenêtre
actuelle : combien de budget reste, jour après jour, face à la ligne droite qui le dépenserait
exactement d'ici la fin de la fenêtre. Au-dessus de la ligne vous allez bien ; en dessous vous êtes
sur le taux de brûlage qui atteint zéro avant l'heure.

La ligne réelle n'est pas bornée à zéro — une fois le budget trop dépensé elle continue, car
l'écart au-dessous de la ligne est précisément ce qu'il vaut la peine de voir. Elle ne remonte
jamais non plus : le budget dépensé est dépensé, et une période calme aplatit la ligne au lieu de
la rembourser. Un jour sans aucun résultat ne dépense rien, pour la même raison qu'une fenêtre sans
résultats n'a pas d'atteinte.

## Périmètre {#scope}

Un objectif couvre **exactement un contrôle ou exactement un groupe de contrôles** — jamais les
deux, jamais aucun. Un objectif de groupe désigne les membres *actuels* du groupe : l'adhésion au
groupe n'est pas versionnée, donc un contrôle qui a quitté le groupe la semaine dernière est
simplement absent de l'évaluation d'aujourd'hui du mois dernier.

Le calcul d'un groupe est une moyenne pondérée — les succès et les totaux sont sommés entre membres,
jamais les pourcentages moyennés — donc un groupe d'un membre et l'objectif propre de ce membre
sont toujours d'accord.

## Exclure la maintenance planifiée {#excluding-planned-maintenance}

Par défaut, un objectif **soustrait les sondes enregistrées pendant une fenêtre de maintenance
active** des deux côtés du ratio. Sans cela, une mise à niveau planifiée de deux heures coûte à un
budget de 99,9 % mensuel environ 4,6× son allocation entière, ce qui rend le nombre inutile pour
toute équipe qui fait du travail planifié.

Deux choses à savoir :

- L'étiquette est écrite **au moment où le résultat est enregistré**, donc elle n'est pas
  rétroactive. Les mois antérieurs à cette fonctionnalité n'ont simplement rien à exclure, et l'API
  de statut rapporte `excludedMaintenanceSeconds` explicitement pour qu'un mois partiellement couvert
  soit lisible plutôt que silencieusement faux.
- Cela n'affecte **que l'objectif**. Les pages de statut, badges et l'API de disponibilité continuent
  d'afficher la disponibilité brute exactement comme avant.

Voir [Fenêtres de maintenance](maintenance-windows.md) pour savoir comment les fenêtres sont
définies.

## Rapports de disponibilité {#uptime-reports}

Un calendrier de rapport envoie un résumé **hebdomadaire ou mensuel**, dans son propre fuseau
horaire, couvrant soit toute l'organisation, soit un ensemble choisi de contrôles et de groupes.
Chaque résumé porte la disponibilité globale, une ventilation par contrôle, le récapitulatif des
incidents et — lorsqu'il est activé — l'état du budget d'erreur de chaque objectif du périmètre.

**Ce que contient un résumé**

- **La disponibilité globale**, avec une comparaison à la période civile précédente (« le mois
  dernier », pas « les 30 derniers jours »). Le premier résumé d'une nouvelle organisation n'affiche
  aucune comparaison du tout plutôt qu'un zéro sans signification, et une période qui n'a vraiment
  pas bougé se lit *no change* en gris neutre — les améliorations sont la seule chose affichée en vert.
- **Incidents** : combien, le plus long, la moyenne et l'indisponibilité totale, chacun comparé à la
  période précédente. Il n'y a volontairement pas de MTBF : avec la poignée d'incidents qu'un mois
  typique produit, ce n'est pas un nombre significatif.
- **Réponse aux incidents** : le temps médian de résolution, le temps médian d'acquittement, et
  « 12 sur 40 acquittés », calculés par le même code que la page insights d'incidents du tableau de
  bord. Un bloc **Most incidents** liste les cinq contrôles ayant ouvert le plus d'incidents, avec
  leurs rechutes, pour qu'un contrôle qui bat de l'aile tout le mois ne soit pas caché derrière une
  bonne disponibilité. Rien n'est affiché pour une période sans incident, et le bloc est omis quand
  le rapport couvre un seul contrôle.
- **Temps de réponse** : moyen, le plus rapide et le plus lent, et combien de sondes ont été plus
  lentes qu'une seconde. Les périodes récentes comptent des *échantillons* individuels ; les
  données plus anciennes sont stockées en agrégats, qui ne peuvent rapporter que des *pics* — une
  période agrégée dont la sonde la plus lente a franchi le seuil — donc le résumé les nomme
  séparément au lieu de les additionner. Ces chiffres incluent les sondes échouées.
- **Table par contrôle, le pire en premier**, pour qu'un contrôle cassé soit la première chose que
  vous lisiez plutôt que quelque chose d'enseveli alphabétiquement. Chaque contrôle porte une bande
  d'une cellule par jour (regroupées en UTC), colorée selon la disponibilité de ce jour ; un jour
  sans données du tout est gris, pour qu'un contrôle créé en cours de période ne ressemble pas à un
  contrôle qui échouait. Les grandes organisations voient les 50 contrôles aux plus faibles
  disponibilités, et le résumé le dit.
- Un périmètre qui a été **en panne toute la période** le dit exactement, et son bloc de temps de
  réponse est omis — les temps de réponse mesurés sur des réponses d'erreur sont du bruit, pas une
  amélioration.

- **Send me a test** rend le rapport de la période qui vient de se clore et l'envoie à *vous*. Il ne
  se propage jamais à la liste des destinataires.
- Chaque message porte un en-tête `List-Unsubscribe`. Se désinscrire retire l'adresse du calendrier
  lui-même, pas seulement de cet envoi — personne ne peut donc être réinscrit par un opérateur qui
  réenregistrerait simplement le calendrier.

## API {#api}

Référence complète des points de terminaison : `GET /api/v1/orgs/:org/slos`, `/slos/:uid/status`,
`/slos/:uid/history`, et `/report-schedules`. La référence d'API générée documente chaque schéma de
requête et de réponse sous le tag **SLOs**.
