package quiz

import (
	_ "embed"
	"fmt"

	"gopkg.in/yaml.v3"

	apperrors "recovery-quiz/internal"
)

// questions are loaded from a yaml file and could be changed based on that config file
//
//go:embed quiz.yaml
var defaultQuizYAML []byte

// LoadConfigFromYAML parses a quiz YAML definition into a Config.
func LoadConfigFromYAML(data []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%w: %v", apperrors.ErrInvalidQuizConfig, err)
	}
	if cfg.StartQuestionID == "" || len(cfg.Questions) == 0 {
		return nil, fmt.Errorf("%w: missing startQuestionId or questions", apperrors.ErrInvalidQuizConfig)
	}
	if cfg.CoreQuestionCount <= 0 {
		cfg.CoreQuestionCount = CoreQuizLength
	}
	if cfg.Disclaimer == "" {
		cfg.Disclaimer = MedicalDisclaimer
	}
	return &cfg, nil
}

// LoadDefaultConfig loads the embedded quiz.yaml configuration.
func LoadDefaultConfig() (*Config, error) {
	return LoadConfigFromYAML(defaultQuizYAML)
}
