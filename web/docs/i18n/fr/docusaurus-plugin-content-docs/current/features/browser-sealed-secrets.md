---
sidebar_position: 12
title: Secrets scellés dans le navigateur
---

# Secrets de contrôle scellés dans le navigateur

Vos agents privés, vos clés privées, vos mots de passe privés.

Un contrôle qui ne s'exécute que sur vos [emplacements privés](./private-locations.md) peut avoir ses secrets chiffrés dans votre navigateur, pour des clés que seuls vos agents détiennent. SolidPing reçoit et stocke un texte chiffré qu'il ne peut pas ouvrir. Même nous ne pouvons pas lire ces mots de passe.

Cela couvre les **identifiants de contrôle sur les emplacements privés**. Les tokens de notification (Slack, webhooks, email) restent lus par SolidPing, car c'est lui qui envoie les alertes.

## Côté serveur ou navigateur {#server-side-or-browser}

Les deux modes sont disponibles sur tous les forfaits, SaaS et auto-hébergé. Vous choisissez par contrôle.

| | Chiffré par SolidPing | Chiffré dans mon navigateur |
|---|---|---|
| Qui peut lire le secret | SolidPing (en mémoire, pendant qu'il exécute votre contrôle ou le scelle pour vos agents) | Seuls vos agents |
| Régions | Toutes | Emplacements privés uniquement |
| Réparation par IA avec les secrets | Oui | S'exécute sans les secrets |
| Tunnel SSH côté cloud | Oui | Uniquement pour les contrôles des mêmes emplacements privés |
| Récupération quand tous les agents sont perdus | Pas nécessaire | Aucune : ressaisissez les secrets |

## Prérequis {#requirements}

- Un emplacement privé avec au moins un agent enrôlé, ou une clé de région partagée.
- dash0 en HTTPS (ou `localhost`). En HTTP simple, l'option navigateur est désactivée et explique pourquoi.
- Un navigateur de 2025 ou plus récent.

## Choisir le mode {#choosing-the-mode}

Dans le formulaire de contrôle, la section **Authentication & secrets** montre *Encrypted by SolidPing* et *Encrypted in my browser*. Le choix navigateur est présélectionné pour un nouveau contrôle dont toutes les régions sont privées. Il est désactivé, avec la raison, dès qu'une région partagée est sélectionnée : le formulaire bascule vers *Encrypted by SolidPing* et vous le signale.

Basculer un contrôle existant d'un mode à l'autre signifie ressaisir ses secrets. Aucun des deux côtés ne peut convertir : le serveur ne peut pas ouvrir un blob navigateur, et le navigateur ne récupère jamais une valeur chiffrée par le serveur.

### Exiger le chiffrement navigateur {#requiring-browser-encryption}

**Organisation → Paramètres → Chiffrement des secrets de contrôle** : *Serveur ou navigateur, par contrôle* (défaut) ou *Navigateur uniquement*. En *Navigateur uniquement*, l'API refuse les champs de secrets en clair (`400 SECRETS_MUST_BE_SEALED`), si bien qu'un contrôle avec secrets ne peut cibler que des emplacements privés. Les contrôles sans secrets gardent toutes les régions.

Basculer vers *Navigateur uniquement* ne touche pas les contrôles stockés. La carte des paramètres liste ceux à corriger (secrets sur une région partagée, ou chiffrés par SolidPing), avec un lien vers chacun. Ils continuent de tourner jusqu'à leur prochain enregistrement porteur de secrets.

## Ce qui change pour un contrôle scellé navigateur {#what-changes-for-a-browser-sealed-check}

- Les secrets sont en écriture seule, comme avant. Il n'y a jamais de révélation.
- Les secrets sont en écriture seule. Le formulaire les garde fermés jusqu'à ce que vous cliquiez sur **Replace**, ce qui ouvre tous les champs de secrets d'un coup.
- Les secrets sont remplacés ensemble : un enregistrement avec de nouveaux secrets doit les inclure tous (ou effacer explicitement ceux que vous abandonnez).
- Emplacements privés uniquement. Changer les régions d'un contrôle scellé navigateur exige de ressaisir les secrets (`409 SEALING_RECIPIENTS_CHANGED`). Les changements de régions en masse sautent ces contrôles et les signalent.
- La page du contrôle montre un badge **Browser-sealed**.

## Clé par agent ou clé de région partagée {#key-per-agent-or-shared-region-key}

Chaque emplacement privé scelle soit :

- **Clé par agent** (défaut) : à la clé propre de chaque agent actif. Un nouvel agent ne peut pas ouvrir les blobs existants. Il ne reçoit pas ces tâches (les autres agents continuent de les exécuter) et les contrôles sont marqués *needs re-seal* jusqu'à ce que vous enregistriez à nouveau leurs secrets. **Emplacements privés > Re-seal** liste ces contrôles, chacun ouvrant son formulaire prêt à ressaisir les secrets.
- **Clé de région partagée** : à une clé de région que chaque agent de l'emplacement détient. Scalez, remplacez une machine ou repartez d'un volume vierge sans rien resceller.

Pour utiliser une clé partagée : **Organisation → Emplacements privés → Use a shared region key**. Le navigateur génère la clé, montre le secret `AGE-SECRET-KEY-PQ-1…` une fois (copiez-le ou téléchargez-le, et gardez une copie dans votre gestionnaire de mots de passe) et n'envoie à SolidPing que la moitié publique `age1pq1…`. Donnez le secret à chaque agent de l'emplacement :

```bash
# comma-separated
SP_AGENT_REGION_KEYS=AGE-SECRET-KEY-1...
# one key per line, # comments
SP_AGENT_REGION_KEYS_FILE=/run/secrets/region-keys
```

L'agent journalise l'empreinte de chaque clé qu'il charge et l'annonce au serveur (jamais la clé). La page de l'emplacement avertit quand aucun agent actif ne détient la clé actuelle.

**Clé hors ligne :** pour garder la clé de région loin du navigateur, générez-la sur une machine de confiance et collez seulement sa clé publique avec *Paste a public key* :

```bash
solidping agent region-key generate > region-keys.txt
# public key: age1pq1…
# fingerprint: 3f2a…
# AGE-SECRET-KEY-1…  (give this line to the agents)
```

La sortie est un `SP_AGENT_REGION_KEYS_FILE` valide.

**Rotation :** *Rotate the region key*, ajoutez la nouvelle clé à chaque agent à côté de l'ancienne, cliquez sur *Re-seal for the current agents* (ou enregistrez à nouveau les contrôles de l'emplacement), puis retirez l'ancienne clé des agents. La page compte les contrôles encore scellés à une clé plus ancienne.

