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

func TestQuestionDefaultNextQuestionAndOptionOverride(t *testing.T) {
	customYAML := []byte(`
title: Custom
coreQuestionCount: 2
startQuestionId: q1
tiers:
  - key: low
    minScore: 0
    label: Low
  - key: high
    minScore: 70
    label: High
questions:
  - id: q1
    category: training
    prompt: "First?"
    nextQuestionId: q3
    options:
      - id: branch
        label: "Branch"
        points: 10
        nextQuestionId: q2
      - id: direct
        label: "Direct"
        points: 5
  - id: q2
    category: sleep
    prompt: "Conditional?"
    isConditional: true
    nextQuestionId: q3
    options:
      - id: ok
        label: "OK"
        points: 10
  - id: q3
    category: stress
    prompt: "Terminal?"
    options:
      - id: done
        label: "Done"
        points: 10
`)
	eng, err := NewEngineFromYAML(customYAML)
	if err != nil {
		t.Fatalf("load custom yaml: %v", err)
	}

	// Default edge: q1(direct) -> q3(done)
	resDirect, err := eng.Evaluate("u1", []Answer{
		{QuestionID: "q1", OptionID: "direct"},
		{QuestionID: "q3", OptionID: "done"},
	})
	if err != nil {
		t.Fatalf("evaluate default edge: %v", err)
	}
	if resDirect.QuestionsTaken != 2 || resDirect.Score != 75 || resDirect.Tier.Key != "high" {
		t.Fatalf("unexpected direct result: taken=%d score=%d tier=%q", resDirect.QuestionsTaken, resDirect.Score, resDirect.Tier.Key)
	}

	// Override edge: q1(branch) -> q2(ok) -> q3(done)
	resBranch, err := eng.Evaluate("u1", []Answer{
		{QuestionID: "q1", OptionID: "branch"},
		{QuestionID: "q2", OptionID: "ok"},
		{QuestionID: "q3", OptionID: "done"},
	})
	if err != nil {
		t.Fatalf("evaluate override edge: %v", err)
	}
	if resBranch.QuestionsTaken != 3 || resBranch.Score != 100 {
		t.Fatalf("unexpected branch result: taken=%d score=%d", resBranch.QuestionsTaken, resBranch.Score)
	}
}

func TestLoadConfigEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{name: "malformed yaml", yaml: ":\n  - [bad"},
		{name: "missing startQuestionId", yaml: "tiers:\n  - key: a\n    minScore: 0\nquestions:\n  - id: q1"},
		{name: "unknown startQuestionId", yaml: "startQuestionId: missing\ntiers:\n  - key: a\n    minScore: 0\nquestions:\n  - id: q1\n    options:\n      - id: a\n        points: 1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewEngineFromYAML([]byte(tc.yaml))
			if !errors.Is(err, apperrors.ErrInvalidQuizConfig) {
				t.Fatalf("expected ErrInvalidQuizConfig, got %v", err)
			}
		})
	}
}

