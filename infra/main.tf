terraform {
  required_version = ">= 1.10.0"

  backend "s3" {
    key          = "recovery-quiz/dev/terraform.tfstate"
    region       = "us-east-1"
    encrypt      = true
    use_lockfile = true
  }

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
    }
  }
}

provider "aws" {
  region = var.aws_region
}

resource "random_id" "suffix" {
  byte_length = 4
}

resource "aws_dynamodb_table" "quiz_results" {
  name           = "${var.project_name}-${var.environment}-results-${random_id.suffix.hex}"
  billing_mode   = "PROVISIONED"
  read_capacity  = 5
  write_capacity = 5
  hash_key       = "user_id"
  range_key      = "result_sk"

  attribute {
    name = "user_id"
    type = "S"
  }

  attribute {
    name = "result_sk"
    type = "S"
  }

  point_in_time_recovery {
    enabled = false
  }
}


resource "random_bytes" "encryption_key" {
  length = 32
}

resource "random_bytes" "session_secret" {
  length = 32
}

resource "aws_secretsmanager_secret" "encryption_key" {
  name                    = "${var.project_name}/${var.environment}/encryption-key-${random_id.suffix.hex}"
  description             = "AES-256 encryption key for Recovery Quiz DynamoDB item payloads"
  recovery_window_in_days = 0
}

resource "aws_secretsmanager_secret_version" "encryption_key" {
  secret_id = aws_secretsmanager_secret.encryption_key.id
  secret_string = jsonencode({
    encryptionKey = random_bytes.encryption_key.base64
  })
}


resource "aws_iam_role" "lambda_exec" {
  name = "${var.project_name}-${var.environment}-lambda-role-${random_id.suffix.hex}"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Action = "sts:AssumeRole"
      Effect = "Allow"
      Principal = {
        Service = "lambda.amazonaws.com"
      }
    }]
  })
}

resource "aws_iam_role_policy_attachment" "lambda_logs" {
  role       = aws_iam_role.lambda_exec.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"
}

resource "aws_iam_role_policy" "lambda_dynamodb_and_secrets" {
  name = "${var.project_name}-${var.environment}-dynamodb-secrets"
  role = aws_iam_role.lambda_exec.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid    = "DynamoDBResultsAccess"
        Effect = "Allow"
        Action = [
          "dynamodb:PutItem",
          "dynamodb:Query",
          "dynamodb:GetItem",
          "dynamodb:DeleteItem"
        ]
        Resource = aws_dynamodb_table.quiz_results.arn
      },
      {
        Sid      = "SecretsManagerReadKey"
        Effect   = "Allow"
        Action   = ["secretsmanager:GetSecretValue"]
        Resource = aws_secretsmanager_secret.encryption_key.arn
      }
    ]
  })
}


resource "aws_cloudwatch_log_group" "lambda_logs" {
  name              = "/aws/lambda/${var.project_name}-${var.environment}"
  retention_in_days = 3
}

resource "aws_lambda_function" "app" {
  function_name    = "${var.project_name}-${var.environment}"
  role             = aws_iam_role.lambda_exec.arn
  runtime          = "provided.al2023"
  handler          = "bootstrap"
  architectures    = [var.lambda_architecture]
  filename         = "${path.module}/../build/function.zip"
  source_code_hash = filebase64sha256("${path.module}/../build/function.zip")
  memory_size      = 256
  timeout          = 15

  depends_on = [aws_cloudwatch_log_group.lambda_logs]

  environment {
    variables = {
      DYNAMODB_TABLE           = aws_dynamodb_table.quiz_results.name
      ENCRYPTION_KEY_SECRET_ID = aws_secretsmanager_secret.encryption_key.arn
      SESSION_SECRET           = random_bytes.session_secret.base64
      # Handled natively by aws_lambda_function_url.app.cors to avoid duplicate CORS headers
      ALLOWED_ORIGIN = ""
    }
  }
}

resource "aws_lambda_function_url" "app" {
  function_name      = aws_lambda_function.app.function_name
  authorization_type = "NONE"

  cors {
    allow_origins = [var.allowed_origin]
    allow_methods = ["GET", "POST"]
    allow_headers = ["content-type", "authorization"]
    max_age       = 3600
  }
}

resource "aws_lambda_permission" "function_url_invoke" {
  statement_id  = "FunctionURLAllowInvokeAction"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.app.function_name
  principal     = "*"
}
