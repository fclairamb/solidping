# DigitalOcean Marketplace 1-Click image of SolidPing (Ubuntu 24.04, SQLite).
# Build: see README.md in this folder.

packer {
  required_plugins {
    digitalocean = {
      version = ">= 1.4.0"
      source  = "github.com/digitalocean/digitalocean"
    }
  }
}

variable "do_token" {
  type      = string
  default   = env("DIGITALOCEAN_TOKEN")
  sensitive = true
}

variable "region" {
  type    = string
  default = "fra1"
}

# DigitalOcean's image cleanup and validation scripts, pinned to a commit of
# https://github.com/digitalocean/marketplace-partners (Apache 2.0).
variable "marketplace_partners_ref" {
  type    = string
  default = "fb9f872e7ade13b530da5ef2b7a3e7938c0f3774"
}

locals {
  timestamp = formatdate("YYYYMMDDhhmm", timestamp())
  scripts   = "https://raw.githubusercontent.com/digitalocean/marketplace-partners/${var.marketplace_partners_ref}/scripts"
  env = [
    "DEBIAN_FRONTEND=noninteractive",
    "LC_ALL=C",
    "LANG=en_US.UTF-8",
    "LC_CTYPE=en_US.UTF-8",
  ]
}

source "digitalocean" "solidping" {
  api_token     = var.do_token
  image         = "ubuntu-24-04-x64"
  region        = var.region
  size          = "s-1vcpu-1gb"
  ssh_username  = "root"
  snapshot_name = "solidping-24-04-${local.timestamp}"
}

build {
  sources = ["source.digitalocean.solidping"]

  provisioner "shell" {
    inline = ["cloud-init status --wait"]
  }

  provisioner "file" {
    source      = "files/etc/"
    destination = "/etc/"
  }

  provisioner "file" {
    source      = "files/var/"
    destination = "/var/"
  }

  provisioner "file" {
    source      = "files/usr/"
    destination = "/usr/"
  }

  provisioner "shell" {
    environment_vars = local.env
    inline = [
      "apt-get -qqy update",
      "apt-get -qqy -o Dpkg::Options::='--force-confdef' -o Dpkg::Options::='--force-confold' full-upgrade",
      "apt-get -qqy -o Dpkg::Options::='--force-confdef' -o Dpkg::Options::='--force-confold' install caddy curl ufw",
      "apt-get -qqy clean",
    ]
  }

  provisioner "shell" {
    environment_vars = local.env
    scripts = [
      "scripts/01-solidping.sh",
      "scripts/02-ufw.sh",
      "scripts/03-force-ssh-logout.sh",
    ]
  }

  provisioner "shell" {
    environment_vars = local.env
    inline = [
      "curl -fsSL ${local.scripts}/90-cleanup.sh | bash",
      "curl -fsSL ${local.scripts}/99-img-check.sh | bash",
    ]
  }

  post-processor "manifest" {
    output     = "manifest.json"
    strip_path = true
  }
}
