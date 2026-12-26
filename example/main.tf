# Hourly granularity has to be on in the Cost Explorer preferences of the
# account. Building needs nix.
#
#   tofu init && tofu apply
#
# Each morning the bucket has a file for each of the last days. What AWS
# charged on 26 December, hour by hour:
#
#   aws s3 cp s3://my-aws-costs/2026/12/26.json -

provider "aws" {
  region = "eu-central-1"
}

module "aws_costs" {
  source = "github.com/teranos/aws-cost-monitoring-service//infra"

  bucket   = "my-aws-costs"
  timezone = "Europe/Amsterdam"
}
