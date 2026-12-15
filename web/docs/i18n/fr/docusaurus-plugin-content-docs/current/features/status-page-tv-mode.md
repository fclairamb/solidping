---
sidebar_position: 21
title: Mode TV (wallboards)
---

# Mode TV

Un foyer très courant pour une page de statut est un téléviseur sur le mur d'un bureau : un
écran que personne ne touche, et que quiconque lève les yeux peut lire depuis l'autre bout de la pièce.
La [page de statut](status-pages.md) ordinaire n'est pas cela. C'est un document
écrit pour un lecteur à 40 cm — sections, lignes par ressource, graphiques de temps de
réponse, une barre de défilement — et à quatre mètres rien de tout cela n'est lisible.

**Le mode TV** est la même page de statut rendue pour cette distance. Ajoutez `/tv` à
n'importe quelle URL de page de statut :

```
https://status.acme.com/tv                       # a custom domain
https://solidping.example.com/s/acme/tv    # the org's default page
https://solidping.example.com/s/acme/main/tv
```

Il n'y a rien à configurer. Le mode TV est un mode d'affichage d'une page que vous avez déjà
construite : la même curation, le même branding, les mêmes seuils de disponibilité,
les mêmes données. Ce n'est pas un second endroit pour décider quels contrôles comptent — la
page de statut est déjà cette décision.

Le tableau de bord vous donne l'URL directement : ouvrez la page de statut sous
**Status Pages**, et la carte **TV mode** porte un bouton de copie.

## Ce qu'il affiche {#what-it-shows}

Un unique viewport non défilant, de haut en bas :

- **L'état ambiant.** Tout l'arrière-plan est teinté par le rollup de la page :
  vert opérationnel, orange dégradé, rouge en panne, bleu pour une fenêtre de maintenance
  planifiée, gris quand rien n'est connu. La teinte est toujours accompagnée d'une icône
  et de l'état écrit en toutes lettres — environ un homme sur douze ne peut pas
  distinguer ce vert de ce rouge, donc la couleur n'est jamais le seul signal.
- **Le chiffre de disponibilité**, en grand, sur la propre fenêtre d'historique de la page (« 30-day
  uptime »). Montré seulement lorsque la page publie de la disponibilité, chargé
  après le reste du tableau, et rafraîchi toutes les cinq minutes.
- **Jours depuis le dernier incident**, depuis l'historique public des incidents de la page.
  Masqué tant qu'un incident est ouvert, parce que « 42 days since the last incident »
  à côté d'une panne en cours est une contradiction sur un mur.
- **Incidents actifs** : titre, sévérité, composants affectés, et une durée
  en direct (« ongoing for 1h 12m »). Plus de deux actifs à la fois sont cyclés
  toutes les dix secondes plutôt que rétrécis — trois cartes illisibles transmettent moins
  qu'une seule lisible.
- **Les trois derniers incidents résolus**, avec le temps que chacun a pris.
- **Un pied de page** avec le nom de la page, une pulsation en direct, et l'heure du dernier
  rafraîchissement réussi.

Rien sur le tableau n'est interactif, et le curseur de la souris se cache après quelques
secondes d'immobilité.

### Les incidents apparaissent avant le reste de la page {#incidents-appear-before-the-rest-of-the-page}

Le tableau n'attend pas que toute la page soit chargée. L'historique des incidents est la
plus rapide de ses lectures et celle dont la pièce a réellement besoin, aussi se peint-il
d'abord : l'état, les incidents ouverts, la bande des résolus et « days since » sont à l'écran
tandis que la page elle-même — son nom, ses compteurs de statut, les contrôles en échec
nommés — arrive encore. Sur une grande page, c'est la différence entre un mur qui
montre une panne en moins d'une seconde et un qui montre « Loading » pendant sept.

### Une fenêtre de maintenance est bleue, jamais rouge {#a-maintenance-window-is-blue-never-red}

