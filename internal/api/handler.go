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
		return h.jsonResponse(http.StatusOK, h.engine.Definition()), nil

	case method == http.MethodGet && reqPath == "/api/health":
		return h.jsonResponse(http.StatusOK, map[string]any{
			"status":      "ok",
			"storageMode": h.store.Mode(),
		}), nil

	case method == http.MethodPost && strings.HasPrefix(reqPath, "/api/users/") && strings.HasSuffix(reqPath, "/submit"):
		userID := extractUserID(reqPath, "/submit")
		return h.handleSubmitQuiz(ctx, userID, req), nil

	case method == http.MethodGet && strings.HasPrefix(reqPath, "/api/users/") && strings.HasSuffix(reqPath, "/results"):
		userID := extractUserID(reqPath, "/results")
		return h.handleListResults(ctx, userID), nil

	default:
		return h.jsonResponse(http.StatusNotFound, map[string]string{
			"error": "endpoint not found",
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

type submitRequest struct {
	Answers []quiz.Answer `json:"answers"`
}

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

	var payload submitRequest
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

func (h *Handler) handleListResults(ctx context.Context, userID string) events.APIGatewayV2HTTPResponse {
	if err := storage.ValidateUserID(userID); err != nil {
		return h.errorResponse(http.StatusBadRequest, err)
	}

	results, err := h.store.ListResults(ctx, userID)
	if err != nil {
		return h.errorResponse(http.StatusInternalServerError, err)
	}

	return h.jsonResponse(http.StatusOK, map[string]any{
		"userId":     userID,
		"count":      len(results),
		"results":    results,
		"disclaimer": quiz.MedicalDisclaimer,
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
	return h.jsonResponse(status, map[string]string{
		"error": err.Error(),
	})
}
