---
sidebar_position: 8
title: YunoHost
---

# Installation YunoHost

[YunoHost](https://yunohost.org/) est une distribution d'auto-hébergement qui installe des applications depuis
son propre catalogue, sous forme de paquets natifs plutôt que d'images Docker. SolidPing est un unique
binaire Go statique avec un stockage SQLite, si bien qu'il correspond à ce modèle : le paquet télécharge le
binaire de la version, l'exécute sous systemd, et place nginx devant lui.

:::info Pas encore au catalogue
Le paquet `solidping_ynh` est encore en cours d'écriture. Une fois qu'il est publié au catalogue YunoHost,
la commande ci-dessous fonctionne telle quelle. D'ici là, installez SolidPing sur un serveur YunoHost
de la même manière que sur toute autre machine Debian — voir
[Binaire Linux](./linux.md), qui couvre l'unité systemd et le reverse proxy nginx.
:::

## Installer depuis le catalogue {#install-from-the-catalog}

```bash
yunohost app install solidping
```

L'installateur demande un domaine, puis met en place le binaire, un utilisateur système dédié, un
service systemd, la configuration nginx et un certificat Let's Encrypt.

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

**Première connexion :**
- E-mail : `admin@solidping.io`
- Mot de passe : généré au premier démarrage et affiché une fois dans les logs. Exécutez `sudo journalctl -u solidping | grep "First login"` sur le serveur
  et cherchez la ligne commençant par `First login`.

Pour choisir vous-même le premier mot de passe, ou pour en récupérer un perdu, définissez
`SP_ADMIN_PASSWORD` et redémarrez. Voir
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
