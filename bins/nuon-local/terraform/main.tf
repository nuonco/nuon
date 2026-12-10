terraform {
  required_version = ">= 1.5.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.0"
    }
  }
}

provider "aws" {
  region              = var.aws_region
  profile             = var.aws_profile
  allowed_account_ids = [var.aws_account_id]

  default_tags {
    tags = {
      ManagedBy = "nuon-local"
    }
  }
}

locals {
  bucket_suffix = "${var.aws_account_id}-${var.aws_region}"
  blob_bucket   = "${var.name_prefix}-blobs-${local.bucket_suffix}"
  cfn_bucket    = "${var.name_prefix}-cfn-templates-${local.bucket_suffix}"
  role_name     = "${var.name_prefix}-management-${var.aws_region}"
}

resource "aws_s3_bucket" "blobs" {
  bucket        = local.blob_bucket
  force_destroy = true
}

resource "aws_s3_bucket_public_access_block" "blobs" {
  bucket = aws_s3_bucket.blobs.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket" "cfn_templates" {
  bucket        = local.cfn_bucket
  force_destroy = true
}

resource "aws_s3_bucket_public_access_block" "cfn_templates" {
  bucket = aws_s3_bucket.cfn_templates.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

data "aws_iam_policy_document" "management_assume" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "AWS"
      identifiers = ["arn:aws:iam::${var.aws_account_id}:root"]
    }
  }
}

resource "aws_iam_role" "management" {
  name               = local.role_name
  assume_role_policy = data.aws_iam_policy_document.management_assume.json
}

data "aws_iam_policy_document" "management_permissions" {
  statement {
    sid    = "ECRManagement"
    effect = "Allow"
    actions = [
      "ecr:*",
    ]
    resources = ["*"]
  }

  statement {
    sid    = "S3Storage"
    effect = "Allow"
    actions = [
      "s3:GetBucketLocation",
      "s3:ListBucket",
      "s3:GetObject",
      "s3:PutObject",
      "s3:DeleteObject",
      "s3:AbortMultipartUpload",
      "s3:ListMultipartUploadParts",
      "s3:ListBucketMultipartUploads",
    ]
    resources = [
      aws_s3_bucket.blobs.arn,
      "${aws_s3_bucket.blobs.arn}/*",
      aws_s3_bucket.cfn_templates.arn,
      "${aws_s3_bucket.cfn_templates.arn}/*",
    ]
  }
}

resource "aws_iam_role_policy" "management" {
  name   = "${local.role_name}-policy"
  role   = aws_iam_role.management.id
  policy = data.aws_iam_policy_document.management_permissions.json
}