Une fenêtre planifiée peint le tableau en bleu, pas en rouge, même si des contrôles échouent
dedans. Un mur de rouge à 03:00 pendant une migration planifiée est ainsi que la pièce apprend à
ignorer l'écran.

### Un incident publié s'affiche toujours {#a-published-incident-always-shows}

Un incident que vous avez publié à la main escalade le tableau même quand toutes les sondes
sont vertes — `critical` au rouge, `major` et `minor` au moins à l'orange. Vous
l'avez publié parce que vous savez quelque chose que les contrôles ignorent, et un tableau qui
aurait continué d'affirmer « all systems operational » au-dessus d'un incident critique ouvert serait
pire que pas de tableau du tout.

## Quand les données cessent d'arriver {#when-the-data-stops-arriving}

Le tableau fait trois lectures, sur deux cadences :

| Lecture | Ce qu'elle porte | Rafraîchie |
|---|---|---|
| Historique des incidents | Les incidents ouverts, la bande des résolus, « days since » | Toutes les 30 s, toutes les 15 s tant que quelque chose cloche |
| La page | Son nom, le rollup, les compteurs de statut, les statuts par contrôle | Toutes les 30 s, toutes les 15 s tant que quelque chose cloche |
| Le résumé de la page | Le chiffre de disponibilité, et rien d'autre | Toutes les 5 minutes |

Le chiffre de disponibilité est sur sa propre cadence lente parce qu'il ne peut pas assez bouger en
cinq minutes pour que quiconque dans la pièce le remarque : c'est une moyenne sur 7 ou 90 jours.
Un résumé lent ou en échec n'affecte jamais le reste du tableau — il signifie seulement
qu'aucun chiffre n'est montré.

Après 90 secondes sans rafraîchissement de page réussi — trois polls manqués — tout
**le tableau passe au gris** et dit « no update received since HH:MM ».

Cela compte plus qu'il n'y paraît. Un écran vert figé pendant une panne est
pire qu'un éteint : la pièce le lit comme un réassurance. Le tableau se rétablit de
lui-même dès qu'un rafraîchissement réussit.

## Le chiffre de disponibilité, précisément {#the-uptime-number-precisely}

Le grand pourcentage est la **moyenne arithmétique des pourcentages de disponibilité
par ressource** montrés sur la page ordinaire, sur la période d'historique configurée de
cette page (24 h, 7 j, 30 j ou 90 j).

Deux détails découlent de cette définition :

- **Les ressources sans données sont exclues**, non comptées à 0 % ou 100 %. Un
  contrôle qui n'a jamais rapporté n'est pas une panne, et ce n'est pas une disponibilité
  parfaite non plus. Si rien sur la page n'a de données, aucun chiffre n'est montré du tout.
- **C'est la moyenne, pas une union pondérée dans le temps** de chaque sonde. Une union
  (« toute ressource down signifie que la page est down ») est plus stricte et, à bien des
  égards, plus proche de la façon dont un client vit une panne, mais elle ne peut pas être réconciliée
  avec les lignes de la page sans expliquer la pondération des sondes. La moyenne est un chiffre qu'un
  lecteur peut vérifier : le pourcentage de chaque composant est listé sur la page, et
  leur moyenne est une arithmétique que tout le monde peut faire de tête.

Le même chiffre est disponible pour les scripts sur le payload de la page et son résumé,
comme `overallAvailabilityPct`.

## Pages non publiques : jetons kiosque {#non-public-pages-kiosk-tokens}

Une page publique n'a besoin de rien — son URL TV fonctionne telle quelle.

