variable "name" {
  type    = string
  default = "aws-cost-monitoring-service"
}

variable "bucket" {
  type = string
}

variable "days" {
  type    = number
  default = 2

  validation {
    condition     = var.days >= 1 && floor(var.days) == var.days
    error_message = "days is a whole number, 1 or more."
  }
}

variable "schedule" {
  type    = string
  default = "cron(0 7 * * ? *)"
}

variable "timezone" {
  type    = string
  default = "UTC"
}
