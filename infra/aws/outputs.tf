output "vpc_id" {
  description = "ID of the isolated Cloudburst VPC."
  value       = aws_vpc.cloudburst.id
}

output "public_subnet_ids" {
  description = "Public subnet IDs keyed by the configured subnet name."
  value       = { for name, subnet in aws_subnet.public : name => subnet.id }
}

output "security_group_id" {
  description = "ID of the Terraform-managed Cloudburst VM security group."
  value       = aws_security_group.vm.id
}
