package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"

	apperrors "recovery-quiz/internal"
	"recovery-quiz/internal/quiz"
)

type fakeS3Client struct {
	objects map[string][]byte
}

func newFakeS3Client() *fakeS3Client {
	return &fakeS3Client{objects: map[string][]byte{}}
}

func (f *fakeS3Client) PutObject(_ context.Context, params *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	b, err := io.ReadAll(params.Body)
	if err != nil {
		return nil, err
	}
	f.objects[*params.Key] = b
	return &s3.PutObjectOutput{}, nil
}

func (f *fakeS3Client) GetObject(_ context.Context, params *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	b, ok := f.objects[*params.Key]
	if !ok {
		return nil, &types.NoSuchKey{}
	}
	return &s3.GetObjectOutput{
		Body: io.NopCloser(bytes.NewReader(b)),
	}, nil
}

func (f *fakeS3Client) DeleteObject(_ context.Context, params *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	delete(f.objects, *params.Key)
	return &s3.DeleteObjectOutput{}, nil
}

func (f *fakeS3Client) ListObjectsV2(_ context.Context, params *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	prefix := aws.ToString(params.Prefix)
	var contents []types.Object
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			key := k
			contents = append(contents, types.Object{Key: &key})
		}
	}
	return &s3.ListObjectsV2Output{
		Contents:    contents,
		IsTruncated: aws.Bool(false),
	}, nil
}

func TestEncryptedS3ObjectStorerUploadDownloadDelete(t *testing.T) {
	client := newFakeS3Client()
	rawS3 := NewS3ObjectStorer(client, "test-bucket")

	enc, err := NewAESGCMEncryptorFromBase64("super-secret-test-key")
	if err != nil {
		t.Fatalf("create encryptor: %v", err)
	}
	storer := NewEncryptedObjectStorer(rawS3, enc)

	ctx := context.Background()
	key := "files/hello.txt"
	plaintext := []byte("sensitive recovery metrics payload")

	if err := storer.Upload(ctx, key, plaintext, "text/plain"); err != nil {
		t.Fatalf("upload: %v", err)
	}

	// Verify the raw bytes stored in S3 are actually encrypted (not plaintext).
	rawStored := client.objects[key]
	if bytes.Contains(rawStored, plaintext) {
		t.Fatalf("expected stored S3 payload to be encrypted, found plaintext")
	}

	// Verify Download transparently decrypts back to original plaintext.
	got, err := storer.Download(ctx, key)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("expected %q, got %q", plaintext, got)
	}

	// Verify decryption fails with a wrong key.
	wrongEnc, _ := NewAESGCMEncryptorFromBase64("different-wrong-key")
	wrongStorer := NewEncryptedObjectStorer(rawS3, wrongEnc)
	if _, err := wrongStorer.Download(ctx, key); !errors.Is(err, apperrors.ErrDecryptionFailed) {
		t.Fatalf("expected ErrDecryptionFailed with wrong key, got %v", err)
	}

	// Verify Delete removes the object.
	if err := storer.Delete(ctx, key); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := storer.Download(ctx, key); !errors.Is(err, apperrors.ErrObjectNotFound) {
		t.Fatalf("expected ErrObjectNotFound after delete, got %v", err)
	}

	// Verify optional encrypt=false stores and retrieves plaintext without encryption.
	plainKey := "public/quiz.yaml"
	plainData := []byte("title: Public Quiz")
	if err := storer.Upload(ctx, plainKey, plainData, "application/yaml", false); err != nil {
		t.Fatalf("upload unencrypted: %v", err)
	}
	if !bytes.Equal(client.objects[plainKey], plainData) {
		t.Fatalf("expected raw S3 payload to remain plaintext when encrypt=false")
	}
	gotPlain, err := storer.Download(ctx, plainKey, false)
	if err != nil || !bytes.Equal(gotPlain, plainData) {
		t.Fatalf("download unencrypted: got=%q err=%v", gotPlain, err)
	}
}

func TestResultRepositoryWithEncryptedS3(t *testing.T) {
	client := newFakeS3Client()
	enc, _ := NewAESGCMEncryptorFromBase64("repo-test-key")
	storer := NewEncryptedObjectStorer(NewS3ObjectStorer(client, "test-bucket"), enc)
	repo := NewResultRepository(storer)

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

	ctx := context.Background()
	if err := repo.SaveResult(ctx, older); err != nil {
		t.Fatalf("save older: %v", err)
	}
	if err := repo.SaveResult(ctx, newer); err != nil {
		t.Fatalf("save newer: %v", err)
	}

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
}

func TestLocalObjectStorerCRUD(t *testing.T) {
	storer := NewLocalObjectStorer(t.TempDir())
	repo := NewResultRepository(storer)

	res := &quiz.QuizResult{
		ID:          "abc123",
		UserID:      "runner-42",
		Score:       76,
		CompletedAt: time.Now().UTC(),
	}
	ctx := context.Background()
	if err := repo.SaveResult(ctx, res); err != nil {
		t.Fatalf("save local result: %v", err)
	}

	list, err := repo.ListResults(ctx, "runner-42")
	if err != nil {
		t.Fatalf("list local results: %v", err)
	}
	if len(list) != 1 || list[0].Score != 76 {
		t.Fatalf("unexpected local results: %+v", list)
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

func TestSecretsManagerProviderLoadsEncryptor(t *testing.T) {
	sm := &fakeSecretsManager{
		secrets: map[string]string{
			"recovery-quiz/key-json": `{"encryptionKey":"my-secret-passphrase-from-sm"}`,
		},
	}
	provider := NewSecretsManagerProvider(sm)
	enc, err := NewEncryptorFromSecretsManager(context.Background(), provider, "recovery-quiz/key-json")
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
