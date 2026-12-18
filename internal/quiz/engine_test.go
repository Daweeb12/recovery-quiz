package quiz

import (
	"errors"
	"math"
	"testing"

	apperrors "recovery-quiz/internal"
)

func TestDAGIntegrityAndBounds(t *testing.T) {
	eng := NewEngine()
	def := eng.Definition()

	if def.TotalQuestionBank <= CoreQuizLength {
		t.Fatalf("expected more than %d questions for branching DAG, got %d", CoreQuizLength, def.TotalQuestionBank)
	}
	if def.TotalQuestionBank != 11 {
		t.Fatalf("expected 11 questions in DAG, got %d", def.TotalQuestionBank)
	}

	visited := map[string]bool{}
	minLen := 100
	maxLen := 0
	minScore := 100
	maxScore := 0

	var dfs func(qID string, depth int, earned, maxPts float64, stack map[string]bool)
	dfs = func(qID string, depth int, earned, maxPts float64, stack map[string]bool) {
		if stack[qID] {
			t.Fatalf("cycle detected at question %q", qID)
		}
		q, ok := def.Questions[qID]
		if !ok {
			t.Fatalf("broken edge to missing question %q", qID)
		}
		if len(q.Options) == 0 {
			t.Fatalf("question %q has no options", qID)
		}

		qMax := 0.0
		for _, opt := range q.Options {
			if opt.Points > qMax {
				qMax = opt.Points
			}
		}

		visited[qID] = true
		stack[qID] = true
		defer delete(stack, qID)

		for _, opt := range q.Options {
			nextEarned := earned + opt.Points
			nextMax := maxPts + qMax
			if opt.NextQuestionID == "" {
				if depth < CoreQuizLength {
					t.Fatalf("path terminated at length %d (< %d) at %q", depth, CoreQuizLength, qID)
				}
				if depth < minLen {
					minLen = depth
				}
				if depth > maxLen {
					maxLen = depth
				}
				score := int(math.Round((nextEarned / nextMax) * 100))
				if score < minScore {
					minScore = score
				}
				if score > maxScore {
					maxScore = score
				}
				continue
			}
			dfs(opt.NextQuestionID, depth+1, nextEarned, nextMax, stack)
		}
	}

	dfs(StartQuestionID, 1, 0, 0, map[string]bool{})

	if len(visited) != len(def.Questions) {
		t.Fatalf("visited %d of %d questions", len(visited), len(def.Questions))
	}
	if minLen != 8 || maxLen != 11 {
		t.Fatalf("expected path lengths 8..11, got %d..%d", minLen, maxLen)
	}
	if maxScore != 100 {
		t.Fatalf("expected max normalized score 100, got %d", maxScore)
	}
	if minScore < 0 || minScore > 5 {
		t.Fatalf("expected min normalized score near 0, got %d", minScore)
	}
}

func TestEvaluateWorkoutSkipAndFollowUpPaths(t *testing.T) {
	eng := NewEngine()

	// Path 1: Did NOT work out (skips q_workout_rating), 8 questions total -> score 100
	skipWorkout := []Answer{
		{QuestionID: "q_workout_done", OptionID: "no_planned_rest"},
		{QuestionID: "q_sleep_duration", OptionID: "8_plus"},
		{QuestionID: "q_sleep_rested", OptionID: "very_rested"},
		{QuestionID: "q_soreness", OptionID: "none"},
		{QuestionID: "q_mood", OptionID: "positive"},
		{QuestionID: "q_energy_motivation", OptionID: "high"},
		{QuestionID: "q_stress_level", OptionID: "low"},
		{QuestionID: "q_readiness", OptionID: "full_go"},
	}

	resSkip, err := eng.Evaluate("user-1", skipWorkout)
	if err != nil {
		t.Fatalf("evaluate skip path: %v", err)
	}
	if resSkip.Score != 100 || resSkip.QuestionsTaken != 8 {
		t.Fatalf("expected score 100 and 8 questions, got score=%d questions=%d", resSkip.Score, resSkip.QuestionsTaken)
	}

	// Path 2: DID work out (includes q_workout_rating), plus tired & high stress -> 11 questions total
	fullBranch := []Answer{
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
	}

	resFull, err := eng.Evaluate("user-1", fullBranch)
	if err != nil {
		t.Fatalf("evaluate full branch path: %v", err)
	}
	if resFull.QuestionsTaken != 11 {
		t.Fatalf("expected 11 questions taken, got %d", resFull.QuestionsTaken)
	}
	if resFull.Tier.Key != "rest" {
		t.Fatalf("expected tier rest, got %q (score=%d)", resFull.Tier.Key, resFull.Score)
	}
}

func TestEvaluateRejectsInvalidEdge(t *testing.T) {
	eng := NewEngine()

	// Chose "no_planned_rest" (which skips q_workout_rating) but submitted q_workout_rating anyway.
	invalid := []Answer{
		{QuestionID: "q_workout_done", OptionID: "no_planned_rest"},
		{QuestionID: "q_workout_rating", OptionID: "rating_8"},
		{QuestionID: "q_sleep_duration", OptionID: "8_plus"},
		{QuestionID: "q_sleep_rested", OptionID: "very_rested"},
		{QuestionID: "q_soreness", OptionID: "none"},
		{QuestionID: "q_mood", OptionID: "positive"},
		{QuestionID: "q_energy_motivation", OptionID: "high"},
		{QuestionID: "q_stress_level", OptionID: "low"},
		{QuestionID: "q_readiness", OptionID: "full_go"},
	}

	_, err := eng.Evaluate("user-1", invalid)
	if !errors.Is(err, apperrors.ErrUnexpectedQuestion) {
		t.Fatalf("expected ErrUnexpectedQuestion, got %v", err)
	}
}

func TestClassifyTierFromYAML(t *testing.T) {
	eng := NewEngine()

	cases := []struct {
		score   int
		wantKey string
	}{
		{100, "primed"},
		{80, "primed"},
		{79, "steady"},
		{60, "steady"},
		{59, "light"},
		{35, "light"},
		{34, "rest"},
		{0, "rest"},
	}

	for _, tc := range cases {
		tier := eng.classifyTier(tc.score)
		if tier.Key != tc.wantKey {
			t.Errorf("score %d: expected tier %q, got %q", tc.score, tc.wantKey, tier.Key)
		}
		if len(tier.Suggestions) == 0 {
			t.Errorf("score %d (tier %q): expected non-empty suggestions from YAML", tc.score, tier.Key)
		}
	}
}

func TestLoadConfigRejectsMissingTiers(t *testing.T) {
	yamlWithoutTiers := []byte(`
startQuestionId: q1
questions:
  - id: q1
    category: training
    prompt: "Test?"
    options:
      - id: a
        label: "A"
        points: 10
        nextQuestionId: ""
`)
	_, err := NewEngineFromYAML(yamlWithoutTiers)
	if !errors.Is(err, apperrors.ErrInvalidQuizConfig) {
		t.Fatalf("expected ErrInvalidQuizConfig when tiers are missing, got %v", err)
	}
}
