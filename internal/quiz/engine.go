package quiz

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"time"

	apperrors "recovery-quiz/internal"
)

// Engine validates DAG quiz paths and computes normalized 0-100 recovery scores.
type Engine struct {
	config    *Config
	questions map[string]Question
}

// NewEngine creates a quiz Engine backed by the embedded quiz.yaml file.
func NewEngine() *Engine {
	eng, err := NewEngineFromYAML(defaultQuizYAML)
	if err != nil {
		panic(fmt.Sprintf("failed to load embedded quiz.yaml: %v", err))
	}
	return eng
}

// NewEngineFromYAML builds a quiz Engine from arbitrary YAML bytes (e.g., loaded from S3 or disk).
func NewEngineFromYAML(data []byte) (*Engine, error) {
	cfg, err := LoadConfigFromYAML(data)
	if err != nil {
		return nil, err
	}

	bank := make(map[string]Question, len(cfg.Questions))
	for _, q := range cfg.Questions {
		bank[q.ID] = q
	}
	if _, ok := bank[cfg.StartQuestionID]; !ok {
		return nil, fmt.Errorf("%w: startQuestionId %q not found", apperrors.ErrInvalidQuizConfig, cfg.StartQuestionID)
	}

	return &Engine{
		config:    cfg,
		questions: bank,
	}, nil
}

// Definition returns the full DAG quiz structure for the frontend client.
func (e *Engine) Definition() QuizDefinition {
	return QuizDefinition{
		Title:             e.config.Title,
		Description:       e.config.Description,
		CoreQuestionCount: e.config.CoreQuestionCount,
		TotalQuestionBank: len(e.questions),
		StartQuestionID:   e.config.StartQuestionID,
		Disclaimer:        e.config.Disclaimer,
		Questions:         e.questions,
	}
}

// Evaluate validates a submission along a legal path through the DAG,
// computes the normalized 0-100 recovery score and per-pillar scores, and builds a QuizResult.
func (e *Engine) Evaluate(userID string, answers []Answer) (*QuizResult, error) {
	if len(answers) < e.config.CoreQuestionCount {
		return nil, fmt.Errorf("%w: got %d", apperrors.ErrEmptyAnswers, len(answers))
	}

	expectedID := e.config.StartQuestionID
	var totalEarned float64
	var totalMax float64
	items := make([]AnsweredItem, 0, len(answers))

	catEarned := map[Category]float64{}
	catMax := map[Category]float64{}

	for i, ans := range answers {
		if expectedID == "" {
			return nil, fmt.Errorf("%w: extra answer at position %d", apperrors.ErrEarlyTermination, i+1)
		}
		if ans.QuestionID != expectedID {
			return nil, fmt.Errorf("%w: position %d expected %q, got %q", apperrors.ErrUnexpectedQuestion, i+1, expectedID, ans.QuestionID)
		}

		q, ok := e.questions[ans.QuestionID]
		if !ok {
			return nil, fmt.Errorf("%w: %q", apperrors.ErrUnknownQuestion, ans.QuestionID)
		}

		var selected *Option
		var qMax float64
		for idx := range q.Options {
			opt := &q.Options[idx]
			if opt.Points > qMax {
				qMax = opt.Points
			}
			if opt.ID == ans.OptionID {
				selected = opt
			}
		}
		if selected == nil {
			return nil, fmt.Errorf("%w: question %q option %q", apperrors.ErrInvalidOption, ans.QuestionID, ans.OptionID)
		}

		totalEarned += selected.Points
		totalMax += qMax
		catEarned[q.Category] += selected.Points
		catMax[q.Category] += qMax

		items = append(items, AnsweredItem{
			Order:       i + 1,
			QuestionID:  q.ID,
			Category:    q.Category,
			Prompt:      q.Prompt,
			OptionID:    selected.ID,
			OptionLabel: selected.Label,
			Points:      selected.Points,
			MaxPoints:   qMax,
		})

		expectedID = selected.NextQuestionID
	}

	if expectedID != "" {
		return nil, fmt.Errorf("%w: next expected %q", apperrors.ErrPathNotTerminated, expectedID)
	}

	score := 0
	if totalMax > 0 {
		score = int(math.Round((totalEarned / totalMax) * 100))
	}
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}

	catScores := make(map[Category]int, len(catMax))
	for cat, maxVal := range catMax {
		if maxVal > 0 {
			pct := int(math.Round((catEarned[cat] / maxVal) * 100))
			// bound score to the range [0,100]
			pct = min(max(0, pct), 100)
			catScores[cat] = pct
		}
	}

	return &QuizResult{
		ID:             newResultID(),
		UserID:         userID,
		Score:          score,
		Tier:           classifyTier(score),
		QuestionsTaken: len(items),
		CategoryScores: catScores,
		Answers:        items,
		Disclaimer:     e.config.Disclaimer,
		CompletedAt:    time.Now().UTC(),
	}, nil
}

func classifyTier(score int) ScoreTier {
	switch {
	case score >= 80:
		return ScoreTier{
			Key:     "primed",
			Label:   "Primed to Train",
			Summary: "Your training readiness, sleep, mood, and stress signals all point to strong recovery today.",
			Suggestions: []string{
				"Great day for higher-intensity training, skill work, or progressive overload.",
				"Keep up your sleep consistency, hydration, and post-session cooldown to sustain momentum.",
				"Check back in after heavy blocks to catch early fatigue before it builds up.",
			},
		}
	case score >= 60:
		return ScoreTier{
			Key:     "steady",
			Label:   "Steady Recovery",
			Summary: "You're in a solid middle zone—capable of productive training with mindful pacing.",
			Suggestions: []string{
				"Favor moderate, controlled sessions and pay close attention to your warm-up.",
				"Protect tonight's sleep window and keep stress-management breaks on your calendar.",
				"Add 10 minutes of mobility or easy walking to support circulation and mood.",
			},
		}
	case score >= 35:
		return ScoreTier{
			Key:     "light",
			Label:   "Light Activity & De-Stress",
			Summary: "Fatigue, sleep debt, or stress is noticeable right now—dialing back intensity will pay off.",
			Suggestions: []string{
				"Swap hard workouts for light active recovery (easy walk, gentle stretching, or breathwork).",
				"Prioritize an earlier bedtime, steady hydration, and nourishing meals.",
				"Carve out screen-free decompression time to help lower mental load.",
			},
		}
	default:
		return ScoreTier{
			Key:     "rest",
			Label:   "Prioritize Rest & Recovery",
			Summary: "Your body and mind are signaling a strong need for genuine rest and restoration today.",
			Suggestions: []string{
				"Take a full rest day from intense training and focus on sleep and low-stress routines.",
				"Give yourself permission to step back from non-essential demands and recharge.",
				"If persistent fatigue, pain, sleep issues, or stress continue, consider speaking with a doctor or qualified healthcare professional.",
			},
		}
	}
}

func newResultID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
