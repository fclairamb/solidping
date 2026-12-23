---
sidebar_position: 4
title: Authentification
---

# Authentification

SolidPing prend en charge plusieurs méthodes d'authentification pour la connexion des utilisateurs.

## Email/Mot de passe {#emailpassword}

La méthode d'authentification par défaut. Les utilisateurs s'inscrivent avec un email et un mot de passe.

### Restreindre les inscriptions {#restricting-registration}

Limitez qui peut s'inscrire par motif d'email :

```bash
# Only allow company emails
SP_AUTH_REGISTRATION_EMAIL_PATTERN=@yourcompany\.com$

# Allow multiple domains
SP_AUTH_REGISTRATION_EMAIL_PATTERN=@(yourcompany|partner)\.com$
```

### Limiter les inscriptions non confirmées par IP {#limiting-unconfirmed-sign-ups-per-ip}

Chaque inscription envoie un email de confirmation à l'adresse saisie dans le formulaire. Pour empêcher un bot d'utiliser le formulaire pour envoyer des emails à des inconnus, vous pouvez plafonner les inscriptions provenant d'une même IP cliente :

```bash
# Unconfirmed sign-ups allowed per client IP over 24 hours (0 turns the limit off)
SP_AUTH_REGISTRATION_MAX_PENDING_PER_IP=10
```

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_AUTH_REGISTRATION_MAX_PENDING_PER_IP` | `0` (`10` en mode SaaS) | Inscriptions d'une même IP cliente pouvant attendre une confirmation par email, en comptant celles soumises au cours des dernières 24 heures. Tant qu'elle est active, une même IP cliente ne peut aussi s'inscrire qu'une fois par minute au plus. `0` désactive les deux limites. |

- La limite est désactivée par défaut sur une instance auto-hébergée et fixée à `10` en mode SaaS (`SP_DEPLOYMENT_MODE=saas`).
- Au-delà de l'une des limites, l'inscription répond `429 RATE_LIMITED` et n'envoie aucun email. Le refus une fois par minute comporte un en-tête `Retry-After: 60`.
- Confirmer une inscription libère son créneau, ainsi plusieurs collègues derrière un même réseau d'entreprise passent tant qu'ils confirment.
- S'inscrire à nouveau avec une adresse déjà en attente de confirmation ne consomme pas un autre créneau. Cela envoie un nouveau lien, au plus une fois par minute.
- La limite est également le paramètre système `auth.registration_max_pending_per_ip`. Une valeur stockée s'applique au prochain démarrage, et la variable d'environnement l'emporte sur elle.
- L'IP cliente suit `SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES`. Derrière un reverse proxy, configurez-le, sinon chaque visiteur partage l'adresse du proxy.
- En mode d'exécution test (`SP_RUNMODE=test`), la limite est désactivée sauf si la variable est définie.

### Configuration JWT {#jwt-configuration}

*Disponible à partir de v0.73.0.*

Les jetons de session, et les liens signés que SolidPing place dans les e-mails et notifications (acquittement, désinscription, abonnés de pages de statut, URL de fichiers signées), sont signés avec des clés stockées dans la base de données, scellées avec la [clé maîtresse](/configuration/security) quand elle est configurée. Il y a deux trousseaux, chacun avec sa clé active : le trousseau **session** signe les jetons de session, le trousseau **link** signe les liens et les URL signées. Une clé de session divulguée ne permet donc pas de forger un lien, et inversement. Il n'y a rien à définir : le premier démarrage génère une clé dans chaque trousseau, et les deux tournent tout seuls.

- Une nouvelle clé est générée dans chaque trousseau tous les `SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL` (par défaut `720h`, 30 jours ; `0` désactive la rotation). Les nouveaux jetons sont signés avec la clé la plus récente de leur trousseau.
- Une clé retirée continue de vérifier ce qu'elle a signé jusqu'à ce que le jeton ou le lien aurait expiré de toute façon, puis elle est supprimée : environ une heure pour une clé de session (la durée de vie du jeton d'accès), 365 jours pour une clé de lien. Une rotation ne déconnecte personne.
- Chaque jeton porte l'identifiant de sa clé (`kid`) : plusieurs instances partageant une base s'accordent toujours sur la clé en cours.

```bash
solidping signing-keys list            # kid, type, state, created, retired, verify until
solidping signing-keys rotate          # retire the active key of both rings and generate new ones
solidping signing-keys rotate --type session   # only one ring (session or link)
solidping signing-keys revoke <kid> --yes   # stop accepting a key now (ends the sessions and links it signed)
```

Les mêmes opérations sont disponibles pour les super-admins sur `GET /api/v1/system/signing-keys`, `POST /api/v1/system/signing-keys/rotate` (`?type=session` ou `?type=link` pour un seul trousseau) et `DELETE /api/v1/system/signing-keys/{kid}` ; la rotation et la révocation sont consignées dans le journal d'audit (`auth.signing_key_rotated`, `auth.signing_key_revoked`). Après une fuite présumée de la clé de signature, lancez `rotate`, puis `revoke` sur l'ancien kid.

:::warning Supprimé dans v0.77.0
`SP_AUTH_JWT_SECRET` (et `auth.jwt_secret`) n'est plus lu. Si la variable est définie, le serveur l'ignore et journalise au démarrage un avertissement qui la nomme : retirez-la de votre environnement.

Les versions v0.73.0 à v0.76.x importaient l'ancien secret une fois, comme clé héritée dans les deux trousseaux. Une instance qui a exécuté l'une de ces versions garde cette clé : elle vérifie ce que l'ancien secret a signé jusqu'à son expiration, jusqu'à un an pour les liens de notification.

**Vous venez d'une version antérieure à v0.73.0 ?** Démarrez v0.76.x une fois avant v0.77.0. Si vous passez directement à v0.77.0, rien n'importe l'ancien secret : tout le monde doit se reconnecter, et les liens déjà envoyés (acquittement, désinscription, URL de fichiers signées) cessent de fonctionner. Avec les SMS OVHcloud et sans `SP_SMS_OVH_DLR_TOKEN`, l'URL des accusés de réception change aussi : SolidPing enregistre la nouvelle au démarrage quand `SP_BASE_URL` est publique ; si vous avez défini le callback à la main, mettez-le à jour.
:::

Les liens de désinscription des abonnés de pages de statut expirent désormais après 365 jours. En ouvrir un expiré affiche une page proposant d'envoyer un nouveau lien à l'adresse.

### Hachage des mots de passe {#password-hashing}

Vous pouvez choisir l'algorithme de hachage des mots de passe et ses paramètres de coût. Les valeurs par défaut reproduisent exactement le profil historique de SolidPing, donc mettre à jour le binaire ne change rien tant que vous ne le reconfigurez pas.

Deux algorithmes sont fournis :

- **`argon2id`** (défaut) — résistant à la mémoire, la recommandation moderne.
- **`bcrypt`** — résistant au CPU avec une empreinte mémoire constante minuscule.

```bash
# Algorithm: "argon2id" (default) or "bcrypt"
SP_AUTH_PASSWORD_ALGORITHM=argon2id

# argon2id cost parameters
# KiB (default 65536 = 64 MiB)
SP_AUTH_PASSWORD_ARGON2_MEMORY=65536
# iterations (default 3)
SP_AUTH_PASSWORD_ARGON2_TIME=3
# parallelism (default 4)
SP_AUTH_PASSWORD_ARGON2_THREADS=4
# output bytes (default 32)
SP_AUTH_PASSWORD_ARGON2_KEY_LENGTH=32
# salt bytes (default 16)
SP_AUTH_PASSWORD_ARGON2_SALT_LENGTH=16
# small-host profile (default true)
SP_AUTH_PASSWORD_ARGON2_AUTO_PROFILE=true

# bcrypt cost (only used when algorithm is "bcrypt")
# range 10–31 (default 12)
SP_AUTH_PASSWORD_BCRYPT_COST=12

