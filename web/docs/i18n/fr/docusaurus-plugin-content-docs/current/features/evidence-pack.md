---
sidebar_position: 21
title: Dossier de preuves
---

# Dossier de preuves

Au moment d'un audit, vous rassemblez des preuves sur la disponibilité, la
gestion des incidents, les changements et les accès : captures d'écran, e-mails
de rapport, appels d'API. Le dossier de preuves (*evidence pack*) rassemble
tout cela, pour une période que vous choisissez, dans un zip qu'un auditeur
peut lire hors ligne. Il est disponible sur toutes les offres et dans tous les
modes de déploiement.

Ouvrez-le depuis **Organisation > Conformité** (ou le bouton *Conformité* de la
page de [revue d'accès](./access-review.md)). Choisissez le dernier trimestre
(défaut), le dernier mois, la dernière année ou une plage personnalisée, puis
**Télécharger le dossier de preuves**. Seuls les propriétaires et les
administrateurs de l'organisation peuvent en générer un.

## Contenu du zip {#what-is-in-the-zip}

Chaque fichier HTML est autonome (CSS en ligne, aucun script, aucune requête
externe) et s'imprime bien : utilisez le « Imprimer en PDF » de votre navigateur
si vous avez besoin d'un PDF. Les horodatages CSV sont en UTC, RFC 3339, et
chaque cellule qu'un tableur pourrait interpréter comme une formule est
neutralisée.

Les deux dernières colonnes sont les mesures de l'annexe A d'ISO 27001:2022 et
les critères SOC 2 (Trust Services Criteria) pour lesquels chaque fichier
apporte une preuve ; `README.html` les liste aussi.
[Utiliser SolidPing pour ISO 27001 et SOC 2](../guides/iso-27001-soc-2.md) les
relie aux fonctionnalités qui les produisent.

| Fichier | Contenu | Annexe A | SOC 2 |
|---|---|---|---|
| `README.html` | Ce qu'est le dossier, la période, qui l'a généré, les fichiers et les contrôles qu'ils soutiennent. | | |
| `availability.html` | Le [rapport de disponibilité](./slos.md) (celui qui peut être envoyé par e-mail selon un calendrier) de la période, à l'échelle de l'organisation : disponibilité par contrôle (tous les contrôles, pas seulement les 50 pires), atteinte des SLO et budgets d'erreur, résumé des incidents. | 5.30, 8.16 | CC7.2, A1.1, A1.2 |
| `incidents.csv` | Une ligne par incident chevauchant la période : contrôle, état, heures d'ouverture, d'accusé de réception et de résolution et par qui, durées, présence d'un post-mortem. | 5.24 à 5.27 | CC7.3, CC7.4, CC7.5 |
| `incidents.html` | Analyses de la période (nombre, temps médian et p90 d'accusé de réception et de résolution), puis chaque incident avec sa chronologie et son post-mortem. | 5.24 à 5.27 | CC7.3, CC7.4, CC7.5 |
| `postmortems/<incident-uid>.md` | Chaque post-mortem tel que stocké, avec un court en-tête. | 5.27 | CC7.5 |
| `audit-log.csv` | Le [journal d'audit](./audit-log.md) de la période : le même CSV que l'export, mêmes colonnes, même rédaction. | 8.15 | CC7.2 |
| `changes.csv` | Versions de contrôles créées durant la période (avec leur origine : utilisateur, API, apply, MCP, système…) et les fenêtres de maintenance la chevauchant. Une colonne `kind` les distingue. | 8.32 | CC8.1 |
| `inventory.csv` | Les contrôles tels qu'ils sont maintenant : type, cible, intervalle, régions, libellés, activation, routage d'alerte (politique d'escalade et canaux par nom). | 5.30, 8.16 | CC7.2, A1.1 |
| `access-review.csv` | La [revue d'accès](./access-review.md) telle qu'elle est maintenant, plus la date et l'auteur de la dernière revue terminée. | 5.18 | CC6.1, CC6.2, CC6.3 |
| `coverage.csv` | La [couverture de la supervision](./monitoring-coverage.md), une ligne par constat avec une colonne `kind` : `check_routing` (chaque check actif : `paged` quand sa politique d'escalade effective atteint une personne, `channel_only` quand seul un canal partagé reçoit l'alerte, `none` quand personne n'est alerté), `policy_gap` (chaque faille d'une politique d'escalade : aucune étape, étape vide, utilisateur ou planning disparu, planning vide ou pas encore commencé, intégration coupée, sévérité sans canal de personne ; `ok` quand il n'y en a pas), `member` (`covered` ou `unreached` par l'ensemble des politiques, avec les types de canaux seulement) et `check_disabled` (chaque intervalle où un check a été désactivé pendant la période, avec qui l'a désactivé puis réactivé). | 5.24, 8.16 | CC7.2, CC7.3 |
| `manifest.json` | La période, quand et par qui le dossier a été généré, la version du produit, la rétention du journal d'audit et, pour chaque autre fichier, sa taille et son SHA-256. Écrit en dernier. | | |

`inventory.csv`, `access-review.csv` et les lignes de routage, de politiques et
de membres de `coverage.csv` sont un instantané pris au moment de la génération
du dossier, pas à la fin de la période ; `README.html` le précise. Les
intervalles de désactivation de `coverage.csv` sont lus dans les versions des
checks : seules les 100 dernières versions d'un check sont gardées, donc un
check dont la plus ancienne version gardée tombe dans la période est marqué
« historique tronqué » et le temps qui la précède n'est pas compté, et un check
supprimé pendant la période n'est pas listé.

## Rétention du journal d'audit {#audit-log-retention}

*Depuis la v0.70.*

`manifest.json` indique la [rétention du journal d'audit](./audit-log.md#keeping-your-organizations-audit-log-longer)
qui s'appliquait quand le dossier a été généré :

```json
"auditRetention": {
  "days": 730,
  "source": "organization",
  "keptForever": false,
  "horizon": "2024-12-16T09:00:00Z",
  "coversPeriod": true
}
```

`source` vaut `organization` quand un propriétaire a allongé la rétention, `server` quand la fenêtre
du serveur s'applique. `horizon` est l'heure de génération moins `days` (null quand les événements
sont conservés pour toujours). `coversPeriod` vaut false quand la période commence avant l'horizon :
une partie du journal d'audit de la période a déjà été supprimée, et `README.html` le dit alors dans
un paragraphe visible, avec la date de l'horizon. La page Conformité affiche le même avertissement
avant que vous ne génériez le dossier.

Le manifeste indique la rétention au moment de la génération. Une modification de la rétention
pendant la période figure dans `audit-log.csv` sous la forme d'une ligne
`org.audit_retention.changed`.

## Comment les secrets sont tenus à l'écart {#how-secrets-are-kept-out}

- `inventory.csv` ne contient que la **cible**, jamais la configuration d'un
  contrôle. Les cibles sont assainies : les informations d'utilisateur d'une URL
  sont retirées (`https://user:pass@host` devient `https://host`), le fragment
  est supprimé et chaque valeur de paramètre de requête est remplacée par
  `REDACTED` (les noms sont conservés). Les chaînes de connexion telles que
  `postgres://...` ou `redis://...` reçoivent le même traitement.
- Le journal d'audit conserve sa rédaction.
- Les post-mortems sont exportés tels que l'organisation les a écrits : ne
  placez pas d'identifiants dans un post-mortem.

## Intégrité {#integrity}

`manifest.json` liste la taille et le SHA-256 de chaque autre fichier, si bien
qu'un fichier altéré après le téléchargement ne correspond plus. Le dossier est
diffusé en flux : si la génération échoue après le premier octet, le
téléchargement est coupé et le manifeste est absent, si bien qu'un dossier
incomplet est visible. La génération d'un dossier est enregistrée comme un
événement `org.evidence_pack.generated` avec la période et les hachés des
fichiers (jamais leur contenu), écrit une fois chaque fichier haché, juste
avant le manifeste. Le dossier n'est pas signé.

## API {#api}

```
GET /api/v1/orgs/{org}/evidence-pack?from=2026-07-01&to=2026-10-01&timezone=Europe/Paris
```

- `from` (inclus) et `to` (exclu) sont des horodatages RFC 3339 ou des dates
  simples interprétées selon `timezone` (défaut UTC). Les deux sont requis,
  `from` doit être antérieur à `to`, avec au plus 366 jours d'écart ; `to` est
  borné à maintenant. Sinon la réponse est `400 VALIDATION_ERROR`.
- La réponse est `application/zip`, nommée
  `solidping-evidence-<org>-<from>-<to>.zip`. Les non-administrateurs reçoivent
  `403`.
- La requête est exemptée du délai d'expiration des requêtes.

Pour lire ces fichiers en JSON, de façon planifiée, avec un jeton en lecture
seule qui n'atteint rien d'autre, voyez l'[API de preuves](./evidence-api.md).

## Non inclus {#not-included}

La sortie PDF, la restriction d'un dossier à un libellé ou à un groupe,
l'envoi de dossiers par un calendrier de rapports et la signature du zip ne
sont pas encore disponibles.
