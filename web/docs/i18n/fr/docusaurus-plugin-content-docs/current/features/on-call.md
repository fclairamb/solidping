---
sidebar_position: 5
title: Astreinte et escalade
---

# Astreinte et escalade

SolidPing peut router les incidents vers la bonne personne au bon moment grâce aux **plannings d'astreinte** et aux **politiques d'escalade**. Ensemble, ils répondent à deux questions : *qui est responsable en ce moment ?* et *que se passe-t-il si cette personne ne répond pas ?*

## Plannings d'astreinte {#on-call-schedules}

Un planning définit une rotation d'utilisateurs qui se relaient dans l'astreinte.

| Paramètre | Description |
|---------|-------------|
| Nom / Slug | Identité du planning |
| Fuseau horaire | Fuseau horaire local utilisé pour les calculs de relève (compatible avec l'heure d'été) |
| Type de rotation | `daily` ou `weekly` |
| Heure de relève | Heure de la journée à laquelle la rotation est relevée (`HH:MM`) |
| Jour de relève | Jour de la semaine pour les rotations hebdomadaires |
| Début à | Point d'ancrage de la première relève |
| Roster | Liste ordonnée des utilisateurs de la rotation |

À tout instant, le planning désigne exactement un utilisateur d'astreinte en parcourant la rotation depuis le point d'ancrage initial.

### Remplacements {#overrides}

Besoin que quelqu'un couvre une vacation ? Ajoutez un **remplacement** borné dans le temps qui remplace temporairement l'utilisateur planifié entre une heure de début et une heure de fin, avec une raison facultative. Les remplacements ont priorité sur la rotation normale. L'ajout ou la suppression d'un remplacement est consigné dans le [journal d'audit](./audit-log.md), avec l'identité de la personne qui a effectué le changement.

### Flux iCal {#ical-feed}

Chaque planning peut publier un **flux iCal** privé, afin que les vacations d'astreinte apparaissent dans Google Calendar, Apple Calendar ou Outlook. Le jeton du flux peut être activé, désactivé ou régénéré à tout moment.

## Politiques d'escalade {#escalation-policies}

Une politique d'escalade est une liste ordonnée d'**étapes**. Lorsqu'un incident se déclenche, la politique parcourt les étapes, en attendant entre chacune, jusqu'à ce que l'incident soit reconnu ou que la politique arrive à son terme.

### Étapes et cibles {#steps-and-targets}

Chaque étape attend un délai configurable, puis notifie une ou plusieurs **cibles** en parallèle. Une cible peut être :

| Type de cible | Notifie |
|-------------|----------|
| `user` | Un utilisateur spécifique |
| `schedule` | La personne actuellement d'astreinte pour un planning d'astreinte |
| `connection` | Une connexion de notification (canal Slack, webhook, etc.) |
| `all_admins` | Tous les administrateurs de l'organisation |

### Répétitions {#repeats}

Une politique peut **répéter** l'ensemble de sa séquence un nombre configurable de fois, avec un délai entre les répétitions — utile pour un comportement du type « continuer à paguer jusqu'à ce que quelqu'un prenne en charge ».

### Vérifier que vos politiques atteignent quelqu'un {#check-that-your-policies-reach-someone}

Une politique peut sembler complète et n'appeler personne : une étape qui cible un planning où il n'y a personne, un utilisateur parti, une intégration désactivée. Le rapport de [couverture de la supervision](./monitoring-coverage.md), dans **Organisation > Conformité**, liste les checks qui n'alertent personne, les trous de chaque politique et les membres qu'aucune politique n'atteint.

## Comment tout s'articule {#how-it-fits-together}

```mermaid
flowchart TD
    Created["Incident created"] --> S1["Escalation step 1<br/>notify on-call user (via schedule)"]
    S1 -->|wait, no ack| S2["Escalation step 2<br/>notify backup user + Slack channel"]
    S2 -->|wait, no ack| S3["Escalation step 3<br/>notify all admins"]
    S3 -.->|repeat?| S1
```

Reconnaître l'incident arrête l'escalade. Voir [Incidents](/features/incidents#acknowledge-snooze-resolve) pour l'accusation de réception, la mise en veille et la résolution.
