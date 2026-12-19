package storage

import (
	"bytes"
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"

	apperrors "recovery-quiz/internal"
	"recovery-quiz/internal/quiz"
)

type fakeDynamoDBClient struct {
	mu     sync.RWMutex
	tables map[string]bool
	items  map[string]map[string]map[string]types.AttributeValue // table -> "pk|sk" -> item
}

func newFakeDynamoDBClient() *fakeDynamoDBClient {
	return &fakeDynamoDBClient{
		tables: map[string]bool{},
		items:  map[string]map[string]map[string]types.AttributeValue{},
	}
}

func (f *fakeDynamoDBClient) DescribeTable(_ context.Context, params *dynamodb.DescribeTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if !f.tables[aws.ToString(params.TableName)] {
		return nil, &types.ResourceNotFoundException{Message: aws.String("table not found")}
	}
	return &dynamodb.DescribeTableOutput{}, nil
}

func (f *fakeDynamoDBClient) CreateTable(_ context.Context, params *dynamodb.CreateTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.CreateTableOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := aws.ToString(params.TableName)
	f.tables[name] = true
	if f.items[name] == nil {
		f.items[name] = map[string]map[string]types.AttributeValue{}
	}
	return &dynamodb.CreateTableOutput{}, nil
}

func (f *fakeDynamoDBClient) PutItem(_ context.Context, params *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	table := aws.ToString(params.TableName)
	if f.items[table] == nil {
		f.items[table] = map[string]map[string]types.AttributeValue{}
	}
	pk := params.Item[attrUserID].(*types.AttributeValueMemberS).Value
	sk := params.Item[attrResultSK].(*types.AttributeValueMemberS).Value
	f.items[table][pk+"|"+sk] = params.Item
	return &dynamodb.PutItemOutput{}, nil
}

func (f *fakeDynamoDBClient) Query(_ context.Context, params *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	table := aws.ToString(params.TableName)
	uid := params.ExpressionAttributeValues[":uid"].(*types.AttributeValueMemberS).Value

	var matched []map[string]types.AttributeValue
	for _, item := range f.items[table] {
		if item[attrUserID].(*types.AttributeValueMemberS).Value == uid {
			matched = append(matched, item)
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		a := matched[i][attrResultSK].(*types.AttributeValueMemberS).Value
		b := matched[j][attrResultSK].(*types.AttributeValueMemberS).Value
		if params.ScanIndexForward != nil && !*params.ScanIndexForward {
			return a > b
		}
		return a < b
	})
	return &dynamodb.QueryOutput{Items: matched}, nil
}

func (f *fakeDynamoDBClient) DeleteItem(_ context.Context, params *dynamodb.DeleteItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	table := aws.ToString(params.TableName)
	pk := params.Key[attrUserID].(*types.AttributeValueMemberS).Value
	sk := params.Key[attrResultSK].(*types.AttributeValueMemberS).Value
	delete(f.items[table], pk+"|"+sk)
	return &dynamodb.DeleteItemOutput{}, nil
}

