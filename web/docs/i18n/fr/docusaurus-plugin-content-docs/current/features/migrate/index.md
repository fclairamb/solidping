---
sidebar_position: 0
title: Vue d'ensemble
description: Importez vos moniteurs existants dans SolidPing depuis Gatus, Better Stack, Uptime Kuma, UptimeRobot, Pingdom, Uptime.com ou un flux Chrome Recorder.
---

# Migrer vers SolidPing

Vous ne devriez pas avoir à recréer votre surveillance à la main pour essayer
autre chose. SolidPing lit l'export que votre outil actuel produit déjà — un
fichier de configuration, une sauvegarde, une réponse d'API — et convertit chaque
moniteur en contrôle SolidPing, avec son type, son intervalle, sa cible et ses
seuils intacts.

## Sources prises en charge {#supported-sources}

| Source | Ce que vous fournissez | Guide |
|---|---|---|
| Gatus | `config.yaml` | [Migrer depuis Gatus](./from-gatus.md) |
| Better Stack | Un jeton d'API | [Migrer depuis Better Stack](./from-better-stack.md) |
| Uptime Kuma | La CLI `sp` lit votre `kuma.db` (2.x), ou un JSON de sauvegarde 1.x | [Migrer depuis Uptime Kuma](./from-uptime-kuma.md) |
| UptimeRobot | Le JSON `getMonitors` de l'API v2 | [Migrer depuis UptimeRobot](./from-uptimerobot.md) |
| Pingdom | Un jeton d'API en lecture seule, ou le JSON `GET /checks` | [Migrer depuis Pingdom](./from-pingdom.md) |
| Uptime.com | Un jeton d'API, ou le JSON `GET /api/v1/checks/` | [Migrer depuis Uptime.com](./from-uptime-com.md) |
| Chrome Recorder | Un flux exporté depuis DevTools > Recorder en JSON | [Enregistrer un flux avec Chrome et l'importer](./from-chrome-recorder.md) |

## Recommandé : laissez un agent IA faire la traduction {#recommended-let-an-ai-agent-do-the-translation}

Les importeurs intégrés mappent champ par champ. C'est ce que vous voulez dans le
cas courant, mais cela signifie que tout ce qui n'a pas d'équivalent SolidPing
direct revient sous forme d'avertissement plutôt que de décision — et les réglages
les plus spécifiques à votre organisation sont justement ceux qui ont le plus de
chances d'y atterrir.

Un assistant IA n'a pas cette limitation. Pointez Claude, Gemini, Codex ou tout
autre agent compétent vers votre configuration existante et vers SolidPing, et il
peut lire vos conventions — comment vous nommez les choses, comment vous les
regroupez, ce qu'un seuil donné ou une sonde artisanale protégeait réellement — et
choisir l'équivalent SolidPing le plus proche au lieu de l'abandonner. C'est la
voie recommandée quand :

- votre outil n'est pas dans le tableau ci-dessus ;
- votre configuration est templatisée, générée, ou répartie sur de nombreux
  fichiers ;
- vous voulez vous réorganiser au passage — en
  [groupes de contrôles](/features/check-groups), [SLO](/features/slos) ou
  [pages de statut](/features/status-pages) — plutôt qu'atterrir avec une copie
  plate de ce que vous aviez déjà.

### Donnez à l'agent l'accès {#give-the-agent-access}

La voie la plus rapide est le [serveur MCP](/features/mcp) intégré. Un client
compatible MCP n'a besoin que de l'URL :

```
{SP_BASE_URL}/api/v1/mcp
```

Cela donne à l'agent les outils dont ce travail a réellement besoin : lister les
types de contrôles disponibles, récupérer une configuration d'exemple pour chacun,
**valider** un contrôle candidat avant que quoi que ce soit soit écrit, puis le
créer. Un agent sans prise en charge de MCP peut travailler directement contre
l'[API REST](/api) à la place.

Puis donnez-lui votre export et laissez-le travailler :

> Voici mon `config.yaml` Gatus. En utilisant le serveur MCP de SolidPing, liste
> les types de contrôles disponibles, détermine l'équivalent le plus proche pour
> chaque endpoint — y compris ceux qui ne se mappent pas proprement — valide
> chacun, et montre-moi ce que tu prévois de créer avant de le créer.

### Passez en revue ce qu'il produit {#review-what-it-produces}

Un agent porte des jugements, donc conservez la discipline que les importeurs vous
imposent : faites-le valider et vous montrer le plan d'abord, puis lisez ce qu'il
a créé. Deux choses rendent l'itération peu coûteuse — les contrôles sont associés
par slug, donc une exécution corrigée met à jour en place au lieu de dupliquer, et
un jeton cantonné à `mcp:read` permet à un agent d'explorer votre instance sans
aucune capacité d'écriture.

## Comment fonctionne un import {#how-an-import-works}

Chaque source emprunte le même chemin, donc la mécanique ci-dessous vaut quel que
soit le guide que vous suivez.

1. Ouvrez **Checks** dans le tableau de bord et cliquez sur **Import**.
2. Choisissez votre source et collez le fichier, le jeton ou le JSON.
3. Cliquez sur **Import preview**. **Rien n'est encore écrit** — vous obtenez la
   liste exacte des contrôles qui seraient créés et mis à jour, plus chaque élément
   qui ne s'est pas mappé proprement.
4. Lisez les avertissements, puis confirmez.

L'aperçu est le même appel que l'import réel avec `dryRun=true`, donc ce que vous
passez en revue est ce que vous obtenez — pas une estimation séparée.

### Réimporter est sans danger {#re-importing-is-safe}

Les contrôles sont associés par slug et mis à jour en place, jamais dupliqués. Vous
pouvez relancer l'import à mesure que votre ancienne configuration évolue, et
garder les deux outils en parallèle jusqu'à ce que vous soyez prêt à basculer.

Chaque contrôle importé porte le libellé `solidping-managed=<source>` (par exemple
`solidping-managed=gatus`), pour que vous puissiez filtrer sur exactement ce que
l'import a créé.

### Ce qui n'est jamais importé {#what-is-never-imported}

- **Les secrets** — les identifiants SSH, clés d'API et mots de passe trouvés dans
  une configuration étrangère sont délibérément abandonnés plutôt que re-persistés
  silencieusement. Ressaisissez-les sur le contrôle.
- **Les liaisons de notification** — contacts d'alerte, politiques d'escalade et
  rotations d'astreinte ne sont pas transportés. Configurez les
  [intégrations](/features/incidents) et [l'astreinte](/features/on-call) de
  SolidPing après l'import.
- **L'historique de statut** — les résultats de surveillance ne sont pas portables
  d'un outil à l'autre.

Tout ce qui n'a pas d'équivalent SolidPing est rapporté comme avertissement dans
l'aperçu ; dans la plupart des cas le contrôle est quand même importé, moins ce seul
réglage. Chaque guide liste ce que sa source laisse de côté.

## Via l'API {#via-the-api}

Chaque importeur est le même endpoint, avec la source en paramètre de requête :

```bash
curl -s -X POST \
  -H "Authorization: Bearer $TOKEN" \
  --data-binary @your-export-file \
  'https://your-instance/api/v1/orgs/myorg/checks/import/convert?source=gatus&dryRun=true' | jq '.'
```

Les valeurs `source` valides sont `gatus`, `betterstack`, `uptime-kuma`,
`uptimerobot`, `pingdom`, `uptime-com` et `chrome-recorder`. Retirez `dryRun=true` pour appliquer. La réponse porte les comptages
`created` et `updated` et la liste complète des avertissements.

## Quitter SolidPing {#leaving-solidping}

La sortie est documentée elle aussi : tout s'exporte vers un simple fichier, et vos
contrôles s'exportent vers une configuration Gatus prête à l'emploi. Voir
[Quitter SolidPing](./leaving-solidping.md).

## Votre outil n'est pas listé ? {#your-tool-is-not-listed}

C'est là qu'un [agent IA](#recommended-let-an-ai-agent-do-the-translation) prouve
sa valeur — il n'a besoin d'aucun importeur, seulement de votre export et d'un
accès au serveur MCP. À défaut, les importeurs sont de fins convertisseurs par-dessus
l'API normale de contrôles, donc tout ce que vous pouvez exporter en données
structurées peut être scripté directement contre
[`POST /api/v1/orgs/:org/checks`](/api). Si vous souhaitez un importeur de
première classe pour un autre outil,
[ouvrez une issue](https://github.com/solidping/solidping/issues) avec un export
d'exemple — cet exemple constitue l'essentiel du travail.
