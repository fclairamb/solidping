---
sidebar_position: 19
title: Diagnostics traceroute
---

# Diagnostics traceroute

Quand un contrôle tombe parce que sa cible n'a pas pu être **rejointe**, SolidPing
exécute un traceroute de type MTR depuis le lieu de sondage et attache le résultat à
l'incident. La table des sauts se trouve sur la page de l'incident à côté du reste
des preuves : numéro de saut, hôte, perte de paquets et temps de réponse moyen, avec
le mode de sondage et la région d'où il a été exécuté indiqués.

L'objectif est de répondre à la question qu'une chaîne d'erreur ne peut pas : *où*
sur le chemin cela a-t-il cassé.

## Ce qui déclenche une capture {#what-triggers-a-capture}

Une trace est prise **uniquement à la transition vers down** — la sonde qui ouvre
(ou rouvre) l'incident — et **uniquement pour les échecs de joignabilité réseau** :

| Échec | Tracé |
|---|---|
| Délai de connexion dépassé (pas de SYN-ACK, pas de refus) | oui |
| Connexion refusée | oui |
| Timeout ICMP ou destination injoignable | oui |
| Poignée de main TLS bloquée après l'établissement de la connexion | oui |
| HTTP 4xx/5xx | **non** |
| Assertion mot-clé / corps non satisfaite | **non** |
| Certificat expiré, auto-signé, ou pour le mauvais nom | **non** |
| Nom DNS qui ne se résout pas | **non** |

La seconde moitié de ce tableau n'est pas un oubli. Dans chacun de ces cas, la cible
**a répondu** — le chemin est démontrablement bon, et une liste de sauts serait du
bruit sur la page de l'incident. Un nom qui ne se résout pas n'a aucune adresse à
tracée du tout ; les diagnostics de résolution sont une fonctionnalité séparée.

Deux autres conséquences à connaître :

- **Un contrôle qui oscille produit une trace par indisponibilité, pas une par sonde
  défaillante.** Un contrôle de 30 secondes défaillant toute la journée ouvre un
  incident et obtient une capture, pas 2 880.
- **Une sonde passant par un [tunnel](./tunnels.md) n'est jamais tracée.**
  L'échec s'est produit de l'autre côté du bastion, donc une trace depuis le worker
  décrirait une route que le paquet n'a jamais empruntée.

## Activer et désactiver {#turning-it-on-and-off}

Le défaut est **activé**. Il y a deux leviers, et la réponse propre au contrôle
l'emporte :

- **Par contrôle** — *Advanced → Traceroute on network failure* : `Inherit
  organization default`, `Always capture`, ou `Never capture`.
- **Par organisation** — *Organization → Settings → Network path diagnostics*.
  C'est vers quoi `Inherit` se résout.

Les auto-hébergeurs ont un troisième interrupteur, à l'échelle du déploiement :

| Variable | Défaut | Description |
|---|---|---|
| `SP_CHECKERS_TRACEROUTE_ENABLED` | `true` | Interrupteur général. Désactive la fonctionnalité partout ; il ne l'active jamais pour un contrôle qui s'en est retiré. |
| `SP_CHECKERS_TRACEROUTE_ROUNDS` | `3` | Sondes envoyées par saut. Plus de tours signifie de meilleures figures de perte et une capture plus longue. |
| `SP_CHECKERS_TRACEROUTE_HOPS` | `30` | TTL maximum. |
| `SP_CHECKERS_TRACEROUTE_BUDGET` | `15s` | Plafond strict pour une capture, DNS inverse compris. |
| `SP_CHECKERS_TRACEROUTE_LIMIT` | `10` | Traces démarrées par minute **par organisation**. |

La limite par organisation est le garde-fou contre les pannes massives. Quand un
seul opérateur en amont tombe, chaque contrôle derrière lui ouvre un incident dans la
même minute ; sans plafond, ce serait un balayage de 15 secondes par contrôle, tous
rapportant le même saut cassé et tous se disputant la sortie dont la surveillance
elle-même a besoin.

