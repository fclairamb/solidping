---
sidebar_position: 27
title: Contrôles rédigés par l'IA
---

# Contrôles rédigés par l'IA

Décrivez ce que vous voulez surveiller en termes simples. Une IA écrit un
script de [contrôle JavaScript](/features/javascript-checks) pour cela, le
teste, et vous l'enregistrez. À partir de là, le script simple s'exécute sur
les workers comme tout autre contrôle `js`, sans aucun appel à l'IA.

Quand la cible change ses pages et que le script casse, SolidPing peut proposer
une réparation. Il ne répare jamais une vraie panne.

La fonctionnalité est désactivée tant que le serveur n'a pas de fournisseur
d'IA (voir [Configuration](#configuration)). Sans en avoir un, le bouton
« Décrivez-le » est masqué et les points d'accès répondent 404.

## Décrivez-le {#describe-it}

Sur la page des contrôles ou la page **Nouveau contrôle**, cliquez
**Décrivez-le**.

1. Écrivez ce que le contrôle doit surveiller, par exemple « se connecter à
   `https://app.acme.com` avec le compte de test, le tableau de bord affiche au
   moins un projet ». Ajoutez des paramètres simples (`env`, par exemple
   `BASE_URL`) et des secrets (`secrets`, par exemple `PASSWORD`) si le script
   en a besoin.
2. SolidPing propose un **contrat** : la liste ordonnée des assertions que le
   script vérifiera. Modifiez-le jusqu'à ce qu'il dise ce que vous voulez.
3. Générez. L'IA explore la cible (`fetch_page`, `browser_snapshot`), écrit un
   script et l'exécute (`run_script`) jusqu'à ce qu'une exécution renvoie
   `up`, ou que la limite de tours soit atteinte. La page montre chaque étape
   en direct : ce que dit l'IA, les pages qu'elle ouvre et les scripts qu'elle
   teste. Vous voyez le script et sa dernière exécution. Quand aucun script ne
   passe, vous voyez pourquoi : la dernière exécution de test, le dernier
   script et le dernier message de l'IA.
4. Enregistrez. Le contrôle est un contrôle `js` normal avec un bloc `ai` dans
   sa configuration.

L'IA peut exécuter des scripts de sondage pendant qu'elle explore la cible. Un
sondage n'est jamais enregistré, même s'il renvoie `up` : seul le script
achevé, celui qui met en œuvre chaque ligne du contrat, met fin à la
génération. Quand l'IA répond avec un script qu'elle n'a pas testé, SolidPing
le teste comme script achevé. Quand elle s'arrête sans en proposer un, elle est
renvoyée au travail, jusqu'à deux fois.

Demandez une capture d'écran dans la description (« puis prenez une capture
d'écran ») et le script appelle `page.screenshot()` à cet endroit, et à
nouveau avant tout `down`. La capture suit les [règles des contrôles js](./javascript-checks.md) :
elle est conservée sur les exécutions `down` et `timeout` et sur
**Capturer maintenant**, et abandonnée sur les autres exécutions `up`.

L'IA ne reçoit jamais la valeur d'un secret. Elle ne voit que les noms des
secrets, et le script les lit comme `secrets.NAME`. Une exécution de test ne
reçoit les vraies valeurs que lorsque chaque hôte contacté par le script
apparaît dans votre description ou vos paramètres. Une exécution qui détient
les vraies valeurs ne peut se connecter qu'à ces hôtes, vérifié à chaque
requête, redirection et socket pendant son exécution, de sorte qu'une URL que
le script construit à l'exécution ne peut atteindre nulle part ailleurs. Une
telle exécution ne peut ni ouvrir un navigateur ni lancer un sous-contrôle
`solidping.*` : tous deux se connectent en dehors du contrôle.
Les valeurs des secrets sont purgées de tout ce qui est rendu à l'IA. La purge
correspond à la valeur littérale, si bien qu'un script qui afficherait une
forme encodée (base64, encodage URL) d'un secret sur la console ne serait pas
repéré : ne journalisez jamais les secrets.
Une fois qu'une génération ou une réparation a produit une exécution avec les
vraies valeurs, chaque `fetch_page`, `browser_snapshot` et exécution à secrets
vides ultérieure de cette session est tenue aux mêmes hôtes (pas de
navigateur), si bien que l'IA n'a nulle part ailleurs où envoyer ce qu'elle a
lu. Un hôte refusé construit à l'exécution n'est pas nommé dans l'erreur.

