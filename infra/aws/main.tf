terraform {
  required_version = ">= 1.14.0, < 2.0.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.62.0"
    }
  }
}

provider "aws" {
  region = var.aws_region

  default_tags {
    tags = {
      Project   = "cloudburst"
      ManagedBy = "terraform"
    }
  }
}

locals {
  common_tags = {
    Project              = "cloudburst"
    "cloudburst-managed" = "true"
  }
}

resource "aws_vpc" "cloudburst" {
  cidr_block           = var.vpc_cidr_block
  enable_dns_support   = true
  enable_dns_hostnames = true

  tags = merge(local.common_tags, {
    Name = "cloudburst-vpc"
  })
}

resource "aws_subnet" "public" {
  for_each = var.public_subnets

  vpc_id                  = aws_vpc.cloudburst.id
  cidr_block              = each.value.cidr_block
  availability_zone       = each.value.availability_zone
  map_public_ip_on_launch = true

  tags = merge(local.common_tags, {
    Name = "cloudburst-public-${each.key}"
  })
}

resource "aws_internet_gateway" "cloudburst" {
  vpc_id = aws_vpc.cloudburst.id

  tags = merge(local.common_tags, {
    Name = "cloudburst-igw"
  })
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.cloudburst.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.cloudburst.id
  }

  tags = merge(local.common_tags, {
    Name = "cloudburst-public"
  })
}

resource "aws_route_table_association" "public" {
  for_each = aws_subnet.public

  route_table_id = aws_route_table.public.id
  subnet_id      = each.value.id
}

resource "aws_security_group" "vm" {
  name        = "cloudburst-vm"
  description = "SSH access for Cloudburst VMs"
  vpc_id      = aws_vpc.cloudburst.id

  tags = merge(local.common_tags, {
    Name = "cloudburst-vm"
  })
}

resource "aws_vpc_security_group_ingress_rule" "ssh" {
  for_each = var.ssh_ingress_cidrs

  security_group_id = aws_security_group.vm.id
  cidr_ipv4         = each.value
  from_port         = 22
  to_port           = 22
  ip_protocol       = "tcp"
  description       = "SSH from an approved source CIDR"
}

resource "aws_vpc_security_group_egress_rule" "all_ipv4" {
  security_group_id = aws_security_group.vm.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}
