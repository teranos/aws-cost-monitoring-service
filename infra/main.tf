locals {
  aws_cost_source = "${path.module}/../lambda"
  aws_cost_zip    = "${local.aws_cost_source}/build/aws-cost.zip"

  aws_cost_source_hash = sha256(join("", [
    for f in ["main.go", "go.mod", "go.sum", "../flake.nix", "../flake.lock"] :
    filesha256("${local.aws_cost_source}/${f}")
  ]))
}

resource "terraform_data" "aws_cost_build" {
  triggers_replace = local.aws_cost_source_hash
  input            = local.aws_cost_source_hash

  provisioner "local-exec" {
    working_dir = local.aws_cost_source
    environment = {
      GOTOOLCHAIN = "local"
      GOOS        = "linux"
      GOARCH      = "arm64"
      CGO_ENABLED = "0"
    }
    command = "rm -rf build && nix develop .. --command sh -c 'go build -trimpath -tags lambda.norpc -o build/bootstrap . && zip -j -X build/aws-cost.zip build/bootstrap'"
  }
}

resource "aws_s3_bucket" "costs" {
  bucket = var.bucket
}

resource "aws_s3_bucket_public_access_block" "costs" {
  bucket                  = aws_s3_bucket.costs.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_cloudwatch_log_group" "aws_cost" {
  name              = "/aws/lambda/${var.name}"
  retention_in_days = 30
}

resource "aws_iam_role" "aws_cost" {
  name = var.name

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "lambda.amazonaws.com" }
      Action    = "sts:AssumeRole"
    }]
  })
}

resource "aws_iam_role_policy" "aws_cost" {
  name = "read-cost-write-bucket"
  role = aws_iam_role.aws_cost.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid      = "CostExplorerRead"
        Effect   = "Allow"
        Action   = ["ce:GetCostAndUsage"]
        Resource = "*"
      },
      {
        Sid      = "CostsWrite"
        Effect   = "Allow"
        Action   = ["s3:PutObject"]
        Resource = "${aws_s3_bucket.costs.arn}/*"
      },
      {
        Sid      = "LogsWrite"
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.aws_cost.arn}:*"
      },
    ]
  })
}

resource "aws_lambda_function" "aws_cost" {
  function_name    = var.name
  role             = aws_iam_role.aws_cost.arn
  runtime          = "provided.al2023"
  architectures    = ["arm64"]
  handler          = "bootstrap"
  filename         = local.aws_cost_zip
  source_code_hash = terraform_data.aws_cost_build.output
  memory_size      = 128
  timeout          = 300

  environment {
    variables = {
      BUCKET = aws_s3_bucket.costs.id
      DAYS   = tostring(var.days)
    }
  }

  depends_on = [
    terraform_data.aws_cost_build,
    aws_cloudwatch_log_group.aws_cost,
    aws_iam_role_policy.aws_cost,
  ]
}

resource "aws_iam_role" "aws_cost_schedule" {
  name = "${var.name}-schedule"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "scheduler.amazonaws.com" }
      Action    = "sts:AssumeRole"
    }]
  })
}

resource "aws_iam_role_policy" "aws_cost_schedule" {
  name = "invoke-aws-cost"
  role = aws_iam_role.aws_cost_schedule.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["lambda:InvokeFunction"]
      Resource = aws_lambda_function.aws_cost.arn
    }]
  })
}

resource "aws_scheduler_schedule" "aws_cost" {
  name                         = "${var.name}-daily"
  schedule_expression          = var.schedule
  schedule_expression_timezone = var.timezone

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = aws_lambda_function.aws_cost.arn
    role_arn = aws_iam_role.aws_cost_schedule.arn
  }
}
