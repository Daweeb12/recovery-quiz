package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	apperrors "recovery-quiz/internal"
	"recovery-quiz/internal/quiz"
)

const (
	attrUserID      = "user_id"
	attrResultSK    = "result_sk"
	attrResultID    = "result_id"
	attrCompletedAt = "completed_at"
	attrEncrypted   = "encrypted"
	attrPayload     = "payload"
)

var validUserIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// DynamoDBAPI defines the minimal AWS DynamoDB client methods required by ResultRepository.
type DynamoDBAPI interface {
	PutItem(ctx context.Context, params *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	Query(ctx context.Context, params *dynamodb.QueryInput, optFns ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	DeleteItem(ctx context.Context, params *dynamodb.DeleteItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
	DescribeTable(ctx context.Context, params *dynamodb.DescribeTableInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error)
	CreateTable(ctx context.Context, params *dynamodb.CreateTableInput, optFns ...func(*dynamodb.Options)) (*dynamodb.CreateTableOutput, error)
}

// ValidateUserID ensures the userId is safe for DynamoDB partition keys.
func ValidateUserID(userID string) error {
	if !validUserIDPattern.MatchString(userID) {
		return apperrors.ErrInvalidUserID
	}
	return nil
}

// ValidateResultKey guards against empty or malformed sort keys.
func ValidateResultKey(key string) error {
	if key == "" || strings.HasPrefix(key, "/") || strings.Contains(key, "..") || strings.Contains(key, `\`) {
		return fmt.Errorf("%w: %q", apperrors.ErrInvalidObjectKey, key)
	}
	return nil
}

// ResultSortKey builds the lexicographically sortable DynamoDB sort key for a quiz result:
// "{completedAtUTC}_{id}", e.g. "20261218T203000.123Z_a1b2c3d4e5f60708".
func ResultSortKey(result *quiz.QuizResult) string {
	ts := result.CompletedAt.UTC().Format("20060102T150405.000Z")
	return fmt.Sprintf("%s_%s", ts, result.ID)
}

// ResultRepository persists quiz results in Amazon DynamoDB (or DynamoDB Local),
// with optional transparent AES-256-GCM encryption of the serialized payload attribute.
type ResultRepository struct {
	client    DynamoDBAPI
	tableName string
	encryptor *AESGCMEncryptor
}

// NewResultRepository constructs a DynamoDB-backed ResultRepository for the given table.
// An optional AESGCMEncryptor may be provided to enable application-level payload encryption.
func NewResultRepository(client DynamoDBAPI, tableName string, encryptor ...*AESGCMEncryptor) *ResultRepository {
	var enc *AESGCMEncryptor
	if len(encryptor) > 0 {
		enc = encryptor[0]
	}
	return &ResultRepository{
		client:    client,
		tableName: tableName,
		encryptor: enc,
	}
}

func (r *ResultRepository) Mode() string {
	if r.encryptor != nil {
		return "dynamodb+encrypted"
	}
	return "dynamodb"
}

// EnsureTable creates the DynamoDB table if it does not already exist.
// Intended for local development against DynamoDB Local.
func (r *ResultRepository) EnsureTable(ctx context.Context) error {
	_, err := r.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String(r.tableName),
	})
	if err == nil {
		return nil
	}
	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("dynamodb describe table %s: %w", r.tableName, err)
	}

	_, err = r.client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:   aws.String(r.tableName),
		BillingMode: types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(attrUserID), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrResultSK), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String(attrUserID), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String(attrResultSK), KeyType: types.KeyTypeRange},
		},
	})
	if err != nil {
		var inUse *types.ResourceInUseException
		if errors.As(err, &inUse) {
			return nil
		}
		return fmt.Errorf("dynamodb create table %s: %w", r.tableName, err)
	}
	return nil
}

func (r *ResultRepository) SaveResult(ctx context.Context, result *quiz.QuizResult) error {
	if err := ValidateUserID(result.UserID); err != nil {
		return err
	}

	payload, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("marshal quiz result: %w", err)
	}

	encrypted := false
	if r.encryptor != nil {
		payload, err = r.encryptor.Encrypt(payload)
		if err != nil {
			return err
		}
		encrypted = true
	}

	sk := ResultSortKey(result)
	_, err = r.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(r.tableName),
		Item: map[string]types.AttributeValue{
			attrUserID:      &types.AttributeValueMemberS{Value: result.UserID},
			attrResultSK:    &types.AttributeValueMemberS{Value: sk},
			attrResultID:    &types.AttributeValueMemberS{Value: result.ID},
			attrCompletedAt: &types.AttributeValueMemberS{Value: result.CompletedAt.UTC().Format(time.RFC3339Nano)},
			attrEncrypted:   &types.AttributeValueMemberBOOL{Value: encrypted},
			attrPayload:     &types.AttributeValueMemberB{Value: payload},
		},
	})
	if err != nil {
		return fmt.Errorf("dynamodb put %s/%s: %w", result.UserID, sk, err)
	}
	return nil
}

func (r *ResultRepository) ListResults(ctx context.Context, userID string) ([]quiz.QuizResult, error) {
	if err := ValidateUserID(userID); err != nil {
		return nil, err
	}

	results := make([]quiz.QuizResult, 0)
	var startKey map[string]types.AttributeValue

	for {
		out, err := r.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(r.tableName),
			KeyConditionExpression: aws.String(attrUserID + " = :uid"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":uid": &types.AttributeValueMemberS{Value: userID},
			},
			ScanIndexForward:  aws.Bool(false),
			ExclusiveStartKey: startKey,
		})
		if err != nil {
			return nil, fmt.Errorf("dynamodb query %s: %w", userID, err)
		}

		for _, item := range out.Items {
			res, err := r.decodeItem(item)
			if err != nil {
				return nil, err
			}
			results = append(results, res)
		}

		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		startKey = out.LastEvaluatedKey
	}

	sortResultsNewestFirst(results)
	return results, nil
}

func (r *ResultRepository) DeleteResult(ctx context.Context, userID, resultKey string) error {
	if err := ValidateUserID(userID); err != nil {
		return err
	}
	if err := ValidateResultKey(resultKey); err != nil {
		return err
	}

	_, err := r.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			attrUserID:   &types.AttributeValueMemberS{Value: userID},
			attrResultSK: &types.AttributeValueMemberS{Value: resultKey},
		},
	})
	if err != nil {
		return fmt.Errorf("dynamodb delete %s/%s: %w", userID, resultKey, err)
	}
	return nil
}

func (r *ResultRepository) decodeItem(item map[string]types.AttributeValue) (quiz.QuizResult, error) {
	payloadAttr, ok := item[attrPayload].(*types.AttributeValueMemberB)
	if !ok {
		return quiz.QuizResult{}, fmt.Errorf("%w: missing binary payload attribute", apperrors.ErrDecryptionFailed)
	}

	isEncrypted := r.encryptor != nil
	if encAttr, ok := item[attrEncrypted].(*types.AttributeValueMemberBOOL); ok {
		isEncrypted = encAttr.Value
	}

	raw := payloadAttr.Value
	if isEncrypted {
		if r.encryptor == nil {
			return quiz.QuizResult{}, fmt.Errorf("%w: item is encrypted but no encryptor configured", apperrors.ErrDecryptionFailed)
		}
		decrypted, err := r.encryptor.Decrypt(raw)
		if err != nil {
			return quiz.QuizResult{}, err
		}
		raw = decrypted
	}

	var res quiz.QuizResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return quiz.QuizResult{}, fmt.Errorf("unmarshal quiz result: %w", err)
	}
	return res, nil
}

func sortResultsNewestFirst(results []quiz.QuizResult) {
	sort.Slice(results, func(i, j int) bool {
		return results[i].CompletedAt.After(results[j].CompletedAt)
	})
}
