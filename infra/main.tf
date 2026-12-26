locals {
  source = "${path.module}/../lambda"
  zip    = "${local.source}/build/lambda.zip"

  source_hash = sha256(join("", [
    for f in ["main.go", "go.mod", "go.sum", "../flake.nix", "../flake.lock"] :
    filesha256("${local.source}/${f}")
  ]))
}

resource "terraform_data" "build" {
  triggers_replace = local.source_hash
  input            = local.source_hash

  provisioner "local-exec" {
    working_dir = local.source
    environment = {
      GOTOOLCHAIN = "local"
      GOOS        = "linux"
      GOARCH      = "arm64"
      CGO_ENABLED = "0"
    }
    command = "rm -rf build && nix develop path:$(cd .. && pwd) --command go build -trimpath -tags lambda.norpc -o build/bootstrap . && zip -j -X build/lambda.zip build/bootstrap"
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

resource "aws_cloudwatch_log_group" "lambda" {
  name              = "/aws/lambda/${var.name}"
  retention_in_days = 30
}

resource "aws_iam_role" "lambda" {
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

resource "aws_iam_role_policy" "lambda" {
  name = "read-cost-write-bucket"
  role = aws_iam_role.lambda.id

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
        Resource = "${aws_cloudwatch_log_group.lambda.arn}:*"
      },
    ]
  })
}

resource "aws_lambda_function" "lambda" {
  function_name    = var.name
  role             = aws_iam_role.lambda.arn
  runtime          = "provided.al2023"
  architectures    = ["arm64"]
  handler          = "bootstrap"
  filename         = local.zip
  source_code_hash = terraform_data.build.output
  memory_size      = 128
  timeout          = 300

  environment {
    variables = {
      BUCKET = aws_s3_bucket.costs.id
    }
  }

  depends_on = [
    terraform_data.build,
    aws_cloudwatch_log_group.lambda,
    aws_iam_role_policy.lambda,
  ]
}

resource "aws_iam_role" "schedule" {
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

resource "aws_iam_role_policy" "schedule" {
  name = "invoke"
  role = aws_iam_role.schedule.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["lambda:InvokeFunction"]
      Resource = aws_lambda_function.lambda.arn
    }]
  })
}

resource "aws_scheduler_schedule" "daily" {
  name                         = "${var.name}-daily"
  schedule_expression          = var.schedule
  schedule_expression_timezone = var.timezone

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = aws_lambda_function.lambda.arn
    role_arn = aws_iam_role.schedule.arn
  }
}