Une [page protégée par mot de passe ou privée](status-pages.md#private-and-password-protected-pages)
ne peut pas être ouverte par un écran non supervisé. Le déblocage par mot de passe dure 12 heures,
si bien que quelqu'un devrait le retaper sur le téléviseur chaque matin ; une page
privée répond 404 sur toute URL publique par conception.

Un **jeton kiosque** est la réponse : un secret longue durée et révocable par page qui
accorde **la vue en lecture seule de cette seule page**. Il contourne la demande de mot de passe et
transforme une page privée en page non listée — pour cet écran uniquement.

Générez-en un depuis la carte **TV mode** de la page de statut, puis utilisez l'URL qu'il
vous donne :

```
https://status.acme.com/tv?kiosk=<token>
```

L'écran lit le jeton une fois, le garde en mémoire, et le retire de la
barre d'adresse, si bien que le secret ne reste pas lisible sur un mur pendant des mois.

### Ce qu'un jeton kiosque fait et ne fait pas {#what-a-kiosk-token-does-and-does-not-do}

| Il peut | Il ne peut pas |
|---|---|
| Rendre le tableau TV pour sa propre page | Ouvrir toute autre page |
| Lire le JSON public de cette page, son résumé et son historique d'incidents | Changer quoi que ce soit |
| Fonctionner indéfiniment, sans supervision | Atteindre le tableau de bord ou l'API |

Autres propriétés à connaître :

- **Le jeton est montré une fois**, à la création. Seul un haché est stocké, donc il
  n'y a rien à révéler plus tard — si vous le perdez, régénérez.
- **Régénérer le remplace.** L'écran utilisant encore l'ancienne URL cesse de fonctionner
  immédiatement. C'est le mécanisme de révocation, et c'est pourquoi le tableau de bord
  demande confirmation avant de le faire.
- **Un jeton invalide ou révoqué se comporte exactement comme aucun jeton** — une page à mot de passe répond toujours 401, une page privée répond toujours 404. Il n'y a
  pas de réponse « bad token », parce qu'une telle réponse confirmerait qu'une page privée
  existe, ce que `private` sert précisément à empêcher.
- **Désactiver la page l'emporte sur le jeton.** Une page désactivée est 404 pour tout le
  monde, wallboards inclus : éteindre une page est ainsi que vous coupez un écran.
- **Les réponses authentifiées par kiosque sont `private, no-store`**, comme celles
  débloquées par mot de passe, si bien qu'aucun cache partagé ne les conserve.
- Le jeton débloque le mode TV et le JSON que le tableau lit. Il ne débloque délibérément pas la route de la page ordinaire — `/{org}/{page}?kiosk=…` montre toujours la demande de mot de passe.

## Un wallboard que personne ne maintient {#a-wallboard-nobody-maintains}

Le mode TV réutilise la curation de la page, ce qui signifie qu'il hérite aussi de ses angles
morts : un contrôle que personne n'a attaché est un service que le tableau affirme
silencieusement aller bien.

La combinaison qui retire cela est une page **privée**, une section réglée sur **tous les
contrôles** ([sections dynamiques](status-pages.md#dynamic-sections)), et un jeton
kiosque sur le téléviseur. Chaque contrôle que l'équipe crée apparaît à l'écran dès
qu'il existe, sans rien à retenir et rien à configurer par service.

« Tous les contrôles » est la bonne règle ici précisément *parce que* la page est privée —
il n'y a aucun public à qui divulguer quoi que ce soit. Sur une page **publique**, la même règle
publie chaque contrôle futur sur l'internet, c'est pourquoi le tableau de bord y avertit à
ce sujet et pourquoi un opt-in par label `public=true` est plutôt la recommandation.

## Notes et limites {#notes-and-limits}

- **Une page d'org sluggée `tv` entre en collision avec l'URL de page par défaut.** `/acme/tv`
  est le mode TV de la page par défaut de `acme` ; une page dont le slug est littéralement `tv` reste
  joignable à `/acme/tv/tv`.
- Les graphiques de temps de réponse sont délibérément absents du tableau. À quatre mètres, un
  graphique est une décoration ; le titre de l'incident, sa durée et les composants affectés portent
  l'information.
- Le tableau s'engage sur un arrière-plan sombre et teinté quel que soit le thème du
  lecteur. Un écran qui tourne 24/7 dans un bureau ne devrait pas être une lampe.
