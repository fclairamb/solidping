---
sidebar_position: 19
title: Revue des accès
---

# Revue des accès

L'annexe A 5.18 d'ISO 27001 demande des revues d'accès périodiques : « montrez-moi votre dernière revue d'accès ». Le rapport de revue des accès donne aux admins d'organisation (owners et admins) un seul écran, et un seul CSV, pour y répondre. Pour SOC 2, il apporte une preuve pour CC6.2
et CC6.3 ; voir [Utiliser SolidPing pour ISO 27001 et SOC 2](../guides/iso-27001-soc-2.md)
pour les autres mesures que SolidPing soutient.

Ouvrez-le depuis **Organisation > Membres > Revue des accès** (ou l'onglet
*Revue des accès* de la page de l'organisation). Seuls les owners et les admins
peuvent le lire ; tout autre utilisateur reçoit « Permission Denied ».

## Contenu du rapport {#what-the-report-contains}

Une ligne par membre actif de l'organisation :

| Champ | Signification |
|---|---|
| Rôle | `owner`, `admin`, `user` ou `viewer`, et qui l'a accordé dans le cas d'un fournisseur d'identité |
| Méthodes de connexion | Les façons dont le compte peut réellement se connecter : `password`, `passkey`, et les identités liées `google`, `github`, `gitlab`, `microsoft`, `discord`, `oidc`, `saml` ou `ldap` |
| Authentification à deux facteurs | Si le membre dispose d'un second facteur (une application d'authentification ou au moins une passkey), avec le drapeau TOTP et le nombre de passkeys |
| Inscrit le, dernière connexion, dernière activité | Quand le membre a rejoint l'organisation, s'est connecté pour la dernière fois et a été vu pour la dernière fois (session du tableau de bord ou usage d'un token) |
| Tokens | Les tokens d'accès personnels actifs que le membre détient dans cette organisation, et la dernière utilisation de l'un d'eux |
| Grants OAuth | Les grants OAuth / MCP actifs pour cette organisation, et la dernière utilisation de l'un d'eux |
| Invité par | Qui a invité le membre, lorsque c'est connu |

Les membres supprimés ne sont pas listés. Les tokens expirés et révoqués ne
sont pas comptés. L'ouverture du rapport n'enregistre rien dans le journal
d'audit.

## Export CSV {#csv-export}

**Exporter CSV** télécharge `access-review-ORG-YYYY-MM-DD.csv` (les mêmes
données depuis l'API avec `?format=csv`). Colonnes : `email`, `name`, `role`,
`sign_in_methods` (séparées par `;`), `two_factor` (`yes`/`no`), `totp`,
`passkeys`, `joined_at`, `last_sign_in_at`, `last_active_at`, `active_tokens`,
`tokens_last_used_at`, `active_oauth_grants`, `oauth_last_used_at`,
`invited_by`. Les horodatages sont en RFC 3339 UTC. Une cellule qu'un
tableur lirait comme une formule (commençant par `=`, `+`, `-` ou `@`) reçoit
un `'` en préfixe.

## Marquer la revue comme faite {#mark-the-review-done}

Après avoir examiné la liste, **Marquer la revue comme faite** enregistre un
événement `org.access_review.completed` dans le [journal d'audit](./audit-log.md)
avec le réviseur, le nombre de membres, combien de membres n'ont pas de second
facteur, le nombre de tokens actifs et une note facultative (jusqu'à 2000
caractères). La page affiche ensuite « Dernière revue » suivie de la date et
du courriel du réviseur. Cet événement constitue la preuve de la revue.

## Association à l'exigence de 2FA {#pairing-with-the-two-factor-requirement}

Le compte « Sans 2FA » est le nombre de membres que
[l'exigence d'authentification à deux facteurs](../configuration/authentication.md)
de l'organisation bloquerait. Examinez la liste, activez l'exigence, puis
marquez la revue comme faite.

## Dossier de preuves {#evidence-pack}

La revue des accès est l'un des fichiers du [dossier de preuves](./evidence-pack.md),
qui rassemble les preuves d'une période pour les auditeurs.

## API {#api}

- `GET /api/v1/orgs/{org}/access-review` (ajoutez `?format=csv` pour l'export)
- `POST /api/v1/orgs/{org}/access-review/complete` avec un objet
  `{ "note": "..." }` facultatif, répondant `201` avec le nouveau `lastReview`.

Un collecteur de conformité peut lire la revue des accès avec un
[jeton de preuves](./evidence-api.md) en lecture seule, qui n'atteint rien d'autre.
