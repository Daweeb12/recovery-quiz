package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"

	"recovery-quiz/internal/api"
	"recovery-quiz/internal/quiz"
	"recovery-quiz/internal/storage"
)

// Config holds local server settings populated from CLI flags and environment variables.
type Config struct {
	Addr                  string        `json:"addr"`
	ReadTimeout           time.Duration `json:"readTimeout"`
	WriteTimeout          time.Duration `json:"writeTimeout"`
	IdleTimeout           time.Duration `json:"idleTimeout"`
	DynamoDBTable         string        `json:"dynamodbTable"`
	DynamoDBEndpoint      string        `json:"dynamodbEndpoint"`
	AWSRegion             string        `json:"awsRegion"`
	EncryptionKeySecretID string        `json:"encryptionKeySecretId"`
	LocalEncryptionKey    string        `json:"localEncryptionKey"`
	SessionSecret         string        `json:"sessionSecret"`
	QuizYAMLPath          string        `json:"quizYamlPath"`
	AllowedOrigin         string        `json:"allowedOrigin"`
}

var (
	flagAddr                  = flag.String("addr", "", "HTTP listen address (default :8080 or ADDR)")
	flagReadTimeout           = flag.Duration("read-timeout", 0, "HTTP server read timeout (default 10s)")
	flagWriteTimeout          = flag.Duration("write-timeout", 0, "HTTP server write timeout (default 15s)")
	flagIdleTimeout           = flag.Duration("idle-timeout", 0, "HTTP server idle timeout (default 60s)")
	flagDynamoDBTable         = flag.String("dynamodb-table", "", "DynamoDB table name (default recovery-quiz-local or DYNAMODB_TABLE)")
	flagDynamoDBEndpoint      = flag.String("dynamodb-endpoint", "", "DynamoDB endpoint URL for DynamoDB Local (default http://localhost:8000 or DYNAMODB_ENDPOINT)")
	flagAWSRegion             = flag.String("aws-region", "", "AWS region (default eu-central-1 or AWS_REGION)")
	flagEncryptionKeySecretID = flag.String("encryption-key-secret-id", "", "AWS Secrets Manager secret ID/ARN (or ENCRYPTION_KEY_SECRET_ID)")
	flagLocalEncryptionKey    = flag.String("local-encryption-key", "", "Local AES-256 key/passphrase (or LOCAL_ENCRYPTION_KEY)")
	flagSessionSecret         = flag.String("session-secret", "", "HMAC secret for signing session JWTs (default local-dev-session-secret or SESSION_SECRET)")
	flagQuizYAMLPath          = flag.String("quiz-yaml", "", "Optional path to external quiz.yaml (or QUIZ_YAML_PATH)")
	flagAllowedOrigin         = flag.String("allowed-origin", "", "CORS Access-Control-Allow-Origin (default * or ALLOWED_ORIGIN)")
)

func loadConfig() Config {
	flag.Parse()

	cfg := Config{
		Addr:                  resolveString(*flagAddr, "ADDR", ":8080"),
		ReadTimeout:           resolveDuration(*flagReadTimeout, "READ_TIMEOUT", 10*time.Second),
		WriteTimeout:          resolveDuration(*flagWriteTimeout, "WRITE_TIMEOUT", 15*time.Second),
		IdleTimeout:           resolveDuration(*flagIdleTimeout, "IDLE_TIMEOUT", 60*time.Second),
		DynamoDBTable:         resolveString(*flagDynamoDBTable, "DYNAMODB_TABLE", "recovery-quiz-local"),
		DynamoDBEndpoint:      resolveEndpoint(*flagDynamoDBEndpoint, "DYNAMODB_ENDPOINT", "http://localhost:8000"),
		AWSRegion:             resolveString(*flagAWSRegion, "AWS_REGION", "eu-central-1"),
		EncryptionKeySecretID: resolveString(*flagEncryptionKeySecretID, "ENCRYPTION_KEY_SECRET_ID", ""),
		LocalEncryptionKey:    resolveString(*flagLocalEncryptionKey, "LOCAL_ENCRYPTION_KEY", ""),
		SessionSecret:         resolveString(*flagSessionSecret, "SESSION_SECRET", "local-dev-session-secret"),
		QuizYAMLPath:          resolveString(*flagQuizYAMLPath, "QUIZ_YAML_PATH", ""),
		AllowedOrigin:         resolveString(*flagAllowedOrigin, "ALLOWED_ORIGIN", "*"),
	}
	return cfg
}

