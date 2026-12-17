---
sidebar_position: 5.5
title: App stores et plateformes en un clic
---

# App stores et plateformes en un clic

SolidPing est référencé dans les catalogues d'applications de plusieurs systèmes NAS,
distributions de serveurs domestiques et panneaux d'auto-hébergement. Chaque référencement exécute
la même image publiée (`ghcr.io/fclairamb/solidping`, également miroir sous `fclairamb/solidping`
sur Docker Hub) avec SQLite sur un volume persistant, donc ce que dit le
[guide Docker](./docker.md) à propos de la configuration, des mises à niveau et des contrôles
navigateur s'applique à tous.

La première connexion est `admin@solidping.io`. Sauf si le référencement vous demande un mot de
passe administrateur, il est aléatoire et affiché une seule fois dans le journal du conteneur, sur
la ligne `First login` : ouvrez les logs de l'application dans votre plateforme pour le lire. Il
vous sera demandé de le changer : vous le saisissez une seule fois, pour vous connecter, et l'écran
suivant ne demande plus que le nouveau mot de passe.

| Plateforme | Où le trouver |
|---|---|
| TrueNAS Community Edition | **Apps > Discover Apps**, recherchez **SolidPing** (train community) |
| Unraid | onglet **Apps** (Community Applications), recherchez **SolidPing** |
| TrueCharts (TrueNAS, tout Kubernetes) | chart `solidping` sur le train stable |
| Dokploy | **Templates**, recherchez **SolidPing** |
| Easypanel | **Templates**, recherchez **SolidPing** |
| openmediavault | **Services > Compose > Files > Add from example**, choisissez **solidping** |
| Portainer | ajoutez l'URL des [templates Lissy93](https://github.com/Lissy93/portainer-templates) sous **Settings > App Templates**, puis recherchez **SolidPing** |
| Home Assistant OS / Supervised | **Settings > Add-ons > Add-on Store**, menu **Repositories**, ajoutez `https://github.com/fclairamb/hassio-addons`, puis installez **SolidPing** ([dépôt](https://github.com/fclairamb/hassio-addons)) |
| DietPi | `dietpi-software`, section **System stats**, sélectionnez **SolidPing** |
| Kubernetes | chart Helm à `oci://ghcr.io/fclairamb/charts/solidping`, voir [Kubernetes](./kubernetes.md) |

Les plateformes sans référencement pour le moment ont leur propre guide :
[Coolify](./coolify.md), [CasaOS / ZimaOS](./casaos.md), [YunoHost](./yunohost.md),
[Railway](./railway.md), [DigitalOcean](./digitalocean.md) et
[Fly.io](./fly-io.md). Sur toute autre plateforme qui exécute une image Docker ou un fichier
compose, suivez [Docker](./docker.md) ou [Docker Compose](./docker-compose.md).

## Permissions {#permissions}

Les contrôles ICMP ont besoin de la capacité `NET_RAW`. Si une plateforme la retire, les contrôles
ping échouent pendant que les autres types de contrôles continuent de fonctionner : ajoutez
`NET_RAW` dans les paramètres de l'application.

L'image s'exécute sous un utilisateur sans privilège. Les plateformes qui créent le répertoire de
données en root avant le démarrage du conteneur (CasaOS, Railway) ont besoin que le conteneur
s'exécute en root, ce que leurs guides expliquent.
