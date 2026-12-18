package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	apperrors "recovery-quiz/internal"
)

// S3API defines the minimal AWS S3 client methods required by S3ObjectStorer.
type S3API interface {
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	GetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	DeleteObject(ctx context.Context, params *s3.DeleteObjectInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectOutput, error)
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
}

// S3ObjectStorer implements ObjectStorer against an Amazon S3 bucket,
// with optional transparent AES-256-GCM payload encryption.
type S3ObjectStorer struct {
	client    S3API
	bucket    string
	encryptor *AESGCMEncryptor
}

// NewS3ObjectStorer constructs a generic S3 ObjectStorer for the given bucket.
// An optional AESGCMEncryptor may be provided to enable application-level payload encryption.
func NewS3ObjectStorer(client S3API, bucket string, encryptor ...*AESGCMEncryptor) *S3ObjectStorer {
	var enc *AESGCMEncryptor
	if len(encryptor) > 0 {
		enc = encryptor[0]
	}
	return &S3ObjectStorer{
		client:    client,
		bucket:    bucket,
		encryptor: enc,
	}
}

func (s *S3ObjectStorer) Mode() string {
	if s.encryptor != nil {
		return "s3+encrypted"
	}
	return "s3"
}

func (s *S3ObjectStorer) Upload(ctx context.Context, key string, data []byte, contentType string, isEncrypted ...bool) error {
	if err := ValidateObjectKey(key); err != nil {
		return err
	}

	payload := data
	if shouldUseCrypto(s.encryptor, isEncrypted...) {
		encrypted, err := s.encryptor.Encrypt(data)
		if err != nil {
			return err
		}
		payload = encrypted
		contentType = "application/octet-stream"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:               aws.String(s.bucket),
		Key:                  aws.String(key),
		Body:                 bytes.NewReader(payload),
		ContentType:          aws.String(contentType),
		ServerSideEncryption: types.ServerSideEncryptionAes256,
	})
	if err != nil {
		return fmt.Errorf("s3 upload %s: %w", key, err)
	}
	return nil
}

func (s *S3ObjectStorer) Download(ctx context.Context, key string, isEncrypted ...bool) ([]byte, error) {
	if err := ValidateObjectKey(key); err != nil {
		return nil, err
	}

	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		var noSuchKey *types.NoSuchKey
		if errors.As(err, &noSuchKey) {
			return nil, fmt.Errorf("%w: %s", apperrors.ErrObjectNotFound, key)
		}
		return nil, fmt.Errorf("s3 download %s: %w", key, err)
	}
	defer func() { _ = out.Body.Close() }()

	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("s3 read %s: %w", key, err)
	}
	if shouldUseCrypto(s.encryptor, isEncrypted...) {
		return s.encryptor.Decrypt(data)
	}
	return data, nil
}

func (s *S3ObjectStorer) Delete(ctx context.Context, key string) error {
	if err := ValidateObjectKey(key); err != nil {
		return err
	}

	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("s3 delete %s: %w", key, err)
	}
	return nil
}

func (s *S3ObjectStorer) List(ctx context.Context, prefix string) ([]string, error) {
	keys := make([]string, 0)
	var continuationToken *string

	for {
		out, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(s.bucket),
			Prefix:            aws.String(prefix),
			ContinuationToken: continuationToken,
		})
		if err != nil {
			return nil, fmt.Errorf("s3 list %s: %w", prefix, err)
		}

		for _, obj := range out.Contents {
			if obj.Key != nil {
				keys = append(keys, *obj.Key)
			}
		}

		if out.IsTruncated == nil || !*out.IsTruncated {
			break
		}
		continuationToken = out.NextContinuationToken
	}

	return keys, nil
}
