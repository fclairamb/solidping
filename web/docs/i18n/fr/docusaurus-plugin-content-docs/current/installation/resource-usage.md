---
sidebar_position: 11
title: Utilisation des ressources
---

# Utilisation des ressources

Combien de mémoire SolidPing exige, mesuré sur l'image publiée. Les chiffres ci-dessous viennent de l'outil de benchmark livré dans le dépôt, si bien que vous pouvez les rejouer sur votre propre matériel.

## Résumé {#summary}

Avec 100 contrôles HTTP s'exécutant toutes les 10 secondes, le conteneur SolidPing détient environ **45 Mio** de mémoire que le noyau ne peut pas récupérer, et environ **67 Mio** lorsque les pages du binaire mappées en mémoire sont comptées. Une instance inactive utilise la même quantité, à 1 Mio près.

Le démarrage coûte plus que le régime permanent. L'usage le plus élevé que le conteneur ait enregistré depuis le boot se situait entre 205 et 250 Mio, cache de pages inclus, et le processus se stabilise aux chiffres ci-dessus dans les 5 minutes de chauffe. Prévoyez pour le pic, pas seulement pour le régime permanent.

## Mesures {#measurements}

Version 0.64.0, image `ghcr.io/fclairamb/solidping:0.64.0`, mesurée le 2026-12-04.

| Scénario | Mémoire non récupérable, médiane (max) | Proportional set size, médiane | Pic d'usage du conteneur, médiane (max) |
|---|---:|---:|---:|
| Inactif, aucun contrôle | 43,9 Mio (45,0) | 65,4 Mio | 205,1 Mio (209,8) |
| 100 contrôles HTTP toutes les 10 s | 44,7 Mio (46,2) | 67,4 Mio | 214,0 Mio (227,4) |
| 1 000 contrôles HTTP toutes les 10 s | 44,0 Mio (44,9) | 66,8 Mio | 233,6 Mio (250,5) |

Signification des colonnes :

- La **mémoire non récupérable** est la mémoire anonyme et noyau imputée au conteneur (cgroup v2). C'est ce qui compte contre une limite mémoire et ce que regarde le tueur OOM.
- Le **proportional set size** ajoute les pages fichier du binaire actuellement mappées. C'est le chiffre le plus proche de ce que montre `docker stats` ou `top` pour une instance stabilisée.
- Le **pic d'usage du conteneur** est la valeur la plus haute que le cgroup ait enregistrée depuis le boot (`memory.peak`). Il inclut le heap de démarrage et le cache de pages, que le noyau récupère sous pression.

L'écart entre des exécutions du même scénario était d'au plus 1,3 Mio sur le chiffre non récupérable, si bien que les trois scénarios ne se distinguent pas entre eux sur cette colonne.

## Comment cela a été mesuré {#how-it-was-measured}

- Un conteneur portant tous les rôles (API, workers de contrôles, ordonnanceur de tâches) avec la base de données SQLite intégrée. Les chiffres valent pour l'installation entière ; avec PostgreSQL, la mémoire propre de la base s'ajoute.
- Limites du conteneur : 1 CPU et 1 Gio de mémoire, sur un hôte Docker linux/arm64.
- Chaque scénario a été exécuté 3 fois depuis un conteneur neuf : 5 minutes de chauffe, puis un échantillon toutes les 5 secondes pendant 5 minutes.
- Les contrôles sont des contrôles HTTP contre le propre endpoint de santé de l'instance. Une période de 10 secondes est plus courte que ce que la plupart des installations utilisent (60 secondes est courant), donc c'est une charge plus lourde qu'à l'accoutumée.
- Pour le scénario à 100 contrôles, les résultats ont été relus pendant une exécution : chacun des 100 contrôles a produit un résultat dans chaque fenêtre de 12 secondes, tous avec le statut `up`. La même vérification n'a pas été faite pour 1 000 contrôles sur un seul CPU, donc lisez cette ligne comme la mémoire avec 1 000 contrôles configurés.

## Exécuter avec une petite limite mémoire {#running-with-a-small-memory-limit}

Le scénario à 100 contrôles a aussi été exécuté une fois avec le conteneur limité à 128 Mio (`--memory=128m`). Il a tenu les 5 minutes du test sans être tué, avec 43,0 Mio de mémoire non récupérable à la médiane. C'est une seule exécution, assez pour dire que cela fonctionne, pas assez pour le recommander comme réglage.

## Ce qui n'est pas couvert {#what-is-not-covered}

- **Les contrôles navigateur.** Ils exigent un Chrome headless, qui utilise bien plus de mémoire que SolidPing lui-même et s'exécute hors de cette image.
- **PostgreSQL.** Sa mémoire dépend de sa propre configuration.
- **La rétention longue et les grandes organisations.** Les exécutions durent 10 minutes et partent d'une base de données vide.
- **Les autres architectures.** Les exécutions ont été faites sur arm64.

## Le reproduire {#reproduce-it}

Depuis un clone du dépôt, avec Go et Docker installés :

```bash
cd server && go build -o ../bin/membench ./cmd/membench && cd ..
./bin/membench -mode docker \
  -image ghcr.io/fclairamb/solidping:0.64.0 \
  -scenarios idle-all-sqlite,checks-100,checks-1000 \
  -label my-run
```

Le rapport est écrit dans `bench-results/` en Markdown et JSON. `wiki/runbooks/memory-profiling.md` dans le dépôt décrit chaque métrique et les autres scénarios.
