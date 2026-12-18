variable "aws_account_id" {
  description = "AWS account ID where nuon-local ECR and S3 resources will be created"
  type        = string

  validation {
    condition     = can(regex("^[0-9]{12}$", var.aws_account_id))
    error_message = "aws_account_id must be a 12-digit AWS account ID."
  }
}

variable "aws_region" {
  description = "AWS region for nuon-local S3 buckets and ECR management"
  type        = string
}

variable "name_prefix" {
  description = "Prefix for created AWS resource names"
  type        = string
  default     = "nuon-local"
}

variable "aws_profile" {
  description = "Optional AWS CLI profile to use for Terraform"
  type        = string
  default     = null
}