func TestEvaluateErrorEdgeCases(t *testing.T) {
	eng := NewEngine()

	t.Run("too few answers", func(t *testing.T) {
		_, err := eng.Evaluate("u1", []Answer{{QuestionID: "q_workout_done", OptionID: "yes"}})
		if !errors.Is(err, apperrors.ErrEmptyAnswers) {
			t.Fatalf("expected ErrEmptyAnswers, got %v", err)
		}
	})

	t.Run("invalid option id", func(t *testing.T) {
		bad := []Answer{
			{QuestionID: "q_workout_done", OptionID: "nonexistent"},
			{QuestionID: "q_sleep_duration", OptionID: "8_plus"},
			{QuestionID: "q_sleep_rested", OptionID: "very_rested"},
			{QuestionID: "q_soreness", OptionID: "none"},
			{QuestionID: "q_mood", OptionID: "positive"},
			{QuestionID: "q_energy_motivation", OptionID: "high"},
			{QuestionID: "q_stress_level", OptionID: "low"},
			{QuestionID: "q_readiness", OptionID: "full_go"},
		}
		_, err := eng.Evaluate("u1", bad)
		if !errors.Is(err, apperrors.ErrInvalidOption) {
			t.Fatalf("expected ErrInvalidOption, got %v", err)
		}
	})

	t.Run("path not terminated", func(t *testing.T) {
		// 8 answers on a 9-question path (stops at q_stress_level, missing q_readiness)
		incomplete := []Answer{
			{QuestionID: "q_workout_done", OptionID: "yes"},
			{QuestionID: "q_workout_rating", OptionID: "rating_8"},
			{QuestionID: "q_sleep_duration", OptionID: "8_plus"},
			{QuestionID: "q_sleep_rested", OptionID: "very_rested"},
			{QuestionID: "q_soreness", OptionID: "none"},
			{QuestionID: "q_mood", OptionID: "positive"},
			{QuestionID: "q_energy_motivation", OptionID: "high"},
			{QuestionID: "q_stress_level", OptionID: "low"},
		}
		_, err := eng.Evaluate("u1", incomplete)
		if !errors.Is(err, apperrors.ErrPathNotTerminated) {
			t.Fatalf("expected ErrPathNotTerminated, got %v", err)
		}
	})

	t.Run("extra answer after terminal question", func(t *testing.T) {
		extra := []Answer{
			{QuestionID: "q_workout_done", OptionID: "no_planned_rest"},
			{QuestionID: "q_sleep_duration", OptionID: "8_plus"},
			{QuestionID: "q_sleep_rested", OptionID: "very_rested"},
			{QuestionID: "q_soreness", OptionID: "none"},
			{QuestionID: "q_mood", OptionID: "positive"},
			{QuestionID: "q_energy_motivation", OptionID: "high"},
			{QuestionID: "q_stress_level", OptionID: "low"},
			{QuestionID: "q_readiness", OptionID: "full_go"},
			{QuestionID: "q_readiness", OptionID: "full_go"},
		}
		_, err := eng.Evaluate("u1", extra)
		if !errors.Is(err, apperrors.ErrEarlyTermination) {
			t.Fatalf("expected ErrEarlyTermination, got %v", err)
		}
	})
}

func TestEvaluateDeterministicScoring(t *testing.T) {
	eng := NewEngine()
	answers := []Answer{
		{QuestionID: "q_workout_done", OptionID: "yes"},
		{QuestionID: "q_workout_rating", OptionID: "rating_7"},
		{QuestionID: "q_sleep_duration", OptionID: "7_to_8"},
		{QuestionID: "q_sleep_rested", OptionID: "rested"},
		{QuestionID: "q_soreness", OptionID: "mild"},
		{QuestionID: "q_mood", OptionID: "steady"},
		{QuestionID: "q_energy_motivation", OptionID: "moderate"},
		{QuestionID: "q_stress_level", OptionID: "moderate"},
		{QuestionID: "q_readiness", OptionID: "moderate_go"},
	}

	first, err := eng.Evaluate("u1", answers)
	if err != nil {
		t.Fatalf("first evaluate: %v", err)
	}
	second, err := eng.Evaluate("u1", answers)
	if err != nil {
		t.Fatalf("second evaluate: %v", err)
	}

	if first.Score != second.Score || first.Tier.Key != second.Tier.Key || first.QuestionsTaken != second.QuestionsTaken {
		t.Fatalf("non-deterministic result: first=(score=%d tier=%q taken=%d) second=(score=%d tier=%q taken=%d)",
			first.Score, first.Tier.Key, first.QuestionsTaken,
			second.Score, second.Tier.Key, second.QuestionsTaken)
	}
	if len(first.CategoryScores) != len(second.CategoryScores) {
		t.Fatalf("category score count mismatch: %v vs %v", first.CategoryScores, second.CategoryScores)
	}
	for cat, want := range first.CategoryScores {
		if got := second.CategoryScores[cat]; got != want {
			t.Fatalf("category %q non-deterministic: %d vs %d", cat, want, got)
		}
	}
}
