output "api_endpoint" {
  description = "Public HTTPS Lambda Function URL of the Recovery Quiz API"
  value       = aws_lambda_function_url.app.function_url
}

output "dynamodb_table_name" {
  description = "Amazon DynamoDB table storing encrypted user quiz results"
  value       = aws_dynamodb_table.quiz_results.name
}

output "encryption_key_secret_arn" {
  description = "AWS Secrets Manager ARN for the AES-256 encryption key"
  value       = aws_secretsmanager_secret.encryption_key.arn
}

output "lambda_function_name" {
  description = "Deployed AWS Lambda function name"
  value       = aws_lambda_function.app.function_name
}
