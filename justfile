set dotenv-load := false

default:
    @just --list

op := "op"
terraform := "terraform"
aws_root := "infra/aws"
hetzner_root := "infra/hetzner"

lint:
    prek run --all-files

fmt:
    prek run gofmt --all-files
    prek run goimports --all-files

test:
    go test ./...

build:
    go build ./...

[private]
[arg("root", pattern="^infra/(aws|hetzner)$")]
[arg("command", pattern="^(init|plan|apply)$")]
_infra root command:
    {{op}} run --env-file={{root}}/.env -- {{terraform}} -chdir={{root}} {{command}}

infra-aws-init: (_infra aws_root "init")

infra-aws-plan: infra-aws-init
    just _infra {{aws_root}} plan

infra-aws-apply: infra-aws-init
    just _infra {{aws_root}} apply

infra-hetzner-init: (_infra hetzner_root "init")

infra-hetzner-plan: infra-hetzner-init
    just _infra {{hetzner_root}} plan

infra-hetzner-apply: infra-hetzner-init
    just _infra {{hetzner_root}} apply

[private]
[arg("provider", pattern="^(aws|hetzner)$")]
[arg("profile", pattern="^(aws-spot|aws-spot-small|aws-on-demand|hetzner-cpx62)$")]
[arg("log_level", pattern="^(info|debug)$")]
_vm provider profile project branch ssh_key log_level="debug" location="":
    {{op}} run --env-file=infra/{{provider}}/.env -- go run ./cmd/cloudburst run --provider {{provider}} --profile {{profile}} --project {{project}} --branch {{branch}} --ssh-key {{ssh_key}} --log-level {{log_level}} {{ if location == "" { "" } else { "--location " + location } }}

[arg("log_level", pattern="^(info|debug)$")]
vm-aws-spot project branch ssh_key location="" log_level="debug":
    just _vm aws aws-spot {{project}} {{branch}} {{ssh_key}} {{log_level}} {{ if location == "" { "" } else { location } }}

[arg("log_level", pattern="^(info|debug)$")]
vm-aws-spot-small project branch ssh_key location="" log_level="debug":
    just _vm aws aws-spot-small {{project}} {{branch}} {{ssh_key}} {{log_level}} {{ if location == "" { "" } else { location } }}

vm-aws-on-demand project branch ssh_key location="" log_level="debug":
    just _vm aws aws-on-demand {{project}} {{branch}} {{ssh_key}} {{log_level}} {{ if location == "" { "" } else { location } }}

[arg("log_level", pattern="^(info|debug)$")]
vm-hetzner project branch ssh_key location="" log_level="debug":
    just _vm hetzner hetzner-cpx62 {{project}} {{branch}} {{ssh_key}} {{log_level}} {{ if location == "" { "" } else { location } }}
