package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"recovery-quiz/internal/quiz"
	"recovery-quiz/internal/storage"
)

type fakeDDB struct {
	items    map[string]map[string]types.AttributeValue
	putErr   error
	queryErr error
}

func (f *fakeDDB) PutItem(_ context.Context, in *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	if f.putErr != nil {
		return nil, f.putErr
	}
	pk := in.Item["user_id"].(*types.AttributeValueMemberS).Value
	sk := in.Item["result_sk"].(*types.AttributeValueMemberS).Value
	f.items[pk+"|"+sk] = in.Item
	return &dynamodb.PutItemOutput{}, nil
}

func (f *fakeDDB) Query(_ context.Context, in *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	if f.queryErr != nil {
		return nil, f.queryErr
	}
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
	return NewHandler(quiz.NewEngine(), repo, []byte("test-session-secret"))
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

func makeAuthV2Request(method, path, body, token string) events.APIGatewayV2HTTPRequest {
	req := makeV2Request(method, path, body)
	req.Headers = map[string]string{
		"authorization": "Bearer " + token,
	}
	return req
}

func createTestSession(t *testing.T, h *Handler) SessionResponse {
	t.Helper()
	resp, err := h.HandleLambda(context.Background(), makeV2Request(http.MethodPost, "/api/session", ""))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 session, got status=%d err=%v body=%s", resp.StatusCode, err, resp.Body)
	}
	var sess SessionResponse
	if err := json.Unmarshal([]byte(resp.Body), &sess); err != nil {
		t.Fatalf("unmarshal session: %v", err)
	}
	if sess.UserID == "" || sess.Token == "" {
		t.Fatalf("expected non-empty userId and token, got %+v", sess)
	}
	return sess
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

	sess := createTestSession(t, h)
	body, _ := json.Marshal(SubmitRequest{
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

	resp, err := h.HandleLambda(ctx, makeAuthV2Request(http.MethodPost, "/api/users/"+sess.UserID+"/submit", string(body), sess.Token))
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

	resp, err = h.HandleLambda(ctx, makeAuthV2Request(http.MethodGet, "/api/users/"+sess.UserID+"/results", "", sess.Token))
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

func TestLambdaSessionAuthChecks(t *testing.T) {
	h := newTestHandler()
	ctx := context.Background()

	sessA := createTestSession(t, h)
	sessB := createTestSession(t, h)

	t.Run("missing token returns 401", func(t *testing.T) {
		resp, err := h.HandleLambda(ctx, makeV2Request(http.MethodGet, "/api/users/"+sessA.UserID+"/results", ""))
		if err != nil || resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401, got status=%d err=%v", resp.StatusCode, err)
		}
		resp, err = h.HandleLambda(ctx, makeV2Request(http.MethodPost, "/api/users/"+sessA.UserID+"/submit", `{}`))
		if err != nil || resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 on submit, got status=%d err=%v", resp.StatusCode, err)
		}
	})

	t.Run("invalid or tampered token returns 401", func(t *testing.T) {
		resp, err := h.HandleLambda(ctx, makeAuthV2Request(http.MethodGet, "/api/users/"+sessA.UserID+"/results", "", sessA.Token+"tampered"))
		if err != nil || resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 for tampered token, got status=%d err=%v", resp.StatusCode, err)
		}
	})

	t.Run("token for different user returns 403", func(t *testing.T) {
		resp, err := h.HandleLambda(ctx, makeAuthV2Request(http.MethodGet, "/api/users/"+sessA.UserID+"/results", "", sessB.Token))
		if err != nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for mismatched user, got status=%d err=%v", resp.StatusCode, err)
		}
		resp, err = h.HandleLambda(ctx, makeAuthV2Request(http.MethodPost, "/api/users/"+sessA.UserID+"/submit", `{}`, sessB.Token))
		if err != nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 on submit for mismatched user, got status=%d err=%v", resp.StatusCode, err)
		}
	})

	t.Run("ServeHTTP forwards Authorization header", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/users/"+sessA.UserID+"/results", nil)
		req.Header.Set("Authorization", "Bearer "+sessA.Token)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 from ServeHTTP with bearer token, got %d body=%s", rec.Code, rec.Body.String())
		}
	})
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

func TestLambdaFunctionURLDisablesDuplicateCORS(t *testing.T) {
	t.Setenv("ALLOWED_ORIGIN", "")
	h := newTestHandler()

	resp, err := h.HandleLambda(context.Background(), makeV2Request(http.MethodGet, "/api/health", ""))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got status=%d err=%v", resp.StatusCode, err)
	}
	if _, exists := resp.Headers["Access-Control-Allow-Origin"]; exists {
		t.Fatalf("expected no Access-Control-Allow-Origin header when ALLOWED_ORIGIN is empty")
	}
}

