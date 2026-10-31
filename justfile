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