## Cela ne retarde jamais rien {#it-never-delays-anything}

Le résultat défaillant est écrit et l'incident est ouvert **d'abord**. La trace
démarre ensuite, sur son propre goroutine, avec le budget de temps strict ci-dessus,
et s'attache quand elle se termine. Une trace qui échoue — pas de privilège, pas de
route, budget épuisé, stockage indisponible — ne vous coûte que la capture, rien
d'autre. L'incident, la notification et la page de statut sont identiques dans tous
les cas.

## Modes de sondage, et ce que chacun peut voir {#probe-modes-and-what-each-one-can-see}

Le traceroute doit envoyer des paquets avec un TTL abaissé et lire les réponses ICMP
qui reviennent. Ce qu'un hôte est autorisé à faire dépend de ses privilèges, donc
SolidPing le découvre en *ouvrant réellement les sockets* — pas en inspectant l'uid
ni en devinant depuis le runtime du conteneur, deux méthodes qui se trompent
suffisamment souvent pour compter.

La sonde s'exécute **une fois par processus, la première fois qu'une trace est
nécessaire**, et la réponse est mise en cache pour la durée de vie de ce processus.
Deux conséquences pratiques : rien n'est tenté au démarrage, donc un déploiement qui
ne trace jamais n'ouvre jamais un socket ; et **un privilège accordé à un processus
en cours d'exécution n'est pas détecté avant son redémarrage** — après un `setcap`
ou un changement de `sysctl`, redémarrez SolidPing (ou l'agent) avant d'espérer que
le mode change.

**Le mode est enregistré dans chaque capture et étiqueté dans l'interface**, car les
trois voient des choses réellement différentes.

| Mode | Requiert | Voit |
|---|---|---|
| **ICMP (privilégié)** | `root` ou `CAP_NET_RAW` | Chaque routeur qui répond TTL-exceeded, avec perte et RTT par saut. |
| **ICMP (non privilégié)** | Un socket de datagramme ICMP — le défaut sur macOS ; sur Linux le gid du processus doit être dans `net.ipv4.ping_group_range` | Les mêmes sauts que l'ICMP privilégié. |
| **TCP (joignabilité uniquement)** | Rien | **Aucune adresse de saut intermédiaire du tout** — seulement jusqu'où le SYN est allé, et donc à combien de sauts se trouve la cible. |

### Pourquoi le mode TCP ne peut pas vous montrer les sauts {#why-the-tcp-mode-cannot-show-you-hops}

Un simple `connect()` donne à votre programme un numéro d'erreur, pas l'adresse du
routeur qui l'a produit. Récupérer cette adresse exige `IP_RECVERR`, qui est propre à
Linux. Donc en mode TCP une colonne d'adresse vide signifie *« nous n'aurions pas pu
entendre les routeurs même s'ils avaient répondu »* — **pas** *« les routeurs sont
restés silencieux »*. Ces deux cas se ressemblent dans une table de sauts et
signifient des choses opposées, c'est pourquoi la page de l'incident le dit
explicitement chaque fois qu'une capture provient de ce mode. Ne lisez pas une table
en mode TCP comme un chemin cassé.

La compensation est réelle, cependant : le mode TCP sonde le **port cible propre** du
contrôle, donc il traverse les mêmes pare-feux que le contrôle. Un chemin qui laisse
passer l'ICMP et bloque 443 semble parfait dans les deux autres modes et cassé dans
celui-ci — et celui-ci a raison.

:::note Le traceroute UDP classique n'est pas une des options
Le `traceroute` familier qui envoie des datagrammes UDP vers des ports hauts a
quand même besoin d'un socket brut pour *lire* les réponses ICMP, donc ce n'est pas
un mode non privilégié. Le palier non privilégié qui existe réellement est le socket
de datagramme ICMP ci-dessus.
:::

## Accorder le privilège (auto-hébergé) {#granting-the-privilege-self-hosted}

Si vos incidents affichent *TCP (reachability only)* et que vous voulez de vraies
listes de sauts, donnez au processus SolidPing l'un des éléments suivants.

**Docker / Docker Compose**

```yaml
services:
  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    cap_add:
      - NET_RAW
```

**Kubernetes**

```yaml
securityContext:
  capabilities:
    add: ["NET_RAW"]
```

**Un binaire simple sur Linux**

```bash
sudo setcap cap_net_raw+ep /usr/local/bin/solidping
```

**Alternative non privilégiée sur Linux** — autorisez le socket de datagramme ICMP
plutôt que d'accorder un socket brut. C'est la plus petite des deux permissions :

```bash
# Allow every group (0 through 2147483647) to open ICMP datagram sockets.
sudo sysctl -w net.ipv4.ping_group_range="0 2147483647"
```

Restreignez la plage au gid sous lequel tourne SolidPing si vous préférez ne pas
l'ouvrir à tout le monde. Sur macOS ce socket est déjà disponible aux processus non
privilégiés, donc une machine de développement n'a généralement besoin de rien.

**Rien n'est requis.** Sans aucun privilège, la fonctionnalité continue de
fonctionner en mode TCP, et un contrôle sans port sur lequel retomber (un contrôle
`icmp` sur un hôte qui ne peut pas ouvrir de socket ICMP) obtient simplement aucune
capture. SolidPing ne fait jamais échouer un contrôle, un incident ou un worker à
cause d'une permission de socket.

## Localisations distribuées et privées {#distributed-and-private-locations}

Un contrôle qui s'exécute sur une [localisation privée](./private-locations.md) est
tracé **par cet agent**, pas par le serveur. C'est tout l'intérêt : l'agent se trouve
à l'intérieur du réseau dont le chemin a échoué, et une trace depuis le serveur
SolidPing décrirait une route complètement différente. L'agent exécute le balayage et
téléverse le résultat par le même endpoint d'attachments signé qu'il utilise pour les
captures d'écran.

Si la connexion de l'agent a chuté entre-temps, la capture est simplement perdue — le
serveur ne substituera pas une trace depuis son propre point d'observation, car cette
trace serait fausse avec assurance.

La région affichée dans la table de sauts est estampillée par le **serveur**, à
partir de la fiche d'enrôlement de l'agent, pas à partir de quoi que ce soit que
l'agent met dans la capture. Un agent ne peut pas faire autorité sur l'endroit où il
a tourné, et « quel point d'observation a produit ce chemin ? » est la première
chose que vous devez savoir quand deux localisations sont en désaccord.

Les privilèges sont propres à chaque agent : un agent dans un conteneur sans
`NET_RAW` retombe sur le mode TCP exactement comme le ferait le serveur, et ses
captures sont étiquetées en conséquence.

## Lire la capture {#reading-the-capture}

- **La perte sur un saut intermédiaire n'est généralement pas le problème.** Beaucoup
  de routeurs dépriorisent ou limitent le débit de l'ICMP qu'ils génèrent pour les
  TTL expirés tout en transmettant parfaitement le trafic. Une perte qui commence à
  un saut et *se poursuit jusqu'à la cible* est le schéma intéressant ; une perte à
  un seul saut avec des sauts propres après lui est presque toujours le routeur qui
  se montre poli avec l'ICMP.
- **Le dernier saut qui a répondu est l'endroit où le chemin cesse de fonctionner**,
  quand la trace n'a jamais atteint la cible.
- **Un saut montrant plusieurs adresses** est un chemin réparti (ECMP) ; des sondes
  différentes ont emprunté des routeurs différents. C'est normal.
- **`truncated`** signifie que le budget de temps est épuisé. Ce qui est affiché est
  réel, mais ce n'est pas le chemin entier.

Le JSON brut est téléchargeable depuis la page de l'incident si vous voulez comparer
deux captures ou alimenter un autre outil avec l'une d'elles.
