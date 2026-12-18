variable "aws_region" {
  description = "AWS region to deploy the Recovery Quiz stack"
  type        = string
  default     = "eu-central-1"
}

variable "project_name" {
  description = "Project prefix for AWS resource names"
  type        = string
  default     = "recovery-quiz"
}

variable "environment" {
  description = "Deployment environment (dev, staging, prod)"
  type        = string
  default     = "dev"
}

variable "lambda_architecture" {
  description = "Lambda CPU architecture (arm64 or x86_64)"
  type        = string
  default     = "arm64"
}

variable "allowed_origin" {
  description = "Allowed CORS origin for the frontend (e.g. https://your-app.vercel.app or *)"
  type        = string
  default     = "*"
}
