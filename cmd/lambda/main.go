package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"

	"recovery-quiz/internal/api"
	"recovery-quiz/internal/quiz"
	"recovery-quiz/internal/storage"
)

func main() {
	ctx := context.Background()

	tableName := os.Getenv("DYNAMODB_TABLE")
	if tableName == "" {
		log.Fatal("DYNAMODB_TABLE environment variable is required")
	}

	sessionSecret := os.Getenv("SESSION_SECRET")
	if sessionSecret == "" {
		log.Fatal("SESSION_SECRET environment variable is required")
	}

	awsCfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatalf("load aws config: %v", err)
	}

	var enc *storage.AESGCMEncryptor
	secretID := os.Getenv("ENCRYPTION_KEY_SECRET_ID")
	if secretID != "" {
		enc, err = storage.NewEncryptorFromSecretsManager(ctx, secretsmanager.NewFromConfig(awsCfg), secretID)
		if err != nil {
			log.Fatalf("load encryption key from secrets manager: %v", err)
		}
	}

	repo := storage.NewResultRepository(dynamodb.NewFromConfig(awsCfg), tableName, enc)

	handler := api.NewHandler(
		quiz.NewEngine(),
		repo,
		[]byte(sessionSecret),
	)

	lambda.Start(handler.HandleLambda)
}
