# Cloudburst infrastructure

AWS and Hetzner use separate Terraform roots and state. AWS creates a dedicated public VPC, subnets, and security group for ephemeral VMs. Hetzner has no VPC prerequisite, so its root manages the shared SSH firewall. The Cloudburst adapters find these resources by their stable Cloudburst names and tags. Per-run VMs, SSH keys, and run ownership remain Cloudburst-managed.

Copy each provider's `.env.example` to `.env`. `TF_VAR_ssh_ingress_cidrs` controls which IPv4 sources can connect to SSH: `0.0.0.0/0` allows any IPv4 source, while your current public IP with `/32` restricts access to that address. SSH key authentication is still required. AWS uses the AWS CLI profile chain. Replace the Hetzner `HCLOUD_TOKEN` reference with the 1Password secret reference for your token; `just` runs Terraform through `op run` so the token is available only to that process. The AWS and Hetzner `.env` files are gitignored.

Initialize and review each stack separately:

```sh
just infra-aws-init
just infra-aws-plan
just infra-hetzner-init
just infra-hetzner-plan
```

After reviewing each plan, run `just infra-aws-apply` and `just infra-hetzner-apply` yourself. The CLI requires the AWS stack before AWS runs and the Hetzner stack before Hetzner runs. Authenticate the 1Password CLI before running Hetzner targets.

Terraform state is local in each root until a backend is deliberately configured. Do not commit state files or `.tfvars` files.
