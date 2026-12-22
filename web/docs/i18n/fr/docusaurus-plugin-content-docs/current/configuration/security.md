---
sidebar_position: 5
title: Sécurité et chiffrement
---

# Sécurité et chiffrement

Pour les mesures ISO 27001 et les critères SOC 2 pour lesquels SolidPing apporte une preuve (accès, authentification, journalisation, supervision), voir [Utiliser SolidPing pour ISO 27001 et SOC 2](../guides/iso-27001-soc-2.md).

Les secrets des contrôles pour les localisations privées peuvent être scellés
dans le navigateur, de sorte que le serveur ne les reçoive jamais : voir
[secrets scellés dans le navigateur](../features/browser-sealed-secrets.md).

SolidPing stocke les données sensibles de deux manières, selon que le serveur
doit ou non les relire :

- **Chiffrées au repos** — secrets de connexion des notifications, identifiants
  des contrôles, tokens d'intégration : AES-256-GCM sous une clé maîtresse
  hors bande que vous fournissez.
- **Hachées au repos** — refresh tokens de session, tokens d'API, liens
  d'invitation, d'inscription et de réinitialisation de mot de passe : seul un
  condensé à sens unique est stocké, si bien qu'une base de données volée ne
  fournit rien qui puisse être rejoué.

Le chiffrement utilise un **schéma d'enveloppe** ancré par une clé maîtresse
hors bande que vous fournissez.

## Fonctionnement {#how-it-works}

```mermaid
flowchart LR
    KEK["Master Key (KEK)<br/>(from env)"] -->|encrypts| DEK["Per-org Data Key (DEK)<br/>(generated per org)"]
    DEK -->|encrypts| Secrets["Stored secrets<br/>(AES-256-GCM)"]
```

1. Vous fournissez une **clé maîtresse** de 32 octets (la Key Encryption Key)
   via l'environnement.
2. SolidPing génère une **clé de chiffrement des données** aléatoire par
   organisation et la stocke chiffrée avec la clé maîtresse.
3. Les secrets individuels sont chiffrés avec la clé de données de leur
   organisation en **AES-256-GCM**.

Une **clé de données système** distincte, enveloppée par la même clé maîtresse,
chiffre les paramètres serveur secrets stockés dans la base de données.

### Ce que couvre l'enveloppe {#what-the-envelope-covers}

Avec une clé maîtresse définie, ces valeurs sont stockées chiffrées :

- les secrets de configuration des contrôles (mots de passe, tokens, clés
  privées) ;
- les identifiants des intégrations et canaux de notification ;
- les paramètres serveur secrets : la clé de signature
  (trousseau de clés `signing_keys`, v0.73.0+), le mot de passe SMTP, les secrets clients SSO (Google,
  GitHub, GitLab, Microsoft, Slack, Discord, OIDC), le secret de signature
  Slack et le token d'application, le token du bot Discord, le secret
  d'application MS Teams, le mot de passe bind LDAP, la clé d'API personnelle
  PostHog, le token de scrape des métriques et la configuration de la boîte
  mail (`email.inbox`, qui contient son mot de passe) ;
- les paramètres d'organisation secrets (valeurs `${param:…}`). Un paramètre
  enregistré comme non secret reste en clair, puisque l'API renvoie de toute
  façon sa valeur ;
- les clés privées que SolidPing génère pour lui-même : la clé du fournisseur
  de service SAML (`saml.sp_private_key_pem`) et la clé VAPID Web Push
  (`webpush.vapid_private_key`). Leurs moitiés publiques, le certificat SP et
  la clé publique VAPID, restent en clair ;
- le token d'API en attente d'une demande d'autorisation d'appareil approuvée
  (`device_auth_requests.token_value`) jusqu'à ce que l'appareil le récupère ;
  la ligne est supprimée à la première remise ;
- les ressources TLS que l'ACME intégré au serveur conserve dans la base de
  données : certificats émis, leurs clés privées et les clés de compte ACME
  générées par certmagic ;
