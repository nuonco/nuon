# Amazon Linux 2023 with the OS packages the runner boot needs, so an AWS
# Marketplace runner installs nothing at boot. The AMI IDs this produces go into
# RunnerAmiRegionMap in the runner/asg-marketplace template.
#
#   packer init images/runner-ami
#   packer build -var version=<version> -var 'ami_regions=["us-east-2","us-west-2"]' images/runner-ami
#
# Add -var architecture=arm64 for a Graviton AMI.

packer {
  required_plugins {
    amazon = {
      source  = "github.com/hashicorp/amazon"
      version = ">= 1.3.0"
    }
  }
}

variable "version" {
  type = string
}

variable "region" {
  type    = string
  default = "us-east-1"
}

variable "ami_regions" {
  type        = list(string)
  default     = []
  description = "Regions the AMI is copied to after it is built in var.region."
}

variable "ami_users" {
  type        = list(string)
  default     = []
  description = "Account IDs the AMI is shared with, such as the AWS Marketplace scanning account."
}

variable "architecture" {
  type        = string
  default     = "x86_64"
  description = "CPU architecture of the AMI: x86_64 or arm64."

  validation {
    condition     = contains(["x86_64", "arm64"], var.architecture)
    error_message = "The architecture must be x86_64 or arm64."
  }
}

variable "instance_type" {
  type        = string
  default     = ""
  description = "Build instance type. Defaults to t3.medium for x86_64 and t4g.medium for arm64."
}

locals {
  instance_type = var.instance_type != "" ? var.instance_type : (var.architecture == "arm64" ? "t4g.medium" : "t3.medium")
  ami_name      = "nuon-runner-al2023-${var.architecture}-${var.version}"
}

variable "subnet_id" {
  type    = string
  default = ""
}

# The template's dnf fallback boots this same alias, so both paths start from one base image.
data "amazon-parameterstore" "al2023" {
  name   = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-${var.architecture}"
  region = var.region
}

source "amazon-ebs" "runner" {
  region          = var.region
  ami_regions     = var.ami_regions
  ami_users       = var.ami_users
  ami_name        = local.ami_name
  ami_description = "Nuon runner: Amazon Linux 2023 with docker, jq, polkit and the CloudWatch agent"
  instance_type   = local.instance_type
  subnet_id       = var.subnet_id
  ssh_username    = "ec2-user"
  imds_support    = "v2.0"
  ena_support     = true

  source_ami = data.amazon-parameterstore.al2023.value

  launch_block_device_mappings {
    device_name           = "/dev/xvda"
    volume_size           = 30
    volume_type           = "gp3"
    encrypted             = true
    delete_on_termination = true
  }

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  tags = {
    Name                 = local.ami_name
    "runner.nuon.co/ami" = var.version
    source_ami           = "{{ .SourceAMI }}"
    source_ami_name      = "{{ .SourceAMIName }}"
  }
}

build {
  sources = ["source.amazon-ebs.runner"]

  provisioner "shell" {
    script          = "${path.root}/provision.sh"
    execute_command = "sudo -E bash '{{ .Path }}'"
  }
}
