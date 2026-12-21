---
sidebar_position: 6
title: Terraform / OpenTofu
---

# Provider Terraform et OpenTofu

Le provider `solidping/solidping` gère la surveillance SolidPing en code, depuis
Terraform ou OpenTofu : contrôles et groupes de contrôles, canaux de notification
et routage, pages de statut, réponse aux incidents (sévérités, politiques
d'escalade, plannings d'astreinte, équipes), SLO et réglages de l'organisation. Il parle à la même API REST que le
tableau de bord et la [CLI](/cli).

- Source et tickets : [github.com/solidping/terraform-provider-solidping](https://github.com/solidping/terraform-provider-solidping)
- Documentation de référence : [Terraform Registry](https://registry.terraform.io/providers/solidping/solidping/latest/docs)

## Mise en place {#setting-up}

Le provider fonctionne sur une seule organisation d'un seul serveur SolidPing.
Il s'authentifie avec un token d'accès personnel à périmètre d'organisation,
créé dans le tableau de bord (**Compte → Tokens**) ou avec
`POST /api/v1/orgs/{org}/tokens`.

```hcl
terraform {
  required_providers {
    solidping = {
      source  = "solidping/solidping"
      version = "~> 0.1"
    }
  }
}

provider "solidping" {
  endpoint = "https://solidping.acme.com" # or SOLIDPING_ENDPOINT
  org      = "acme"                       # or SOLIDPING_ORG
  token    = var.solidping_token          # or SOLIDPING_TOKEN
}

variable "solidping_token" {
  type      = string
  sensitive = true
}
```

Le même bloc fonctionne avec `terraform init` et `tofu init`. OpenTofu résout
`solidping/solidping` depuis son propre registre ; si `tofu init` le signale
absent de celui-ci, écrivez l'adresse complète
`registry.terraform.io/solidping/solidping` comme `source`, qu'OpenTofu
installe et vérifie tout aussi bien.

Jusqu'à la v0.2.0, le provider était publié sous `fclairamb/solidping`. Ces versions restent
téléchargeables. Pour passer une configuration à `solidping/solidping`, changez `source` et
lancez une fois (`tofu` fonctionne de même) :

```bash
terraform state replace-provider fclairamb/solidping solidping/solidping
```

## Ce qu'il gère {#what-it-manages}

| Ressource | Remarques |
|---|---|
| `solidping_check` | Tout [type de contrôle](/features/check-types). Réglages propres au type dans `config` (JSON), secrets dans `config_sensitive`. |
| `solidping_check_group` | Un groupe de contrôles, pour les organiser et leur donner une politique d'escalade commune. |
| `solidping_channel` | Tout [canal de notification](/configuration/notifications) sauf Slack, qui se connecte en installant l'app Slack. |
| `solidping_status_page` | Une [page de statut](/features/status-pages). |
| `solidping_status_page_section` | Une section et ses composants : une liste de contrôles choisie à la main, ou un sélecteur. |
| `solidping_maintenance_window` | Une [fenêtre de maintenance](/features/maintenance-windows) ponctuelle ou récurrente, avec ses contrôles et groupes de contrôles. |

Depuis la version 0.3.0 du provider :

| Ressource | Remarques |
|---|---|
| `solidping_check` `channels` | Les canaux de notification vers lesquels un contrôle envoie ses alertes, déclarés sur le contrôle. |
| `solidping_status_update` | Une publication sur une page de statut, éventuellement limitée à une section, un contrôle ou un incident. |
| `solidping_severity` | Une sévérité d'incident, avec ses canaux de notification. |
| `solidping_escalation_policy` | Les étapes successives d'une alerte : utilisateurs, plannings, connexions, tous les administrateurs. |
| `solidping_on_call_schedule` | Une rotation quotidienne ou hebdomadaire sur une liste ordonnée d'utilisateurs. |
| `solidping_on_call_schedule_override` | Un utilisateur prend l'astreinte pendant une période donnée. |
| `solidping_team` | Les membres de l'organisation et leur accès aux groupes de contrôles. |
| `solidping_slo` | Un objectif de niveau de service sur un contrôle ou un groupe de contrôles, avec ses alertes de burn rate. |
| `solidping_report_schedule` | Un rapport de disponibilité récurrent envoyé par e-mail à une liste de destinataires. |
| `solidping_event_feed` | Un flux Atom d'événements. |
| `solidping_org_parameter` | Une valeur `${param:KEY}` ; les valeurs secrètes sont en écriture seule. |
| `solidping_private_region` | Un emplacement privé depuis lequel des agents exécutent les contrôles. |

Les data sources `solidping_check`, `solidping_check_group`, `solidping_channel` et
`solidping_status_page` recherchent des objets existants par UID, slug ou nom.
Depuis la version 0.3.0 du provider, `solidping_severity`, `solidping_team`,
`solidping_escalation_policy` et `solidping_on_call_schedule` aussi (les
politiques d'escalade et les plannings n'ont pas de slug : on les recherche par
UID).

Les utilisateurs sont référencés par UID : leur invitation se fait dans le
tableau de bord.

## Exemple {#example}

```hcl
resource "solidping_check" "website" {
  name   = "Website"
  type   = "http"
  config = jsonencode({ url = "https://www.acme.com/health" })
}

resource "solidping_channel" "ops_webhook" {
  type     = "webhook"
  name     = "Ops webhook"
  settings = jsonencode({ url = "https://hooks.acme.com/solidping" })
}

resource "solidping_status_page" "public" {
  name = "Acme status"
}

resource "solidping_status_page_section" "core" {
  status_page_uid = solidping_status_page.public.id
  name            = "Core services"
  resources       = [{ check_uid = solidping_check.website.id }]
}

resource "solidping_maintenance_window" "weekly_patching" {
  title          = "Weekly patching"
  start_at       = "2027-01-03T02:00:00Z"
  end_at         = "2027-01-03T04:00:00Z"
  recurrence     = "weekly"
  recurrence_end = "2027-12-31T00:00:00Z"
  check_uids     = [solidping_check.website.id]
}
```

## Secrets {#secrets}

SolidPing stocke les secrets chiffrés et ne les renvoie jamais : lire un
contrôle ou un canal donne ses réglages publics et seulement les *noms* de ses
clés secrètes. Le provider scinde chaque objet JSON en deux attributs :

- `config` / `settings` portent les clés publiques. Seules les clés que vous
  avez écrites sont comparées avec le serveur, de sorte que les défauts et les
  valeurs générées que le serveur ajoute n'apparaissent jamais comme dérive.
- `config_sensitive` / `settings_sensitive` portent les clés secrètes. Elles
  sont marquées sensibles, conservées dans le state tels quels et jamais
  rafraîchies. Retirer une clé efface le secret sur le serveur.

## Importer des objets existants {#importing-existing-objects}

Chaque ressource est importée par organisation et UID :

```bash
terraform import solidping_check.website acme/<checkUid>
terraform import solidping_status_page_section.core acme/<statusPageUid>/<sectionUid>
```

L'UID d'un objet figure dans son URL du tableau de bord, et dans la sortie de
la [CLI](/cli) et de l'API.

## Terraform ou `sp apply` ? {#terraform-or-sp-apply}

SolidPing a aussi son propre [config as code](/features/config-as-code) :
`sp apply -f` sur un manifeste YAML au format d'export, pour les contrôles,
canaux, fenêtres de maintenance et pages de statut. Utilisez-le quand SolidPing
est tout ce que décrit le manifeste et que vous voulez que le fichier fasse un
aller-retour avec un export. Utilisez le provider quand SolidPing fait partie
d'un ensemble Terraform ou OpenTofu plus vaste, par exemple pour créer un
contrôle à côté du service qu'il surveille, à partir des outputs de ce service.

Plutôt sur Ansible ? Voir [Ansible](/ansible).