# Re-hash existing passwords on next sign-in (default true)
SP_AUTH_PASSWORD_REHASH_ON_LOGIN=true
```

### Petites machines {#small-hosts}

Sur une machine avec 2 GiB de mémoire ou moins (la limite du cgroup quand elle est définie, sinon
la RAM de la machine), une installation mono-processus (`SP_NODE_ROLE=all`, le défaut) utilise
le profil argon2id minimal OWASP `m=19456, t=2, p=1` au lieu de
`m=65536, t=3, p=4`. Les règles :

- Cela s'applique uniquement quand aucun champ de coût argon2 (`memory`, `time` ou `threads`) n'est
  défini dans `config.yml`, une variable `SP_AUTH_PASSWORD_ARGON2_*` ou les Paramètres
  serveur. Une valeur explicite n'est jamais remplacée.
- `SP_AUTH_PASSWORD_ARGON2_AUTO_PROFILE=false` (`auth.password.argon2.auto_profile`)
  le désactive et conserve 64 MiB.
- Les déploiements à rôles séparés (`SP_NODE_ROLE` autre que `all`) ne l'utilisent jamais, afin
  que des nœuds de tailles différentes ne rehachent pas un utilisateur dans les deux sens.
- Le serveur le journalise une fois au démarrage. Les hachages existants de 64 MiB sont
  refaits à 19 MiB à la prochaine connexion, sauf si `SP_AUTH_PASSWORD_REHASH_ON_LOGIN=false`.

### Modification depuis le tableau de bord {#editing-from-the-dashboard}

Les super-admins peuvent changer tout ce qui précède depuis **Paramètres serveur → Hachage des
mots de passe** (`/orgs/{org}/server/hashing`) au lieu d'éditer le YAML ou les variables
d'environnement — choisissez l'algorithme, définissez ses paramètres de coût (des boutons de
préréglage des profils recommandés sont fournis pour argon2id), et activez le rehachage à la
connexion. Les modifications sont validées immédiatement et **prennent effet après un
redémarrage du serveur**, comme tous les autres réglages d'identifiants. Un champ laissé vide
hérite de la valeur par défaut du serveur. Les valeurs configurées via YAML/env ne sont pas
affichées dans le formulaire (seules les surcharges stockées apparaissent). Une valeur hors
plage est rejetée à l'enregistrement, et une valeur stockée malformée ne peut jamais empêcher
le démarrage — la re-résolution de la politique au démarrage est non fatale et conserve la
politique précédente.

**Rehachage transparent à la connexion.** Les hachages stockés sont auto-identifiants, donc changer l'algorithme ou ses paramètres de coût n'invalide jamais les mots de passe existants — les anciens hachages continuent de vérifier. À la prochaine connexion réussie d'un utilisateur, si son hachage stocké ne correspond plus à la politique configurée, il est rehaché de manière transparente et persisté. Il n'y a pas de réinitialisation de mot de passe forcée ni de migration en arrière-plan : les utilisateurs qui ne se connectent jamais conservent leur ancien hachage (toujours valide). Cette mise à niveau est conditionnée par `SP_AUTH_PASSWORD_REHASH_ON_LOGIN` (défaut `true`) ; mettez-le à `false` pour laisser les hachages existants intacts, de sorte que seuls les nouveaux mots de passe (nouveaux utilisateurs, changements/réinitialisations de mot de passe) utilisent le nouveau profil.

**Profils recommandés :**

| Algorithme | Paramètres | Mémoire/connexion | Remarque |
|---|---|---|---|
| argon2id (défaut) | `m=65536, t=3, p=4` | 64 MiB | actuel ; profil contraignant en mémoire RFC 9106 |
| argon2id (plus léger) | `m=19456, t=2, p=1` | 19 MiB | OWASP ; supprime la contention CPU à 4 threads |
| argon2id (min) | `m=9216, t=4, p=1` | 9 MiB | plancher OWASP ; toujours hostile aux GPU |
| bcrypt | `cost=12` | ~4 KiB | constant ; pas résistant à la mémoire (plus faible face aux GPU/ASIC) |

:::note bcrypt et mots de passe longs
L'algorithme `bcrypt` pré-hache les mots de passe en `base64(sha256(password))` avant le hachage. Cela contourne la limite d'entrée de 72 octets de bcrypt et sa troncature aux octets NUL embarqués — les hachages bcrypt de SolidPing ne sont produits et consommés que par SolidPing, donc tout est parfaitement cohérent.
:::

:::warning Validation
Le serveur valide la politique de hachage au démarrage et **échoue rapidement** en cas de mauvaise configuration (algorithme inconnu ; coût bcrypt hors de `10–31` ; mémoire argon2id sous le plancher de `8192` KiB). Les valeurs sous les planchers recommandés par l'OWASP sont autorisées mais journalisées comme avertissement. Il n'y a jamais de repli silencieux.
:::

## Inscription et organisations {#sign-up-and-organizations}

Chaque contrôle, page de statut et alerte vit dans une organisation. Quand `auth.auto_personal_org` est actif, un utilisateur qui se connecte et n'appartient à aucune est placé ainsi, dans l'ordre :

1. une invitation en attente pour son email : il rejoint cette organisation ;
2. une organisation dont le motif d'email d'inscription correspond à son email : il la rejoint ;
3. une demande d'adhésion qu'il a déjà envoyée : il attend la réponse sur la page « sans organisation » ;
4. sinon SolidPing crée une organisation personnelle pour lui (« L'organisation d'Alice », dans sa langue) et le rend propriétaire. Il arrive sur son tableau de bord, sans formulaire à remplir.

Les étapes 1 et 2 ne font confiance à l'email que lorsqu'il est vérifié : une inscription confirmée, un lien d'invitation, ou un fournisseur d'identité qui garantit l'adresse. Il en va de même quand une connexion via un fournisseur d'identité part de la page de connexion d'une organisation : une invitation ou un motif d'email n'admet l'utilisateur qu'avec un email vérifié.

La page « sans organisation » ne propose alors de rejoindre une organisation existante que si l'utilisateur est venu via un lien d'adhésion ou a une demande d'adhésion en cours. Un utilisateur obtient une seule organisation personnelle : s'il la supprime, la prochaine connexion affiche cette page.

Avec le réglage désactivé, un tel utilisateur arrive sur la page « sans organisation », où il crée une organisation ou demande à en rejoindre une.

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_AUTH_AUTO_PERSONAL_ORG` | `true` quand `SP_DEPLOYMENT_MODE=saas`, `false` sinon | Créer une organisation personnelle pour un utilisateur qui se connecte sans en avoir. Également le paramètre système `auth.auto_personal_org`, appliqué au démarrage |

## Se connecter avec un nom d'utilisateur {#signing-in-with-a-username}

*Depuis la v0.77*, un compte peut avoir un nom d'utilisateur, accepté à la connexion à la place de l'adresse email, avec le même mot de passe. Il est facultatif, et l'adresse email continue de fonctionner.

Un utilisateur le définit depuis **Compte > Profil > Nom d'utilisateur**, et le supprime en enregistrant un champ vide. Un super admin voit les noms d'utilisateur dans **Serveur > Utilisateurs** mais ne peut pas les y modifier.

- Un nom d'utilisateur compte de 3 à 32 caractères : `a-z`, `0-9`, et `.`, `_` ou `-` au milieu. Il commence et se termine par une lettre ou un chiffre. Les majuscules sont acceptées et enregistrées en minuscules.
- `admin`, `administrator`, `root`, `system`, `support`, `security` et `solidping` sont réservés. Seul un super admin peut en prendre un.
- Un nom d'utilisateur appartient à un seul compte sur tout le serveur. Un nom déjà pris est refusé, et un compte peut essayer 10 noms par heure.
- Le définir, le changer ou le supprimer enregistre `auth.username_changed` dans le journal d'audit de chaque organisation à laquelle l'utilisateur appartient.

Le nom d'utilisateur remplace seulement l'adresse email dans le formulaire de connexion et dans `sp auth login --email`. La réinitialisation du mot de passe, les invitations et les notifications utilisent toujours l'adresse email. Une connexion par clé d'accès ignore un nom d'utilisateur saisi et affiche le sélecteur de clés d'accès du navigateur.

Via l'API : `PATCH /api/v1/auth/me` avec `{"username": "alice"}`, ou `{"username": ""}` pour le supprimer. Les jetons d'accès personnels, les sessions d'usurpation et le compte de démonstration ne peuvent pas le changer. `POST /api/v1/auth/login` prend le nom d'utilisateur dans son champ `email`.

