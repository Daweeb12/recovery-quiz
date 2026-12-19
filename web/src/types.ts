export type Category = 'training' | 'sleep' | 'feelings' | 'stress';

export interface Option {
  id: string;
  label: string;
  description?: string;
  nextQuestionId: string;
}

export interface Question {
  id: string;
  category: Category;
  isConditional: boolean;
  prompt: string;
  options: Option[];
}

export interface QuizDefinition {
  title: string;
  description: string;
  coreQuestionCount: number;
  totalQuestionBank: number;
  startQuestionId: string;
  disclaimer: string;
  questions: Record<string, Question>;
}

export interface Answer {
  questionId: string;
  optionId: string;
}

export interface AnsweredItem {
  order: number;
  questionId: string;
  category: Category;
  prompt: string;
  optionId: string;
  optionLabel: string;
  points: number;
  maxPoints: number;
}

export interface ScoreTier {
  key: 'primed' | 'steady' | 'light' | 'rest' | string;
  label: string;
  summary: string;
  suggestions: string[];
}

export interface QuizResult {
  id: string;
  userId: string;
  score: number;
  tier: ScoreTier;
  questionsTaken: number;
  categoryScores: Partial<Record<Category, number>>;
  answers: AnsweredItem[];
  disclaimer: string;
  completedAt: string;
}

export interface ResultsResponse {
  userId: string;
  count: number;
  results: QuizResult[];
  disclaimer: string;
}

export interface Session {
  userId: string;
  token: string;
}
