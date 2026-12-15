---
sidebar_position: 8
title: YunoHost
---

# Installation YunoHost

[YunoHost](https://yunohost.org/) est une distribution d'auto-hébergement qui installe des applications depuis
son propre catalogue, sous forme de paquets natifs plutôt que d'images Docker. SolidPing est un unique
binaire Go statique avec un stockage SQLite, si bien qu'il correspond à ce modèle : le paquet télécharge le
binaire de la version, l'exécute sous systemd, et place nginx devant lui.

:::info Soumission au catalogue en cours
Le paquet [`solidping_ynh`](https://github.com/fclairamb/solidping_ynh) est écrit et
son ajout au catalogue YunoHost est en cours de revue
([YunoHost/apps#3767](https://github.com/YunoHost/apps/pull/3767)). Tant qu'il n'est pas fusionné,
installez-le depuis son dépôt :

```bash
sudo yunohost app install https://github.com/fclairamb/solidping_ynh
```
:::

## Installer depuis le catalogue {#install-from-the-catalog}

```bash
yunohost app install solidping
```

L'installateur demande un domaine, l'e-mail du compte administrateur SolidPing et son premier
mot de passe, puis met en place le binaire, un utilisateur système dédié, un service systemd et la
configuration nginx. Les données (la base SQLite et `config.env`) se trouvent dans
`/home/yunohost.app/solidping` et sont incluses dans les sauvegardes YunoHost.

## SolidPing exige un domaine complet {#solidping-needs-a-full-domain}

SolidPing sert le tableau de bord, les pages de statut, la documentation et l'API à des préfixes
fixes (`/d`, `/s`, `/docs`, `/api`). Il n'y a aucun réglage de base-path, si bien qu'il ne peut pas être installé
sous un sous-chemin : `example.org/solidping` ne fonctionne pas. Donnez-lui un domaine ou un sous-domaine
qui lui soit propre, par exemple `status.example.org`, et ajoutez ce domaine dans YunoHost avant
d'installer.

L'application apporte aussi ses propres comptes. Elle n'utilise ni l'annuaire LDAP de YunoHost ni la
connexion SSO — vous vous connectez avec un compte SolidPing, et les pages de statut publiques sous `/s`
restent joignables sans aucune connexion.

## Première connexion {#first-login}

Ouvrez `https://<your-domain>/` une fois l'installation terminée.

Connectez-vous avec l'e-mail administrateur et le mot de passe donnés à l'installateur.

Mot de passe perdu avant la première connexion ? Modifiez `SP_ADMIN_PASSWORD` dans
`/home/yunohost.app/solidping/config.env` puis exécutez `sudo systemctl restart solidping`. Voir
[Mot de passe du premier admin](/configuration/authentication#password-of-the-first-admin).

:::warning La première connexion impose un nouveau mot de passe
Le premier mot de passe ne vous achète qu'exactement une
connexion. SolidPing vous amène sur un écran « set a new password » et le compte ne peut rien
faire d'autre tant que vous ne l'avez pas complété.
:::

## Limitations {#limitations}

- **Les contrôles navigateur ne sont pas disponibles.** Les [contrôles navigateur](../features/check-types.md#browser)
  pilotent un Chrome headless via CDP, et le paquet n'installe aucun navigateur. Tout le reste
  — HTTP, TCP, DNS, ICMP, SSH, certificats TLS et le reste — fonctionne.
- **Pas d'installation en sous-chemin.** Domaine complet uniquement, pour la raison ci-dessus.

Les contrôles ICMP fonctionnent : l'unité systemd accorde au service `CAP_NET_RAW`, si bien que les pings sont
envoyés depuis le serveur YunoHost lui-même sans configuration supplémentaire.

## Alertes e-mail {#email-alerts}

Les e-mails d'alerte partent via le serveur SMTP que vous configurez dans SolidPing. Sur un serveur
YunoHost, le relais Postfix local sur `127.0.0.1:25` est généralement la bonne réponse — voir le
bloc `email` dans la [référence de configuration](../configuration/index.md).