Si le serveur utilise LDAP, voir [comment interagissent les noms d'utilisateur et les identifiants de l'annuaire](#usernames-and-directory-identifiers).

## Changer une adresse email {#changing-an-email-address}

Un utilisateur change son email de connexion depuis **Compte > Profil** : saisissez la nouvelle adresse et le mot de passe actuel. Un super admin change l'email de n'importe qui depuis **Serveur > Utilisateurs**, avec l'icône crayon sur la ligne de l'utilisateur, sans le mot de passe de l'utilisateur.

Quand un email change :

- la nouvelle adresse est marquée non vérifiée : tant qu'elle n'est pas vérifiée, elle ne correspond plus à une invitation ni au motif d'email d'une organisation à la connexion (accepter une invitation via son lien fonctionne toujours),
- toutes les autres sessions de l'utilisateur sont déconnectées (la session qui a fait le changement reste connectée),
- l'ancienne adresse reçoit un avis, quand [l'envoi d'emails](/configuration/notifications) est configuré,
- `auth.email_changed` est enregistré dans le journal d'audit de chaque organisation à laquelle l'utilisateur appartient.

Un compte sans mot de passe (il se connecte via OAuth, OIDC, SAML ou LDAP) ne peut pas changer son email dans SolidPing. Changez-le chez le fournisseur d'identité, ou demandez à un super admin. Une adresse déjà utilisée par un autre compte est refusée.

Via l'API : `PATCH /api/v1/auth/me` avec `{"email": "...", "currentPassword": "..."}`, ou, en tant que super admin, `PATCH /api/v1/system/users/{uid}` avec `{"email": "..."}`.

### Email du premier admin {#email-of-the-first-admin}

Au premier démarrage d'une base de données vide, SolidPing crée un super admin nommé `admin@solidping.io`. Définissez `SP_ADMIN_EMAIL` pour l'initialiser avec votre propre adresse à la place. Elle n'est lue que lorsqu'aucune organisation n'existe encore. Son mot de passe est décrit ci-dessous et doit être changé à la première connexion.

Tant que cet admin se connecte encore avec `admin@solidping.io`, l'écran de première connexion « définir un nouveau mot de passe » demande aussi une adresse email et sa confirmation. Remplissez les deux pour changer l'adresse en même temps que le mot de passe, ou laissez-les vides pour la conserver. La nouvelle adresse n'est pas vérifiée, `auth.email_changed` est enregistré, et rien n'est envoyé à `admin@solidping.io` (cette adresse n'est pas la vôtre). Via l'API, ajoutez `"email"` au corps de `POST /api/v1/auth/change-password` ; c'est refusé avec `400` une fois que le compte a une autre adresse.

*Depuis la v0.76*, une instance auto-hébergée n'envoie aucun email à `admin@solidping.io`, qui est une boîte du projet SolidPing : ni alertes, ni demandes d'adhésion, ni réinitialisations de mot de passe. Le serveur écrit un avertissement (`Email not sent to the default admin address`) à chaque email retenu, et le tableau de bord affiche un bandeau à ce compte tant que son adresse n'est pas changée dans **Compte > Profil**.

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_ADMIN_EMAIL` | `admin@solidping.io` | Email du super admin créé au premier démarrage |
| `SP_ADMIN_PASSWORD` | généré | Premier mot de passe de ce super admin. Voir ci-dessous |

### Mot de passe du premier admin {#password-of-the-first-admin}

SolidPing génère un mot de passe aléatoire pour ce super admin lorsqu'il le crée, et l'affiche une fois dans le journal du serveur, dans une ligne commençant par `First login` :

```
level=WARN msg="First login: generated admin password, shown once, you will be asked to change it. ..." email=admin@solidping.io password=Kx7mPq2RtW9vLz4NcHb3
```

Trouvez-le avec la commande de journal de votre plateforme :

| Plateforme | Commande |
|----------|---------|
| Docker | `docker logs <container> 2>&1 \| grep "First login"` |
| Docker Compose | `docker compose logs solidping \| grep "First login"` |
| Kubernetes / Helm | `kubectl logs -l app.kubernetes.io/instance=<release> \| grep "First login"` |
| Fly.io | `fly logs \| grep "First login"` |
| systemd | `journalctl -u solidping \| grep "First login"` |

Vous saisissez ce mot de passe une seule fois, pour vous connecter. L'écran suivant ne demande que le nouveau mot de passe : un changement de mot de passe imposé à la connexion ne redemande pas le mot de passe actuel tant que la connexion a moins de 10 minutes. Au-delà (un onglet resté ouvert), il le redemande.

Le mot de passe n'est stocké que haché, donc cette ligne n'est plus jamais affichée. Les démarrages suivants affichent une ligne `First login` avec l'email seulement, tant que le mot de passe n'a pas été changé.

Pour choisir vous-même le premier mot de passe, définissez `SP_ADMIN_PASSWORD` avant le premier démarrage. Utilisez-le sur les plateformes où vous ne pouvez pas lire les journaux, ou depuis un modèle de déploiement. Il n'est jamais écrit dans le journal. La première connexion demande quand même un nouveau mot de passe.

**Mot de passe généré perdu ?** Redémarrez SolidPing avec `SP_ADMIN_PASSWORD` défini. Tant que le premier admin n'a pas encore changé son mot de passe, le démarrage le remplace par cette valeur. Il ne touche jamais un autre compte, et il ne fait plus rien une fois le mot de passe changé. Retirez ensuite la variable si vous voulez : elle n'est plus lue.

Si le mot de passe a déjà été changé, voir [Réinitialiser un mot de passe en ligne de commande](#resetting-a-password-from-the-command-line).

Les modes d'exécution `test` et `demo` (`SP_RUN_MODE`) conservent le mot de passe de développement public `solidpass`, afin que les tests de bout en bout et la démo publique puissent se connecter.

### Réinitialiser un mot de passe en ligne de commande {#resetting-a-password-from-the-command-line}

*Depuis la v0.78.* Quand plus personne ne peut se connecter, donnez un nouveau mot de passe au super admin depuis le serveur lui-même. Il ne faut ni e-mail ni redémarrage, et la commande fonctionne pendant que le serveur tourne :

```bash
docker exec <container> /app/solidping admin reset-password
```

```
Password reset for a super admin account.

  Email:     alice@acme.com
  Username:  alice
  Password:  Kx7mPq2RtW9vLz4NcHb3

Sign in at https://solidping.acme.com. You will be asked to choose a new password.
```

| Plateforme | Commande |
|----------|---------|
| Docker | `docker exec <container> /app/solidping admin reset-password` |
| Docker Compose | `docker compose exec solidping /app/solidping admin reset-password` |
| Kubernetes / Helm | `kubectl exec <pod> -- /app/solidping admin reset-password` |
| Paquet Linux | voir ci-dessous |

Avec les paquets Linux, lancez-la comme le fait le service : en tant que `solidping`, dans son dossier de données et avec son `config.env` :

```sh
su -s /bin/sh -c 'cd /var/lib/solidping; export HOME=/var/lib/solidping; set -a; [ -f config.env ] && . ./config.env; exec solidping admin reset-password' solidping
```

- S'il y a un seul super admin, la commande réinitialise ce compte. S'il y en a plusieurs, elle liste leurs e-mails et ne change rien : relancez-la avec celui que vous voulez.
- `admin reset-password <e-mail ou nom d'utilisateur>` réinitialise n'importe quel compte, super admin ou non.
- Le mot de passe n'est stocké que haché et n'est affiché que cette fois-là. La connexion suivante en demande un nouveau.
- Les sessions ouvertes du compte prennent fin (un access token déjà émis reste valable jusqu'à son expiration). Ses tokens d'API continuent de fonctionner.
- Si `SP_ADMIN_PASSWORD` est défini et que le serveur redémarre avant votre connexion, le mot de passe du premier admin redevient cette valeur.
- L'authentification à deux facteurs reste active : le code est toujours demandé après le mot de passe.
- Un compte qui ne se connectait que par SSO obtient un mot de passe en plus. Un compte LDAP se connecte désormais avec ce mot de passe, et non avec celui du LDAP.
- Si la [connexion locale est désactivée](#turning-local-login-off), la commande vous avertit : le mot de passe ne fonctionnera qu'une fois celle-ci réactivée.
- `auth.password_reset` est enregistré dans le journal d'audit de chaque organisation à laquelle l'utilisateur appartient.

Quiconque peut lancer cette commande a déjà accès au serveur et à sa base de données.

## Fournisseurs OAuth {#oauth-providers}

SolidPing prend en charge l'authentification OAuth2 avec les principaux fournisseurs d'identité. Définissez à la fois `_CLIENT_ID` et `_CLIENT_SECRET` pour activer chaque fournisseur.

### Google {#google}

```bash
SP_GOOGLE_CLIENT_ID=your-client-id.apps.googleusercontent.com
SP_GOOGLE_CLIENT_SECRET=your-client-secret
```

**Configuration :**
1. Allez sur la [Google Cloud Console](https://console.cloud.google.com/apis/credentials)
2. Créez un nouvel ID client OAuth 2.0
3. Définissez l'URI de redirection autorisée sur `{SP_BASE_URL}/api/v1/auth/google/callback`

### GitHub {#github}

```bash
SP_GITHUB_CLIENT_ID=your-github-client-id
SP_GITHUB_CLIENT_SECRET=your-github-client-secret
```

**Configuration :**
1. Allez dans les [Paramètres développeur GitHub](https://github.com/settings/developers)
2. Créez une nouvelle OAuth App
3. Définissez l'URL de callback d'autorisation sur `{SP_BASE_URL}/api/v1/auth/github/callback`

### GitLab {#gitlab}

```bash
SP_GITLAB_CLIENT_ID=your-gitlab-client-id
SP_GITLAB_CLIENT_SECRET=your-gitlab-client-secret
```

**Configuration :**
1. Allez dans GitLab → Préférences → Applications
2. Créez une nouvelle application
3. Définissez l'URI de redirection sur `{SP_BASE_URL}/api/v1/auth/gitlab/callback`
4. Sélectionnez les scopes : `read_user`, `openid`

**Vérifications d'email :**
- SolidPing exige un email GitLab confirmé. Le compte GitLab doit être confirmé, et son email principal doit être listé comme confirmé dans ses emails. Sinon la connexion est refusée avec `EMAIL_NOT_VERIFIED`. Sur une instance auto-gérée dont la confirmation d'email est `off` ou `soft`, les utilisateurs doivent d'abord confirmer leur email.
- Une première connexion GitLab n'est jamais liée à un compte SolidPing existant avec le même email : elle est refusée avec `ACCOUNT_EXISTS_SIGN_IN_FIRST`. Le propriétaire de ce compte se connecte avec la méthode qu'il utilise déjà. Une connexion GitLab dont l'email ne correspond à aucun compte en crée un nouveau.

### Microsoft {#microsoft}

```bash
SP_MICROSOFT_CLIENT_ID=your-microsoft-client-id
SP_MICROSOFT_CLIENT_SECRET=your-microsoft-client-secret
SP_MICROSOFT_TENANT_ID=common
```

`SP_MICROSOFT_TENANT_ID` sélectionne le tenant Entra (Azure AD) intégré aux
URLs authorize/token (`https://login.microsoftonline.com/{tenant}/oauth2/v2.0/...`).
Valeurs acceptées : le **GUID** de votre annuaire (tenant), un **domaine vérifié**
(p. ex. `contoso.onmicrosoft.com`), ou l'un de `common` / `organizations` /
`consumers`. Laissez-le non défini (ou vide) pour le défaut `common` (multi-tenant).
Définissez-le sur votre tenant pour une inscription d'application mono-tenant, qui
rejette les connexions `common`. Cela se définit aussi depuis **Paramètres serveur →
Authentification** et prend effet dès l'enregistrement.

**Configuration :**
1. Allez dans les [Inscriptions d'applications Azure](https://portal.azure.com/#blade/Microsoft_AAD_RegisteredApps)
2. Enregistrez une nouvelle application
3. Ajoutez l'URI de redirection : `{SP_BASE_URL}/api/v1/auth/microsoft/callback`
4. Créez un secret client sous « Certificats & secrets »
5. Pour une application mono-tenant, définissez `SP_MICROSOFT_TENANT_ID` sur l'ID de votre annuaire (tenant)
6. Pour une application multi-tenant (`common` / `organizations` / `consumers`), ouvrez
   **Configuration des jetons → Ajouter une revendication facultative → ID** et ajoutez les
   revendications `email` et `xms_edov`.

**Quel email SolidPing considère comme fiable.** Une connexion avec Microsoft n'est liée à un
compte existant avec le même email, ou n'en crée un, que lorsque SolidPing peut faire confiance
à l'adresse :

- **Tenant épinglé** (`SP_MICROSOFT_TENANT_ID` défini sur un GUID ou un domaine) : le `mail` de
  Microsoft Graph (ou le nom principal d'utilisateur) est considéré comme fiable. Seuls les
  utilisateurs de votre propre annuaire peuvent se connecter, et ses admins sont les vôtres.
  Rien d'autre à configurer.
- **Multi-tenant** (`common`, `organizations`, `consumers`, ou non défini) : le `mail` de Graph
  est un attribut d'annuaire qu'aucun admin de tenant ne peut définir sur n'importe quelle
  adresse, il n'est donc jamais utilisé. L'email vient du jeton ID, et seulement lorsque sa
  revendication `xms_edov` (propriétaire du domaine de l'email vérifié) est `true`. Sans les
  revendications facultatives de l'étape 6, les utilisateurs dont le compte Microsoft est déjà
  lié se connectent quand même, mais chaque première connexion est refusée avec
  `EMAIL_NOT_VERIFIED`. Le serveur journalise un avertissement avec les IDs de tenant
  (`tid`) et d'objet (`oid`).

### Slack {#slack}

« Se connecter avec Slack » réutilise la même application Slack que vous configurez pour les [notifications](/configuration/notifications#slack).

```bash
SP_SLACK_CLIENT_ID=1234567890.1234567890123
SP_SLACK_CLIENT_SECRET=your-client-secret
```

**Configuration :**
1. Dans votre [application Slack](https://api.slack.com/apps), activez OpenID Connect / « Sign in with Slack »
2. Ajoutez l'URL de redirection : `{SP_BASE_URL}/api/v1/auth/slack/callback`

#### Les membres d'un workspace rejoignent automatiquement leur organisation {#workspace-members-join-their-organization-automatically}

Une organisation créée depuis un workspace Slack reste liée à ce workspace.
Slack ne termine l'échange OAuth que pour un membre du workspace, donc
SolidPing considère une connexion réussie « Sign in with Slack » (ou une
installation de l'application) comme preuve d'appartenance : l'utilisateur
rejoint l'organisation liée comme **utilisateur** régulier et arrive
directement dans le tableau de bord, sans qu'un admin approuve d'abord une
demande.

Le lien est apparié sur l'ID du workspace renvoyé par Slack — jamais sur un
nom de workspace ni sur l'organisation nommée dans l'URL de connexion — si bien
que les membres d'un workspace ne peuvent jamais atteindre l'organisation
d'un autre workspace. Tout le reste s'applique toujours : une organisation à
sa limite de membres, ou dont le lien de workspace a été retiré, retombe sur
le flux normal de demande d'adhésion, et la première personne d'une organisation
vide en devient toujours l'admin.

Les **invités** mono- et multi-canaux du workspace sont également admis, car
Slack n'expose pas le statut d'invité pendant la connexion.

##### Ce qui lie une organisation à un workspace {#what-links-an-organization-to-a-workspace}

Seules deux choses font d'un workspace le workspace d'accueil d'une
organisation, et arment donc l'auto-adhésion :

- l'organisation a été **créée depuis Slack** (une installation Marketplace ou
  un « Sign in with Slack » qui n'a trouvé aucune organisation pour le workspace) ;
- un **admin ou propriétaire** d'organisation (ou un super admin) a installé
  l'application Slack depuis le tableau de bord, et le workspace n'était pas
  encore lié à une autre organisation.

Un membre avec le rôle **user** peut toujours installer l'application Slack
depuis le tableau de bord pour câbler les notifications : le workspace est
connecté et les alertes l'atteignent, mais le workspace n'est **pas** lié
comme workspace d'accueil et personne ne peut s'y auto-joindre. Les connexions
suivantes depuis ce workspace déposent plutôt une demande d'adhésion.
L'enregistrement ou le déplacement du lien écrit un événement
`org.settings_updated` nommant l'ID du workspace et l'utilisateur agissant
dans le journal d'audit de l'organisation.

##### Le désactiver {#turning-it-off}

L'auto-adhésion peut être désactivée par organisation avec le paramètre
`registration.slack_workspace_auto_join`. Quand il vaut `false`, les membres
du workspace ont besoin d'une invitation, d'un `registration.email_pattern`
correspondant, ou d'une demande d'adhésion approuvée, exactement comme avant.

Il n'y a **pas encore d'API ni de contrôle dans le tableau de bord pour ce
paramètre** — un interrupteur dans l'interface des paramètres est un
développement à venir. Aujourd'hui, il s'écrit directement dans la base de
données, dans la table `parameters` à portée d'organisation (`organization_uid` =
le `uid` de l'organisation, `key` = `registration.slack_workspace_auto_join`,
`value` = l'objet JSON `{"value": false}`) :

```sql
-- PostgreSQL; on SQLite replace gen_random_uuid() with any unique UID string.
INSERT INTO parameters (uid, organization_uid, key, value)
VALUES (
  gen_random_uuid(),
  (SELECT uid FROM organizations WHERE slug = 'your-org'),
  'registration.slack_workspace_auto_join',
  '{"value": false}'
);
```

Le paramètre est lu à chaque connexion Slack, donc le changement prend effet
immédiatement — sans redémarrage. S'il contient une valeur que SolidPing ne peut
pas lire comme booléen (`"off"`, `"no"`, …), l'auto-adhésion est traitée comme
**désactivée** et un avertissement nommant l'organisation et la valeur est
journalisé, si bien qu'un interrupteur mal orthographié ne laisse jamais
silencieusement des gens entrer.

### Discord {#discord}

```bash
SP_DISCORD_CLIENT_ID=your-discord-client-id
SP_DISCORD_CLIENT_SECRET=your-discord-client-secret
```

**Configuration :**
1. Allez sur le [Portail développeur Discord](https://discord.com/developers/applications)
2. Créez une application et ouvrez **OAuth2**
3. Ajoutez l'URL de redirection : `{SP_BASE_URL}/api/v1/auth/discord/callback`

Définissez aussi `SP_DISCORD_ENABLED=true` : les routes de connexion ne sont pas montées sans cela.

Si vous voulez aussi le bot Discord (le bouton **Install Discord bot**), la même
application a besoin d'un second URI de redirection et de quelques réglages
supplémentaires. Voir [Configuration de l'application Discord](notifications.md#discord-application-setup).

### Telegram {#telegram}

La connexion avec Telegram réutilise le [bot Telegram](telegram.md) qui envoie les alertes.
Il ne nécessite ni client ID ni secret, seulement un opt-in :

```bash
# already set for Telegram alerts
SP_TELEGRAM_BOT_TOKEN=123456789:AA...
SP_TELEGRAM_LOGIN_ENABLED=true
```

**Configuration :**
1. Dans Telegram, ouvrez [@BotFather](https://t.me/BotFather), envoyez `/setdomain`,
   choisissez le bot et saisissez l'hôte de `SP_BASE_URL` (par exemple
   `solidping.acme.example`). Un bot a un seul domaine, donc dev et prod utilisent
   chacun leur propre bot, comme ils le font déjà pour les alertes.
2. Définissez `SP_TELEGRAM_LOGIN_ENABLED=true` et redémarrez. Le bouton
   **Telegram** apparaît alors sur la page de connexion.

Telegram ne renvoie aucune adresse email, donc il ne crée jamais de compte. Il ne
connecte qu'un utilisateur qui a déjà relié le même compte Telegram sous
**Compte → Notifications** (appuyer sur **Start** dans la conversation du bot
prouve que le compte lui appartient). Quiconque d'autre reçoit « Ce compte
Telegram n'est pas lié à un compte SolidPing » et se connecte d'abord d'une autre
manière. Le bouton n'est pas affiché sur la page d'inscription.

SolidPing vérifie la signature que Telegram appose sur le résultat (HMAC-SHA256
avec la clé du token du bot) et refuse un résultat de plus de 5 minutes. La
connexion est enregistrée avec la méthode `telegram`. Quand le compte est relié
dans plusieurs organisations, se connecter depuis la page de connexion d'une
organisation atterrit dans cette organisation ; sinon cela atterrit là où le
compte a été relié en premier.

### Après le retour du fournisseur {#after-the-provider-sends-you-back}

Quel que soit le fournisseur, le callback ne place jamais votre session dans
l'URL. Il stocke la session côté serveur sous un code à usage unique et envoie
le navigateur vers `{SP_BASE_URL}/d/auth/complete?code=…`. Le tableau de bord
échange ce code contre la session avec `POST /api/v1/auth/handoff/exchange`,
puis poursuit vers la page d'où vous étiez parti.

Le code fonctionne une fois et expire après 60 secondes. Seul son SHA-256 est
stocké. Ainsi une URL de connexion qui finit dans l'historique du navigateur,
un journal de proxy ou une capture d'écran ne peut pas être rejouée. Si vous
placez SolidPing derrière un reverse proxy, rien ne change : `/d/auth/complete`
est une page ordinaire du tableau de bord.

### Interrupteurs des fournisseurs {#provider-switches}

Chaque fournisseur possède aussi un interrupteur `_ENABLED`. Les routes de
connexion d'un fournisseur répondent seulement lorsqu'il est actif et que son
client ID est défini (pour OIDC : URL de l'émetteur, client ID et client secret) ;
sinon elles répondent `404`.

Un fournisseur enregistré depuis **Paramètres serveur → Authentification** prend
effet dès l'enregistrement, sans redémarrage : la page de connexion affiche son
bouton, ses routes de connexion répondent, et la connexion locale peut être
désactivée. Sur un déploiement à plusieurs instances, l'instance qui a
enregistré le changement l'applique immédiatement et les autres dans les 30
secondes. Les variables d'environnement priment toujours sur ce qui est
enregistré dans le tableau de bord.

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_GOOGLE_ENABLED` | `false` | Active la connexion Google |
| `SP_GITHUB_ENABLED` | `false` | Active la connexion GitHub |
| `SP_GITLAB_ENABLED` | `false` | Active la connexion GitLab |
| `SP_MICROSOFT_ENABLED` | `false` | Active la connexion Microsoft |
| `SP_SLACK_ENABLED` | `false` | Active « Sign in with Slack » |
| `SP_TELEGRAM_LOGIN_ENABLED` | `false` | Active « Sign in with Telegram » (nécessite le bot Telegram et `/setdomain`, voir [Telegram](#telegram)) |
| `SP_SLACK_SOCKET_MODE_ENABLED` | `false` | Recevoir les événements Slack via Socket Mode au lieu de webhooks HTTPS (nécessite `SP_SLACK_ENABLED`). Voir les [notifications](notifications.md) |
| `SP_SLACK_APP_TOKEN` | vide | Token au niveau application Slack (`xapp-...`) utilisé par Socket Mode. Secret |

## OpenID Connect (OIDC) {#openid-connect-oidc}

N'importe quel fournisseur d'identité OpenID Connect (Keycloak, Authentik, Okta, Auth0, Azure
AD, ...) peut connecter les utilisateurs. SolidPing trouve les points de terminaison via
`{SP_OIDC_ISSUER_URL}/.well-known/openid-configuration`. Enregistrez
`{SP_BASE_URL}/api/v1/auth/oidc/callback` comme URI de redirection chez le fournisseur.
Un utilisateur est créé à sa première connexion, et seulement si le fournisseur indique que
son email est vérifié (`email_verified: true`).

Définissez `SP_OIDC_ISSUER_URL` sur la valeur `issuer` de ce document de découverte. Un
slash final est optionnel : les fournisseurs ne sont pas d'accord là-dessus (Authentik en
ajoute un, Keycloak non), et SolidPing utilise la forme que le fournisseur annonce.

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_OIDC_ENABLED` | `false` | Active la connexion OIDC |
| `SP_OIDC_DISPLAY_NAME` | `SSO` | Libellé du bouton de connexion |
| `SP_OIDC_ISSUER_URL` | vide | Émetteur, p. ex. `https://idp.acme.com/realms/acme` |
| `SP_OIDC_CLIENT_ID` | vide | Client ID |
| `SP_OIDC_CLIENT_SECRET` | vide | Client secret. Secret |
| `SP_OIDC_SCOPES` | `openid email profile` | Scopes séparés par des espaces. Ajoutez celui qui fait envoyer les groupes par votre fournisseur (souvent `groups`) |
| `SP_OIDC_EMAIL_CLAIM` | `email` | Revendication contenant l'email |
| `SP_OIDC_NAME_CLAIM` | `name` | Revendication contenant le nom affiché |
| `SP_OIDC_AVATAR_CLAIM` | `picture` | Revendication contenant l'URL de l'avatar |
| `SP_OIDC_GROUPS_CLAIM` | `groups` | Revendication contenant les groupes de l'utilisateur : un tableau de chaînes, une chaîne, ou une chaîne séparée par des espaces |
| `SP_OIDC_SUPER_ADMIN_GROUPS` | vide | Groupes séparés par des virgules dont les membres sont super admins de l'instance. Vide désactive |
| `SP_OIDC_ORG_ADMIN_GROUPS` | vide | Groupes séparés par des virgules dont les membres obtiennent le rôle `admin` dans l'organisation où ils se connectent, en la rejoignant si nécessaire. Vide désactive |

### Admins issus des groupes IdP {#admins-from-idp-groups}

Les groupes sont lus depuis le jeton ID signé, et depuis le point de terminaison userinfo
quand le fournisseur ne les met que là. Ils sont appliqués à chaque connexion :

- Un membre d'un groupe `SP_OIDC_SUPER_ADMIN_GROUPS` devient super admin. Quand
  il quitte le groupe, la connexion suivante le lui retire. Un super admin créé
  à la main (le premier admin, ou un défini depuis l'annuaire des utilisateurs)
  n'est jamais retiré par un groupe. Le dernier super admin de l'instance n'est
  jamais retiré.
- Un membre d'un groupe `SP_OIDC_ORG_ADMIN_GROUPS` devient `admin` de
  l'organisation où il se connecte. Quand il quitte le groupe, la prochaine
  connexion à cette organisation le rend `user`. Un rôle donné à la main (une
  invitation, ou un changement depuis la page des membres) n'est jamais changé
  par un groupe, un `owner` reste `owner`, et le dernier propriétaire ou admin
  d'une organisation n'est jamais rétrogradé.

Chaque changement est journalisé, enregistré dans le journal d'audit
(`auth.super_admin_changed`, `member.joined`, `member.role_changed`) et renvoyé
dans la réponse de connexion comme `roleChanges` (`super_admin_granted`,
`super_admin_revoked`, `org_admin_granted`, `org_admin_revoked`,
`org_owner_granted`, et `super_admin_kept_last` / `org_admin_kept_last` quand
un retrait a été ignoré pour conserver le dernier admin).

Les groupes ne donnent jamais le rôle `owner` sur une organisation qui a déjà des
membres. Voir [Rendre un compte SSO owner](#making-an-sso-account-owner).

## Désactiver la connexion locale {#turning-local-login-off}

Définissez `SP_LOCAL_LOGIN_ENABLED=false` (ou le paramètre système
`auth.local_login.enabled`) pour arrêter la connexion par mot de passe. La page
de connexion n'affiche alors que les boutons SSO, et la connexion par mot de
passe, la connexion LDAP, l'inscription, la réinitialisation et le changement de
mot de passe répondent `403 LOCAL_LOGIN_DISABLED`. Accepter une invitation en
créant un compte par mot de passe est refusé aussi ; un utilisateur invité se
connecte d'abord avec le SSO, puis accepte. Les clés d'accès (passkeys), OAuth,
OIDC, SAML, les tokens d'API et le device flow continuent de fonctionner. Le
paramètre système prend effet sans redémarrage.

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_LOCAL_LOGIN_ENABLED` | `true` | Autorise la connexion par mot de passe (et LDAP), l'inscription et la réinitialisation de mot de passe |

Cela ne s'applique que tant qu'au moins un fournisseur SSO est configuré et
activé. Sans lui, la connexion locale reste active et le serveur journalise un
avertissement au démarrage, si bien qu'une faute de frappe ne peut verrouiller
tout le monde. Pour la même raison, l'API refuse de définir le paramètre sur
`false` tant qu'aucun fournisseur SSO n'est activé. Pour garder LDAP sans les
mots de passe locaux, utilisez plutôt `SP_LDAP_ENABLED`.

### OIDC uniquement, dès le premier démarrage {#oidc-only-from-the-first-start}

Avec la connexion locale désactivée et `SP_OIDC_SUPER_ADMIN_GROUPS` défini avant
le premier démarrage, SolidPing n'amorce aucun admin par mot de passe. Il crée
l'organisation par défaut sans membre et journalise `waiting for the first SSO
login from a super-admin group`. Le premier utilisateur de l'un de ces groupes
qui se connecte devient super admin et `owner` de l'organisation. Jusque-là,
personne d'autre ne peut s'en emparer.

```yaml
services:
  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    environment:
      SP_BASE_URL: https://solidping.acme.com
      SP_LOCAL_LOGIN_ENABLED: "false"
      SP_OIDC_ENABLED: "true"
      SP_OIDC_DISPLAY_NAME: Acme SSO
      SP_OIDC_ISSUER_URL: https://idp.acme.com/realms/acme
      SP_OIDC_CLIENT_ID: solidping
      SP_OIDC_CLIENT_SECRET: ${OIDC_CLIENT_SECRET}
      SP_OIDC_SCOPES: openid email profile groups
      SP_OIDC_SUPER_ADMIN_GROUPS: solidping-admins
      SP_OIDC_ORG_ADMIN_GROUPS: solidping-team-leads
```

**Verrouillé dehors ?** Redémarrez avec `SP_LOCAL_LOGIN_ENABLED=true` et
`SP_ADMIN_PASSWORD` défini. Sur une instance démarrée en OIDC uniquement, ce
démarrage crée le premier admin (`SP_ADMIN_EMAIL`, défaut `admin@solidping.io`)
comme super admin avec ce mot de passe, à changer à la première connexion. Sur
une instance dont le premier admin a été amorcé, cela réinitialise le mot de
passe de cet admin tant qu'il n'a pas été changé. S'il a été changé, réactivez
la connexion locale et
[réinitialisez-le en ligne de commande](#resetting-a-password-from-the-command-line).

## Durée de vie des sessions {#session-lifetime}

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_AUTH_SESSION_MAX_DURATION` | `0` (illimitée) | Plafond strict de la durée de vie d'une session, en secondes, compté depuis la connexion. Une organisation peut la surcharger |

## LDAP / Active Directory {#ldap--active-directory}

SolidPing peut vérifier les mots de passe contre un annuaire LDAP : lldap, OpenLDAP, FreeIPA ou Active Directory. Il existe un connecteur global pour tout le serveur.

**Fonctionnement.** Il n'y a pas de bouton LDAP séparé : les utilisateurs saisissent leur identifiant et leur mot de passe dans le formulaire de connexion normal.

- `POST /api/v1/auth/login` vérifie d'abord le mot de passe local. Il ne retombe sur LDAP que pour un utilisateur qui n'a pas de mot de passe local, ou qui a saisi un [nom d'utilisateur](#usernames-and-directory-identifiers) plutôt qu'une adresse email.
- SolidPing recherche dans l'annuaire avec le compte de service (`bind_dn` ; une recherche anonyme quand il est vide), puis se lie comme l'entrée trouvée avec le mot de passe soumis. Un mot de passe vide n'est jamais envoyé.
- Une liaison réussie crée l'utilisateur à la première connexion. Si un compte avec le même email existe déjà et n'a pas de mot de passe local (il venait d'OIDC, de SAML ou d'une connexion LDAP antérieure), l'identité de l'annuaire lui est liée.
- Un compte qui a un mot de passe local continue de se connecter avec. Quand il se connecte avec son adresse email, LDAP n'est jamais essayé, même après un mauvais mot de passe.
- Chaque échec (annuaire injoignable, utilisateur inconnu, mauvais mot de passe, filtre ambigu) répond le même `401`, si bien que le formulaire ne révèle pas qui existe dans l'annuaire.

### Configuration {#configuring-it}

Trois endroits, avec cette précédence : **variable d'environnement > tableau de bord (base de données) > `config.yml`**.

- Les variables d'environnement, dans le tableau ci-dessous.
- Le tableau de bord : **Paramètres serveur > Authentification > LDAP** (`/orgs/{org}/server/auth`, super admin uniquement). La page signale un réglage surchargé par une variable d'environnement.
- Le bloc `ldap:` de `config.yml`, montré à la fin de cette page.

Un changement prend effet après un redémarrage du serveur.

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_LDAP_ENABLED` | `false` | Active la connexion LDAP |
| `SP_LDAP_SERVER_URL` | vide | Adresse de l'annuaire, p. ex. `ldaps://dc.acme.com:636` ou `ldap://lldap:3890` |
| `SP_LDAP_START_TLS` | `false` | Passe une connexion `ldap://` en clair au TLS avant la liaison. Ignoré pour `ldaps://` |
| `SP_LDAP_INSECURE_SKIP_VERIFY` | `false` | Ignore la vérification du certificat TLS. Tests locaux uniquement |
| `SP_LDAP_BIND_DN` | vide | Compte de service utilisé pour rechercher l'utilisateur. Vide signifie une recherche anonyme |
| `SP_LDAP_BIND_PASSWORD` | vide | Mot de passe du compte de service. **Secret** |
| `SP_LDAP_BASE_DN` | vide | Où la recherche commence, p. ex. `ou=people,dc=acme,dc=com` |
| `SP_LDAP_USER_FILTER` | `(mail=%s)` | Filtre de recherche, avec exactement un `%s` pour l'identifiant soumis |
| `SP_LDAP_EMAIL_ATTRIBUTE` | `mail` | Attribut lu comme email de l'utilisateur |
| `SP_LDAP_NAME_ATTRIBUTE` | `cn` | Attribut lu comme nom affiché de l'utilisateur |

### TLS {#tls}

Les identifiants traversent le réseau en clair sur `ldap://` simple. Utilisez `ldaps://` (généralement le port 636), ou `ldap://` avec `SP_LDAP_START_TLS=true`. `SP_LDAP_INSECURE_SKIP_VERIFY=true` accepte n'importe quel certificat et n'est destiné qu'aux tests contre un annuaire auto-signé.

### Le filtre utilisateur {#the-user-filter}

`user_filter` doit contenir exactement un `%s`. SolidPing échappe l'identifiant soumis (RFC 4515) avant de le substituer, si bien qu'un utilisateur ne peut pas injecter de syntaxe de filtre. Les filtres composites conviennent :

```text
(&(objectClass=person)(mail=%s))
```

Le filtre doit correspondre à une entrée. S'il en correspond plusieurs, la connexion échoue. Ce sur quoi il correspond est ce que l'utilisateur saisit dans le formulaire : `(mail=%s)` signifie une adresse email, `(uid=%s)` un nom d'utilisateur.

### Noms d'utilisateur et identifiants de l'annuaire {#usernames-and-directory-identifiers}

*Depuis la v0.77*, un utilisateur peut définir un [nom d'utilisateur](#signing-in-with-a-username) dans SolidPing. Il est distinct du `uid` ou du `sAMAccountName` de l'annuaire, et les deux se saisissent dans le même champ. Une adresse email l'emporte toujours sur un nom d'utilisateur.

| Ce qui a été saisi | Le compte désigné | Ce qui se passe |
|---|---|---|
| Son email | a un mot de passe local | Seul le mot de passe local est vérifié |
| Son nom d'utilisateur | a un mot de passe local | Le mot de passe local est vérifié, puis l'annuaire avec ce qui a été saisi |
| Son email | n'a pas de mot de passe local | L'annuaire est interrogé avec ce qui a été saisi |
| Son nom d'utilisateur | n'a pas de mot de passe local | L'annuaire est interrogé avec ce qui a été saisi, puis avec l'email du compte s'il n'a trouvé aucune entrée |
| Autre chose | aucun | L'annuaire est interrogé avec ce qui a été saisi |

- Avec `(mail=%s)`, un utilisateur de l'annuaire qui a défini un nom d'utilisateur dans SolidPing peut se connecter avec : la seconde recherche utilise son adresse email.
- Avec `(uid=%s)`, un nom d'utilisateur SolidPing ne bloque jamais l'utilisateur de l'annuaire qui a le même `uid` : son mot de passe d'annuaire connecte son propre compte.
- L'annuaire décide quel compte se connecte. Si l'entrée trouvée appartient à un autre compte que le nom d'utilisateur, l'entrée l'emporte.
- Un utilisateur dont le nom d'utilisateur SolidPing est égal à son `uid` et qui se trompe de mot de passe local provoque une liaison refusée dans l'annuaire, qui peut compter dans sa politique de verrouillage.

### Exemple : lldap {#example-lldap}

```bash
SP_LDAP_ENABLED=true
SP_LDAP_SERVER_URL=ldap://lldap:3890
SP_LDAP_BIND_DN=uid=admin,ou=people,dc=acme,dc=com
SP_LDAP_BIND_PASSWORD=the-lldap-admin-password
SP_LDAP_BASE_DN=ou=people,dc=acme,dc=com
# or (uid=%s) to sign in with the username
SP_LDAP_USER_FILTER=(mail=%s)
```

lldap expose `mail` et `cn`, donc les attributs par défaut fonctionnent. Quand vous utilisez `(uid=%s)`, l'utilisateur a quand même besoin d'une valeur `mail` dans lldap, car c'est ce que SolidPing stocke.

### Exemple : Active Directory {#example-active-directory}

```bash
SP_LDAP_ENABLED=true
SP_LDAP_SERVER_URL=ldaps://dc.acme.com:636
SP_LDAP_BIND_DN=CN=solidping,OU=Service Accounts,DC=acme,DC=com
SP_LDAP_BIND_PASSWORD=the-service-account-password
SP_LDAP_BASE_DN=DC=acme,DC=com
SP_LDAP_USER_FILTER=(sAMAccountName=%s)
SP_LDAP_NAME_ATTRIBUTE=displayName
```

Le compte de service n'a besoin que d'un accès en lecture aux utilisateurs. Les utilisateurs se connectent ensuite avec leur `sAMAccountName` ; l'attribut `mail` doit être rempli.

### Dépannage {#troubleshooting}

Chaque échec est volontairement un `401`, si bien que le navigateur ne vous dit rien. Définissez `SP_LOG_LEVEL=debug` : le serveur journalise alors `LDAP authentication failed` avec la cause (erreur de connexion, liaison du compte de service refusée, aucune entrée trouvée, liaison de l'utilisateur refusée).

Vérifiez le côté annuaire avec `ldapsearch`, en utilisant les mêmes valeurs :

```bash
# 1. Can the service account bind and find the user?
ldapsearch -H ldap://lldap:3890 -D "uid=admin,ou=people,dc=acme,dc=com" -w "$BIND_PASSWORD" \
  -b "ou=people,dc=acme,dc=com" "(mail=alice@acme.com)" mail cn

# 2. Does the user's own password bind? (use the DN returned by step 1)
ldapwhoami -H ldap://lldap:3890 -D "uid=alice,ou=people,dc=acme,dc=com" -w "alice-password"
```

Causes typiques : le filtre ne correspond à aucune entrée ou à plusieurs, le DN de base est trop étroit, l'attribut email est vide, un certificat que le serveur ne reconnaît pas (voir TLS), ou l'utilisateur a déjà un mot de passe local (il doit alors l'utiliser).

## Rôles des membres {#member-roles}

Chaque membre d'une organisation détient l'un des quatre rôles, ordonnés
**owner > admin > user > viewer**. Ils sont hiérarchiques : un owner peut faire
tout ce qu'un admin peut, un admin tout ce qu'un user peut, et ainsi de suite.

| Rôle | Ce qu'il peut faire |
|---|---|
| `owner` | Tout ce qu'un admin peut, **plus** supprimer l'organisation, la renommer, et accorder ou révoquer la propriété |
| `admin` | Lecture/écriture complète sur les ressources de l'organisation, plus la gestion des membres et des intégrations (canaux de notification et sources de données) |
| `user` | Lecture/écriture sur les ressources de surveillance — contrôles, incidents, pages de statut. Lit les intégrations et envoie des notifications de test, mais ne peut pas en créer, modifier, désactiver ou supprimer une |
| `viewer` | Lit tout, ne change rien — sauf ses propres réglages de notification et ses propres tokens d'API |

`viewer` est réellement en lecture seule : chaque appel d'API modifiant un état
est refusé avec `403 FORBIDDEN`, y compris l'acquittement ou la résolution
d'un incident, ce qui change ce dont toute l'équipe est alertée. Un viewer peut
toujours choisir où *il* est personnellement notifié, et générer son propre
token d'API — ce token hérite de son rôle, il peut donc automatiser la lecture
et rien de plus.

La règle est appliquée depuis le rôle actuel du membre, pas depuis le token qu'il
présente : rétrogradez quelqu'un en `viewer` et sa toute prochaine requête cesse
d'écrire, sans attendre une déconnexion ni un renouvellement de token. Cela
s'applique à l'API REST, aux tokens d'accès personnels et au
[serveur MCP](../features/mcp.md) de la même façon.

Si vous voulez que quelqu'un acquitte des incidents, donnez-lui `user`.

Les intégrations appartiennent aux admins : un membre qui pourrait modifier un
canal de notification pourrait pointer les alertes de l'organisation vers une
destination qu'il contrôle, ou désactiver les alertes. Créer, modifier,
désactiver ou supprimer une intégration, renouveler un secret de signature de
webhook et jumeler une Freebox répondent `403 FORBIDDEN` sous `admin`, via
l'API REST comme via l'outil MCP `create_integration`. Les membres voient
toujours chaque intégration (réglages secrets masqués) et peuvent envoyer une
notification de test.

### Rendre un compte SSO owner {#making-an-sso-account-owner}

Seul un owner de l'organisation ou un super admin peut rendre quelqu'un owner,
et personne ne peut changer son propre rôle depuis la page des membres. Sur une
instance auto-hébergée, le premier owner est le
[premier admin](#email-of-the-first-admin) (`admin@solidping.io`, ou votre
`SP_ADMIN_EMAIL`), même quand tout le monde se connecte en SSO. Un compte SSO
qui n'est qu'`admin` ne voit donc pas le rôle **Propriétaire**. Pour lui donner
la propriété de l'organisation :

1. Connectez-vous une fois en tant que premier admin. Si vous n'avez pas son mot
   de passe, [réinitialisez-le en ligne de commande](#resetting-a-password-from-the-command-line).
   Si la connexion locale est désactivée, mettez `SP_LOCAL_LOGIN_ENABLED=true` le
   temps de l'opération.
2. Choisissez un nouveau mot de passe quand il vous est demandé.
3. Ouvrez **Organisation > Membres** et passez le compte SSO à
   **Propriétaire**. Le compte doit s'être connecté au moins une fois pour
   apparaître dans la liste.
4. Déconnectez-vous, puis reconnectez-vous en SSO.

Une organisation peut avoir plusieurs owners. Gardez le premier admin, avec son
nouveau mot de passe en lieu sûr : c'est votre accès quand le fournisseur
d'identité est en panne.

Une instance démarrée en [OIDC uniquement](#oidc-only-from-the-first-start) n'a
pas cet admin : le premier membre d'un groupe super admin à se connecter est
l'owner.

## Authentification à deux facteurs (2FA) {#two-factor-authentication-2fa}

Les utilisateurs peuvent sécuriser leurs comptes avec l'authentification à deux facteurs **TOTP** (compatible avec Google Authenticator, Authy, 1Password, etc.). La 2FA s'active par utilisateur depuis les paramètres du compte — aucune configuration de serveur n'est requise.

- L'enrôlement génère un secret TOTP (montré sous forme de QR code) que l'utilisateur confirme avec un code à usage unique.
- À la confirmation, SolidPing émet des **codes de récupération** à utiliser si l'appareil authenticateur est perdu.
- À la connexion, les utilisateurs avec la 2FA activée fournissent un code de leur application authenticateur (ou un code de récupération).
- Les codes de récupération sont des valeurs de 128 bits (32 caractères hexadécimaux), utilisables une fois chacune, et ne sont stockés que sous forme de **hachages de mot de passe** (Argon2id par défaut) : les codes en clair sont montrés une seule fois, à la confirmation de la 2FA, et jamais stockés sur le serveur.
- Quand une [clé maîtresse](/configuration/security) est configurée, le secret TOTP lui-même est **chiffré au repos** avec la clé de données du système. Sans elle, il est stocké en clair, comme les autres secrets couverts par la clé maîtresse.
- Le code est demandé à chaque connexion : mot de passe, LDAP, et chaque connecteur SSO / OAuth (Google, GitHub, GitLab, Microsoft, Discord, Slack, OIDC, SAML, et l'installation de l'application Slack). Après le retour du fournisseur d'identité, le tableau de bord affiche l'étape du code, et aucune session n'existe tant que le code n'est pas accepté.
- Les clés d'accès (passkeys) sont la seule connexion qui l'évite, car une passkey est déjà un second facteur.
- SolidPing ne s'appuie pas sur la MFA propre du fournisseur d'identité (OIDC `amr`, SAML `AuthnContextClassRef`) : un utilisateur qui a activé la 2FA est toujours interrogé.
- Chaque code fonctionne une fois (RFC 6238 §5.2). Après l'acceptation d'un code, à la connexion ou lors de l'activation ou la désactivation de la 2FA, ce code et les précédents sont refusés comme un code erroné, et le refus compte comme une tentative échouée. Pour faire une seconde opération immédiatement, attendez le prochain code.
- L'activation ou la désactivation de la 2FA envoie un email d'avis à l'adresse du compte.

### Exiger l'authentification à deux facteurs {#requiring-two-factor-authentication}

Un propriétaire ou un admin peut exiger un second facteur de chaque membre d'une organisation : **Organisation → Paramètres → Exiger l'authentification à deux facteurs**. Un second facteur est une application authenticateur (TOTP) ou une passkey. Le réglage montre combien de membres n'en ont aucun.

- Vous ne pouvez l'activer qu'une fois que votre propre compte possède un second facteur (sinon `409 TWO_FACTOR_REQUIRED_FOR_ACTOR`), si bien que vous ne pouvez pas vous verrouiller vous-même.
- L'activer envoie un email à chaque membre qui n'a pas encore de second facteur, avec un lien vers sa page de sécurité. Il n'y a pas de période de grâce : ils sont bloqués immédiatement.
- L'activer ou le désactiver est enregistré dans le journal d'audit de l'organisation (`org.two_factor_requirement.enabled` / `.disabled`).

Ce que voit un membre sans second facteur :

- La connexion fonctionne toujours (mot de passe, SSO ou LDAP). Le tableau de bord ouvre alors la page de sécurité du compte avec une bannière nommant l'organisation, où il peut configurer une application authenticateur ou une passkey, ou se déconnecter. Une fois enrôlé, il retourne là où il était.
- Tout autre point de terminaison de cette organisation répond `403` avec le code `TWO_FACTOR_REQUIRED`, y compris le serveur MCP et le socket de mises à jour en direct. Ce qui reste joignable : `GET /auth/me`, la déconnexion, la configuration TOTP, l'enregistrement d'une passkey, le changement de mot de passe, et le passage à une autre organisation.
- Le bloc est par organisation : le même membre conserve un accès complet à ses autres organisations qui ne l'exigent pas.
- Les tokens d'accès personnels et les tokens OAuth (MCP) d'un tel membre sont refusés sur cette organisation aussi. Les tokens d'agent, de heartbeat et de page de statut ne sont pas des identifiants d'utilisateur et continuent de fonctionner.
- Une connexion via un fournisseur d'identité (OIDC, SAML, LDAP, OAuth) exige quand même un second facteur SolidPing : la MFA propre du fournisseur d'identité n'est pas encore considérée comme fiable pour cela.

Ce que voit un membre dont le seul second facteur est une passkey (depuis la v0.73.0) :

- Avoir une passkey ne suffit pas : la session doit la prouver. Une connexion avec la passkey le fait. Une connexion par mot de passe, LDAP ou fournisseur d'identité ne le fait pas : la passkey est donc demandée au membre avant d'accéder à l'organisation. Le tableau de bord ouvre la page de sécurité du compte avec un bouton **Confirmer avec ma passkey**, puis le ramène là où il était.
- D'ici là, les points de terminaison de l'organisation répondent `403` avec le code `TWO_FACTOR_STEP_UP_REQUIRED`, et `GET /auth/me` porte `twoFactorStepUpRequired: true`. `POST /auth/passkeys/step-up/begin` et `/finish` vérifient la passkey de l'utilisateur connecté et répondent une nouvelle session qui l'a prouvée ; la précédente est déconnectée. Chaque défi ne fonctionne qu'une fois.
- Rafraîchir une session ou changer d'organisation conserve ce que la connexion a prouvé : une session par mot de passe ne devient jamais une session qui a prouvé un second facteur.
- Les membres qui ont une application authenticateur doivent donner son code à chaque connexion : leurs sessions le prouvent donc toujours.
- Les tokens d'accès personnels et les tokens OAuth (MCP) ne sont pas des connexions interactives : ils continuent de fonctionner pour un membre qui a une passkey, comme avant.

Les auto-hébergeurs peuvent l'exiger dans chaque organisation de l'instance :

```yaml
auth:
  require_two_factor: true # env: SP_AUTH_REQUIRE_TWO_FACTOR=true
```

Chaque organisation se comporte alors comme si son réglage était actif, l'interrupteur est affiché verrouillé dans les paramètres, et le désactiver répond `409 TWO_FACTOR_ENFORCED_BY_SERVER`.

## Fichier de configuration {#configuration-file}

```yaml
auth:
  signing_key_rotation_interval: 720h  # 0 turns the key rotation off
  registration_email_pattern: "@yourcompany\\.com$"
  registration_max_pending_per_ip: 10 # 0 turns the limit off (default: 10 in SaaS mode, else 0)
  password:
    algorithm: argon2id # or "bcrypt"
    argon2:
      memory: 65536 # KiB
      time: 3
      threads: 4
      key_length: 32
      salt_length: 16
      auto_profile: true # small-host profile, see "Small hosts"
    bcrypt:
      cost: 12

google:
  client_id: your-google-client-id
  client_secret: your-google-client-secret

github:
  client_id: your-github-client-id
  client_secret: your-github-client-secret

gitlab:
  client_id: your-gitlab-client-id
  client_secret: your-gitlab-client-secret

microsoft:
  client_id: your-microsoft-client-id
  client_secret: your-microsoft-client-secret

slack:
  client_id: your-slack-client-id
  client_secret: your-slack-client-secret

discord:
  client_id: your-discord-client-id
  client_secret: your-discord-client-secret

ldap:
  enabled: true
  server_url: ldaps://dc.acme.com:636
  start_tls: false
  insecure_skip_verify: false
  bind_dn: CN=solidping,OU=Service Accounts,DC=acme,DC=com
  bind_password: the-service-account-password
  base_dn: DC=acme,DC=com
  user_filter: "(sAMAccountName=%s)"
  email_attribute: mail
  name_attribute: displayName
```