**Les clés de région générées dans le tableau de bord sur v0.47.0 doivent être tournées** (avis GHSA-c9qq-4m99-c7f6). Sur v0.47.0, la boîte de dialogue de la clé de région était enregistrée par la répétition de session PostHog, donc sur SolidPing SaaS, et sur toute instance avec `SP_POSTHOG_PROJECT_API_KEY` définie, le secret `AGE-SECRET-KEY-1…` peut se trouver dans le projet PostHog. Générez une nouvelle clé, donnez-la aux agents, rescellez (*Re-seal for the current agents*), puis retirez l'ancienne clé des agents. Les clés collées avec *Paste a public key* n'ont jamais atteint le navigateur et ne sont pas affectées. La page des emplacements privés montre un avis sur chaque clé partagée créée avant la correction, jusqu'à ce que vous le fermiez. Depuis la correction, le tableau de bord tient tous les secrets qu'il montre (clés de région, tokens, secrets de signature, codes de récupération) hors de la répétition de session et de l'autocapture, et suspend l'enregistrement pendant que la boîte de dialogue de la clé de région est ouverte.

## Rescellement par un agent {#re-sealing-on-an-agent}

Quand un agent rejoint un emplacement, ou que la clé de région change, les contrôles scellés avant sont marqués. *Re-seal for the current agents* (sur la page de l'emplacement, la page Re-seal, et l'avertissement d'un contrôle marqué) les corrige sans ressaisir les secrets :

1. Le serveur choisit un agent en ligne qui détient une clé à laquelle les secrets ont été scellés (sa propre clé, ou une clé de région qu'il a chargée).
2. **Défi de possession.** Le serveur scelle une valeur aléatoire à cette seule clé, et à rien d'autre, et la remet à l'agent avec les secrets. L'agent l'ouvre et la renvoie avec le nouveau texte chiffré. Le serveur ne garde que le haché de la valeur. Une clé publique n'est pas une preuve : un agent qui a enregistré une copie de la clé d'un autre agent, ou qui annonce une clé de région qu'il ne détient pas, ne peut pas ouvrir le défi, et son résultat est refusé (`invalid_result`). Le contrôle garde ses anciens secrets.
3. L'agent ouvre les secrets, vérifie qu'ils ne portent que des champs secrets du type de contrôle (et le [liage](#binding-to-the-target) de ce contrôle), les scelle pour les agents actuels (ou la clé de région actuelle), et ne renvoie que le nouveau texte chiffré.
4. Le serveur le vérifie comme un enregistrement scellé (un créneau de clé par destinataire, les empreintes actuelles, la limite de taille).
5. **Second agent.** Avant de le stocker, le serveur envoie le nouveau texte chiffré à un autre agent en ligne qui détient une clé actuelle, avec son propre défi de possession. Cet agent l'ouvre, vérifie qu'il ne porte que des champs secrets du type de contrôle, et, quand il peut ouvrir aussi les anciens secrets, qu'ils n'ont pas changé. Sur sa réponse, le serveur stocke le nouveau texte chiffré. Le contrôle garde son statut *Encrypted in the browser*. Si le second agent ne peut pas l'ouvrir, ou le refuse, rien n'est stocké et la raison est montrée.

La règle des champs secrets des étapes 3 et 5 vaut pour chaque contrôle, y compris les contrôles d'un emplacement dont les agents sont tous privés et dont le serveur a scellé les secrets lui-même. Ces secrets ne portent que des champs secrets, si bien qu'un texte chiffré rescellé portant un champ public (un `url`, un `host`, `verifySsl`) est refusé, et le contrôle garde ses anciens secrets. Une fois rescellés, ces secrets sont marqués comme rescellés par un agent, et chaque agent revérifie la même règle avant d'exécuter le contrôle.

Sans second agent en ligne, le nouveau texte chiffré est stocké, mais le contrôle reste marqué avec la raison *Not confirmed by a second agent*. Rescellez à nouveau quand deux agents sont en ligne, ou ressaisissez les secrets. Un emplacement à agent unique finit donc toujours là : c'est le prix de ne pas prendre un agent au mot.

Le serveur ne relaie que du texte chiffré ; la liste des destinataires vient du serveur, la même confiance que le navigateur lui accorde déjà. Un contrôle reste marqué, avec la raison montrée, quand aucun agent en ligne ne peut l'ouvrir, quand aucun agent ne termine dans les 5 minutes, ou quand le texte chiffré renvoyé est refusé. Ressaisissez alors ses secrets.

Quand une clé de région est tournée ou retirée, le serveur garde sa clé publique (jamais l'identité), si bien que les agents qui détiennent encore l'ancienne clé peuvent être mis au défi dessus. Une clé tournée avant la version 0.48 n'est pas enregistrée : ses contrôles montrent « les agents qui détiennent ces secrets ne peuvent le prouver », et vous ressaisissez leurs secrets.

Un agent ne peut pas s'enrôler avec une clé X25519 qui est déjà celle d'un autre agent actif, ou une clé de région de l'organisation : l'enrôlement est refusé, et le token reste valide pour une nouvelle tentative avec une nouvelle identité.

**Le désactiver.** L'agent scelle à la liste de destinataires que le serveur envoie. Un serveur compromis pourrait ajouter sa propre clé à cette liste et lire les secrets au prochain rescellement. Pour l'écarter, définissez `SP_AGENT_REWRAP_ENABLED=false` sur chaque agent de l'emplacement : l'agent ne rescelle alors jamais, et seul l'opérateur de l'agent peut changer cela, pas le serveur. Les contrôles marqués montrent « les agents qui détiennent ces secrets n'exécutent pas le rescellement », et vous ressaisissez leurs secrets. Chaque rescellement qu'un agent fait est journalisé sur l'agent (`Sealed secrets re-wrapped`) avec les empreintes vers lesquelles il a scellé, si bien qu'une clé inconnue se remarque.

API : `POST /api/v1/orgs/:org/sealing/rewrap` avec `{"region":"@dc1"}` ou `{"checkUids":["…"]}` (chaque contrôle marqué sans corps), puis `GET /api/v1/orgs/:org/sealing/rewrap?checkUid=<uid>,<uid>` jusqu'à ce que chaque statut soit `done` ou `failed`. Admins uniquement. Les agents doivent être en version 0.48 ou plus (un agent plus ancien ne peut pas répondre au défi de possession : ses contrôles montrent « n'exécutent pas le rescellement »).

## Ajouter, révoquer et perdre des agents {#adding-revoking-and-losing-agents}

- La clé d'un agent révoqué ouvre encore les blobs où il était. Enregistrez à nouveau les secrets pour le retirer.
- Dans un emplacement partagé, la copie de la clé de région d'un agent révoqué ouvre chaque blob de l'emplacement : tournez la clé de région.
- Si la machine d'un agent peut être compromise, tournez les mots de passe eux-mêmes. Resceller ne fait pas disparaître une fuite de clé.
- Si tous les agents d'un emplacement sont perdus (et, avec une clé partagée, toutes ses copies), les secrets sont perdus. Ressaisissez-les.

## Sceller depuis l'API ou un script {#sealing-from-the-api-or-a-script}

Avec le binaire `solidping` et un Personal Access Token :

```bash
echo '{"basicAuth":"alice:hunter2"}' | SP_TOKEN=… \
  solidping seal --server https://solidping.example.com --org acme --region @dc1 \
    --type http --config-json '{"url":"https://db.acme.com/health"}'
# {"keys":["basicAuth"],"fingerprints":["3f2a…"],"ct":"<base64 age file>","bound":true}
```

`--type` et `--config-json` (la configuration publique du contrôle, ou `@file.json`) sont requis : les secrets sont liés à cette cible (voir [Liage à la cible](#binding-to-the-target)).

Ou avec la CLI `age` :

```bash
curl -s -H "Authorization: Bearer $TOKEN" \
  "https://solidping.example.com/api/v1/orgs/acme/sealing-recipients?region=@dc1"
# {"data":[{"kind":"agent","region":"@dc1","recipient":"age1…","fingerprint":"3f2a…"}],"browserSealingMode":"optional"}

echo -n '{"basicAuth":"alice:hunter2"}' | age -r age1… | base64 -w0
```

Puis envoyez-le à côté de `config` à la création ou au PATCH du contrôle :

```json
"sealedSecrets": { "keys": ["basicAuth"], "fingerprints": ["3f2a…"], "ct": "<base64 age file>", "bound": true }
```

Avec la CLI `age`, ajoutez vous-même le `_binding` au texte en clair (ci-dessous) et envoyez `"bound": true`, avec `"targetFields"` fixé à la liste que vous avez digérée. Un blob sans ce champ est accepté pour l'instant et listé sur la page Re-seal.

`fingerprints` doit être les destinataires actuels, sinon `409 SEALING_RECIPIENTS_CHANGED` avec la liste actuelle. Un document de configuration en code (`/checks/import`, `/checks/apply`, `sp checks apply`) prend le même objet `sealedSecrets` sur chaque contrôle ; un obsolète est une erreur d'élément avec le code `SEALING_RECIPIENTS_CHANGED`, dans le dry run aussi. Les exports ne contiennent jamais de secrets. Les outils MCP `create_check` et `update_check` acceptent le même objet. Comparez les empreintes avec celles que vos agents journalisent au démarrage (`Agent sealing key`).

## Liage à la cible {#binding-to-the-target}

Le texte en clair scellé porte un `_binding` réservé à côté des secrets : le type de contrôle et un digeste SHA-256 des *champs cibles* du contrôle, les clés de configuration qui décident où vont les secrets. Chaque type de contrôle les liste comme `targetFields` dans `GET /api/v1/orgs/:org/check-types` : `url` pour HTTP, hôte, port et base de données pour les contrôles de bases de données, hôte et port pour TCP, SMTP, SSH et FTP, le script et son `env` pour les contrôles JS, chaque clé publique pour les types plugin, et le tunnel (`tunnelCheckUid`) pour chaque type.

Un type plugin, dont la destination est choisie par son propre code parmi n'importe quelle clé de configuration, liste le joker `*` : chaque clé de la configuration publique sauf `timeout`. Un objet vide (`"env": {}`) compte comme un champ absent.

```json
{"basicAuth": "alice:hunter2", "_binding": {"type": "http", "digest": "<hex sha256>"}}
```

L'agent recalcule le digeste depuis la configuration de chaque tâche. Quand il diffère, ou quand le type diffère, il n'exécute pas le contrôle et rapporte *sealed secrets were sealed for another target: type them again*. Un blob ne peut aussi porter que des champs secrets de son type, si bien qu'il ne peut jamais remplacer l'URL ou tout autre champ public.

Ainsi, quiconque peut écrire la configuration stockée (un serveur compromis, quelqu'un avec un accès en écriture à la base de données) ne peut pas pointer un contrôle scellé vers une machine qu'il contrôle, ni copier son blob sur un autre contrôle : le liage se trouve à l'intérieur du texte chiffré, que nul autre que les agents ne peut ouvrir ou changer. Cela vaut aussi avec `SP_AGENT_REWRAP_ENABLED=false`, et un rescellement par un agent copie le liage tel quel : il ne lie jamais à nouveau à une cible que le serveur envoie.

De votre côté :

- Changer un champ cible (l'URL, l'hôte, le port, la base de données, le tunnel, le `env` d'un contrôle JS, toute clé d'un contrôle plugin sauf son timeout) d'un contrôle scellé exige de ressaisir les secrets. Le formulaire de contrôle ouvre tout seul les champs de secrets ; l'API répond `409 SEALED_TARGET_CHANGED` à un PATCH sans nouveaux `sealedSecrets`, et un document de configuration en code reçoit une erreur d'élément avec ce code, dans le dry run aussi. Les autres modifications (timeout, assertions, nom, période) gardent le blob.
- Les contrôles scellés avant l'existence du liage (v0.47.0) tournent encore, avec un avertissement dans le journal de l'agent, et la page Re-seal les liste comme *Seal again to bind to the target*. Ressaisissez leurs secrets pour les lier. Une version ultérieure refusera les blobs non liés.
- Les contrôles JS liés avant que leur `env` ne devienne un champ cible, et les contrôles plugin liés à l'ancienne liste de clés d'adresse, sont refusés par les agents dès que ce changement donne un autre digeste (un contrôle JS avec un `env` non vide, un contrôle plugin avec une clé hors de l'ancienne liste). La page Re-seal les liste comme *Seal again to bind to the target* : ressaisissez leurs secrets.

Le digeste est calculé sur un JSON canonique des champs cibles portant une valeur, clés triées, nombres et booléens écrits comme chaînes, `url` avec son schéma et son hôte en minuscules et le port par défaut rendu explicite, `host` en minuscules. Le tableau de bord et le code Go partagent un vecteur de test (`web/dash0/src/lib/__fixtures__/target-binding.json`).

Le liage ne couvre pas une cible que l'attaquant contrôle déjà (il lie un nom, pas qui y répond), le DNS de la machine cible, ni les réglages TLS du contrôle.

## Ce que le serveur voit encore {#what-the-server-still-sees}

Les noms de contrôles, les cibles, la configuration publique, les résultats, et les tokens de notification. Le serveur peut toujours éditer les cibles, mais les agents refusent les secrets scellés dès qu'une cible change (voir [Liage à la cible](#binding-to-the-target)).

## Modèle de menace {#threat-model}

Il protège contre une fuite de base de données ou de sauvegarde, l'opérateur lisant les corps de requêtes, les journaux ou la mémoire (le texte en clair n'atteint jamais le serveur), une compromission ultérieure du serveur, et une demande légale à l'opérateur pour vos mots de passe de contrôle.

Il protège aussi contre un serveur qui pointerait un contrôle scellé vers une autre machine, ou copierait ses secrets sur un autre contrôle : les secrets sont liés à leur cible (voir [Liage à la cible](#binding-to-the-target)).

Il ne protège pas contre un serveur qui servirait un JavaScript de tableau de bord modifié ou échangerait les clés de destinataires (comparez les empreintes, ou scellez avec la CLI `age`), un navigateur ou une extension compromis, une machine agent compromise, une clé de région copiée quelque part d'insécurisé, une cible qui renverrait un secret dans son message d'erreur, ni les secrets de notification.

## FAQ {#faq}

**J'ai perdu tous les agents d'un emplacement.** Enrôlez de nouveaux agents et ressaisissez les secrets.

**J'ai perdu la clé de région.** Générez-en une nouvelle, donnez-la aux agents, et ressaisissez les secrets.

**Le support de SolidPing peut-il récupérer mon mot de passe ?** Non.

**Pourquoi ne puis-je pas utiliser une région partagée ?** Une région partagée tourne sur les workers de SolidPing, qui devraient lire le secret.
