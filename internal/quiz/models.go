package quiz

import "time"

const (
	// CoreQuizLength is the minimum number of core questions on every path through the DAG.
	CoreQuizLength = 8

	// StartQuestionID is the default entry node of the recovery DAG.
	StartQuestionID = "q_workout_done"

	// MedicalDisclaimer is included in every quiz definition and saved result.
	MedicalDisclaimer = "Disclaimer: This recovery check-in is for general informational and self-reflection purposes only. It is NOT medical or doctor's advice, diagnosis, or treatment. Always consult a qualified healthcare professional or physician regarding any physical pain, injury, persistent fatigue, sleep disorder, or mental health concern."
)

// Category groups each question into one of the four recovery pillars.
type Category string

const (
	CategoryTraining Category = "training"
	CategorySleep    Category = "sleep"
	CategoryFeelings Category = "feelings"
	CategoryStress   Category = "stress"
)

// Option represents a single selectable answer and its outgoing DAG edge.
type Option struct {
	ID             string  `json:"id" yaml:"id"`
	Label          string  `json:"label" yaml:"label"`
	Description    string  `json:"description,omitempty" yaml:"description,omitempty"`
	Points         float64 `json:"-" yaml:"points"`
	NextQuestionID string  `json:"nextQuestionId" yaml:"nextQuestionId"`
}

// Question defines a node in the recovery DAG.
type Question struct {
	ID             string   `json:"id" yaml:"id"`
	Category       Category `json:"category" yaml:"category"`
	IsConditional  bool     `json:"isConditional" yaml:"isConditional"`
	Prompt         string   `json:"prompt" yaml:"prompt"`
	NextQuestionID string   `json:"-" yaml:"nextQuestionId,omitempty"`
	Options        []Option `json:"options" yaml:"options"`
}

// Config mirrors the quiz.yaml schema.
type Config struct {
	Title             string      `yaml:"title"`
	Description       string      `yaml:"description"`
	CoreQuestionCount int         `yaml:"coreQuestionCount"`
	StartQuestionID   string      `yaml:"startQuestionId"`
	Disclaimer        string      `yaml:"disclaimer"`
	Tiers             []ScoreTier `yaml:"tiers"`
	Questions         []Question  `yaml:"questions"`
}

// QuizDefinition is returned by GET /api/quiz for the frontend.
type QuizDefinition struct {
	Title             string              `json:"title"`
	Description       string              `json:"description"`
	CoreQuestionCount int                 `json:"coreQuestionCount"`
	TotalQuestionBank int                 `json:"totalQuestionBank"`
	StartQuestionID   string              `json:"startQuestionId"`
	Disclaimer        string              `json:"disclaimer"`
	Questions         map[string]Question `json:"questions"`
}

// Answer is a user's submitted choice for a specific question node.
type Answer struct {
	QuestionID string `json:"questionId"`
	OptionID   string `json:"optionId"`
}

// AnsweredItem captures the full human-readable record of an answered question for history.
type AnsweredItem struct {
	Order       int      `json:"order"`
	QuestionID  string   `json:"questionId"`
	Category    Category `json:"category"`
	Prompt      string   `json:"prompt"`
	OptionID    string   `json:"optionId"`
	OptionLabel string   `json:"optionLabel"`
	Points      float64  `json:"points"`
	MaxPoints   float64  `json:"maxPoints"`
}

// ScoreTier summarizes the 0-100 recovery score into an actionable wellness band.
type ScoreTier struct {
	Key         string   `json:"key" yaml:"key"`
	MinScore    int      `json:"-" yaml:"minScore"`
	Label       string   `json:"label" yaml:"label"`
	Summary     string   `json:"summary" yaml:"summary"`
	Suggestions []string `json:"suggestions" yaml:"suggestions"`
}

// QuizResult is the authoritative scored submission saved to DynamoDB.
type QuizResult struct {
	ID             string           `json:"id"`
	UserID         string           `json:"userId"`
	Score          int              `json:"score"`
	Tier           ScoreTier        `json:"tier"`
	QuestionsTaken int              `json:"questionsTaken"`
	CategoryScores map[Category]int `json:"categoryScores"`
	Answers        []AnsweredItem   `json:"answers"`
	Disclaimer     string           `json:"disclaimer"`
	CompletedAt    time.Time        `json:"completedAt"`
}