func TestLambdaEdgeCases(t *testing.T) {
	h := newTestHandler()
	ctx := context.Background()
	sess := createTestSession(t, h)

	t.Run("not found route", func(t *testing.T) {
		resp, err := h.HandleLambda(ctx, makeV2Request(http.MethodGet, "/api/does-not-exist", ""))
		if err != nil || resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404, got status=%d err=%v", resp.StatusCode, err)
		}
	})

	t.Run("malformed JSON body", func(t *testing.T) {
		resp, err := h.HandleLambda(ctx, makeAuthV2Request(http.MethodPost, "/api/users/"+sess.UserID+"/submit", "{not-json", sess.Token))
		if err != nil || resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400, got status=%d err=%v", resp.StatusCode, err)
		}
	})

	t.Run("invalid base64 body", func(t *testing.T) {
		req := makeAuthV2Request(http.MethodPost, "/api/users/"+sess.UserID+"/submit", "%%%not-base64%%%", sess.Token)
		req.IsBase64Encoded = true
		resp, err := h.HandleLambda(ctx, req)
		if err != nil || resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid base64, got status=%d err=%v", resp.StatusCode, err)
		}
	})

	t.Run("valid base64 encoded submit", func(t *testing.T) {
		body, _ := json.Marshal(SubmitRequest{
			Answers: []quiz.Answer{
				{QuestionID: "q_workout_done", OptionID: "no_planned_rest"},
				{QuestionID: "q_sleep_duration", OptionID: "8_plus"},
				{QuestionID: "q_sleep_rested", OptionID: "very_rested"},
				{QuestionID: "q_soreness", OptionID: "none"},
				{QuestionID: "q_mood", OptionID: "positive"},
				{QuestionID: "q_energy_motivation", OptionID: "high"},
				{QuestionID: "q_stress_level", OptionID: "low"},
				{QuestionID: "q_readiness", OptionID: "full_go"},
			},
		})
		req := makeAuthV2Request(http.MethodPost, "/api/users/"+sess.UserID+"/submit", base64.StdEncoding.EncodeToString(body), sess.Token)
		req.IsBase64Encoded = true
		resp, err := h.HandleLambda(ctx, req)
		if err != nil || resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 for base64 submit, got status=%d err=%v body=%s", resp.StatusCode, err, resp.Body)
		}
	})

	t.Run("list results rejects invalid userId", func(t *testing.T) {
		resp, err := h.HandleLambda(ctx, makeV2Request(http.MethodGet, "/api/users/bad@id/results", ""))
		if err != nil || resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400, got status=%d err=%v", resp.StatusCode, err)
		}
	})

	t.Run("ServeHTTP adapter", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/health", bytes.NewReader(nil))
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 from ServeHTTP, got %d", rec.Code)
		}
	})
}

func TestLambdaInternalErrorsAreSanitized(t *testing.T) {
	ddb := &fakeDDB{
		items:    map[string]map[string]types.AttributeValue{},
		putErr:   errors.New("dynamodb secret-table-name throttled"),
		queryErr: errors.New("dynamodb secret-table-name access denied"),
	}
	repo := storage.NewResultRepository(ddb, "secret-table-name")
	h := NewHandler(quiz.NewEngine(), repo, []byte("test-session-secret"))
	ctx := context.Background()
	sess := createTestSession(t, h)

	body, _ := json.Marshal(SubmitRequest{
		Answers: []quiz.Answer{
			{QuestionID: "q_workout_done", OptionID: "no_planned_rest"},
			{QuestionID: "q_sleep_duration", OptionID: "8_plus"},
			{QuestionID: "q_sleep_rested", OptionID: "very_rested"},
			{QuestionID: "q_soreness", OptionID: "none"},
			{QuestionID: "q_mood", OptionID: "positive"},
			{QuestionID: "q_energy_motivation", OptionID: "high"},
			{QuestionID: "q_stress_level", OptionID: "low"},
			{QuestionID: "q_readiness", OptionID: "full_go"},
		},
	})

	for _, tc := range []struct {
		name string
		req  events.APIGatewayV2HTTPRequest
	}{
		{name: "submit storage failure", req: makeAuthV2Request(http.MethodPost, "/api/users/"+sess.UserID+"/submit", string(body), sess.Token)},
		{name: "list storage failure", req: makeAuthV2Request(http.MethodGet, "/api/users/"+sess.UserID+"/results", "", sess.Token)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := h.HandleLambda(ctx, tc.req)
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if resp.StatusCode != http.StatusInternalServerError {
				t.Fatalf("expected 500, got %d", resp.StatusCode)
			}
			var errResp ErrorResponse
			if err := json.Unmarshal([]byte(resp.Body), &errResp); err != nil {
				t.Fatalf("unmarshal error response: %v", err)
			}
			if errResp.Error != "internal server error" {
				t.Fatalf("expected sanitized error message, got %q", errResp.Error)
			}
		})
	}
}
