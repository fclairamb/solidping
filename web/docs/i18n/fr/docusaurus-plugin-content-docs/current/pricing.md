---
sidebar_position: 8
title: Philosophie de tarification
description: Chaque fonctionnalité d'un SolidPing auto-hébergé est gratuite. Les organisations de plus de 30 utilisateurs sont invitées à acheter une licence.
---

# Philosophie de tarification

SolidPing est open source sous [AGPL-3.0](https://github.com/fclairamb/solidping/blob/main/LICENSE). Cette page explique ce qui est gratuit, ce pour quoi nous demandons aux grandes équipes de payer, et pourquoi.

## La version courte {#the-short-version}

- **Chaque fonctionnalité est gratuite sur un SolidPing auto-hébergé.** Il n'y a pas d'« édition entreprise » ni de fonctionnalité réservée à un forfait payant : SSO, SAML, LDAP, emplacements privés, pages de statut, astreinte et white-labeling sont tous dans le même binaire.
- **Il n'y a aucune limite sur ce que vous surveillez.** Contrôles, fréquence des contrôles, agents, pages de statut et domaines personnalisés sont illimités.
- **Une organisation de plus de 30 utilisateurs est invitée à acheter une licence**, à 100 € par mois.

## Pourquoi pas de verrouillage de fonctionnalités {#why-no-feature-gating}

Verrouiller des fonctionnalités derrière des forfaits rapporte plus d'argent, et rend le produit pire. Le SSO gardé pour le forfait supérieur est l'exemple habituel : la sécurité devient un luxe. Chaque fonctionnalité verrouillée est aussi une fonctionnalité que la plupart des utilisateurs n'essayent jamais, ne signalent jamais de bugs et n'améliorent jamais.

Nous préférons un seul produit que tout le monde exécute en entier.

## Pourquoi les utilisateurs, et pas les contrôles {#why-users-and-not-checks}

Un projet a toujours besoin de revenus pour durer. La question est de savoir qui doit les fournir. Notre réponse : les organisations qui utilisent SolidPing intensivement.

L'usage intensif est plus facile à définir par les personnes que par les contrôles :

- **Une limite de contrôles vous pousse à surveiller moins.** C'est l'inverse de ce qu'un outil de surveillance doit encourager. Ajoutez un contrôle pour tout ce qui vous importe.
- **Le nombre d'utilisateurs suit la taille de l'organisation.** Une équipe de 5 personnes et une entreprise de 200 personnes qui se connectent ne retirent pas la même valeur de SolidPing, et n'ont pas les mêmes moyens.

La plupart des équipes n'atteignent jamais 30 utilisateurs, et ne paient jamais rien. C'est l'intention.

## Comment fonctionne la limite {#how-the-limit-works}

Une organisation auto-hébergée démarre avec une limite de 30 membres. Le compte couvre chaque membre de l'organisation, quel que soit son mode d'arrivée (SSO, invitation, email). Vous le voyez dans le tableau de bord, sur la page **Usage** de votre organisation.

La limite est un marqueur, pas un verrou. Un admin d'organisation peut l'augmenter à tout moment avec la [CLI `sp`](./cli.md) :

```bash
sp --url https://solidping.example.com auth login
sp --url https://solidping.example.com entitlements get --usage
sp --url https://solidping.example.com entitlements patch --max-users 100
```

Il n'y a ni clé de licence ni appel à la maison. Si votre organisation dépasse 30 utilisateurs, nous vous faisons confiance pour acheter une licence. SolidPing est un logiciel AGPL : rien de technique ne vous empêche de retirer la limite, et nous préférons le dire franchement.

## Acheter une licence {#buying-a-license}

Ouvrez une conversation dans [GitHub Discussions](https://github.com/fclairamb/solidping/discussions) et nous reviendrons vers vous. Une licence est le moyen de financer le projet dont vous dépendez, et l'endroit pour demander une facture, un contact support ou des conditions commerciales.

## Et le service hébergé {#what-about-the-hosted-service}

Le SolidPing hébergé tourne sur une infrastructure que nous payons, si bien que ses forfaits portent des quotas (contrôles, débit de contrôles, sièges, volume SMS et voix) qu'une instance auto-hébergée n'a pas. Le principe ci-dessus s'applique au logiciel que vous exécutez vous-même.
