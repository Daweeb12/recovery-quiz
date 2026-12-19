# Possible Improvements

## Infrastructure & Security

- **DynamoDB KMS Server-Side Encryption (`server_side_encryption`)**: Disabled in `infra/main.tf` due to AWS Free Tier limitations (enabling `server_side_encryption` switches DynamoDB from the free AWS-owned key to the AWS-managed KMS key `alias/aws/dynamodb`, which incurs KMS API request charges beyond the free allowance). Note that DynamoDB still encrypts data at rest using an AWS-owned key by default, and quiz payloads are additionally encrypted at the application layer with AES-256-GCM. For production, re-enable `server_side_encryption` with a dedicated KMS key (`aws/dynamodb` or a customer-managed key).

- **Adding a staging environment** due to free plan limitations I left only a dev environment and did not add a prod one 

- **API Gateway (HTTP API) Rate Limiting & Throttling**: The Lambda Function URL currently relies on `reserved_concurrent_executions = 5` in `infra/main.tf` as a free concurrency cap (~50 RPS max), since Function URLs do not support native per-route or burst throttling. For production, place **Amazon API Gateway (HTTP API)** in front of Lambda to enforce explicit steady-state and burst rate limits per route (and optionally CloudFront + AWS WAF for per-IP rate limiting).