### Modifier et régénérer {#edit-and-regenerate}

La page de modification du contrôle affiche son prompt, son contrat et son mode
de réparation en haut de la section du script. Modifiez le prompt ou le
contrat, puis cliquez **Régénérer le script** : l'IA écrit et teste un nouveau
script, qui remplace celui de l'éditeur. L'exécution de test utilise les
secrets enregistrés du contrôle, sauf si vous en avez saisi de nouveaux dans le
formulaire. Rien ne change tant que vous n'enregistrez pas, et le script
précédent reste dans l'historique du contrôle. Enregistrer sans régénérer
conserve le script actuel et met seulement à jour le prompt, le contrat ou le
mode de réparation.

## Le bloc `ai` {#the-ai-block}

```yaml
type: js
config:
  script: |
    ...
  ai:
    prompt: "the acme api lists at least one project"
    contract:
      - "GET /api answers 200"
      - "the list has at least one project"
    model: glm-5.3-flash
    generated_at: "2026-10-03T10:00:00Z"
    repair: propose
```

| Champ | Signification |
|---|---|
| `prompt` | Votre description |
| `contract` | Les assertions que vous avez confirmées. Obligatoire quand `prompt` est défini |
| `model` | Le modèle qui a écrit le script actuel |
| `generated_at` | Quand il a été écrit |
| `repair` | `off`, `propose` (défaut) ou `auto` |
| `repair_hosts`, `repair_grant` | Écrits uniquement par `repair: auto` : les hôtes que la version appliquée peut atteindre (voir ci-dessous) |

Le script reste modifiable, s'exporte avec `sp export` et s'exécute à
l'identique sur les workers cloud et les agents privés. Les workers ne voient
jamais le fournisseur ni la clé.

Enregistrer un script généré enregistre la version avec l'origine
`ai_generate` dans l'[historique du contrôle](/features/check-history).

## Réparations uniquement en cas de dérive {#drift-only-repairs}

Les scripts générés étiquettent leurs échecs : `output.failure = "assertion"`
quand le service se comporte mal, `output.failure = "drift"` quand le script ne
trouve pas ce qu'il attendait (un sélecteur, un champ, une structure de page).

Une tentative de réparation ne démarre que si toutes ces conditions sont
réunies :

- l'échec est une dérive : une exception du script, ou
  `output.failure == "drift"`. Un `down` propre étiqueté `assertion`, un
  timeout ou une erreur de connexion ne qualifient jamais ;
- 3 exécutions consécutives en échec ;
- la cible semble saine : un GET sur l'URL de base du script répond 2xx ou 3xx ;
- au plus une tentative par contrôle par 24 h, et au plus 20 par organisation
  par jour UTC.

L'IA reçoit l'ancien script, le contrat, la sortie de l'échec et un nouveau
regard sur la cible. Avant qu'un candidat soit conservé, des garde-fous
mécaniques s'exécutent :

- il ne contacte aucun hôte que la version précédente ne contactait pas. Le
  texte est d'abord vérifié, puis chaque exécution détenant les secrets
  (exécutions de test et exécution de vérification) est tenue aux hôtes de la
  version précédente pendant qu'elle tourne, de sorte qu'aucun candidat
  n'envoie les secrets à un nouvel hôte, y compris via une URL construite à
  l'exécution ;
- il n'ajoute aucun `try`/`catch` ;
- il peut toujours rapporter `down`, et n'utilise aucune nouvelle API de
  protocole ;
- une exécution de vérification renvoie `up`.

Avec `repair: propose`, un candidat qui passe est enregistré comme version
**proposée** (origine `ai_repair`). Le contrôle reste en panne, l'incident
reste ouvert. Approuvez-le ou rejetez-le depuis la page **Historique** du
contrôle, avec le diff et une raison d'une ligne. Un candidat qui échoue à un
garde-fou est abandonné.

Avec `repair: auto`, un candidat qui a passé tous les garde-fous et son
exécution de vérification est appliqué directement comme nouvelle version.
L'incident se résout à la prochaine exécution, et l'auteur de la version
remplacée reçoit un courriel avec le diff. Annulez-le avec une restauration de
version normale. Ceux-ci retombent plutôt en proposition :

