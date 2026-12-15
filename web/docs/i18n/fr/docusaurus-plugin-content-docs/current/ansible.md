---
sidebar_position: 7
title: Ansible
---

# Ansible

La [collection `fclairamb.solidping`](https://github.com/fclairamb/ansible-collection-solidping)
installe le serveur et gère les contrôles, canaux de notification, pages de statut et fenêtres de maintenance
avec des modules idempotents. Tout est également accessible sans elle, via l'API REST ou le
[CLI config-as-code](/features/config-as-code) :

| | Utilisez-la pour | Requiert |
|---|---|---|
| [La collection](#the-fclairambsolidping-collection) | Installer le serveur, gérer les ressources une tâche à la fois | la collection |
| [A. `ansible.builtin.uri`](#a-one-task-per-check-with-uri) | Quelques contrôles, sans outil supplémentaire | rien |
| [B. `sp apply`](#b-a-templated-manifest-with-sp-apply) | Toute une organisation, avec détection de dérive | le binaire `sp` |
| [C. Event-Driven Ansible](#c-event-driven-ansible-remediation-from-an-alert) | Exécuter un playbook quand un contrôle échoue | `ansible-rulebook` |

Vous utilisez déjà Terraform ou OpenTofu ? Consultez plutôt le [provider](/terraform).

## La collection `fclairamb.solidping` {#the-fclairambsolidping-collection}

Installez-la depuis [Ansible Galaxy](https://galaxy.ansible.com/ui/repo/published/fclairamb/solidping/) (ansible-core 2.17 ou supérieur) :

```bash
ansible-galaxy collection install fclairamb.solidping
```

Le rôle `server` installe le binaire de la version correspondant à l'architecture de l'hôte (somme de contrôle vérifiée),
l'enregistre avec `solidping service install` et écrit `config.env` à partir de vos variables `SP_*`.
`solidping_install_method: container` exécute plutôt l'image (nécessite `community.docker`).

```yaml
- hosts: monitoring
  become: true
  roles:
    - role: fclairamb.solidping.server
      vars:
        solidping_version: latest
        solidping_env:
          SP_ADMIN_EMAIL: admin@acme.com
          SP_DB_TYPE: postgres
          SP_DB_URL: "{{ vault_solidping_db_url }}"
```

Les modules reflètent le [provider Terraform](/terraform) : `check`, `notification_channel`,
`status_page`, `status_page_section` et `maintenance_window`, chacun avec un module `*_info`.
Ils prennent en charge le mode check et `--diff`, et signalent `changed` uniquement lorsque le serveur diffère de la
tâche : seules les options définies par la tâche sont comparées, et dans `config` seules les clés qu'elle écrit.

```yaml
- hosts: localhost
  gather_facts: false
  module_defaults:
    group/fclairamb.solidping.solidping:
      url: "{{ solidping_url }}"
      org: "{{ solidping_org }}"
      token: "{{ solidping_token }}"
  tasks:
    - name: Website check
      fclairamb.solidping.check:
        slug: website
        name: Website
        type: http
        config:
          url: https://www.acme.com
        labels:
          env: prod

    - name: Status page section listing the production checks
      fclairamb.solidping.status_page_section:
        status_page: acme
        name: Production
        selector:
          labels:
            env: prod
```

Les secrets (`config_sensitive`, `settings_sensitive`, le `password` d'une page) ne sont jamais renvoyés par l'
API, ils sont donc envoyés lors de la création de la ressource ; définissez `secrets_update: always` pour les envoyer à
chaque exécution. Le [README](https://github.com/fclairamb/ansible-collection-solidping#readme) et
`ansible-doc fclairamb.solidping.check` listent toutes les options.

## Authentification {#authentication}

Créez un jeton d'accès personnel à l'échelle d'une organisation (**Account → Tokens**, ou
`POST /api/v1/orgs/{org}/tokens`) et conservez-le dans Ansible Vault. La collection et l'option A nécessitent un jeton avec un accès en écriture aux ressources qu'elles gèrent. L'option B nécessite un jeton
**admin** : `sp apply` et `sp checks diff` appellent les endpoints de plan réservés aux administrateurs
(`/checks/apply` et `/checks/export`), et un rôle inférieur est refusé.

```yaml
# group_vars/all/vault.yml (ansible-vault encrypt)
solidping_token: "pat_..."
```

```yaml
# group_vars/all/solidping.yml
solidping_url: https://solidping.acme.com
solidping_org: acme
```

## A. Une tâche par contrôle avec `uri` {#a-one-task-per-check-with-uri}

`PUT /api/v1/orgs/{org}/checks/{slug}` crée le contrôle si le slug est nouveau et le met à jour
sinon. Elle répond `201` lorsqu'elle a créé le contrôle et `200` lorsqu'elle a mis à jour (ou laissé
inchangé) un contrôle existant.

```yaml
- name: Make sure the website check exists
  ansible.builtin.uri:
    url: "{{ solidping_url }}/api/v1/orgs/{{ solidping_org }}/checks/website"
    method: PUT
    headers:
      Authorization: "Bearer {{ solidping_token }}"
    body_format: json
    body:
      name: Website
      type: http
      config:
        url: https://www.acme.com
      period: "00:01:00"
    status_code: [200, 201]
  register: website_check
  changed_when: website_check.status == 201
  no_log: true
```

`changed_when` ne signale qu'une création : l'API n'indique pas si un `200` a modifié quelque chose.
Utilisez l'option B lorsque vous avez besoin que `changed` signifie « une dérive a été corrigée ». `no_log: true` empêche le
jeton d'apparaître dans les logs ; retirez-le pendant le débogage.

Pour supprimer un contrôle, `DELETE /api/v1/orgs/{org}/checks/{checkUid}` avec `status_code: [200, 204, 404]`.

## B. Un manifeste templatisé avec `sp apply` {#b-a-templated-manifest-with-sp-apply}

Templatisez le [manifeste au format d'export](/features/config-as-code), puis laissez `sp apply` réconcilier.
`sp apply --dry-run -o json` renvoie le plan avec les compteurs `created`, `updated` et `deleted`,
ce qui est exactement ce dont `changed_when` a besoin, et `--dry-run` le rend sûr en mode check.

```yaml
- name: Render the monitoring manifest
  ansible.builtin.template:
    src: solidping.yaml.j2
    dest: /etc/solidping/config.yaml
    mode: "0600"

- name: Log the CLI in with the token
  ansible.builtin.command: sp auth login --token "{{ solidping_token }}"
  environment: &sp_env
    SOLIDPING_URL: "{{ solidping_url }}"
    SOLIDPING_ORG: "{{ solidping_org }}"
  changed_when: false
  check_mode: false
  no_log: true

- name: Plan the changes
  ansible.builtin.command: sp apply -f /etc/solidping/config.yaml --dry-run -o json
  environment: *sp_env
  register: sp_plan
  changed_when: false
  check_mode: false

- name: Apply them
  ansible.builtin.command: sp apply -f /etc/solidping/config.yaml --yes -o json
  environment: *sp_env
  when: >-
    (sp_plan.stdout | from_json).created > 0 or
    (sp_plan.stdout | from_json).updated > 0 or
    (sp_plan.stdout | from_json).deleted > 0
  changed_when: true

- name: Report drift without changing anything
  ansible.builtin.command: sp checks diff /etc/solidping/config.yaml
  environment: *sp_env
  register: sp_diff
  check_mode: false
  failed_when: sp_diff.rc > 1 or sp_diff.stdout.startswith('Error:')
  changed_when: sp_diff.rc == 1
```

```yaml
# templates/solidping.yaml.j2
version: 2
checks:
{% for check in solidping_checks %}
  - slug: {{ check.slug }}
    name: {{ check.name }}
    type: http
    config:
      url: {{ check.url }}
    period: 1m
{% endfor %}
```

Deux points à connaître :

- `sp checks diff <file>` se termine avec le code `0` en l'absence de dérive, `1` en cas de dérive et `2` ou plus pour la plupart des erreurs, donc
  `failed_when: rc > 1` avec `changed_when: rc == 1` en fait un rapport de dérive. Un serveur
  injoignable se termine aussi avec le code `1`, avec une ligne `Error: ...` sur stdout au lieu de la table de dérive,
  c'est pourquoi la tâche ci-dessus échoue également sur un code `1` dont la sortie commence par `Error:`.
  `check_mode: false` lui permet de s'exécuter sous `ansible-playbook --check`.
- Sous `--check`, la tâche de template n'écrit pas le fichier, donc le plan et le diff décrivent le
  fichier de l'exécution précédente. Exécutez `--diff` sur la tâche de template pour voir ce qui y changerait.
- `sp apply --prune` supprime ce que le manifeste ne liste plus. Ne l'utilisez pas tant que le manifeste n'est pas
  complet.

## C. Event-Driven Ansible : remédiation à partir d'une alerte {#c-event-driven-ansible-remediation-from-an-alert}

Pointez une [intégration webhook](/configuration/notifications#webhooks) vers une source
[`ansible.eda.webhook`](https://ansible.readthedocs.io/projects/rulebook/), et exécutez un
playbook lorsqu'un incident s'ouvre.

```yaml
# rulebook.yml
- name: SolidPing remediation
  hosts: all
  sources:
    - ansible.eda.webhook:
        host: 0.0.0.0
        port: 5000
  rules:
    - name: Restart the service when the website check fails
      condition: >-
        event.payload.type == "incident.created"
        and event.payload.data.check.name == "Website"
      action:
        run_playbook:
          name: restart-website.yml
          extra_vars:
            incident_uid: "{{ event.payload.data.incident.uid }}"
            check_name: "{{ event.payload.data.check.name }}"
```

Le rulebook lit ces champs du [payload webhook](/configuration/notifications#payload-format) :

| Champ | Signification |
|---|---|
| `type` | Événement : `incident.created`, `incident.resolved`, `incident.reopened`, `incident.escalated`... |
| `data.check.uid`, `data.check.name`, `data.check.type` | Le contrôle. Le payload transporte le nom et l'UID, pas le slug : faites la correspondance sur l'un d'eux |
| `data.incident.uid`, `data.incident.kind` | L'incident ; `kind` vaut `check`, `degraded` ou `slo_burn` |
| `data.incident.regions.failingRegions` | Les régions qui ont constaté l'échec |

Remarques :

- La source webhook est en HTTP simple et ne vérifie pas la
  [signature Standard Webhooks](/configuration/notifications#signature-verification). Exécutez-la sur un
  réseau privé ou derrière un reverse proxy qui fait la vérification.
- Une livraison est comptée comme échouée à partir d'un statut de 300 ou plus, ou après 30 secondes sans réponse,
  donc le playbook s'exécute de manière asynchrone : la source répond immédiatement.
- Faites la correspondance sur `incident.resolved` pour exécuter une action de suivi (fermer un ticket, annuler un basculement).
