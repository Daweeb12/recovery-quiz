package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"recovery-quiz/internal/quiz"
)

func TestIntegrationQuizScoringByCategoryAndTotal(t *testing.T) {
	srv := httptest.NewServer(newTestHandler())
	defer srv.Close()
	client := srv.Client()

	// Verify GET /api/quiz serves the embedded quiz definition.
	quizResp, err := client.Get(srv.URL + "/api/quiz")
	if err != nil {
		t.Fatalf("GET /api/quiz: %v", err)
	}
	defer func() { _ = quizResp.Body.Close() }()
	if quizResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /api/quiz, got %d", quizResp.StatusCode)
	}
	var def quiz.QuizDefinition
	if err := json.NewDecoder(quizResp.Body).Decode(&def); err != nil {
		t.Fatalf("decode /api/quiz: %v", err)
	}
	if def.StartQuestionID != quiz.StartQuestionID || def.TotalQuestionBank != 11 {
		t.Fatalf("unexpected quiz definition: start=%q total=%d", def.StartQuestionID, def.TotalQuestionBank)
	}

	scenarios := []struct {
		name               string
		answers            []quiz.Answer
		wantQuestionsTaken int
		wantTotalScore     int
		wantTierKey        string
		wantCategoryScores map[quiz.Category]int
	}{
		{
			name: "primed_shortest_path_8_questions",
			answers: []quiz.Answer{
				{QuestionID: "q_workout_done", OptionID: "no_planned_rest"},
				{QuestionID: "q_sleep_duration", OptionID: "8_plus"},
				{QuestionID: "q_sleep_rested", OptionID: "very_rested"},
				{QuestionID: "q_soreness", OptionID: "none"},
				{QuestionID: "q_mood", OptionID: "positive"},
				{QuestionID: "q_energy_motivation", OptionID: "high"},
				{QuestionID: "q_stress_level", OptionID: "low"},
				{QuestionID: "q_readiness", OptionID: "full_go"},
			},
			wantQuestionsTaken: 8,
			wantTotalScore:     100,
			wantTierKey:        "primed",
			wantCategoryScores: map[quiz.Category]int{
				quiz.CategoryTraining: 100,
				quiz.CategorySleep:    100,
				quiz.CategoryFeelings: 100,
				quiz.CategoryStress:   100,
			},
		},
		{
			name: "steady_with_workout_rating_branch_9_questions",
			answers: []quiz.Answer{
				{QuestionID: "q_workout_done", OptionID: "yes"},
				{QuestionID: "q_workout_rating", OptionID: "rating_7"},
				{QuestionID: "q_sleep_duration", OptionID: "7_to_8"},
				{QuestionID: "q_sleep_rested", OptionID: "rested"},
				{QuestionID: "q_soreness", OptionID: "mild"},
				{QuestionID: "q_mood", OptionID: "steady"},
				{QuestionID: "q_energy_motivation", OptionID: "moderate"},
				{QuestionID: "q_stress_level", OptionID: "moderate"},
				{QuestionID: "q_readiness", OptionID: "moderate_go"},
			},
			wantQuestionsTaken: 9,
			wantTotalScore:     75,
			wantTierKey:        "steady",
			wantCategoryScores: map[quiz.Category]int{
				quiz.CategoryTraining: 77,
				quiz.CategorySleep:    80,
				quiz.CategoryFeelings: 70,
				quiz.CategoryStress:   70,
			},
		},
		{
			name: "light_with_sleep_and_stress_branches_10_questions",
			answers: []quiz.Answer{
				{QuestionID: "q_workout_done", OptionID: "no_too_tired"},
				{QuestionID: "q_sleep_duration", OptionID: "6_to_7"},
				{QuestionID: "q_sleep_rested", OptionID: "tired"},
				{QuestionID: "q_sleep_disruption", OptionID: "late_bedtime"},
				{QuestionID: "q_soreness", OptionID: "moderate"},
				{QuestionID: "q_mood", OptionID: "flat"},
				{QuestionID: "q_energy_motivation", OptionID: "low"},
				{QuestionID: "q_stress_level", OptionID: "high"},
				{QuestionID: "q_stress_impact", OptionID: "moderate_impact"},
				{QuestionID: "q_readiness", OptionID: "light_only"},
			},
			wantQuestionsTaken: 10,
			wantTotalScore:     39,
			wantTierKey:        "light",
			wantCategoryScores: map[quiz.Category]int{
				quiz.CategoryTraining: 30,
				quiz.CategorySleep:    54,
				quiz.CategoryFeelings: 35,
				quiz.CategoryStress:   38,
			},
		},
		{
			name: "rest_all_conditional_branches_11_questions",
			answers: []quiz.Answer{
				{QuestionID: "q_workout_done", OptionID: "yes"},
				{QuestionID: "q_workout_rating", OptionID: "rating_1"},
				{QuestionID: "q_sleep_duration", OptionID: "under_5"},
				{QuestionID: "q_sleep_rested", OptionID: "very_tired"},
				{QuestionID: "q_sleep_disruption", OptionID: "frequent_waking"},
				{QuestionID: "q_soreness", OptionID: "severe"},
				{QuestionID: "q_mood", OptionID: "drained"},
				{QuestionID: "q_energy_motivation", OptionID: "depleted"},
				{QuestionID: "q_stress_level", OptionID: "very_high"},
				{QuestionID: "q_stress_impact", OptionID: "heavy_impact"},
				{QuestionID: "q_readiness", OptionID: "rest_needed"},
			},
			wantQuestionsTaken: 11,
			wantTotalScore:     10,
			wantTierKey:        "rest",
			wantCategoryScores: map[quiz.Category]int{
				quiz.CategoryTraining: 25,
				quiz.CategorySleep:    0,
				quiz.CategoryFeelings: 0,
				quiz.CategoryStress:   0,
			},
		},
	}

	for _, tc := range scenarios {
		t.Run(tc.name, func(t *testing.T) {
			// 1. Create an anonymous session over HTTP.
			sessResp, err := client.Post(srv.URL+"/api/session", "application/json", nil)
			if err != nil {
				t.Fatalf("POST /api/session: %v", err)
			}
			defer func() { _ = sessResp.Body.Close() }()
			if sessResp.StatusCode != http.StatusCreated {
				t.Fatalf("expected 201 from /api/session, got %d", sessResp.StatusCode)
			}
			var sess SessionResponse
			if err := json.NewDecoder(sessResp.Body).Decode(&sess); err != nil {
				t.Fatalf("decode session: %v", err)
			}

			// 2. Submit quiz answers over HTTP with Bearer token.
			body, err := json.Marshal(SubmitRequest{Answers: tc.answers})
			if err != nil {
				t.Fatalf("marshal submit request: %v", err)
			}
			submitReq, err := http.NewRequest(http.MethodPost, srv.URL+"/api/users/"+sess.UserID+"/submit", bytes.NewReader(body))
			if err != nil {
				t.Fatalf("new submit request: %v", err)
			}
			submitReq.Header.Set("Content-Type", "application/json")
			submitReq.Header.Set("Authorization", "Bearer "+sess.Token)

			submitResp, err := client.Do(submitReq)
			if err != nil {
				t.Fatalf("POST /submit: %v", err)
			}
			defer func() { _ = submitResp.Body.Close() }()
			if submitResp.StatusCode != http.StatusCreated {
				t.Fatalf("expected 201 from /submit, got %d", submitResp.StatusCode)
			}

			var result quiz.QuizResult
			if err := json.NewDecoder(submitResp.Body).Decode(&result); err != nil {
				t.Fatalf("decode submit result: %v", err)
			}

			assertResultScores := func(label string, got quiz.QuizResult) {
				t.Helper()
				if got.QuestionsTaken != tc.wantQuestionsTaken {
					t.Errorf("%s: questionsTaken = %d, want %d", label, got.QuestionsTaken, tc.wantQuestionsTaken)
				}
				if got.Score != tc.wantTotalScore {
					t.Errorf("%s: total score = %d, want %d", label, got.Score, tc.wantTotalScore)
				}
				if got.Tier.Key != tc.wantTierKey {
					t.Errorf("%s: tier = %q, want %q", label, got.Tier.Key, tc.wantTierKey)
				}
				if len(got.CategoryScores) != len(tc.wantCategoryScores) {
					t.Errorf("%s: category score count = %d, want %d (%v)", label, len(got.CategoryScores), len(tc.wantCategoryScores), got.CategoryScores)
				}
				for cat, wantScore := range tc.wantCategoryScores {
					if gotScore, ok := got.CategoryScores[cat]; !ok {
						t.Errorf("%s: missing category %q", label, cat)
					} else if gotScore != wantScore {
						t.Errorf("%s: category %q score = %d, want %d", label, cat, gotScore, wantScore)
					}
				}
			}

			assertResultScores("submit response", result)

			// 3. Read back persisted encrypted results via GET /api/users/{userId}/results.
			listReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/users/"+sess.UserID+"/results", nil)
			if err != nil {
				t.Fatalf("new list request: %v", err)
			}
			listReq.Header.Set("Authorization", "Bearer "+sess.Token)

			listResp, err := client.Do(listReq)
			if err != nil {
				t.Fatalf("GET /results: %v", err)
			}
			defer func() { _ = listResp.Body.Close() }()
			if listResp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200 from /results, got %d", listResp.StatusCode)
			}

			var list ResultsListResponse
			if err := json.NewDecoder(listResp.Body).Decode(&list); err != nil {
				t.Fatalf("decode list results: %v", err)
			}
			if list.Count != 1 || len(list.Results) != 1 {
				t.Fatalf("expected 1 persisted result, got count=%d len=%d", list.Count, len(list.Results))
			}

			assertResultScores("persisted result", list.Results[0])
		})
	}
}
