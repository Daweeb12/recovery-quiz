package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"recovery-quiz/internal/quiz"
	"recovery-quiz/internal/storage"
)

type fakeDDB struct {
	items map[string]map[string]types.AttributeValue
}

func (f *fakeDDB) PutItem(_ context.Context, in *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	pk := in.Item["user_id"].(*types.AttributeValueMemberS).Value
	sk := in.Item["result_sk"].(*types.AttributeValueMemberS).Value
	f.items[pk+"|"+sk] = in.Item
	return &dynamodb.PutItemOutput{}, nil
}

func (f *fakeDDB) Query(_ context.Context, in *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	uid := in.ExpressionAttributeValues[":uid"].(*types.AttributeValueMemberS).Value
	var out []map[string]types.AttributeValue
	for _, item := range f.items {
		if item["user_id"].(*types.AttributeValueMemberS).Value == uid {
			out = append(out, item)
		}
	}
	return &dynamodb.QueryOutput{Items: out}, nil
}

func (f *fakeDDB) DeleteItem(_ context.Context, in *dynamodb.DeleteItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	pk := in.Key["user_id"].(*types.AttributeValueMemberS).Value
	sk := in.Key["result_sk"].(*types.AttributeValueMemberS).Value
	delete(f.items, pk+"|"+sk)
	return &dynamodb.DeleteItemOutput{}, nil
}

func (f *fakeDDB) DescribeTable(_ context.Context, _ *dynamodb.DescribeTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error) {
	return &dynamodb.DescribeTableOutput{}, nil
}

func (f *fakeDDB) CreateTable(_ context.Context, _ *dynamodb.CreateTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.CreateTableOutput, error) {
	return &dynamodb.CreateTableOutput{}, nil
}

func newTestHandler() *Handler {
	enc, _ := storage.NewAESGCMEncryptorFromBase64("api-test-key")
	ddb := &fakeDDB{items: map[string]map[string]types.AttributeValue{}}
	repo := storage.NewResultRepository(ddb, "test-table", enc)
	return NewHandler(quiz.NewEngine(), repo)
}

func makeV2Request(method, path, body string) events.APIGatewayV2HTTPRequest {
	return events.APIGatewayV2HTTPRequest{
		RawPath: path,
		Body:    body,
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: method,
				Path:   path,
			},
		},
	}
}

func TestLambdaGetQuizAndHealth(t *testing.T) {
	h := newTestHandler()
	ctx := context.Background()

	resp, err := h.HandleLambda(ctx, makeV2Request(http.MethodGet, "/api/health", ""))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 health, got status=%d err=%v", resp.StatusCode, err)
	}

	resp, err = h.HandleLambda(ctx, makeV2Request(http.MethodGet, "/", ""))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on GET /, got status=%d err=%v", resp.StatusCode, err)
	}

	resp, err = h.HandleLambda(ctx, makeV2Request(http.MethodGet, "/api/quiz", ""))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 quiz, got status=%d err=%v", resp.StatusCode, err)
	}

	var def quiz.QuizDefinition
	if err := json.Unmarshal([]byte(resp.Body), &def); err != nil {
		t.Fatalf("unmarshal quiz def: %v", err)
	}
	if def.CoreQuestionCount != 8 || def.TotalQuestionBank != 11 {
		t.Fatalf("unexpected quiz counts: core=%d bank=%d", def.CoreQuestionCount, def.TotalQuestionBank)
	}
	if def.Disclaimer == "" {
		t.Fatalf("expected non-empty disclaimer")
	}
}

func TestLambdaSubmitAndListUserHistory(t *testing.T) {
	h := newTestHandler()
	ctx := context.Background()

	userID := "550e8400-e29b-41d4-a716-446655440000"
	body, _ := json.Marshal(submitRequest{
		Answers: []quiz.Answer{
			{QuestionID: "q_workout_done", OptionID: "yes"},
			{QuestionID: "q_workout_rating", OptionID: "rating_9"},
			{QuestionID: "q_sleep_duration", OptionID: "7_to_8"},
			{QuestionID: "q_sleep_rested", OptionID: "rested"},
			{QuestionID: "q_soreness", OptionID: "mild"},
			{QuestionID: "q_mood", OptionID: "positive"},
			{QuestionID: "q_energy_motivation", OptionID: "high"},
			{QuestionID: "q_stress_level", OptionID: "low"},
			{QuestionID: "q_readiness", OptionID: "full_go"},
		},
	})

	resp, err := h.HandleLambda(ctx, makeV2Request(http.MethodPost, "/api/users/"+userID+"/submit", string(body)))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 created, got status=%d err=%v body=%s", resp.StatusCode, err, resp.Body)
	}

	var result quiz.QuizResult
	if err := json.Unmarshal([]byte(resp.Body), &result); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if result.Score < 80 || result.Score > 100 || result.QuestionsTaken != 9 {
		t.Fatalf("unexpected result: score=%d questions=%d", result.Score, result.QuestionsTaken)
	}

	resp, err = h.HandleLambda(ctx, makeV2Request(http.MethodGet, "/api/users/"+userID+"/results", ""))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 results, got status=%d err=%v", resp.StatusCode, err)
	}

	var history struct {
		Count   int               `json:"count"`
		Results []quiz.QuizResult `json:"results"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &history); err != nil {
		t.Fatalf("unmarshal history: %v", err)
	}
	if history.Count != 1 || history.Results[0].ID != result.ID {
		t.Fatalf("unexpected history response: %+v", history)
	}
}

func TestLambdaSubmitRejectsInvalidUserID(t *testing.T) {
	h := newTestHandler()

	resp, err := h.HandleLambda(context.Background(), makeV2Request(http.MethodPost, "/api/users/bad@user/submit", `{}`))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid userId, got %d", resp.StatusCode)
	}
}

func TestLambdaCORSPreflight(t *testing.T) {
	h := newTestHandler()

	resp, err := h.HandleLambda(context.Background(), makeV2Request(http.MethodOptions, "/api/quiz", ""))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 for OPTIONS, got %d", resp.StatusCode)
	}
	if resp.Headers["Access-Control-Allow-Origin"] == "" {
		t.Fatalf("expected CORS Allow-Origin header")
	}
}
