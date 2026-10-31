variable "ssh_ingress_cidrs" {
  type        = set(string)
  description = "CIDRs allowed to SSH to Cloudburst VMs; prefer your current public IP with /32."

  validation {
    condition     = length(var.ssh_ingress_cidrs) > 0 && alltrue([for cidr in var.ssh_ingress_cidrs : can(cidrhost(cidr, 0))])
    error_message = "Provide at least one valid IPv4 or IPv6 CIDR for SSH access."
  }
}
