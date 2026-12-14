---
sidebar_position: 6
title: Terraform / OpenTofu
---

# Provider Terraform et OpenTofu

Le provider `fclairamb/solidping` gère la surveillance SolidPing en code, depuis
Terraform ou OpenTofu : contrôles, canaux de notification, pages de statut et
leurs sections, et fenêtres de maintenance. Il parle à la même API REST que le
tableau de bord et la [CLI](/cli).

- Source et tickets : [github.com/fclairamb/terraform-provider-solidping](https://github.com/fclairamb/terraform-provider-solidping)
- Documentation de référence : [Terraform Registry](https://registry.terraform.io/providers/fclairamb/solidping/latest/docs)

## Mise en place {#setting-up}

Le provider fonctionne sur une seule organisation d'un seul serveur SolidPing.
Il s'authentifie avec un token d'accès personnel à périmètre d'organisation,
créé dans le tableau de bord (**Compte → Tokens**) ou avec
`POST /api/v1/orgs/{org}/tokens`.

```hcl
terraform {
  required_providers {
    solidping = {
      source  = "fclairamb/solidping"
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
`fclairamb/solidping` depuis son propre registre ; si `tofu init` le signale
absent de celui-ci, écrivez l'adresse complète
`registry.terraform.io/fclairamb/solidping` comme `source`, qu'OpenTofu
installe et vérifie tout aussi bien.

## Ce qu'il gère {#what-it-manages}

| Ressource | Remarques |
|---|---|
| `solidping_check` | Tout [type de contrôle](/features/check-types). Réglages propres au type dans `config` (JSON), secrets dans `config_sensitive`. |
| `solidping_channel` | Tout [canal de notification](/configuration/notifications) sauf Slack, qui se connecte en installant l'app Slack. |
| `solidping_status_page` | Une [page de statut](/features/status-pages). |
| `solidping_status_page_section` | Une section et ses composants : une liste de contrôles choisie à la main, ou un sélecteur. |
| `solidping_maintenance_window` | Une [fenêtre de maintenance](/features/maintenance-windows) ponctuelle ou récurrente, avec ses contrôles et groupes de contrôles. |

Les data sources `solidping_check`, `solidping_channel` et
`solidping_status_page` recherchent des objets existants par UID, slug ou nom.

Les politiques d'escalade et les astreintes ne sont pas encore couvertes.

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