func TestDynamoDBResultRepositoryEncryptedCRUD(t *testing.T) {
	client := newFakeDynamoDBClient()
	enc, err := NewAESGCMEncryptorFromBase64("repo-test-key")
	if err != nil {
		t.Fatalf("create encryptor: %v", err)
	}
	repo := NewResultRepository(client, "recovery-quiz-test", enc)

	if repo.Mode() != "dynamodb+encrypted" {
		t.Fatalf("expected mode dynamodb+encrypted, got %q", repo.Mode())
	}

	ctx := context.Background()
	if err := repo.EnsureTable(ctx); err != nil {
		t.Fatalf("ensure table: %v", err)
	}
	// Second EnsureTable should be a no-op.
	if err := repo.EnsureTable(ctx); err != nil {
		t.Fatalf("ensure table idempotent: %v", err)
	}

	older := &quiz.QuizResult{
		ID:          "res-1",
		UserID:      "alex_1",
		Score:       55,
		CompletedAt: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC),
	}
	newer := &quiz.QuizResult{
		ID:          "res-2",
		UserID:      "alex_1",
		Score:       88,
		CompletedAt: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC),
	}

	if err := repo.SaveResult(ctx, older); err != nil {
		t.Fatalf("save older: %v", err)
	}
	if err := repo.SaveResult(ctx, newer); err != nil {
		t.Fatalf("save newer: %v", err)
	}

	// Verify the raw payload stored in DynamoDB is actually encrypted (not plaintext JSON).
	rawItem := client.items["recovery-quiz-test"]["alex_1|"+ResultSortKey(older)]
	rawPayload := rawItem[attrPayload].(*types.AttributeValueMemberB).Value
	if bytes.Contains(rawPayload, []byte("res-1")) {
		t.Fatalf("expected DynamoDB payload to be encrypted, found plaintext")
	}

	// Verify ListResults decrypts and orders newest first.
	list, err := repo.ListResults(ctx, "alex_1")
	if err != nil {
		t.Fatalf("list results: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 results, got %d", len(list))
	}
	if list[0].ID != "res-2" || list[1].ID != "res-1" {
		t.Fatalf("expected newest-first order [res-2, res-1], got [%s, %s]", list[0].ID, list[1].ID)
	}

	// Verify decryption fails with a wrong key.
	wrongEnc, _ := NewAESGCMEncryptorFromBase64("different-wrong-key")
	wrongRepo := NewResultRepository(client, "recovery-quiz-test", wrongEnc)
	if _, err := wrongRepo.ListResults(ctx, "alex_1"); !errors.Is(err, apperrors.ErrDecryptionFailed) {
		t.Fatalf("expected ErrDecryptionFailed with wrong key, got %v", err)
	}

	// Verify DeleteResult removes the item.
	if err := repo.DeleteResult(ctx, "alex_1", ResultSortKey(older)); err != nil {
		t.Fatalf("delete older: %v", err)
	}
	afterDelete, err := repo.ListResults(ctx, "alex_1")
	if err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	if len(afterDelete) != 1 || afterDelete[0].ID != "res-2" {
		t.Fatalf("expected only res-2 after delete, got %+v", afterDelete)
	}
}

func TestDynamoDBResultRepositoryUnencrypted(t *testing.T) {
	client := newFakeDynamoDBClient()
	repo := NewResultRepository(client, "recovery-quiz-plain")
	if repo.Mode() != "dynamodb" {
		t.Fatalf("expected mode dynamodb, got %q", repo.Mode())
	}

	res := &quiz.QuizResult{
		ID:          "abc123",
		UserID:      "runner-42",
		Score:       76,
		CompletedAt: time.Now().UTC(),
	}
	ctx := context.Background()
	if err := repo.SaveResult(ctx, res); err != nil {
		t.Fatalf("save result: %v", err)
	}

	list, err := repo.ListResults(ctx, "runner-42")
	if err != nil {
		t.Fatalf("list results: %v", err)
	}
	if len(list) != 1 || list[0].Score != 76 {
		t.Fatalf("unexpected results: %+v", list)
	}
}

func TestValidateUserIDRejectsTraversal(t *testing.T) {
	badIDs := []string{"", "../etc", "user/sub", "has space", "bad@email.com"}
	for _, id := range badIDs {
		err := ValidateUserID(id)
		if !errors.Is(err, apperrors.ErrInvalidUserID) {
			t.Errorf("expected ErrInvalidUserID for %q, got %v", id, err)
		}
	}
}

type fakeSecretsManager struct {
	secrets map[string]string
}

func (f *fakeSecretsManager) GetSecretValue(_ context.Context, params *secretsmanager.GetSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	val, ok := f.secrets[aws.ToString(params.SecretId)]
	if !ok {
		return nil, errors.New("secret not found")
	}
	return &secretsmanager.GetSecretValueOutput{SecretString: aws.String(val)}, nil
}

