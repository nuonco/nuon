output "aws_account_id" {
  value = var.aws_account_id
}

output "aws_region" {
  value = var.aws_region
}

output "blob_storage_bucket" {
  value = aws_s3_bucket.blobs.bucket
}

output "cfn_template_bucket" {
  value = aws_s3_bucket.cfn_templates.bucket
}

output "management_iam_role_arn" {
  value = aws_iam_role.management.arn
}

output "management_ecr_registry_id" {
  value = var.aws_account_id
}

output "nuon_local_env" {
  description = "Environment variables to export before running `nuon-local init`"
  value       = <<-EOT
    export NUON_LOCAL_AWS_ACCOUNT_ID=${var.aws_account_id}
    export NUON_LOCAL_AWS_REGION=${var.aws_region}
    export NUON_LOCAL_BLOB_STORAGE_BUCKET=${aws_s3_bucket.blobs.bucket}
    export NUON_LOCAL_CFN_TEMPLATE_BUCKET=${aws_s3_bucket.cfn_templates.bucket}
    export NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN=${aws_iam_role.management.arn}
  EOT
}