- un candidat échouant à un garde-fou ou à la vérification ;
- un candidat qui peut atteindre un hôte que son texte ne montre pas : un
  appel réseau dont l'URL ou l'hôte n'est ni un littéral de chaîne ni une
  lecture d'`env` (une variable, une chaîne construite par morceaux, un
  template, `eval`, un sous-contrôle), ou plus d'appels réseau que la version
  précédente ;
- une seconde réparation dans les 24 h.

Une version `repair: auto` appliquée ne peut jamais atteindre, selon le
planning, un hôte que la version précédente ne pouvait pas atteindre. Elle
enregistre ces hôtes dans son bloc `ai` (`repair_hosts`, avec `repair_grant`
les liant à ce script et cet env). Chaque exécution planifiée de cette version
est tenue à ces hôtes, que ses identifiants se trouvent dans `secrets` ou
proviennent d'une référence `${param:…}` ou `${env:…}`. Une connexion vers tout
autre hôte fait échouer l'exécution avec une erreur, et le contrôle repasse à
`repair: propose`, de sorte que la prochaine réparation exige un humain.
Modifier le script ou l'env supprime le grant : une version que vous avez
écrite n'est pas tenue.

Le fait qu'une exécution soit tenue est décidé à partir du script et de l'env
enregistrés, avant que toute référence `${param:…}`, `${env:…}` ou `${var:…}`
ne soit résolue. Une référence ne lève pas le grant, et `repair: auto` propose,
sans jamais appliquer, un candidat qui ajoute une référence que la version
précédente n'avait pas. Un grant qui ne correspond plus à son script ou à son
env ne tient l'exécution à aucun hôte du tout.

Chaque tentative figure sur la chronologie du contrôle
(`check.ai_repair_attempted`, `check.ai_repair_proposed`,
`check.ai_repair_applied`, et `check.ai_repair_revoked` quand une exécution
refusée remet le contrôle à `propose`).

## Apportez votre propre agent {#bring-your-own-agent}

Le [serveur MCP](/features/mcp) expose les mêmes sondages via son outil `probe`
(`kind` : `script`, `fetch` ou `browser`), de sorte que tout agent externe peut
rédiger des contrôles `js`. Il n'a besoin d'aucun fournisseur d'IA sur le
serveur.

## Configuration {#configuration}

| Variable | Défaut | Description |
|---|---|---|
| `SP_AI_PROVIDER` | - | `openai` ou `anthropic`. Vide = désactivé |
| `SP_AI_BASE_URL` | défaut du driver | URL de base du point d'accès |
| `SP_AI_API_KEY` | - | Clé du fournisseur, serveur uniquement |
| `SP_AI_MODEL` | - | Identifiant du modèle, passé tel quel |
| `SP_AI_MAX_TURNS` | `12` | Limite de la boucle d'agent |
| `SP_AI_TIMEOUT` | `120s` | Timeout par appel |

Le driver `openai` parle Chat Completions (`POST {base_url}/chat/completions`
avec `tools`), ce qui couvre OpenAI, BytePlus ModelArk, Mistral, Groq, DeepSeek,
le point d'accès OpenAI de Gemini, OpenRouter, LiteLLM, Ollama et vLLM. Le
`reasoning_content` d'un modèle à réflexion (DeepSeek, GLM) est renvoyé avec
son tour, comme ces API l'exigent quand des outils sont en jeu. Le driver
`anthropic` utilise l'API Messages avec du prompt caching sur le prompt
système.

Exemple BytePlus ModelArk :

```bash
SP_AI_PROVIDER=openai
SP_AI_BASE_URL=https://ark.ap-southeast.bytepluses.com/api/v3
SP_AI_MODEL=glm-5.3-flash
# activate the model in the Ark console first
SP_AI_API_KEY=...
```

Chaque appel LLM est journalisé avec l'organisation, le contrôle, le but
(`contract`, `generate`, `repair`) et l'usage de tokens, chaque appel d'outil
avec sa durée et son résultat, et chaque appel est enregistré comme événement
`check.ai_usage`. Sur le SaaS, le droit `maxAiTokensPerDay` plafonne les tokens
qu'une organisation dépense par jour UTC (429 une fois épuisé). L'auto-hébergé
est illimité : votre clé paie.