func TestSecretsManagerLoadsEncryptor(t *testing.T) {
	sm := &fakeSecretsManager{
		secrets: map[string]string{
			"recovery-quiz/key-json": `{"encryptionKey":"my-secret-passphrase-from-sm"}`,
		},
	}
	enc, err := NewEncryptorFromSecretsManager(context.Background(), sm, "recovery-quiz/key-json")
	if err != nil {
		t.Fatalf("load encryptor from secrets manager: %v", err)
	}

	ct, err := enc.Encrypt([]byte("hello"))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	pt, err := enc.Decrypt(ct)
	if err != nil || string(pt) != "hello" {
		t.Fatalf("decrypt failed: pt=%q err=%v", pt, err)
	}
}

func TestStorageAndCryptoEdgeCases(t *testing.T) {
	t.Run("ValidateResultKey rejects invalid keys", func(t *testing.T) {
		badKeys := []string{"", "/leading", "../traversal", `back\slash`}
		for _, k := range badKeys {
			if err := ValidateResultKey(k); !errors.Is(err, apperrors.ErrInvalidObjectKey) {
				t.Errorf("expected ErrInvalidObjectKey for %q, got %v", k, err)
			}
		}
	})

	t.Run("NewAESGCMEncryptor rejects non-32-byte key", func(t *testing.T) {
		if _, err := NewAESGCMEncryptor([]byte("short")); !errors.Is(err, apperrors.ErrInvalidEncryptionKey) {
			t.Fatalf("expected ErrInvalidEncryptionKey, got %v", err)
		}
		if _, err := NewAESGCMEncryptorFromBase64(""); !errors.Is(err, apperrors.ErrInvalidEncryptionKey) {
			t.Fatalf("expected ErrInvalidEncryptionKey for empty string, got %v", err)
		}
	})

	t.Run("Decrypt rejects truncated ciphertext", func(t *testing.T) {
		enc, _ := NewAESGCMEncryptorFromBase64("edge-case-key")
		if _, err := enc.Decrypt([]byte("short")); !errors.Is(err, apperrors.ErrDecryptionFailed) {
			t.Fatalf("expected ErrDecryptionFailed, got %v", err)
		}
	})

	t.Run("ListResults fails when item is encrypted without encryptor", func(t *testing.T) {
		client := newFakeDynamoDBClient()
		enc, _ := NewAESGCMEncryptorFromBase64("secret-key")
		encRepo := NewResultRepository(client, "tbl", enc)
		plainRepo := NewResultRepository(client, "tbl")

		res := &quiz.QuizResult{ID: "r1", UserID: "u1", Score: 90, CompletedAt: time.Now().UTC()}
		if err := encRepo.SaveResult(context.Background(), res); err != nil {
			t.Fatalf("save encrypted: %v", err)
		}
		if _, err := plainRepo.ListResults(context.Background(), "u1"); !errors.Is(err, apperrors.ErrDecryptionFailed) {
			t.Fatalf("expected ErrDecryptionFailed, got %v", err)
		}
	})

	t.Run("SecretsManager raw secret string and empty secretID", func(t *testing.T) {
		sm := &fakeSecretsManager{
			secrets: map[string]string{"raw-key": "plain-passphrase-secret"},
		}
		if _, err := NewEncryptorFromSecretsManager(context.Background(), sm, ""); !errors.Is(err, apperrors.ErrInvalidEncryptionKey) {
			t.Fatalf("expected ErrInvalidEncryptionKey for empty secretID, got %v", err)
		}
		enc, err := NewEncryptorFromSecretsManager(context.Background(), sm, "raw-key")
		if err != nil {
			t.Fatalf("expected raw secret to load encryptor, got %v", err)
		}
		ct, _ := enc.Encrypt([]byte("ok"))
		if pt, err := enc.Decrypt(ct); err != nil || string(pt) != "ok" {
			t.Fatalf("round-trip failed: pt=%q err=%v", pt, err)
		}
	})
}
