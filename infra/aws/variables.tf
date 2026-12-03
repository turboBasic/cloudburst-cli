variable "aws_region" {
  type        = string
  description = "AWS region for the Cloudburst VPC."
  default     = "eu-central-1"
}

variable "vpc_cidr_block" {
  type        = string
  description = "IPv4 CIDR block for the isolated Cloudburst VPC."
  default     = "10.1.0.0/16"
}

variable "public_subnets" {
  type = map(object({
    availability_zone = string
    cidr_block        = string
  }))
  description = "Public subnet CIDRs and availability zones for ephemeral VMs."
  default = {
    a = {
      availability_zone = "eu-central-1a"
      cidr_block        = "10.1.1.0/24"
    }
    b = {
      availability_zone = "eu-central-1b"
      cidr_block        = "10.1.2.0/24"
    }
  }
}

variable "ssh_ingress_cidrs" {
  type        = set(string)
  description = "IPv4 CIDRs allowed to SSH to Cloudburst VMs; prefer your current public IP with /32."

  validation {
    condition     = length(var.ssh_ingress_cidrs) > 0 && alltrue([for cidr in var.ssh_ingress_cidrs : can(cidrnetmask(cidr))])
    error_message = "Provide at least one valid IPv4 CIDR for SSH access."
  }
}
