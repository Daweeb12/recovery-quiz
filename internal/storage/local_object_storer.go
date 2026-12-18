package storage

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	apperrors "recovery-quiz/internal"
)

// LocalObjectStorer implements ObjectStorer using the local filesystem for development,
// with optional transparent payload encryption.
type LocalObjectStorer struct {
	baseDir   string
	encryptor *AESGCMEncryptor
	mu        sync.RWMutex
}

// NewLocalObjectStorer initializes a local directory ObjectStorer.
// An optional AESGCMEncryptor may be provided to enable application-level payload encryption.
func NewLocalObjectStorer(baseDir string, encryptor ...*AESGCMEncryptor) *LocalObjectStorer {
	var enc *AESGCMEncryptor
	if len(encryptor) > 0 {
		enc = encryptor[0]
	}
	return &LocalObjectStorer{baseDir: baseDir, encryptor: enc}
}

func (l *LocalObjectStorer) Mode() string {
	if l.encryptor != nil {
		return "local+encrypted"
	}
	return "local"
}

func (l *LocalObjectStorer) Upload(_ context.Context, key string, data []byte, _ string, isEncrypted ...bool) error {
	if err := ValidateObjectKey(key); err != nil {
		return err
	}

	payload := data
	if shouldUseCrypto(l.encryptor, isEncrypted...) {
		encrypted, err := l.encryptor.Encrypt(data)
		if err != nil {
			return err
		}
		payload = encrypted
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	fullPath := filepath.Join(l.baseDir, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return fmt.Errorf("local mkdir: %w", err)
	}
	if err := os.WriteFile(fullPath, payload, 0o644); err != nil {
		return fmt.Errorf("local write %s: %w", key, err)
	}
	return nil
}

func (l *LocalObjectStorer) Download(_ context.Context, key string, isEncrypted ...bool) ([]byte, error) {
	if err := ValidateObjectKey(key); err != nil {
		return nil, err
	}

	l.mu.RLock()
	defer l.mu.RUnlock()

	fullPath := filepath.Join(l.baseDir, filepath.FromSlash(key))
	data, err := os.ReadFile(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", apperrors.ErrObjectNotFound, key)
		}
		return nil, fmt.Errorf("local read %s: %w", key, err)
	}
	if shouldUseCrypto(l.encryptor, isEncrypted...) {
		return l.encryptor.Decrypt(data)
	}
	return data, nil
}

func (l *LocalObjectStorer) Delete(_ context.Context, key string) error {
	if err := ValidateObjectKey(key); err != nil {
		return err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	fullPath := filepath.Join(l.baseDir, filepath.FromSlash(key))
	if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("local delete %s: %w", key, err)
	}
	return nil
}

func (l *LocalObjectStorer) List(_ context.Context, prefix string) ([]string, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	keys := make([]string, 0)
	if _, err := os.Stat(l.baseDir); os.IsNotExist(err) {
		return keys, nil
	}

	err := filepath.WalkDir(l.baseDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(l.baseDir, path)
		if err != nil {
			return err
		}
		slashKey := filepath.ToSlash(rel)
		if strings.HasPrefix(slashKey, prefix) {
			keys = append(keys, slashKey)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("local list %s: %w", prefix, err)
	}
	return keys, nil
}

// MemoryObjectStorer is an in-memory ObjectStorer for unit and HTTP tests,
// with optional transparent payload encryption.
type MemoryObjectStorer struct {
	mu        sync.RWMutex
	objects   map[string][]byte
	encryptor *AESGCMEncryptor
}

func NewMemoryObjectStorer(encryptor ...*AESGCMEncryptor) *MemoryObjectStorer {
	var enc *AESGCMEncryptor
	if len(encryptor) > 0 {
		enc = encryptor[0]
	}
	return &MemoryObjectStorer{
		objects:   make(map[string][]byte),
		encryptor: enc,
	}
}

func (m *MemoryObjectStorer) Mode() string {
	if m.encryptor != nil {
		return "memory+encrypted"
	}
	return "memory"
}

func (m *MemoryObjectStorer) Upload(_ context.Context, key string, data []byte, _ string, isEncrypted ...bool) error {
	if err := ValidateObjectKey(key); err != nil {
		return err
	}
	payload := data
	if shouldUseCrypto(m.encryptor, isEncrypted...) {
		encrypted, err := m.encryptor.Encrypt(data)
		if err != nil {
			return err
		}
		payload = encrypted
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(payload))
	copy(cp, payload)
	m.objects[key] = cp
	return nil
}

func (m *MemoryObjectStorer) Download(_ context.Context, key string, isEncrypted ...bool) ([]byte, error) {
	if err := ValidateObjectKey(key); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	data, ok := m.objects[key]
	if !ok {
		return nil, fmt.Errorf("%w: %s", apperrors.ErrObjectNotFound, key)
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	if shouldUseCrypto(m.encryptor, isEncrypted...) {
		return m.encryptor.Decrypt(cp)
	}
	return cp, nil
}

func (m *MemoryObjectStorer) Delete(_ context.Context, key string) error {
	if err := ValidateObjectKey(key); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

func (m *MemoryObjectStorer) List(_ context.Context, prefix string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	keys := make([]string, 0)
	for k := range m.objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	return keys, nil
}
