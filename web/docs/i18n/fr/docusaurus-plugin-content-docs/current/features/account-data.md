---
sidebar_position: 19
title: Vos données de compte
---

# Vos données de compte

Tout utilisateur peut télécharger ou supprimer son propre compte depuis
**Compte > Profil**, sans solliciter un administrateur.

## Télécharger vos données {#download-your-data}

**Télécharger mes données** enregistre un fichier JSON avec les données
personnelles détenues à propos du compte : profil, organisations et rôles,
contacts de notification, fournisseurs de connexion liés, passkeys, sessions et
tokens (dates uniquement), attribution à l'inscription et préférences. Les
hachés de mots de passe, les secrets de double authentification et les valeurs
de tokens ne sont jamais inclus.

Le même fichier est disponible via l'API :

```bash
curl -H "Authorization: Bearer $TOKEN" https://solidping.acme.com/api/v1/auth/me/export
```

`$TOKEN` est un token de session (provenant du tableau de bord ou de
`sp auth login`). Un token d'accès personnel est lié à une seule organisation
alors que l'export couvre toutes, il reçoit donc `403 PAT_FORBIDDEN`.

Les contrôles, les incidents et les résultats appartiennent à l'organisation,
non à la personne : exportez-les depuis l'organisation.

## Supprimer votre compte {#delete-your-account}

**Supprimer mon compte** vous demande de saisir votre adresse e-mail, puis :

- supprime vos contacts de notification, fournisseurs de connexion, passkeys,
  sessions et tokens, ainsi que vos adhésions ;
- efface votre nom, e-mail, avatar, mot de passe et réglages de double
  authentification de l'enregistrement utilisateur, qui n'est conservé que
  comme placeholder anonyme afin que l'historique de chaque organisation (les
  incidents que vous avez accusés réception, par exemple) reste cohérent.

Si vous êtes le seul propriétaire d'une organisation, la suppression est
refusée et nomme l'organisation : supprimez-la ou désignez d'abord quelqu'un
d'autre comme propriétaire.

API : `DELETE /api/v1/auth/me` avec `{"email": "<your email>"}`. Un token
d'accès personnel ou une session d'impersonnalisation ne peut pas supprimer un
compte.

## Organisations supprimées {#deleted-organizations}

Une organisation supprimée est conservée pendant 30 jours, puis purgée avec
tout ce qu'elle possède (contrôles, résultats, incidents, pages de statut,
abonnés, agents). La purge est exécutée par la tâche de nettoyage, qui tourne
toutes les deux heures.