func resolveString(flagVal, envKey, fallback string) string {
	if flagVal != "" {
		return flagVal
	}
	if envVal := os.Getenv(envKey); envVal != "" {
		return envVal
	}
	return fallback
}

// resolveEndpoint allows setting DYNAMODB_ENDPOINT="" explicitly to target AWS DynamoDB directly.
func resolveEndpoint(flagVal, envKey, fallback string) string {
	if flagVal != "" {
		return flagVal
	}
	if envVal, ok := os.LookupEnv(envKey); ok {
		return envVal
	}
	return fallback
}

func resolveDuration(flagVal time.Duration, envKey string, fallback time.Duration) time.Duration {
	if flagVal > 0 {
		return flagVal
	}
	if envVal := os.Getenv(envKey); envVal != "" {
		if d, err := time.ParseDuration(envVal); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}

func main() {
	cfg := loadConfig()

	if err := run(context.Background(), cfg); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func run(ctx context.Context, cfg Config) error {
	if cfg.AllowedOrigin != "" {
		_ = os.Setenv("ALLOWED_ORIGIN", cfg.AllowedOrigin)
	}

	repo, err := buildResultRepository(ctx, cfg)
	if err != nil {
		return err
	}

	engine, err := buildQuizEngine(cfg)
	if err != nil {
		return err
	}

	handler := api.NewHandler(engine, repo, []byte(cfg.SessionSecret))

	srv := &http.Server{
		Addr:         cfg.Addr,
		Handler:      handler,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf(
			"Recovery Quiz local API listening on http://localhost%s (storage=%s, table=%s, endpoint=%s, allowedOrigin=%s)",
			cfg.Addr, repo.Mode(), cfg.DynamoDBTable, cfg.DynamoDBEndpoint, cfg.AllowedOrigin,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return err
	case sig := <-sigCh:
		log.Printf("received %s, shutting down...", sig)
		shutdownCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

func buildResultRepository(ctx context.Context, cfg Config) (*storage.ResultRepository, error) {
	opts := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion(cfg.AWSRegion),
	}
	if cfg.DynamoDBEndpoint != "" && os.Getenv("AWS_ACCESS_KEY_ID") == "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider("local", "local", ""),
		))
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, err
	}

	var enc *storage.AESGCMEncryptor
	switch {
	case cfg.EncryptionKeySecretID != "":
		enc, err = storage.NewEncryptorFromSecretsManager(ctx, secretsmanager.NewFromConfig(awsCfg), cfg.EncryptionKeySecretID)
		if err != nil {
			return nil, err
		}
	case cfg.LocalEncryptionKey != "":
		enc, err = storage.NewAESGCMEncryptorFromBase64(cfg.LocalEncryptionKey)
		if err != nil {
			return nil, err
		}
	}

	ddbClient := dynamodb.NewFromConfig(awsCfg, func(o *dynamodb.Options) {
		if cfg.DynamoDBEndpoint != "" {
			o.BaseEndpoint = aws.String(cfg.DynamoDBEndpoint)
		}
	})

	repo := storage.NewResultRepository(ddbClient, cfg.DynamoDBTable, enc)
	if cfg.DynamoDBEndpoint != "" {
		if err := repo.EnsureTable(ctx); err != nil {
			return nil, err
		}
	}
	return repo, nil
}

func buildQuizEngine(cfg Config) (*quiz.Engine, error) {
	if cfg.QuizYAMLPath != "" {
		data, err := os.ReadFile(cfg.QuizYAMLPath)
		if err != nil {
			return nil, err
		}
		return quiz.NewEngineFromYAML(data)
	}
	return quiz.NewEngine(), nil
}
