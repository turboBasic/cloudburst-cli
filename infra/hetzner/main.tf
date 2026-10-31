terraform {
  required_version = ">= 1.14.0, < 2.0.0"

  required_providers {
    hcloud = {
      source  = "hetznercloud/hcloud"
      version = "~> 1.70.0"
    }
  }
}

provider "hcloud" {}

resource "hcloud_firewall" "cloudburst_vm" {
  name = "cloudburst-vm"

  labels = {
    project              = "cloudburst"
    managed_by           = "terraform"
    "cloudburst-managed" = "true"
  }

  rule {
    direction   = "in"
    protocol    = "tcp"
    port        = "22"
    source_ips  = tolist(var.ssh_ingress_cidrs)
    description = "SSH from approved source CIDRs"
  }

  rule {
    direction       = "out"
    protocol        = "tcp"
    port            = "1-65535"
    destination_ips = ["0.0.0.0/0", "::/0"]
    description     = "TCP egress"
  }

  rule {
    direction       = "out"
    protocol        = "udp"
    port            = "1-65535"
    destination_ips = ["0.0.0.0/0", "::/0"]
    description     = "UDP egress"
  }

  rule {
    direction       = "out"
    protocol        = "icmp"
    destination_ips = ["0.0.0.0/0", "::/0"]
    description     = "ICMP egress"
  }
}
