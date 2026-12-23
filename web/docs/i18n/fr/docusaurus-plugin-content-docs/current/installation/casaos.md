---
sidebar_position: 7
title: CasaOS / ZimaOS
---

# Installation CasaOS / ZimaOS

[CasaOS](https://www.casaos.io/) et [ZimaOS](https://www.zimaspace.com/zimaos) sont
des systèmes d'exploitation pour serveur domestique construits autour d'un magasin
d'applications en un clic. SolidPing publie des images `linux/amd64`, `linux/arm64` et
`linux/riscv64`, donc il tourne sur le Raspberry Pi et le matériel NAS ARM que la
plupart des boîtiers CasaOS/ZimaOS utilisent, ainsi qu'en x86.

Pour les contrôles navigateur, utilisez plutôt l'image
`ghcr.io/fclairamb/solidping:latest-chrome` (voir [Docker](./docker.md#browser-checks)).

## Depuis le magasin {#from-the-store}

Une fois la [fiche amont](https://github.com/IceWhaleTech/CasaOS-AppStore) fusionnée,
recherchez **SolidPing** dans le magasin d'applications CasaOS et cliquez sur
Install. CasaOS crée et possède pour vous le répertoire de données de
l'application.

## Installer une application personnalisée {#install-a-customized-app}

Jusqu'à ce que la fiche du magasin soit fusionnée — ou si vous voulez modifier un
réglage avant d'installer — utilisez l'écran **Install a customized app** de CasaOS
et collez ce fichier compose :

```yaml
name: solidping
services:
  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    container_name: solidping
    network_mode: bridge
    restart: unless-stopped
    # Runs as root: CasaOS creates /DATA/AppData/<id>/... as root before the
    # container starts, and the image itself has no shell to `chown` it with.
    # The image stays `nonroot` otherwise — this is compose-only.
    user: "0:0"
    cap_add:
      - NET_RAW
    ports:
      - target: 4000
        published: "4000"
        protocol: tcp
    volumes:
      - type: bind
        source: /DATA/AppData/solidping/data
        target: /data
    healthcheck:
      test: ["CMD", "/app/solidping", "healthcheck"]
      interval: 30s
      timeout: 5s
      retries: 3
```

Adaptez `/DATA/AppData/solidping/data` à l'endroit où CasaOS met les données des
applications sur votre installation (la version du magasin substitue `$AppID`
automatiquement ; un compose tapé à la main a besoin d'un vrai chemin). Le fichier
complet dont ceci est généré se trouve à
[`deploy/casaos/solidping/docker-compose.yml`](https://github.com/solidping/solidping/blob/main/deploy/casaos/solidping/docker-compose.yml)
dans le dépôt SolidPing, à côté de l'icône et des captures d'écran utilisées dans la
fiche du magasin.

## Première connexion {#first-login}

Une fois en marche, ouvrez l'application depuis le tableau de bord CasaOS (ou
directement `http://<your-nas>:4000`).

**Première connexion :**
- E-mail : `admin@solidping.io`
- Mot de passe : généré au premier démarrage et affiché une seule fois dans les logs.
  Dans le tableau de bord CasaOS, ouvrez les logs de l'application (ou lancez
  `docker logs solidping 2>&1 | grep "First login"` sur le NAS)
  et cherchez la ligne commençant par `First login`.

Pour choisir vous-même le premier mot de passe, ou pour en retrouver un perdu,
définissez `SP_ADMIN_PASSWORD` et redémarrez. Voir
[Mot de passe du premier admin](/configuration/authentication#password-of-the-first-admin).

Mot de passe déjà changé, puis perdu ? Depuis la v0.78, lancez `docker exec solidping /app/solidping admin reset-password` sur le NAS : voir
[Réinitialiser un mot de passe en ligne de commande](/configuration/authentication#resetting-a-password-from-the-command-line).

:::warning La première connexion impose un nouveau mot de passe
Le premier mot de passe ne vous achète qu'exactement une
connexion. SolidPing vous amène sur un écran « définir un nouveau mot de passe » et
le compte ne peut rien faire d'autre tant que vous ne l'avez pas complété.
:::