- la graine TOTP de l'authentification à deux facteurs de chaque utilisateur
  (le secret d'enrôlement de l'application d'authentification).

Comme la clé maîtresse vit en dehors de la base de données, un dump d'une base
chiffrée de cette manière ne révèle pas ces secrets.

Au démarrage, `SP_ENCRYPTION_AUTO_MIGRATE` chiffre également les paramètres
serveur, les deux clés privées, les paramètres d'organisation secrets et les
ressources TLS encore stockés en clair. Les valeurs restent identiques, si bien que les utilisateurs
connectés le restent, que les contrôles utilisant `${param:…}` continuent de
tourner, que les abonnements Web Push existants continuent de recevoir des
notifications que la copie du certificat SP détenue par l'IdP reste valide et que les
certificats émis continuent de se renouveler sans réémission.

La migration des ressources TLS attend aussi la flotte : tant qu'un worker de
supervision actif tourne sur une version antérieure à ce chiffrement, les
ressources sont scellées au prochain démarrage ou au prochain passage de
réessai après sa mise à jour. Les workers de versions plus anciennes lisent
`tls_storage` directement via certmagic et traiteraient une ligne scellée
comme une ressource corrompue, qu'ils réémettraient par-dessus ; le scellement
reste donc différé, avec un avertissement au démarrage, jusqu'à ce qu'aucun ne
soit actif. Les ressources écrites entre-temps restent en clair et sont
scellées par ce même réessai.

Un serveur qui rencontre un paramètre chiffré qu'il ne peut pas ouvrir, parce
que la clé maîtresse est absente ou différente, refuse de démarrer et nomme la
variable à corriger. Il ne remplace jamais la clé de signature, la clé SP
SAML ou la clé VAPID par une nouvelle : une clé SP SAML illisible fait échouer
la connexion SAML et l'endpoint de métadonnées, et une clé VAPID illisible
laisse Web Push désactivé, avec une erreur nommant la variable.

Perdre la clé maîtresse fait aussi perdre les ressources TLS : les certificats
et clés privées scellés ne peuvent plus être ouverts, et certmagic les traite
comme absents — les certificats sont réémis et les clés de compte ACME
régénérées à la prochaine émission. Cela consomme du quota de limite de débit
chez le fournisseur ACME, pas des données. Si le chiffrement est désactivé
après avoir été activé (clé retirée), il en va de même : les lignes scellées ne
se chargent plus et les certificats qu'elles contiennent sont réémis en clair
dès que le serveur peut de nouveau écrire. Un avertissement au démarrage nomme
les lignes chiffrées présentes mais illisibles.

### La clé de signature {#the-signing-key}

Depuis v0.73.0, les clés de signature vivent dans deux trousseaux en base de données, un pour les sessions et un pour les liens (voir [Configuration JWT](/configuration/authentication#jwt-configuration)) : chiffrées avec la clé maîtresse quand elle est configurée, en clair sans elle, et ré-enveloppées par une rotation de la clé maîtresse comme toute valeur scellée. Quiconque peut lire une clé peut signer un token de session valide pour n'importe quel utilisateur. `SP_AUTH_JWT_SECRET` est obsolète et n'est importé qu'une fois comme clé héritée. Le token de rapport de livraison SMS d'OVH est une valeur scellée distincte (`sms.ovh_dlr_token`), qui n'est plus dérivée de la clé de signature.

Sans clé maîtresse, le serveur journalise un avertissement au démarrage qui
liste les paramètres secrets stockés en clair et compte les paramètres
d'organisation secrets et les clés privées TLS dans le même état.

## Configuration {#configuration}

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_ENCRYPTION_MASTER_KEY` | - | Clé maîtresse de 32 octets encodée en Base64 (KEK) |
| `SP_ENCRYPTION_MASTER_KEY_FILE` | - | Chemin vers un fichier contenant la clé maîtresse en base64 (l'emporte sur `SP_ENCRYPTION_MASTER_KEY` lorsque les deux sont définis) |
| `SP_ENCRYPTION_MASTER_KEY_PREVIOUS` | - | Anciennes clés maîtresses en base64 séparées par des virgules, conservées uniquement pour ouvrir les clés de données enveloppées avant une [rotation](#rotating-the-master-key) |
| `SP_ENCRYPTION_MASTER_KEY_PREVIOUS_FILE` | - | Chemin vers un fichier contenant une ancienne clé maîtresse en base64 par ligne (l'emporte sur `SP_ENCRYPTION_MASTER_KEY_PREVIOUS` lorsque les deux sont définis) |
| `SP_ENCRYPTION_AUTO_MIGRATE` | `true` | Chiffre les identifiants en clair existants au démarrage |
| `SP_ENCRYPTION_GENERATE_KEY` | `false` | Crée `SP_ENCRYPTION_MASTER_KEY_FILE` avec une clé aléatoire s'il n'existe pas. `SP_ENCRYPTION_MASTER_KEY` l'emporte toujours s'il est défini. Les images de conteneur officielles le définissent à `true` avec `SP_ENCRYPTION_MASTER_KEY_FILE=/data/encryption.key` |

Générez une clé avec :

```bash
openssl rand -base64 32
```

```bash
SP_ENCRYPTION_MASTER_KEY=$(openssl rand -base64 32)
```

Pour Kubernetes, montez la clé comme fichier secret et faites pointer
`SP_ENCRYPTION_MASTER_KEY_FILE` vers celui-ci.

Pour laisser le serveur créer la clé lui-même, définissez
`SP_ENCRYPTION_GENERATE_KEY=true` et faites pointer
`SP_ENCRYPTION_MASTER_KEY_FILE` vers un chemin sur un volume persistant
(l'[exemple Docker Compose](/installation/docker-compose) utilise
`/data/encryption.key`). Au premier démarrage sans fichier, le serveur y écrit
une clé aléatoire (mode `0600`) et journalise son chemin. Il refuse en revanche
de démarrer si la base de données contient déjà des secrets chiffrés avec une
clé maîtresse : restaurez le fichier perdu plutôt que de perdre ces secrets.
La clé se trouve alors sur le même hôte que la base de données, mais pas dedans :
un dump ou une sauvegarde de la base ne révèle toujours aucun des secrets.

### Les images de conteneur officielles génèrent la clé par défaut {#the-official-container-images-generate-the-key-by-default}

Les images Docker publiées (y compris la variante `-chrome`) définissent
`SP_ENCRYPTION_MASTER_KEY_FILE=/data/encryption.key` et
`SP_ENCRYPTION_GENERATE_KEY=true`, si bien que le chiffrement au repos est
actif d'emblée :

- Au premier démarrage, le serveur écrit une clé maîtresse aléatoire dans
  `/data` (mode `0600`) et chiffre sur place chaque identifiant encore stocké
  en clair. **Sauvegardez le fichier de clé séparément de la base de
  données** — le perdre fait perdre les secrets chiffrés.
- La clé vit dans le même volume que la base SQLite : cela protège un dump ou
  une sauvegarde de la base, pas le vol du volume entier. Lorsque le vol du
  volume entre dans le périmètre, fournissez plutôt la clé hors bande :
  `SP_ENCRYPTION_MASTER_KEY` ou `SP_ENCRYPTION_MASTER_KEY_FILE` pointant vers
  un fichier secret monté de l'extérieur (un `SP_ENCRYPTION_MASTER_KEY`
  explicite l'emporte sur le fichier généré, et le serveur ne génère alors
  plus de clé).
- Une installation Postgres a quand même besoin d'un `/data` persistant pour
  la clé générée, ou d'une clé explicite.
- Pour renoncer au comportement par défaut de l'image, définissez **les deux**
  `SP_ENCRYPTION_GENERATE_KEY=false` et `SP_ENCRYPTION_MASTER_KEY_FILE=`
  (vide) — en effacer un seul ne suffit pas.

Sur Kubernetes, le [chart Helm](/installation/kubernetes#with-helm) conserve le
comportement par défaut de l'image et applique une garde :
`persistence.enabled=false` exige `encryption.existingSecret` (un Secret
contenant la clé de 32 octets en base64 sous `master-key`), qu'il transmet au
pod en tant que `SP_ENCRYPTION_MASTER_KEY`.

Sans clé maîtresse, un super administrateur voit également une bannière en
haut du tableau de bord indiquant que les secrets sont stockés en clair.

:::warning Protégez la clé maîtresse
La clé maîtresse est requise pour déchiffrer les secrets stockés. **Sauvegardez-la**
et gardez-la stable — la perdre signifie perdre l'accès à chaque identifiant
chiffré. Pour la changer, suivez [Rotation de la clé maîtresse](#rotating-the-master-key).
:::

## Rotation de la clé maîtresse {#rotating-the-master-key}

*Disponible depuis la v0.73.0.*

La clé maîtresse n'enveloppe que des **clés de données** : une par organisation
et une pour la portée système. Chaque secret est chiffré avec une clé de
données, jamais avec la clé maîtresse elle-même. Faire tourner la clé maîtresse
ré-enveloppe donc une poignée de lignes et ne re-chiffre rien.

### Ce que la rotation corrige, et ce qu'elle ne corrige pas {#what-rotation-fixes-and-what-it-does-not}

| Ce qui a fuité | Effet | Remède |
|---|---|---|
| La clé maîtresse seule | Quiconque obtiendrait plus tard un dump de la base pourrait l'ouvrir | **Faire tourner la clé maîtresse** (ci-dessous) : ensuite, la clé qui a fuité n'ouvre plus rien dans la base actuelle |
| La clé maîtresse et un dump de la base | L'attaquant peut déballer les clés de données de ce dump, donc tous les secrets qu'il contient | Faire tourner la clé maîtresse **et** les clés de données, **et** changer les vrais identifiants à leur source (mots de passe de contrôles, tokens, secrets SSO..., et les clés de signature : `solidping signing-keys rotate` puis `revoke`) : aucun re-chiffrement ne rend de nouveau inconnu un secret en clair volé |

Les sauvegardes de la base faites avant une rotation ont toujours besoin de
l'ancienne clé. La rotation n'atteint pas les sauvegardes : conservez l'ancienne
clé à côté d'elles, ou détruisez-les.

### Comment les clés sont identifiées {#how-keys-are-identified}

Chaque clé a une **empreinte** : les 8 premiers octets, en hexadécimal, de
`HMAC-SHA256(key, "solidping-kek-fingerprint-v1")`. Elle identifie une clé dans
les journaux, dans l'API et dans les clés de données enveloppées (`kid`) sans la
révéler. Au démarrage, le serveur journalise l'empreinte de chaque clé chargée et
le nombre de clés de données que chacune enveloppe. Une clé de données qu'aucune
clé chargée n'ouvre arrête le démarrage et nomme l'empreinte nécessaire.

Un super administrateur peut lire les mêmes informations via
`GET /api/mgmt/encryption` : les empreintes, les clés de données par empreinte,
et si un ré-enveloppement est en attente ou différé (et par quels workers).

### Procédure 1 : une clé que vous fournissez (variable d'environnement ou fichier monté) {#procedure-1-a-key-you-supply-environment-variable-or-mounted-file}

1. Générez une clé (`openssl rand -base64 32`) et stockez-la dans votre coffre
   de secrets, à côté de l'actuelle.
2. Redémarrez chaque serveur et chaque worker en accès direct à la base avec la
   nouvelle clé dans `SP_ENCRYPTION_MASTER_KEY` (ou `_FILE`) et l'ancienne dans
   `SP_ENCRYPTION_MASTER_KEY_PREVIOUS` (ou `_FILE`). Une nouvelle clé mal formée
   fait échouer ce redémarrage tant que l'ancienne clé est encore configurée :
   corrigez la valeur et redémarrez, rien n'est perdu.
3. Le serveur ré-enveloppe les clés de données une fois que chaque worker actif
   en accès direct à la base détient la nouvelle clé (les workers signalent les
   empreintes qu'ils détiennent ; un worker d'une version plus ancienne compte
   comme ne la détenant pas, et le ré-enveloppement est retenté toutes les
   quelques minutes). Vous pouvez aussi lancer `solidping rotate-master-key`
   (`--force` saute l'attente).
4. Lorsque `GET /api/mgmt/encryption` (ou le journal de démarrage) indique 0 clé
   de données sous l'ancienne empreinte, retirez l'ancienne clé de la
   configuration et redémarrez. Ne gardez une copie de l'ancienne clé qu'avec
   les sauvegardes faites avant l'étape 3.

Retirer une ancienne clé alors qu'une clé de données en a encore besoin arrête
le démarrage et nomme l'empreinte manquante.

### Procédure 2 : un fichier de clé généré par le serveur (`SP_ENCRYPTION_GENERATE_KEY`) {#procedure-2-a-key-file-the-server-generated-sp_encryption_generate_key}

Les images de conteneur officielles écrivent elles-mêmes `/data/encryption.key`.
Lancez `solidping rotate-master-key --generate` (valable uniquement avec
`SP_ENCRYPTION_GENERATE_KEY=true` et la clé dans `SP_ENCRYPTION_MASTER_KEY_FILE`) :

1. Il écrit la nouvelle clé dans `encryption.key.new` (mode `0600`), synchronise
   le fichier et le répertoire, puis la relit.
2. Il ré-enveloppe chaque clé de données avec la nouvelle clé dans une seule
   transaction, et relit chaque ligne avec la seule nouvelle clé.
3. Il renomme `encryption.key` en `encryption.key.previous`, puis
   `encryption.key.new` en `encryption.key`.

Cet ordre rend sûr un plantage à n'importe quel moment : chaque clé dont une clé
de données a besoin est sur le disque. Au démarrage suivant, le serveur termine
ou annule seul une rotation interrompue, et supprime `encryption.key.previous`
dès qu'aucune clé de données n'est enveloppée par elle. **Avant cela, copiez
`encryption.key.previous` à côté des sauvegardes de base plus anciennes, et
sauvegardez la nouvelle `encryption.key`.**

Les réplicas qui partagent le volume prennent le nouveau fichier à leur
redémarrage ; une seule rotation s'exécute à la fois (verrou de base de données
sur PostgreSQL), et la même attente de la flotte s'applique.

### Rotation des clés de données {#rotating-the-data-keys}

*Disponible depuis la v0.73.0.*

Si la clé maîtresse et un dump de la base ont tous deux fuité, faire tourner la
clé maîtresse ne suffit pas : l'attaquant détient déjà les clés de données de ce
dump, déballées. `solidping rotate-data-keys` génère une **nouvelle clé de
données** et re-chiffre avec elle toutes les valeurs scellées :

```bash
solidping rotate-data-keys --org acme      # one organization (slug)
solidping rotate-data-keys --system        # the system data key
solidping rotate-data-keys --all           # the system key and every organization
```

Elle s'exécute sur la base configurée et a besoin de la clé maîtresse (et des
précédentes, si une clé de données est encore enveloppée par l'une d'elles).
Chaque enveloppe scellée porte `dkid`, l'identifiant de la clé de données qui l'a
scellée : les lectures l'ouvrent avec cette clé, et une enveloppe écrite avant
l'existence de `dkid` est essayée avec la clé courante, puis avec la précédente.

Ce que fait une exécution, pour chaque portée :

1. En une transaction, elle stocke l'ancienne clé de données, enveloppée par la
   clé maîtresse, comme clé précédente de la portée (`encryption.dek.previous`,
   ou `encryption.system_dek.previous`) et la nouvelle comme clé courante.
2. Elle re-chiffre les valeurs scellées de la portée, par lots d'une transaction
   chacun. Rien n'est illisible à aucun moment : une valeur est ouverte par celle
   des deux clés qui l'a scellée.
3. Elle attend une minute (le temps dont les autres processus ont besoin pour
   recharger leurs clés de données), re-chiffre ce qu'ils ont scellé entre-temps
   avec l'ancienne clé, et vérifie qu'aucune valeur scellée n'a encore besoin de
   la clé précédente.
4. Ce n'est qu'alors qu'elle supprime la clé précédente. Si une valeur l'utilise
   encore, la clé est conservée et la commande le dit : relancez-la.

Une exécution interrompue en cours de route (plantage, `Ctrl-C`, connexion
perdue) se reprend en relançant la même commande : elle retrouve la clé
précédente et continue avec la même nouvelle clé, en sautant ce qui est déjà
re-chiffré. La lancer sur une portée terminée démarre une nouvelle rotation.

Les emplacements qu'elle parcourt sont ceux listés dans
[Ce que couvre l'enveloppe](#what-the-envelope-covers) : la clé de données de
l'organisation scelle `checks.config_private`, `check_jobs.config_private`,
`integrations.settings_private`, `status_page_subscriber.endpoint_private`,
`organization_providers.metadata_private` et les valeurs scellées du
`jobs.config` des jobs en file de l'organisation ; la clé de données système
scelle `parameters.value` (les paramètres serveur secrets et les paramètres
d'organisation secrets), `app_settings.value`, `signing_keys.secret`,
`users.totp_secret`, `device_auth_requests.token_value`, `tls_storage.value` et
le `jobs.config` des jobs sans organisation. Un test liste chaque endroit du
code qui scelle une valeur, si bien qu'un nouvel endroit ne peut pas être
oublié.

**Garde de la flotte.** Un worker en accès direct à la base ouvre lui-même les
valeurs scellées. Les workers signalent une capacité `dkid` lorsque leur version
comprend les identifiants de clés de données, et la commande refuse de démarrer
tant qu'un worker actif en accès direct à la base d'une version plus ancienne
est en ligne (`--force` saute l'attente). Une rotation de la clé maîtresse au
milieu d'une rotation des clés de données ré-enveloppe aussi la clé de données
précédente.

**Ce qu'elle ne fait pas.** Elle empêche seulement les clés de données de
l'ancien dump d'ouvrir la base *actuelle*. Les secrets qui se trouvaient dans le
dump ayant fuité (mots de passe de contrôles, tokens, secrets SSO, clés de
signature...) restent connus de quiconque le détient : changez-les à leur
source. Les sauvegardes faites avant la rotation gardent leurs anciennes clés de
données, et ont besoin de l'ancienne clé maîtresse.

## Les secrets ne sont jamais renvoyés {#secrets-are-never-echoed-back}

Les champs secrets (mots de passe, tokens, secrets de webhook) ne sont
**jamais renvoyés au tableau de bord ni à l'API** après leur enregistrement.
Les réponses les masquent avec un placeholder et listent quels champs sont
secrets, afin que l'interface puisse afficher « une valeur est définie » sans
l'exposer. Les secrets ne sont déchiffrés côté serveur que lorsqu'ils sont
réellement nécessaires pour exécuter un contrôle ou envoyer une notification.

## Les tokens sont stockés hachés {#tokens-are-stored-hashed}

Le chiffrement protège les secrets que le serveur doit relire. Un identifiant
qui n'est que *présenté* — le serveur vérifie uniquement si la valeur fournie
est la bonne — est stocké différemment : sous la forme d'un **haché SHA-256 de
la valeur**, jamais de la valeur elle-même.

| Stocké sous forme de haché | Ce qu'il authentifie |
|---|---|
| Refresh token de session | maintenir une session connectée |
| Token d'API (`pat_…`) | accès CLI et API |
| Refresh grant MCP / OAuth | accès OAuth de longue durée |
| Lien d'invitation | rejoindre une organisation |
| Lien de confirmation d'inscription | activer un nouveau compte |
| Lien de réinitialisation de mot de passe | récupération de compte |
| Code de passation SSO | l'échange à usage unique après un aller-retour SSO |
| Token kiosque de page de statut | mode TV / wallboard |
| Token d'enrôlement d'agent de localisation privée | appairage d'un agent |

**Un simple dump de la base de données est inopérant contre cela.** Il n'y a
aucune colonne en clair à lire : une sauvegarde, un réplica ou une lecture par
injection SQL ne fournit que des condensés qui ne peuvent être rejoués ni comme
session, ni comme token d'API, ni comme lien d'invitation. C'est la différence
avec le chiffrement ci-dessus — le chiffrement est réversible par quiconque
détient la clé maîtresse, un haché n'est réversible par personne.

Les recherches fonctionnent de la même manière partout dans la table : la
valeur présentée est hachée à la volée et confrontée à ce qui est stocké. Pour
un lien à usage unique, le condensé *est* la clé de la ligne, si bien que le
token en clair du lien n'atterrit jamais sur disque, et qu'un condensé à lui
seul n'authentifie jamais rien.

**Pourquoi SHA-256 et pas argon2id :** chaque valeur de cette table est une
sortie CSPRNG d'au moins 192 bits — il n'y a pas de dictionnaire à attaquer —
et les tokens sont vérifiés sur des chemins chauds où un haché résistant à la
mémoire coûterait très cher sans rien apporter. Les mots de passe et les
secrets clients OAuth sont le cas inverse (courts, à faible entropie, proches
de l'humain) et utilisent argon2id — voir
[Hachage des mots de passe](/configuration/authentication#password-hashing).

**Les mises à niveau sont transparentes.** Les lignes existantes sont hachées
sur place et la colonne en clair est supprimée dans la même transaction, si
bien que les sessions, les tokens d'API et les invitations en attente continuent
de fonctionner lors d'une mise à niveau. Les liens d'inscription encore en
attente au moment de la mise à niveau échouent une fois à leur confirmation et
doivent être redemandés.

:::warning Un retour arrière supprime chaque token stocké
Une version antérieure s'attend à des tokens en clair, ne trouve que des
condensés et se dégrade en les supprimant : chaque utilisateur est déconnecté
et chaque token d'API et grant OAuth est révoqué. Effectuez à nouveau la mise
à niveau et reconnectez-vous.
:::

**Tout ne peut pas être haché.** Les secrets de connexion des notifications,
les secrets de signature de webhook, les identifiants des contrôles et les
tokens d'intégration doivent être relus pour être utilisés — un haché ne peut
être retransformé en token Slack — ce sont donc eux qui sont chiffrés, comme
décrit ci-dessus. Le hachage couvre ce que le serveur ne fait que *vérifier*.

## Optionnel, avec repli en clair {#optional-with-a-plaintext-fallback}

Si aucune clé maîtresse n'est configurée, le chiffrement est désactivé et les
identifiants sont stockés tels quels (le comportement d'origine). Définir une
clé maîtresse active le chiffrement et — avec `SP_ENCRYPTION_AUTO_MIGRATE` —
migre de manière transparente les données existantes. Configurer la clé
maîtresse est fortement recommandé pour tout déploiement en production.

Le hachage des tokens n'a pas de tel repli ni de configuration : il ne dépend
pas de la clé maîtresse et ne stocke jamais un token en clair.

## Les tokens d'API sont liés à une seule organisation {#api-tokens-are-bound-to-one-organization}

Un token d'API (`pat_…`) appartient à l'organisation dans laquelle il a été
créé, avec votre rôle y afférent. Il ne lit et n'écrit que cette organisation :
une requête pour une autre organisation répond `403`, même si vous en êtes
membre.

Un token est destiné à un script, une tâche CI ou la CLI, il ne peut donc pas
modifier la façon dont votre compte se connecte ni ouvrir une session. Ces
requêtes répondent `403 PAT_FORBIDDEN` :

- changer d'organisation, créer une organisation ou accepter une invitation
  (chacune ouvrirait une session) ;
- approuver une connexion d'appareil (elle fabriquerait un token pour une
  autre organisation) ;
- changer votre mot de passe ou votre e-mail de connexion, configurer ou
  retirer la 2FA, ajouter ou retirer une passkey ;
- lier un compte Discord, ou un salon Discord ou Telegram pour l'alerte.

Pour faire l'une de ces actions, connectez-vous au tableau de bord, ou avec
`sp auth login`. Un token peut toujours créer un autre token dans sa propre
organisation, si bien qu'une tâche CI peut faire tourner son propre token, mais
jamais un token qui lui survivrait : lorsque le token appelant expire, le
nouveau token doit avoir une échéance au plus celle de l'appelant. Une requête
sans `expiresAt`, ou avec une échéance postérieure, répond `403 PAT_FORBIDDEN`.
Révoquer un token, ou le laisser expirer, ne laisse donc aucune copie plus
longue derrière lui. Un token qui n'expire jamais n'est pas limité, et le
tableau de bord peut toujours créer un token sans échéance.

Lister et révoquer vos sessions et vos tokens reste aussi limité à cette
organisation (depuis la v0.73.0). Avec un token, `GET /api/v1/auth/tokens` ne
renvoie que les sessions, les tokens et les autorisations de l'organisation du
token, et `DELETE /api/v1/auth/tokens/{uid}` révoque le token lui-même ou un
autre identifiant de cette organisation ; celui d'une autre organisation répond
`404`, comme un token inconnu. Connecté au tableau de bord, vous les voyez et
les révoquez toujours tous.

L'ajout d'une passkey vous envoie un e-mail, avec un lien vers la page de
sécurité de votre compte : une passkey se connecte à toutes les organisations
du compte et survit à une réinitialisation de mot de passe, donc une que vous
n'avez pas ajoutée ne doit pas passer inaperçue. L'activation de la 2FA en
envoie un également.

## Connecter l'extension de navigateur {#connecting-the-browser-extension}

*Depuis la v0.71 pour Chrome ; Firefox à partir de la version suivant la v0.71.* L'extension de navigateur SolidPing se connecte avec **Connect** : elle ouvre une fenêtre SolidPing, vous choisissez l'organisation et cliquez sur **Approve**, et la fenêtre se ferme. Elle utilise la connexion d'appareil de `sp auth login` avec une redirection : le serveur envoie un code à usage unique à une adresse que seule l'extension peut recevoir (`https://<extension-id>.chromiumapp.org/` dans Chrome, `https://<hash>.extensions.allizom.org/` dans Firefox), et l'extension l'échange, avec un vérificateur PKCE, contre un token d'API de l'organisation choisie, valable 90 jours ou la durée que vous choisissez sur cette page (depuis la v0.74). Vous recevez le même e-mail que pour toute connexion d'appareil.

C'est pourquoi cette page ne demande ni code à comparer ni case « J'ai lancé moi-même cette connexion » : un lien qu'on vous envoie ne donne rien à son auteur, puisque le code part vers votre navigateur et est inutile sans son vérificateur, et qu'une telle demande ne peut pas être menée à terme par interrogation.

N'importe quelle extension de navigateur peut se connecter ainsi : une version de développement, un fork, ou la même extension depuis un autre magasin. Seules celles publiées sur le Chrome Web Store et sur addons.mozilla.org ont un nom dont SolidPing se porte garant. Toute autre affiche son identifiant d'extension et un avertissement « Unverified extension », puisque son nom est celui qu'elle s'est donné elle-même : n'approuvez que si vous venez de cliquer sur **Connect** dans une extension de confiance. Pour vous porter garant d'une autre version, enregistrez son callback :

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_AUTH_APP_REDIRECT_URIS` | (aucun) | Callbacks supplémentaires présentés comme l'application officielle, séparés par des virgules, sous la forme `solidping-chrome=https://<extension-id>.chromiumapp.org/` |

## Connecter Home Assistant {#connecting-home-assistant}

*Depuis la v0.74.* L'[intégration Home Assistant](../features/home-assistant.md) se connecte de la même façon, sauf pour l'adresse qui reçoit le code à usage unique : `https://my.home-assistant.io/redirect/oauth`, celle que Home Assistant utilise pour tous les services. Cette page renvoie le navigateur vers le Home Assistant que vous y avez réglé, qui n'accepte que la réponse à une demande qu'il a faite lui-même.

## Ajouter un facteur de connexion demande qui vous êtes {#adding-a-sign-in-factor-asks-who-you-are}

Être connecté ne suffit pas pour ajouter un moyen de se connecter. Configurer
la 2FA, ajouter une passkey ou définir un premier mot de passe vous demande de
prouver à nouveau que c'est bien vous, afin que quelqu'un qui aurait mis la
main sur une session connectée ne puisse pas vous verrouiller avec son propre
authentificateur, ni conserver un moyen d'entrée après une réinitialisation de
votre mot de passe :

- **Un compte avec mot de passe** saisit son mot de passe actuel. Un mauvais
  mot de passe répond `401 INVALID_CURRENT_PASSWORD` ; les tentatives partagent
  le budget du formulaire de changement de mot de passe, et au-delà la réponse
  est `429`.
- **Un compte sans mot de passe** (il se connecte via un fournisseur d'identité
  ou une passkey) doit s'être connecté au cours des 10 dernières minutes.
  Sinon la réponse est `403 REAUTHENTICATION_REQUIRED` et le tableau de bord
  vous demande de vous reconnecter. Rafraîchir une session ne compte pas comme
  une connexion.

Via l'API, envoyez `currentPassword` dans le corps de
`POST /api/v1/auth/2fa/setup` et `POST /api/v1/auth/passkeys/register/begin`.
La configuration renvoie un `setupToken`, valable 10 minutes, que
`POST /api/v1/auth/2fa/confirm` exige avec le code.

## Les abonnements aux pages de statut sont soumis à des budgets {#status-page-subscriptions-are-budgeted}

N'importe qui peut abonner une adresse e-mail à une page de statut publique,
sans compte. L'adresse reçoit ensuite un lien de confirmation (double opt-in).
Pour empêcher ce formulaire d'inonder la boîte d'un tiers depuis votre domaine
de messagerie, l'e-mail de confirmation dispose de trois budgets horaires :

| Variable | Défaut | Comptabilise |
|---|---|---|
| `SP_STATUS_SUBSCRIBERS_CONFIRM_PER_RECIPIENT_PER_HOUR` | `3` | e-mails vers une adresse, toutes les pages de statut confondues |
| `SP_STATUS_SUBSCRIBERS_CONFIRM_PER_PAGE_PER_HOUR` | `100` | e-mails envoyés par une page de statut |
| `SP_STATUS_SUBSCRIBERS_CONFIRM_PER_IP_PER_HOUR` | `20` | e-mails qu'une seule IP cliente peut déclencher |

`0` désactive un budget. L'IP cliente suit `SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES`,
comme le limiteur de débit.

Au-delà du budget, le formulaire répond toujours `202` mais n'envoie rien.
Abonner une adresse déjà confirmée ne change rien et n'envoie rien non plus,
avec le même `202`. Ainsi, le formulaire ne révèle à personne si une adresse
est abonnée, et personne ne peut annuler l'abonnement d'autrui par son biais.

Un lien de confirmation expire après 7 jours. La tâche de nettoyage supprime
alors l'abonnement non confirmé.

### Nouveaux liens de désabonnement {#fresh-unsubscribe-links}

*Depuis la v0.73.*

Un lien de désabonnement expire. Sa page propose alors d'envoyer un nouveau lien
à l'adresse de l'abonné lui-même. Cet e-mail a ses propres budgets horaires :

| Variable | Défaut | Comptabilise |
|---|---|---|
| `SP_STATUS_SUBSCRIBERS_FRESH_LINK_PER_SUBSCRIBER_PER_HOUR` | `1` | nouveaux liens envoyés à un abonné |
| `SP_STATUS_SUBSCRIBERS_FRESH_LINK_PER_PAGE_PER_HOUR` | `100` | nouveaux liens envoyés par une page de statut |
| `SP_STATUS_SUBSCRIBERS_FRESH_LINK_PER_IP_PER_HOUR` | `20` | nouveaux liens qu'une seule IP cliente peut déclencher |

`0` désactive un budget. Seul un lien expiré en obtient un nouveau : un lien
encore valide permet déjà de se désabonner, il ne déclenche donc aucun e-mail.
Au-delà du budget, ou pour un lien encore valide, la page répond quand même
« Consultez votre boîte de réception » et n'envoie rien.

## Impersonnalisation par super administrateur {#super-admin-impersonation}

Un super administrateur peut se connecter comme un autre utilisateur pour voir
exactement ce qu'il voit : **Serveur → Utilisateurs**, puis l'icône en forme
d'œil sur la ligne de l'utilisateur. C'est destiné au support et au débogage,
et c'est conçu pour ne pas pouvoir devenir une prise de contrôle de compte :

- La session agit comme l'utilisateur, avec **son** rôle dans **son**
  organisation. Les droits de super administrateur de l'admin ne voyagent pas
  avec elle.
- Elle dure **30 minutes** et n'a **aucun refresh token**. Lorsqu'elle prend
  fin, ou lorsque l'admin clique sur **Quitter** dans la bannière, le tableau
  de bord revient à la session propre de l'admin.
- Les sessions propres de l'utilisateur ne sont pas touchées : rien n'est
  ajouté à sa liste de sessions et il n'est pas déconnecté.
- Elle **ne peut pas** changer le mot de passe, l'e-mail, le profil, la 2FA ou
  les passkeys de l'utilisateur, créer des tokens d'API ou des sessions en son
  nom, révoquer ses sessions, ni démarrer une autre impersonnalisation. Ces
  requêtes répondent `403 IMPERSONATION_FORBIDDEN`.
- Les super administrateurs, le compte de démo partagé et vous-même ne peuvent
  pas être impersonnalisés. Un utilisateur avec 2FA peut l'être : c'est la
  connexion propre de l'admin qui conditionne cela.
- Chaque démarrage est enregistré comme `auth.impersonation_started` dans le
  journal d'audit de l'organisation de l'utilisateur, et chaque événement écrit
  pendant la session porte `impersonated_by` avec l'ID utilisateur de l'admin.

L'utilisateur n'est pas notifié par e-mail. Le journal d'audit fait foi.

Pour désactiver entièrement la fonctionnalité :

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_AUTH_IMPERSONATION_ENABLED` | `true` | Lorsque `false`, `POST /api/v1/system/users/:uid/impersonate` répond `404` |
