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

// NewEncryptorFromSecretsManager loads an AES-256-GCM encryptor from AWS Secrets Manager.
// If the secret is stored as JSON with an "encryptionKey" field, that field is extracted;
// otherwise the raw secret string is used.
func NewEncryptorFromSecretsManager(ctx context.Context, client SecretsManagerAPI, secretID string) (*AESGCMEncryptor, error) {
	if secretID == "" {
		return nil, apperrors.ErrInvalidEncryptionKey
	}

	out, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(secretID),
	})
	if err != nil {
		return nil, fmt.Errorf("secretsmanager GetSecretValue %s: %w", secretID, err)
	}

	raw := aws.ToString(out.SecretString)
	if raw == "" {
		return nil, apperrors.ErrInvalidEncryptionKey
	}

	var parsed struct {
		EncryptionKey string `json:"encryptionKey"`
	}
	keyStr := raw
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil && parsed.EncryptionKey != "" {
		keyStr = parsed.EncryptionKey
	}
	return NewAESGCMEncryptorFromBase64(keyStr)
}
