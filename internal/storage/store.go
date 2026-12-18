package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	apperrors "recovery-quiz/internal"
	"recovery-quiz/internal/quiz"
)

var validUserIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// ObjectStorer is a generic object storage interface for uploading, downloading,
// deleting, and listing files/objects (e.g., S3, local disk, in-memory, or encrypted wrappers).
// The optional variadic bool on Upload/Download controls whether payload encryption/decryption is applied.
type ObjectStorer interface {
	Mode() string
	Upload(ctx context.Context, key string, data []byte, contentType string, isEncrypted ...bool) error
	Download(ctx context.Context, key string, isEncrypted ...bool) ([]byte, error)
	Delete(ctx context.Context, key string) error
	List(ctx context.Context, prefix string) ([]string, error)
}

// Store defines the quiz-domain persistence contract used by the HTTP API.
type Store interface {
	Mode() string
	SaveResult(ctx context.Context, result *quiz.QuizResult) error
	ListResults(ctx context.Context, userID string) ([]quiz.QuizResult, error)
	DeleteResult(ctx context.Context, userID, key string) error
}

// ValidateUserID ensures the userId is safe for object keys and filesystem paths.
func ValidateUserID(userID string) error {
	if !validUserIDPattern.MatchString(userID) {
		return apperrors.ErrInvalidUserID
	}
	return nil
}

// ValidateObjectKey guards against empty keys or path traversal sequences.
func ValidateObjectKey(key string) error {
	if key == "" || strings.HasPrefix(key, "/") || strings.Contains(key, "..") {
		return fmt.Errorf("%w: %q", apperrors.ErrInvalidObjectKey, key)
	}
	return nil
}

// ResultRepository persists quiz results using any generic ObjectStorer.
type ResultRepository struct {
	objects ObjectStorer
}

// NewResultRepository builds a quiz result Store on top of an ObjectStorer.
func NewResultRepository(objects ObjectStorer) *ResultRepository {
	return &ResultRepository{objects: objects}
}

func (r *ResultRepository) Mode() string {
	return r.objects.Mode()
}

func (r *ResultRepository) SaveResult(ctx context.Context, result *quiz.QuizResult) error {
	if err := ValidateUserID(result.UserID); err != nil {
		return err
	}

	payload, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal quiz result: %w", err)
	}

	key := resultObjectKey(result)
	return r.objects.Upload(ctx, key, payload, "application/json", true)
}

func (r *ResultRepository) ListResults(ctx context.Context, userID string) ([]quiz.QuizResult, error) {
	if err := ValidateUserID(userID); err != nil {
		return nil, err
	}

	keys, err := r.objects.List(ctx, userResultsPrefix(userID))
	if err != nil {
		return nil, err
	}

	results := make([]quiz.QuizResult, 0, len(keys))
	for _, key := range keys {
		data, err := r.objects.Download(ctx, key, true)
		if err != nil {
			return nil, err
		}
		var res quiz.QuizResult
		if err := json.Unmarshal(data, &res); err != nil {
			return nil, fmt.Errorf("unmarshal quiz result %s: %w", key, err)
		}
		results = append(results, res)
	}

	sortResultsNewestFirst(results)
	return results, nil
}

func (r *ResultRepository) DeleteResult(ctx context.Context, userID, key string) error {
	if err := ValidateUserID(userID); err != nil {
		return err
	}
	prefix := userResultsPrefix(userID)
	if !strings.HasPrefix(key, prefix) {
		return fmt.Errorf("%w: key %q does not belong to user %q", apperrors.ErrInvalidObjectKey, key, userID)
	}
	return r.objects.Delete(ctx, key)
}

func resultObjectKey(result *quiz.QuizResult) string {
	ts := result.CompletedAt.UTC().Format("20060102T150405.000Z")
	return fmt.Sprintf("users/%s/results/%s_%s.json", result.UserID, ts, result.ID)
}

func userResultsPrefix(userID string) string {
	return fmt.Sprintf("users/%s/results/", userID)
}

func sortResultsNewestFirst(results []quiz.QuizResult) {
	sort.Slice(results, func(i, j int) bool {
		return results[i].CompletedAt.After(results[j].CompletedAt)
	})
}
