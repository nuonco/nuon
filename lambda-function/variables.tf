variable "function_name" {
  type = string
}

variable "region" {
  type = string
}

variable "install_id" {
  type = string
}

variable "account_id" {
  type    = string
  default = ""
}

variable "boundary_stack_name" {
  type    = string
  default = ""
}
