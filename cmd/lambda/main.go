package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"

	"recovery-quiz/internal/api"
	"recovery-quiz/internal/quiz"
	"recovery-quiz/internal/storage"
)

func main() {
	ctx := context.Background()

	bucket := os.Getenv("S3_BUCKET")
	if bucket == "" {
		log.Fatal("S3_BUCKET environment variable is required")
	}

	awsCfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatalf("load aws config: %v", err)
	}

	var objects storage.ObjectStorer = storage.NewS3ObjectStorer(s3.NewFromConfig(awsCfg), bucket)

	secretID := os.Getenv("ENCRYPTION_KEY_SECRET_ID")
	if secretID != "" {
		smProvider := storage.NewSecretsManagerProvider(secretsmanager.NewFromConfig(awsCfg))
		enc, err := storage.NewEncryptorFromSecretsManager(ctx, smProvider, secretID)
		if err != nil {
			log.Fatalf("load encryption key from secrets manager: %v", err)
		}
		objects = storage.NewEncryptedObjectStorer(objects, enc)
	}

	handler := api.NewHandler(
		quiz.NewEngine(),
		storage.NewResultRepository(objects),
	)

	lambda.Start(handler.HandleLambda)
}
