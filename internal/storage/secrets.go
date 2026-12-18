package storage

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"

	apperrors "recovery-quiz/internal"
)

// SecretsManagerAPI defines the minimal AWS Secrets Manager surface used for loading keys.
type SecretsManagerAPI interface {
	GetSecretValue(ctx context.Context, params *secretsmanager.GetSecretValueInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
}

// SecretProvider retrieves secret values by ID or ARN.
type SecretProvider interface {
	GetSecret(ctx context.Context, secretID string) (string, error)
}

// SecretsManagerProvider loads secrets from AWS Secrets Manager.
type SecretsManagerProvider struct {
	client SecretsManagerAPI
}

// NewSecretsManagerProvider creates a provider backed by AWS Secrets Manager.
func NewSecretsManagerProvider(client SecretsManagerAPI) *SecretsManagerProvider {
	return &SecretsManagerProvider{client: client}
}

// GetSecret fetches the secret value. If the secret is stored as JSON with an
// "encryptionKey" field, that field is extracted; otherwise the raw string is returned.
func (p *SecretsManagerProvider) GetSecret(ctx context.Context, secretID string) (string, error) {
	if secretID == "" {
		return "", apperrors.ErrInvalidEncryptionKey
	}

	out, err := p.client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(secretID),
	})
	if err != nil {
		return "", fmt.Errorf("secretsmanager GetSecretValue %s: %w", secretID, err)
	}

	raw := aws.ToString(out.SecretString)
	if raw == "" {
		return "", apperrors.ErrInvalidEncryptionKey
	}

	var parsed struct {
		EncryptionKey string `json:"encryptionKey"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil && parsed.EncryptionKey != "" {
		return parsed.EncryptionKey, nil
	}
	return raw, nil
}

// NewEncryptorFromSecretsManager loads an AES-256-GCM encryptor from a SecretProvider.
func NewEncryptorFromSecretsManager(ctx context.Context, provider SecretProvider, secretID string) (*AESGCMEncryptor, error) {
	keyStr, err := provider.GetSecret(ctx, secretID)
	if err != nil {
		return nil, err
	}
	return NewAESGCMEncryptorFromBase64(keyStr)
}
