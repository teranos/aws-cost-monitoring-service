variable "name" {
  type    = string
  default = "aws-cost-monitoring-service"
}

variable "bucket" {
  type = string
}

variable "schedule" {
  type    = string
  default = "cron(0 7 * * ? *)"
}

variable "timezone" {
  type    = string
  default = "UTC"
}
