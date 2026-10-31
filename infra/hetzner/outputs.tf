output "firewall_id" {
  description = "ID of the Terraform-managed Cloudburst firewall."
  value       = hcloud_firewall.cloudburst_vm.id
}
