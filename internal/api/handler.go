// @title           Recovery Quiz API
// @version         1.0
// @description     Adaptive Training, Sleep, Feelings & Stress Recovery Check-In API backed by AWS Lambda and DynamoDB.
// @BasePath        /
// @schemes         http https
package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/events"

	apperrors "recovery-quiz/internal"
	"recovery-quiz/internal/quiz"
	"recovery-quiz/internal/storage"
)

// Handler is the native AWS Lambda API Gateway v2 handler for the Recovery Quiz API.
type Handler struct {
	engine        *quiz.Engine
	store         *storage.ResultRepository
	allowedOrigin string
}

// HealthResponse is returned by GET /api/health.
type HealthResponse struct {
	Status      string `json:"status" example:"ok"`
	StorageMode string `json:"storageMode" example:"dynamodb+encrypted"`
}

// SubmitRequest is the JSON request body for POST /api/users/{userId}/submit.
type SubmitRequest struct {
	Answers []quiz.Answer `json:"answers"`
}

// ResultsListResponse is returned by GET /api/users/{userId}/results.
type ResultsListResponse struct {
	UserID     string            `json:"userId" example:"550e8400-e29b-41d4-a716-446655440000"`
	Count      int               `json:"count" example:"1"`
	Results    []quiz.QuizResult `json:"results"`
	Disclaimer string            `json:"disclaimer"`
}

// ErrorResponse is returned for 4xx and 5xx API errors.
type ErrorResponse struct {
	Error string `json:"error" example:"invalid userId: must be 1-64 alphanumeric, hyphen, or underscore characters"`
}

// NewHandler constructs the native Lambda API handler.
func NewHandler(engine *quiz.Engine, store *storage.ResultRepository) *Handler {
	origin := os.Getenv("ALLOWED_ORIGIN")
	if origin == "" {
		origin = "*"
	}
	return &Handler{
		engine:        engine,
		store:         store,
		allowedOrigin: origin,
	}
}

// HandleLambda is registered directly with lambda.Start(handler.HandleLambda).
func (h *Handler) HandleLambda(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	method := strings.ToUpper(req.RequestContext.HTTP.Method)
	reqPath := req.RawPath
	if reqPath == "" {
		reqPath = req.RequestContext.HTTP.Path
	}

	if method == http.MethodOptions {
		return events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusNoContent,
			Headers:    h.corsHeaders(),
		}, nil
	}

	switch {
	case method == http.MethodGet && (reqPath == "/" || reqPath == "" || reqPath == "/api/quiz"):
		return h.handleGetQuiz(), nil

	case method == http.MethodGet && reqPath == "/api/health":
		return h.handleHealth(), nil

	case method == http.MethodPost && strings.HasPrefix(reqPath, "/api/users/") && strings.HasSuffix(reqPath, "/submit"):
		userID := extractUserID(reqPath, "/submit")
		return h.handleSubmitQuiz(ctx, userID, req), nil

	case method == http.MethodGet && strings.HasPrefix(reqPath, "/api/users/") && strings.HasSuffix(reqPath, "/results"):
		userID := extractUserID(reqPath, "/results")
		return h.handleListResults(ctx, userID), nil

	default:
		return h.jsonResponse(http.StatusNotFound, ErrorResponse{
			Error: "endpoint not found",
		}), nil
	}
}

// ServeHTTP adapts local HTTP requests to HandleLambda so cmd/local exercises the exact same Lambda path.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bodyBytes, _ := io.ReadAll(r.Body)
	_ = r.Body.Close()

	lambdaReq := events.APIGatewayV2HTTPRequest{
		RawPath: r.URL.Path,
		Body:    string(bodyBytes),
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: r.Method,
				Path:   r.URL.Path,
			},
		},
	}

	resp, err := h.HandleLambda(r.Context(), lambdaReq)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	for k, v := range resp.Headers {
		w.Header().Set(k, v)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write([]byte(resp.Body))
}

// handleGetQuiz godoc
// @Summary      Get quiz definition
// @Description  Returns the full adaptive DAG quiz structure, questions, options, and disclaimer.
// @Tags         quiz
// @Produce      json
// @Success      200  {object}  quiz.QuizDefinition
// @Router       /api/quiz [get]
func (h *Handler) handleGetQuiz() events.APIGatewayV2HTTPResponse {
	return h.jsonResponse(http.StatusOK, h.engine.Definition())
}

// handleHealth godoc
// @Summary      Health check
// @Description  Returns service health status and the active storage mode.
// @Tags         health
// @Produce      json
// @Success      200  {object}  HealthResponse
// @Router       /api/health [get]
func (h *Handler) handleHealth() events.APIGatewayV2HTTPResponse {
	return h.jsonResponse(http.StatusOK, HealthResponse{
		Status:      "ok",
		StorageMode: h.store.Mode(),
	})
}

