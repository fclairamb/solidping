---
sidebar_position: 22
title: Appareils embarqués (TCP/UDP)
---

# Appareils embarqués : heartbeats en push sur TCP ou UDP

Les contrôles heartbeat sont la primitive passive « cette chose est vivante » de SolidPing,
mais jusqu'ici la seule façon d'en atteindre un était HTTPS. Cela exclut exactement les
émetteurs auxquels la sémantique du heartbeat convient le mieux :

- TLS coûte des dizaines de kilooctets de RAM, un magasin de CA et une horloge correcte pour
  la validation des certificats — souvent indisponibles sur un ESP8266 ou un microcontrôleur
  de classe STM32.
- L'encapsulation HTTP est de la pure surcharge pour un message dont tout le sens tient en
  un bit.
- Un capteur sur batterie veut **un seul datagramme envoyé et oublié**, pas une poignée de
  main de connexion.

Les transports de push embarqués sont deux minuscules auditeurs qui acceptent une ligne
délimitée par retour à la ligne par beat et alimentent le **même** ingest que le point de
terminaison HTTPS — mêmes lignes de résultats, mêmes incidents, même récupération. Il n'y a
pas de nouveau type de contrôle : un contrôle heartbeat existant gagne simplement deux portes
supplémentaires.

:::info Désactivé par défaut
Les deux auditeurs sont désactivés tant qu'un opérateur ne les active pas, et l'exposition de
leurs ports est une décision de déploiement (un `Service` Kubernetes, une règle de
répartiteur de charge, un pare-feu). Voir [Activer les auditeurs](#enabling-the-listeners).
:::

## Le protocole filaire {#the-wire-protocol}

Une ligne par beat, toujours débogable avec `netcat`. Les champs sont séparés par exactement
un espace ; une série d'espaces est rejetée.

### SP1 — token en clair {#sp1--plaintext-token}

```
SP1 <org>/<check-identifier> <token> [annotation]\n
```

```bash
# TCP
printf 'SP1 acme/sensor-1 <TOKEN>\n' | nc beats.example.com 4001

# UDP — fire and forget
printf 'SP1 acme/sensor-1 <TOKEN>' | nc -u -w1 beats.example.com 4001
```

`<check-identifier>` est le slug ou l'UID du contrôle, exactement comme dans l'URL de ping
HTTPS. Le token est celui montré sur la page de détail du contrôle.

### SP2 — signé par HMAC, aucun secret sur le fil {#sp2--hmac-signed-no-secret-on-the-wire}

```
SP2 <org>/<check-identifier> <ts> <ctr> [annotation] <mac>\n
```

- **`ts`** — secondes unix de l'horloge de l'appareil, ou `0` quand l'appareil n'a pas
  d'horloge.
- **`ctr`** — un compteur strictement croissant (voir
  [la recette du compteur](#the-counter-recipe)).
- **`mac`** — HMAC-SHA256 avec la clé du token du contrôle, calculé sur la ligne exacte
  **jusqu'à mais sans inclure l'espace final ni le MAC lui-même**, tronqué à 16 octets et
  encodé en hexadécimal.

Le MAC est toujours le dernier token séparé par des espaces. C'est ce qui met l'annotation
dans la signature : tout ce qui se trouve entre le compteur et le MAC est couvert, si bien
qu'une annotation sur un beat signé ne peut pas être falsifiée en vol.

Un datagramme SP2 nu fait environ 80 octets.

```
signed bytes:  SP2 acme/sensor-1 1754640000 4294967297 started volts=3.71
sent line:     SP2 acme/sensor-1 1754640000 4294967297 started volts=3.71 <mac>
```

La vérification se fait dans cet ordre :

1. Résoudre le contrôle, recalculer le MAC avec son token, comparer en temps constant.
2. Si `ts != 0`, exiger qu'il soit à ±5 minutes de l'heure du serveur (configurable).
3. Exiger que `ctr` soit **strictement supérieur** au dernier compteur accepté pour ce
   contrôle, puis persister la nouvelle valeur.

L'étape 3 est la protection contre le rejeu : un vieux datagramme échoue, et même le
datagramme le plus récent ne peut pas être envoyé deux fois. L'étape 2 n'existe que pour
borner les dégâts si l'état du compteur du serveur venait à être perdu — une sauvegarde
restaurée, par exemple.

### La recette du compteur {#the-counter-recipe}

`ctr` est un compteur, pas un nonce, précisément pour qu'un appareil n'ait besoin ni de RNG
ni de quasi aucune usure de flash. Persistez un compteur de démarrage (une écriture flash
par démarrage) et envoyez :

```c
ctr = ((uint64_t)boot_count << 32) | seconds_since_boot;
```

C'est monotone entre les redémarrages, ne coûte aucune écriture flash en régime établi, et
survit à une coupure de courant. Les compteurs au-dessus de 2^63−1 sont rejetés.

### Un sketch Arduino / ESP minimal {#a-minimal-arduino--esp-sketch}

Avant de flasher, remplacez les quatre espaces réservés ci-dessous — `ORG`, `CHECK`,
`TOKEN` et `HOST`/`PORT` — par les valeurs du panneau **Embedded
devices (TCP/UDP)** propre au contrôle, sur sa page de détail : le slug de l'org et
l'identifiant du contrôle, le token de ping montré là, et l'hôte/port de l'auditeur (TCP ou
UDP) que vous avez activé.

```cpp
// Requires an HMAC-SHA256 implementation — mbedTLS ships with the ESP32 core,
// and a self-contained one is about 200 lines. Nothing like a TLS stack.
#include <WiFiUdp.h>
#include <mbedtls/md.h>

const char *ORG   = "acme";
const char *CHECK = "sensor-1";
const char *TOKEN = "…";               // from the check detail page
const char *HOST  = "beats.example.com";
const uint16_t PORT = 4001;

uint64_t bootCount;                     // restored from flash at boot

void sendBeat(float volts) {
  char line[192];
  uint64_t ctr = (bootCount << 32) | (millis() / 1000);

  // ts = 0: this device has no clock. Perfectly fine — the counter is what
  // stops replays.
  int n = snprintf(line, sizeof(line), "SP2 %s/%s 0 %llu volts=%.2f",
                   ORG, CHECK, (unsigned long long)ctr, volts);

  uint8_t mac[32];
  mbedtls_md_context_t ctx;
  mbedtls_md_init(&ctx);
  mbedtls_md_setup(&ctx, mbedtls_md_info_from_type(MBEDTLS_MD_SHA256), 1);
  mbedtls_md_hmac_starts(&ctx, (const uint8_t *)TOKEN, strlen(TOKEN));
  mbedtls_md_hmac_update(&ctx, (const uint8_t *)line, n);
  mbedtls_md_hmac_finish(&ctx, mac);
  mbedtls_md_free(&ctx);

  n += snprintf(line + n, sizeof(line) - n, " ");
  for (int i = 0; i < 16; i++) {          // truncate to 16 bytes, hex-encode
    n += snprintf(line + n, sizeof(line) - n, "%02x", mac[i]);
  }

  WiFiUDP udp;
  udp.beginPacket(HOST, PORT);
  udp.write((const uint8_t *)line, n);
  udp.endPacket();
}
```

## Annotations : envoyer des données avec le beat {#annotations-send-data-with-the-beat}

Les deux formes de message acceptent une annotation facultative après la cible — un mot de
statut, puis des champs `clé=valeur` :

```
started volts=3.71 rssi=-67 fw=1.4.2
```

- Le **mot de statut** est un token nu sans `=`. Il est stocké aujourd'hui comme annotation
  opaque ; `started`, `ok` et `fail` sont réservés pour que le micrologiciel puisse adopter
  ce vocabulaire dès maintenant, mais aucun ne change encore le statut du contrôle. La valeur
  immédiate est la visibilité des redémarrages : un appareil qui bat `started` toutes les dix
  minutes est dans une boucle de crash, ce qu'un heartbeat nu ne peut pas distinguer d'un
  appareil sain.
- **Les valeurs numériques deviennent des métriques** — séries temporelles de premier rang
  sur la page du contrôle, agrégées selon les conventions habituelles des
  [suffixes d'agrégation](./observability.md) (un nom nu fait une moyenne ; `_max`, `_min`,
  `_sum`, `_cnt` et leurs semblables choisissent un autre type d'agrégation). Volts de
  batterie, RSSI et température dans un seul datagramme UDP.
- **Les valeurs non numériques** sont stockées dans la sortie du résultat à côté du mot de
  statut.

Limites par beat : au plus 10 paires, clés `[a-z0-9_]` jusqu'à 32 caractères, valeurs
jusqu'à 64 octets sans espaces (pas de guillemets), et 128 octets pour toute l'annotation.

:::tip Une annotation ne fait jamais échouer un beat
L'analyse est au mieux de l'effort. Si l'annotation ne correspond pas à la grammaire, elle
est stockée comme texte brut et **le beat compte quand même**. Une faute de frappe dans un
nom de clé ne doit jamais faire paraître mort un appareil sain.
:::

L'ingest HTTPS accepte la même grammaire, via `?annotation=…` ou une clé `"annotation"` dans
le corps JSON, si bien que le champ signifie une seule chose sur les trois transports.

## Ce que fait chaque transport {#what-each-transport-does}

### UDP {#udp}

Un datagramme porte exactement une ligne. En cas de succès, le serveur répond facultativement
`OK\n` (3 octets) — la même réponse que TCP — et jamais plus d'octets qu'il n'en a reçus,
si bien que l'auditeur ne peut jamais servir de vecteur d'amplification.

**En cas d'échec, il ne répond rien du tout.** Une ligne malformée, une organisation
inconnue, un contrôle inconnu, un mauvais token, un MAC erroné, un compteur rejoué et une
source limitée en débit sont tous un silence identique à l'octet près. C'est délibéré :
toute distinction serait un oracle gratuit qui dirait à un attaquant non authentifié quels
contrôles existent et quand un token deviné approche.

### TCP {#tcp}

Le flux est délimité par des retours à la ligne et chaque ligne est un beat indépendant,
répondu `OK\n`. Un appareil peut envoyer un beat et fermer, ou garder la connexion ouverte et
continuer à battre dessus — une poignée de main au total, et l'alvéole NAT reste chaude, ce
qui compte beaucoup en cellulaire.

Une ligne invalide ferme la connexion sans réponse.

:::warning Une connexion ouverte n'est pas un heartbeat
Seule une **ligne** acceptée marque le contrôle vivant. Un appareil suspendu qui garde un
socket ouvert n'est jamais lu comme en service. Après toute déconnexion, reconnectez-vous
avec un backoff jitteré.
:::

Gardes-fous : un timeout d'inactivité (10 minutes par défaut), une longueur de ligne
bornée (512 octets), un plafond de connexions, et **deux budgets de débit indépendants** :

- un budget **par IP source**, partagé par toutes les connexions d'une même adresse ;
- un budget **par connexion**, appliqué à chaque socket individuellement.

Ils ne sont pas redondants. Le budget par source borne ce qu'une source réseau coûte au
serveur, mais chaque appareil derrière un même NAT le partage — si bien que sans le plafond
par connexion, un seul appareil coincé dans une boucle de réessai drainerait le budget dont
dépendent ses voisins bien élevés. Une connexion qui dépasse son propre budget est fermée
plutôt que bridée : le protocole n'a aucun moyen de dire « ralentissez », et un client qui
bat bien au-dessus de la période de son contrôle est mal configuré. Reconnectez-vous avec un
backoff jitteré.

## Exiger des beats signés {#requiring-signed-beats}

Chaque contrôle heartbeat possède une option `require_hmac`, désactivée par défaut :

| `require_hmac` | SP1 (en clair) | SP2 (signé) | HTTPS |
|---|---|---|---|
| `false` (défaut) | accepté | accepté | accepté |
| `true` | **rejeté** | accepté | accepté |

Activez-la depuis la page de détail du contrôle, ou via l'API :

```bash
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"config":{"require_hmac":true}}' \
  'https://solidping.example.com/api/v1/orgs/acme/checks/sensor-1'
```

:::danger Tournez le token quand vous l'activez
Un contrôle qui a déjà accepté du SP1 a mis son token en clair sur le fil, où n'importe quel
auditeur passif aurait pu le prendre — et ce même token est la clé de signature SP2. Activer
`require_hmac` sans rotation laisse un attaquant qui a déjà capturé le token capable de
fabriquer des beats signés parfaitement valides. Utilisez **Regenerate** sur la page de
détail du contrôle immédiatement après.
:::

## La sécurité, dite franchement {#security-stated-plainly}

- **SP1 envoie le token en clair, et un beat capturé peut être rejoué pour masquer une vraie
  panne.** C'est exactement ce que `require_hmac` existe pour fermer. Traitez SP1 comme un
  mode de démarrage sur un réseau de confiance.
- **SP2 authentifie le message, pas le transport.** Un attaquant peut toujours laisser
  tomber des datagrammes — UDP ne garantit de toute façon rien. Le HMAC protège contre la
  fausse vivacité forgée, pas contre la censure. Un appareil brouillé paraît hors service,
  ce qui est le résultat correct.
- **Les adresses sources UDP sont usurpables.** SolidPing enregistre l'adresse source à des
  fins d'investigation et l'utilise comme clé de compartiment de limitation de débit ; elle
  n'est jamais traitée comme une identité.
- **Rien sur ces ports n'est un oracle.** Les échecs sont silencieux sur UDP et ferment la
  connexion sur TCP, et ni l'un ni l'autre ne nomme jamais de raison.

## Activer les auditeurs {#enabling-the-listeners}

| Réglage | Variable d'environnement | Défaut |
|---|---|---|
| `heartbeat.tcp_listen` | `SP_HEARTBEAT_TCP_LISTEN` | *(désactivé)* |
| `heartbeat.udp_listen` | `SP_HEARTBEAT_UDP_LISTEN` | *(désactivé)* |
| `heartbeat.timestamp_window` | `SP_HEARTBEAT_TIMESTAMP_WINDOW` | `5m` |
| `heartbeat.idle_timeout` | `SP_HEARTBEAT_IDLE_TIMEOUT` | `10m` |
| `heartbeat.rate_per_minute` | `SP_HEARTBEAT_RATE_PER_MINUTE` | `120` |
| `heartbeat.rate_burst` | `SP_HEARTBEAT_RATE_BURST` | `60` |
| `heartbeat.conn_rate_per_minute` | `SP_HEARTBEAT_CONN_RATE_PER_MINUTE` | `60` |
| `heartbeat.conn_rate_burst` | `SP_HEARTBEAT_CONN_RATE_BURST` | `10` |
| `heartbeat.max_source_ips` | `SP_HEARTBEAT_MAX_SOURCE_IPS` | `10000` |
| `heartbeat.max_connections` | `SP_HEARTBEAT_MAX_CONNECTIONS` | `512` |
| `heartbeat.udp_reply_ok` | `SP_HEARTBEAT_UDP_REPLY_OK` | `true` |

`rate_per_minute` / `rate_burst` sont le budget par IP source sur les deux auditeurs ;
`conn_rate_per_minute` / `conn_rate_burst` sont le budget par connexion sur TCP. Mettre l'un
des débits à `0` désactive ce garde-fou, ce qui n'est jamais justifié que sur un réseau fermé.

```bash
SP_HEARTBEAT_TCP_LISTEN=:4001
SP_HEARTBEAT_UDP_LISTEN=:4001
```

**Port 4001, le même numéro en TCP et en UDP** — un seul numéro à documenter, une seule
règle de pare-feu, adjacent au 4000 de l'application elle-même. La version du protocole
voyage dans le préfixe de ligne `SP1`/`SP2`, jamais dans le port, si bien qu'un port sert
toute forme de message future. Un port nu (`4001`) ou un `true` simple se normalisent tous
deux en `:4001`.

Une fois un auditeur actif, la page de détail du contrôle montre des one-liners `nc`
prêts à l'emploi pour ce contrôle à côté de son URL HTTPS.

### Kubernetes {#kubernetes}

Activer le réglage lie le port à l'intérieur du pod ; l'atteindre depuis l'extérieur reste à
la charge de votre `Service` et de votre répartiteur de charge. SolidPing n'automatise pas
cela.

```yaml
ports:
  - name: beats-tcp
    port: 4001
    targetPort: 4001
    protocol: TCP
  - name: beats-udp
    port: 4001
    targetPort: 4001
    protocol: UDP
```

Notez que beaucoup de répartiteurs de charge cloud gèrent TCP et UDP sur des ressources
séparées, et que certains ne transfèrent pas du tout l'UDP.

### Métriques {#metrics}

Les deux auditeurs exportent `solidping_heartbeat_push_beats_total`, étiqueté par `transport`
(`tcp`/`udp`) et `outcome` (`accepted`, `rejected`, `malformed`, `rate_limited`, `error`),
plus `solidping_heartbeat_push_connections_total` pour les acceptations et refus TCP. Seul
`error` signifie une panne serveur — tout le reste est du trafic normal sur un port public.
