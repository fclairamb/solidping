---
sidebar_position: 13
title: Domaines personnalisés
---

# Domaines personnalisés pour les pages de statut

Servez une page de statut sur un domaine dont vous êtes propriétaire —
`status.yourcompany.com` — plutôt que sur l'URL `.../s/...` propre à
l'installation. C'est la surface que vos clients voient, donc un nom d'hôte
marqué à votre enseigne compte.

**Un enregistrement CNAME, puis HTTPS automatique.** Voilà toute la
configuration.

## Vue d'ensemble {#overview}

Un domaine personnalisé est :

- **Un par page de statut.** Liez un nom d'hôte à une page ; la page est ensuite
  servie à la racine de cet hôte (`https://status.yourcompany.com/`).
- **Vérifié avec un unique `CNAME`.** Pas de second enregistrement, pas de
  défi TXT.
- **Sécurisé automatiquement** lorsque le TLS intégré au serveur est activé :
  SolidPing obtient un certificat Let's Encrypt à la première requête HTTPS et
  le renouvelle pour vous. Si vous préférez, le TLS peut toujours être terminé
  par votre propre reverse proxy — voir
  [Alternative : un proxy TLS externe](#alternative-an-external-tls-proxy).
- **Revérifié périodiquement.** SolidPing revérifie le `CNAME` toutes les
  quelques heures. Une panne DNS passagère est tolérée pendant des jours sans
  interrompre votre page, et le domaine se rétablit de lui-même ; seul un
  domaine qui reste injoignable pendant des jours cesse d'être servi.

Seules les pages **vérifiées, activées, publiques** sont servies sur un hôte
personnalisé. Tout le reste sur cet hôte — le tableau de bord opérateur, la
documentation, le reste de l'API — renvoie `404`. L'API publique de la page de
statut (données de page, flux Atom, abonnement/confirmation, badges) est
disponible sur l'hôte personnalisé afin que la page soit pleinement
fonctionnelle.

## Mise en place {#setting-it-up}

1. **Ajoutez le domaine.** Ouvrez la page de statut dans le tableau de bord,
   trouvez la section **Domaine personnalisé**, saisissez votre nom d'hôte
   (p. ex. `status.yourcompany.com`) et enregistrez. SolidPing vous montre
   l'unique enregistrement DNS à créer.
2. **Créez le `CNAME`** chez votre fournisseur de domaine :

   | Type    | Nom                      | Valeur                           |
   | ------- | ------------------------ | -------------------------------- |
   | `CNAME` | `status.yourcompany.com` | *(cible de votre installation)*  |

   La valeur exacte est affichée à côté de l'enregistrement dans le tableau de
   bord, avec un bouton de copie.
3. **Cliquez sur Vérifier.** SolidPing résout le `CNAME` et vérifie qu'il pointe
   vers la cible attendue. Une fois que c'est le cas, la pastille passe à
   **Vérifié** et la page commence à être servie sur votre domaine.
4. **Visitez `https://status.yourcompany.com/`.** Avec le TLS intégré activé, le
   certificat est obtenu lors de cette première requête, si bien que la toute
   première visite peut prendre quelques secondes. Le tableau de bord affiche
   ensuite une pastille **HTTPS actif**.

La cible du `CNAME` vaut par défaut l'hôte de l'URL de base de votre
installation. Définissez-la explicitement avec
`SP_CUSTOM_DOMAIN_CNAME_TARGET` (voir [Configuration](#configuration)).

### Domaines apex {#apex-domains}

Un `CNAME` est illégal à l'apex d'une zone (`yourcompany.com` sans
sous-domaine). Utilisez un sous-domaine (`status.yourcompany.com`), ou un
enregistrement `ALIAS`/`ANAME` si votre fournisseur DNS en propose un qui
pointe vers la même cible.

## Modes de vérification {#verification-modes}

`server.custom_domain_cname_mode` choisit ce vers quoi le `CNAME` doit pointer.
Les deux modes demandent au client exactement un enregistrement.

### `shared` (défaut) {#shared-default}

Le client pointe son hôte vers la cible simple de l'installation :

```
status.yourcompany.com.  CNAME  solidping.example.com.
```

C'est l'expérience la plus simple possible et cela correspond à ce que demande
tout produit hébergé de page de statut.

:::caution Compromis du CNAME pendant
Comme chaque client pointe vers la *même* cible, la cible seule ne prouve pas
qui détient le domaine. Si un client supprime sa page de statut mais laisse le
`CNAME` en place, une autre organisation peut revendiquer ce nom d'hôte — la
contrainte d'unicité globale signifie que le premier qui la revendique gagne,
et l'ancien propriétaire reçoit un `409 Conflict` s'il revient.

C'est acceptable pour la plupart des installations. Si cela ne l'est pas pour
la vôtre, utilisez le mode `token`.
:::

### `token` {#token}

La cible du `CNAME` est dérivée d'un secret propre à la page :

```
status.yourcompany.com.  CNAME  spq7f3k2m6x4t7b.cname.solidping.example.com.
```

Toujours un seul enregistrement, mais désormais la cible elle-même prouve la
propriété : un `CNAME` pendant ne peut être revendiqué que par une page qui
détient exactement ce token. Un domaine vérifié en mode `token` ne se vérifie
**pas** contre la cible partagée simple — il n'y a délibérément pas de double
acceptation, car accepter les deux annulerait la protection.

:::warning Exigence de DNS générique (mode token)
Le mode token exige que la zone propre à l'installation réponde pour
`*.cname.<your-target>`, et ce wildcard **doit être un enregistrement
`A`/`AAAA` (ou `ALIAS`) — jamais un `CNAME`.**

Le résolveur de Go renvoie le nom *canonique* (final) d'une chaîne de CNAME. Si
`*.cname.<target>` était lui-même un `CNAME`, le saut de token du client serait
invisible dans la réponse et la vérification ne pourrait jamais correspondre.
:::

Changer de mode ne réécrit pas les lignes existantes : une page adopte
l'enregistrement du nouveau mode à la prochaine vérification de son domaine, et
le tableau de bord affiche l'enregistrement du mode actuellement configuré.

## HTTPS {#https}

### Intégré au serveur (recommandé) {#in-server-recommended}

Définissez `SP_ACME_ENABLED=true` et `SP_ACME_EMAIL=...` et le serveur termine
le TLS lui-même :

- Il écoute sur `:80` (défi ACME HTTP-01, et une redirection `308` vers https
  pour tout le reste) et `:443` (TLS).
- Les certificats sont obtenus **à la demande**, lors de la première poignée de
  main TLS pour un nom d'hôte, et renouvelés automatiquement.
- Un nom d'hôte n'est transmis à l'autorité que s'il s'agit d'un des hôtes
  propres à l'installation *ou* d'un domaine personnalisé vérifié, activé et
  public. Les noms d'hôtes inconnus et non vérifiés sont refusés avant tout
  trafic vers l'autorité, ce qui bloque le squattage de certificats et protège
  la limite de taux d'échecs de validation de Let's Encrypt.
- Les certificats, clés privées et le compte ACME vivent dans la base de
  données (`tls_storage`), si bien que chaque réplica les partage et qu'un
  redémarrage ne réémet jamais.
- Le nom d'hôte propre à votre installation obtient aussi un certificat, si
  bien qu'un auto-hébergeur n'a besoin d'aucun reverse proxy.

Le tableau de bord affiche l'état du certificat par domaine à côté du domaine :
**HTTPS en attente** (rien n'a été émis), **HTTPS actif**, ou **HTTPS en
échec** (la raison figure dans le journal du serveur, indexée par domaine).

Prérequis :

- Le processus doit pouvoir lier `:80` et `:443` — exécutez-le avec la
  capacité, en tant que root, ou remappez les ports avec
  `SP_ACME_LISTEN_HTTP` / `SP_ACME_LISTEN_HTTPS` et redirigez vers eux.
- Le trafic des domaines personnalisés doit atteindre le processus sans que le
  TLS soit **déjà** terminé par autre chose. Derrière un ingress Kubernetes qui
  termine le TLS uniquement pour les noms d'hôtes connus, utilisez du SNI
  passthrough ou un LoadBalancer/NodePort dédié pour la cible du `CNAME`.

### Derrière un passthrough TLS : protocole PROXY {#behind-a-tls-passthrough-proxy-protocol}

Un passthrough TLS est opaque par nature : le proxy devant (un routeur TCP
Traefik ``HostSNI(`*`)``, un frontend HAProxy `mode tcp`, un NLB…) ne voit
jamais le HTTP, donc il n'y a pas de `X-Forwarded-For` et chaque requête
semblerait venir de l'adresse du proxy elle-même. La limitation de débit par IP
et la journalisation des abus se réduisent silencieusement à « tout vient d'une
seule IP ».

Définissez `SP_ACME_PROXY_PROTOCOL=true` et les deux listeners ACME lisent un
préambule de protocole PROXY (v1 ou v2) avant la charge utile — sur le listener
TLS il est consommé *avant* la poignée de main, si bien que rien d'autre dans
la chaîne ne change et que les handlers voient le vrai client. Configurez le
proxy pour l'envoyer (dans Traefik, un service TCP avec
`proxyProtocol: {version: 2}`).

`SP_ACME_PROXY_PROTOCOL_TRUSTED_CIDRS` est la moitié qui compte pour la
sécurité. Le préambule n'est pas authentifié — quiconque peut ouvrir une
connexion TCP peut en préfixer un — il n'est donc honoré que depuis les
sources que vous listez (plages CIDR ou IP nues, séparées par des virgules ;
pour Kubernetes, les CIDR de pods/nœuds depuis lesquels le proxy se connecte) :

- **Source de confiance** : l'en-tête est utilisé lorsqu'il est présent, et une
  connexion *sans* en-tête reste acceptée. Les sondes de santé (kubelet,
  contrôles intra-cluster) n'envoient pas de préambule et doivent continuer de
  fonctionner.
- **Toute autre source** : la connexion est servie normalement, mais son
  en-tête est ignoré — l'adresse réelle du pair est ce que voient le limiteur
  de débit et les journaux. Un client se connectant directement ne peut jamais
  forger une IP arbitraire.
- **Liste vide** : le démarrage échoue. Faire confiance à tout le monde par
  défaut serait un trou d'usurpation d'IP, donc cela échoue fermé plutôt que de
  deviner. Des entrées non analysables font aussi échouer le démarrage au lieu
  d'être silencieusement ignorées.

Les deux listeners sont enveloppés, pas seulement celui du TLS : le listener
simple porte le défi HTTP-01 et la redirection vers https, et son IP cliente
alimente le même limiteur de débit.

### Alternative : un proxy TLS externe {#alternative-an-external-tls-proxy}

L'ACME intégré au serveur est optionnel et totalement indépendant du parcours
par proxy externe, qui reste pris en charge et inchangé. SolidPing expose un
petit contrat que votre edge peut utiliser pour décider s'il doit obtenir un
certificat pour un nom d'hôte entrant :

```
GET /api/v1/public/custom-domains/allowed?domain=status.yourcompany.com
  → 204  the domain is a verified, enabled, public custom domain
  → 404  otherwise
```

#### Caddy `on_demand_tls` {#caddy-on_demand_tls}

[Caddy](https://caddyserver.com/) peut obtenir des certificats à la demande,
conditionnés par cet endpoint, si bien qu'il n'émet des certificats que pour
les domaines réellement servis par SolidPing :

```caddyfile
{
  on_demand_tls {
    ask http://solidping:4000/api/v1/public/custom-domains/allowed
  }
}

# Your own hosts, terminated normally.
solidping.example.com {
  reverse_proxy solidping:4000
}

# Any other host: obtain a cert on demand (gated by `ask`) and proxy through.
https:// {
  tls {
    on_demand
  }
  reverse_proxy solidping:4000
}
```

Laissez `SP_ACME_ENABLED` non défini (`false`) dans cette configuration pour
que le serveur n'essaie pas aussi de lier `:80`/`:443`.

#### Certificats wildcard ou manuels {#wildcard-or-manual-certificates}

Si vous possédez une seule zone parente, placez un **certificat wildcard**
(`*.yourcompany.com`) ou un certificat géré manuellement sur votre reverse
proxy et omettez entièrement l'émission à la demande.

#### cert-manager / Kubernetes {#cert-manager--kubernetes}

Terminez à l'edge en utilisant le même endpoint `allowed` — un sidecar Caddy
avec `on_demand_tls`, ou cert-manager conditionné sur l'endpoint.

## Vérification et protection contre le détournement {#verification--takeover-protection}

Après la première vérification réussie, une tâche en arrière-plan relance la
vérification du `CNAME` toutes les 6 heures et fait progresser le domaine à
travers quatre états :

| État       | Servi ?  | Signification |
| ---        | ---      | --- |
| **En attente** | non  | Configuré, jamais vérifié. Seule une action explicite **Vérifier** le fait progresser. |
| **Actif**  | oui      | Vérifié et sain. |
| **Grâce**  | **oui**  | Les revérifications ont échoué 3 fois de suite (~18 heures). La page continue d'être servie ; le tableau de bord affiche un avertissement *Échec de la revérification DNS* avec le dernier diagnostic. |
| **Rétrogradé** | non  | Les revérifications ont échoué 12 fois de suite (~3 jours). Le service s'arrête, le renouvellement du certificat s'arrête, et l'endpoint `allowed` répond `404`. |

L'état de grâce existe parce que les deux choses qu'un compteur confondait
auterfois ne sont pas les mêmes : un accroc DNS est courant et temporaire, un
domaine libéré ou transféré est rare et permanent. Réagir au premier comme s'il
s'agissait du second mettait des pages de statut hors ligne pendant des heures
de difficultés de résolution.

**Le rétablissement est automatique.** Dès que le `CNAME` se résout à nouveau
correctement, un domaine rétrogradé est repromu après **3 vérifications
consécutives réussies** — pour autant que SolidPing détienne encore un
certificat non expiré pour lui. Vous pouvez toujours passer l'attente en
cliquant sur **Vérifier**. Un domaine qui n'a *jamais* été vérifié n'est jamais
promu automatiquement : la première vérification est toujours une action
explicite.

**Une rétrogradation définitive vous notifie.** Elle écrit un événement
`statuspage.custom_domain.demoted` dans le fil d'activité de l'organisation et
envoie un e-mail à chaque propriétaire et administrateur, afin qu'une page de
statut noire ne soit pas découverte par vos clients pendant une panne. L'entrée
en *grâce* est délibérément silencieuse — la page est toujours servie.

**Un domaine qui n'est plus servi échoue de façon lisible, pas au niveau TLS.**
Si SolidPing détient toujours un certificat valide pour le nom d'hôte, la
poignée de main se termine et le visiteur reçoit une simple page « page de
statut indisponible » (`503`) nommant l'hôte. Elle ne renvoie jamais un
interstitiel de sécurité du navigateur, et elle ne sert jamais le tableau de
bord opérateur sur un nom d'hôte que vous ne contrôlez plus. Un nom d'hôte pour
lequel SolidPing ne détient aucun certificat reste refusé carrément à la
poignée de main — ce refus est ce qui protège la limite de taux d'échecs de
validation de Let's Encrypt contre un balayage SNI hostile.

Effacer ou modifier un domaine personnalisé supprime son certificat et sa clé
privée de `tls_storage`, si bien qu'aucune clé vivante ne subsiste pour un nom
d'hôte que quelqu'un d'autre pourrait désormais contrôler.

La décision de service est mémoïsée pendant 30 secondes, si bien qu'un domaine
que vous retirez peut encore être servi jusqu'à ce délai. Seules les réponses
*positives* sont mises en cache : un domaine que vous venez de vérifier commence
à être servi dès la requête suivante.

La colonne du domaine personnalisé est **globalement unique** parmi les pages
vivantes, si bien que deux organisations ne peuvent jamais détenir le même nom
d'hôte simultanément ; une tentative conflictuelle est rejetée avec un
`409 Conflict`.

## Configuration {#configuration}

| Réglage                              | Variable d'environnement                                                 | Défaut             | Description                                                                        |
| ------------------------------------ | ------------------------------------------------------------------------ | ------------------ | ---------------------------------------------------------------------------------- |
| `server.custom_domain_cname_target`  | `SP_CUSTOM_DOMAIN_CNAME_TARGET` / `SP_SERVER_CUSTOM_DOMAIN_CNAME_TARGET` | hôte de `base_url` | Le nom d'hôte vers lequel les clients pointent leur `CNAME` (affiché dans l'enregistrement DNS). |
| `server.custom_domain_cname_mode`    | `SP_CUSTOM_DOMAIN_CNAME_MODE` / `SP_SERVER_CUSTOM_DOMAIN_CNAME_MODE`     | `shared`           | `shared` ou `token` — voir [Modes de vérification](#verification-modes).           |
| `acme.enabled`                       | `SP_ACME_ENABLED`                                                        | `false`            | Interrupteur principal du TLS intégré. Désactivé = aucun listener supplémentaire et aucun trafic vers l'autorité. |
| `acme.email`                         | `SP_ACME_EMAIL`                                                          | *(aucune)*         | Adresse de contact du compte ACME. **Requise** lorsque `acme.enabled` est vrai.    |
| `acme.ca_url`                        | `SP_ACME_CA_URL`                                                         | Let's Encrypt prod | URL du répertoire ACME. Pointez-la vers le répertoire de staging LE pendant les tests. |
| `acme.listen_http`                   | `SP_ACME_LISTEN_HTTP`                                                    | `:80`              | Listener du défi HTTP-01 ; redirige tout le reste vers https avec un `308`.        |
| `acme.listen_https`                  | `SP_ACME_LISTEN_HTTPS`                                                   | `:443`             | Listener TLS. Les requêtes suivent le routage normal, si bien que les hôtes personnalisés se comportent de même. |
| `acme.proxy_protocol`                | `SP_ACME_PROXY_PROTOCOL`                                                 | `false`            | Lit un préambule de protocole PROXY (v1/v2) sur **les deux** listeners ACME — voir [Derrière un passthrough TLS](#behind-a-tls-passthrough-proxy-protocol). |
| `acme.proxy_protocol_trusted_cidrs`  | `SP_ACME_PROXY_PROTOCOL_TRUSTED_CIDRS`                                   | *(aucune)*         | Plages CIDR ou IP séparées par des virgules dont l'en-tête PROXY est honoré. **Requis** lorsque `acme.proxy_protocol` est vrai — une liste vide fait échouer le démarrage. |
| `acme.fallback_upstream_https`       | `SP_ACME_FALLBACK_UPSTREAM_HTTPS`                                        | *(aucune)*         | `host:port` d'une seconde instance à qui confier les connexions TLS à SNI inconnu, non terminées. Vide = les refuser ici, comme avant. |
| `acme.fallback_upstream_http`        | `SP_ACME_FALLBACK_UPSTREAM_HTTP`                                         | *(aucune)*         | Même saut suivant pour le `:80` en clair, afin que l'amont puisse résoudre ses propres défis HTTP-01. |
| `acme.fallback_upstream_proxy_protocol` | `SP_ACME_FALLBACK_UPSTREAM_PROXY_PROTOCOL`                            | `true`             | Préfixe les connexions transférées d'un en-tête PROXY v2 portant le client d'origine. |

### Chaîner une seconde instance {#chaining-a-second-instance}

Certains edges (un catch-all Traefik `HostSNI(*)`, par exemple) ne peuvent
transférer les noms d'hôtes inconnus qu'à UN seul backend. Définir
`acme.fallback_upstream_https` et `acme.fallback_upstream_http` permet à ce
backend de transmettre ce qu'il ne sert pas : le nom d'hôte est lu depuis le
ClientHello TLS (ou l'en-tête `Host`) *sous* toute terminaison TLS, et une
connexion pour un domaine que cette instance ne possède pas est épissée vers le
saut suivant avec chaque octet rejoué, si bien que cette instance accomplit sa
propre poignée de main avec son propre certificat. Le saut suivant devrait
faire confiance à celui-ci pour le protocole PROXY (`acme.proxy_protocol` +
`acme.proxy_protocol_trusted_cidrs`) afin qu'il voie toujours le vrai client.
Un saut suivant injoignable ferme la connexion — un domaine transféré n'est
jamais servi ici.

## Droits acquis {#entitlements}

Les domaines personnalisés sont conditionnés par le droit `maxCustomDomains`.
Les installations auto-hébergées sont illimitées par défaut ; les offres
gérées (SaaS) fixent un plafond par offre. Tenter d'ajouter un domaine au-delà
du plafond renvoie une erreur de quota avec un lien vers la page d'utilisation
de votre offre.