// handleSubmitQuiz godoc
// @Summary      Submit quiz answers
// @Description  Validates an ordered DAG answer path, computes the 0-100 recovery score and pillar breakdown, and saves the result to DynamoDB.
// @Tags         results
// @Accept       json
// @Produce      json
// @Param        userId  path      string         true  "User ID (1-64 alphanumeric, hyphen, or underscore characters)"
// @Param        body    body      SubmitRequest  true  "Ordered list of quiz answers"
// @Success      201     {object}  quiz.QuizResult
// @Failure      400     {object}  ErrorResponse
// @Failure      500     {object}  ErrorResponse
// @Router       /api/users/{userId}/submit [post]
func (h *Handler) handleSubmitQuiz(ctx context.Context, userID string, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	if err := storage.ValidateUserID(userID); err != nil {
		return h.errorResponse(http.StatusBadRequest, err)
	}

	rawBody := req.Body
	if req.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(req.Body)
		if err != nil {
			return h.errorResponse(http.StatusBadRequest, apperrors.ErrInvalidRequestBody)
		}
		rawBody = string(decoded)
	}

	var payload SubmitRequest
	if err := json.Unmarshal([]byte(rawBody), &payload); err != nil {
		return h.errorResponse(http.StatusBadRequest, apperrors.ErrInvalidRequestBody)
	}

	result, err := h.engine.Evaluate(userID, payload.Answers)
	if err != nil {
		return h.errorResponse(http.StatusBadRequest, err)
	}

	if err := h.store.SaveResult(ctx, result); err != nil {
		return h.errorResponse(http.StatusInternalServerError, err)
	}

	return h.jsonResponse(http.StatusCreated, result)
}

// handleListResults godoc
// @Summary      List user recovery results
// @Description  Returns a user's saved recovery check-ins ordered newest first.
// @Tags         results
// @Produce      json
// @Param        userId  path      string  true  "User ID (1-64 alphanumeric, hyphen, or underscore characters)"
// @Success      200     {object}  ResultsListResponse
// @Failure      400     {object}  ErrorResponse
// @Failure      500     {object}  ErrorResponse
// @Router       /api/users/{userId}/results [get]
func (h *Handler) handleListResults(ctx context.Context, userID string) events.APIGatewayV2HTTPResponse {
	if err := storage.ValidateUserID(userID); err != nil {
		return h.errorResponse(http.StatusBadRequest, err)
	}

	results, err := h.store.ListResults(ctx, userID)
	if err != nil {
		return h.errorResponse(http.StatusInternalServerError, err)
	}

	return h.jsonResponse(http.StatusOK, ResultsListResponse{
		UserID:     userID,
		Count:      len(results),
		Results:    results,
		Disclaimer: h.engine.Definition().Disclaimer,
	})
}

func extractUserID(reqPath, suffix string) string {
	trimmed := strings.TrimPrefix(reqPath, "/api/users/")
	trimmed = strings.TrimSuffix(trimmed, suffix)
	return trimmed
}

func (h *Handler) corsHeaders() map[string]string {
	return map[string]string{
		"Access-Control-Allow-Origin":  h.allowedOrigin,
		"Access-Control-Allow-Methods": "GET, POST, OPTIONS",
		"Access-Control-Allow-Headers": "Content-Type",
	}
}

func (h *Handler) jsonResponse(status int, payload any) events.APIGatewayV2HTTPResponse {
	b, _ := json.Marshal(payload)
	headers := h.corsHeaders()
	headers["Content-Type"] = "application/json; charset=utf-8"
	return events.APIGatewayV2HTTPResponse{
		StatusCode: status,
		Headers:    headers,
		Body:       string(b),
	}
}

func (h *Handler) errorResponse(status int, err error) events.APIGatewayV2HTTPResponse {
	if errors.Is(err, apperrors.ErrInvalidUserID) ||
		errors.Is(err, apperrors.ErrInvalidRequestBody) ||
		errors.Is(err, apperrors.ErrEmptyAnswers) ||
		errors.Is(err, apperrors.ErrUnexpectedQuestion) ||
		errors.Is(err, apperrors.ErrUnknownQuestion) ||
		errors.Is(err, apperrors.ErrInvalidOption) ||
		errors.Is(err, apperrors.ErrEarlyTermination) ||
		errors.Is(err, apperrors.ErrPathNotTerminated) {
		status = http.StatusBadRequest
	}
	return h.jsonResponse(status, ErrorResponse{
		Error: err.Error(),
	})
}
