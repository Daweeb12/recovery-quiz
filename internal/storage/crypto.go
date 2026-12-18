package storage

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"

	apperrors "recovery-quiz/internal"
)

// Encryptor handles symmetric encryption and decryption of object payloads.
type Encryptor interface {
	Encrypt(plaintext []byte) ([]byte, error)
	Decrypt(ciphertext []byte) ([]byte, error)
}

// AESGCMEncryptor encrypts and decrypts payloads using AES-256-GCM with a random nonce.
type AESGCMEncryptor struct {
	aead cipher.AEAD
}

// NewAESGCMEncryptor creates an AES-256-GCM encryptor from a 32-byte raw key.
func NewAESGCMEncryptor(key []byte) (*AESGCMEncryptor, error) {
	if len(key) != 32 {
		return nil, apperrors.ErrInvalidEncryptionKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &AESGCMEncryptor{aead: aead}, nil
}

// NewAESGCMEncryptorFromBase64 decodes a base64-encoded 32-byte key (or derives a
// 32-byte key via SHA-256 when a passphrase string is provided).
func NewAESGCMEncryptorFromBase64(encoded string) (*AESGCMEncryptor, error) {
	if encoded == "" {
		return nil, apperrors.ErrInvalidEncryptionKey
	}
	if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil && len(decoded) == 32 {
		return NewAESGCMEncryptor(decoded)
	}
	sum := sha256.Sum256([]byte(encoded))
	return NewAESGCMEncryptor(sum[:])
}

// Encrypt seals plaintext into [nonce || ciphertext+tag].
func (e *AESGCMEncryptor) Encrypt(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, e.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	return e.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Decrypt opens [nonce || ciphertext+tag] and returns the original plaintext.
func (e *AESGCMEncryptor) Decrypt(ciphertext []byte) ([]byte, error) {
	nonceSize := e.aead.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, apperrors.ErrDecryptionFailed
	}
	nonce, body := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := e.aead.Open(nil, nonce, body, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", apperrors.ErrDecryptionFailed, err)
	}
	return plaintext, nil
}

// EncryptedObjectStorer decorates any ObjectStorer with transparent encryption on Upload
// and decryption on Download.
type EncryptedObjectStorer struct {
	inner     ObjectStorer
	encryptor Encryptor
}

// NewEncryptedObjectStorer wraps inner with the provided Encryptor.
func NewEncryptedObjectStorer(inner ObjectStorer, encryptor Encryptor) *EncryptedObjectStorer {
	return &EncryptedObjectStorer{
		inner:     inner,
		encryptor: encryptor,
	}
}

func (s *EncryptedObjectStorer) Mode() string {
	return s.inner.Mode() + "+encrypted"
}

func shouldUseCrypto(opts ...bool) bool {
	if len(opts) > 0 {
		return opts[0]
	}
	return true
}

func (s *EncryptedObjectStorer) Upload(ctx context.Context, key string, data []byte, contentType string, isEncrypted ...bool) error {
	if !shouldUseCrypto(isEncrypted...) {
		return s.inner.Upload(ctx, key, data, contentType)
	}
	encrypted, err := s.encryptor.Encrypt(data)
	if err != nil {
		return err
	}
	return s.inner.Upload(ctx, key, encrypted, "application/octet-stream")
}

func (s *EncryptedObjectStorer) Download(ctx context.Context, key string, isEncrypted ...bool) ([]byte, error) {
	raw, err := s.inner.Download(ctx, key)
	if err != nil {
		return nil, err
	}
	if !shouldUseCrypto(isEncrypted...) {
		return raw, nil
	}
	return s.encryptor.Decrypt(raw)
}

func (s *EncryptedObjectStorer) Delete(ctx context.Context, key string) error {
	return s.inner.Delete(ctx, key)
}

func (s *EncryptedObjectStorer) List(ctx context.Context, prefix string) ([]string, error) {
	return s.inner.List(ctx, prefix)
}
