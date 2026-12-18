import { useEffect, useMemo, useState } from 'react';
import {
  clearDraftAnswers,
  fetchQuizDefinition,
  fetchUserResults,
  loadDraftAnswers,
  loadOrCreateUserId,
  saveDraftAnswers,
  submitQuizAnswers,
} from './api';
import type { Answer, Category, Question, QuizDefinition, QuizResult } from './types';

type View = 'welcome' | 'quiz' | 'result';

const CATEGORY_LABELS: Record<Category, string> = {
  training: 'Training',
  sleep: 'Sleep',
  feelings: 'Feelings',
  stress: 'Stress',
};

function resolveNextQuestionId(quiz: QuizDefinition, answers: Answer[]): string {
  let nextId = quiz.startQuestionId;
  for (const ans of answers) {
    if (ans.questionId !== nextId) {
      break;
    }
    const q = quiz.questions[ans.questionId];
    const opt = q?.options.find((o) => o.id === ans.optionId);
    if (!opt) {
      break;
    }
    nextId = opt.nextQuestionId;
  }
  return nextId;
}

function validateDraftPrefix(quiz: QuizDefinition, draft: Answer[]): Answer[] {
  const valid: Answer[] = [];
  let expectedId = quiz.startQuestionId;
  for (const ans of draft) {
    if (!expectedId || ans.questionId !== expectedId) {
      break;
    }
    const q = quiz.questions[ans.questionId];
    const opt = q?.options.find((o) => o.id === ans.optionId);
    if (!opt) {
      break;
    }
    valid.push(ans);
    expectedId = opt.nextQuestionId;
  }
  return valid;
}

function formatDate(iso: string): string {
  const d = new Date(iso);
  return d.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

function scoreColor(score: number): string {
  if (score >= 80) return '#0f9d7a';
  if (score >= 60) return '#2563eb';
  if (score >= 35) return '#d97706';
  return '#dc2626';
}

export function App() {
  const [userId] = useState<string>(() => loadOrCreateUserId());

  const [quiz, setQuiz] = useState<QuizDefinition | null>(null);
  const [answers, setAnswers] = useState<Answer[]>([]);
  const [view, setView] = useState<View>('welcome');
  const [latestResult, setLatestResult] = useState<QuizResult | null>(null);
  const [history, setHistory] = useState<QuizResult[]>([]);
  const [expandedHistoryId, setExpandedHistoryId] = useState<string | null>(null);

  const [loading, setLoading] = useState<boolean>(true);
  const [submitting, setSubmitting] = useState<boolean>(false);
  const [error, setError] = useState<string>('');

  useEffect(() => {
    let active = true;
    setLoading(true);
    fetchQuizDefinition()
      .then((def) => {
        if (active) setQuiz(def);
      })
      .catch((err: unknown) => {
        if (active) setError(err instanceof Error ? err.message : 'Unable to load quiz');
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, []);

  useEffect(() => {
    if (!quiz) return;
    setAnswers(validateDraftPrefix(quiz, loadDraftAnswers(userId)));
  }, [quiz, userId]);

  useEffect(() => {
    let active = true;
    fetchUserResults(userId)
      .then((resp) => {
        if (active) setHistory(resp.results ?? []);
      })
      .catch(() => {
        if (active) setHistory([]);
      });
    return () => {
      active = false;
    };
  }, [userId]);

  const currentQuestion: Question | null = useMemo(() => {
    if (!quiz) return null;
    const nextId = resolveNextQuestionId(quiz, answers);
    return nextId ? quiz.questions[nextId] ?? null : null;
  }, [quiz, answers]);

  const isReadyToSubmit = Boolean(quiz && answers.length >= quiz.coreQuestionCount && !currentQuestion);

  const handleStartFresh = () => {
    clearDraftAnswers(userId);
    setAnswers([]);
    setLatestResult(null);
    setError('');
    setView('quiz');
  };

  const handleResume = () => {
    setError('');
    setView('quiz');
  };

  const handleSelectOption = async (question: Question, optionId: string) => {
    if (!quiz) return;
    const nextAnswers: Answer[] = [...answers, { questionId: question.id, optionId }];
    setAnswers(nextAnswers);
    saveDraftAnswers(userId, nextAnswers);

    const opt = question.options.find((o) => o.id === optionId);
    if (opt && opt.nextQuestionId === '') {
      setSubmitting(true);
      setError('');
      try {
        const res = await submitQuizAnswers(userId, nextAnswers);
        clearDraftAnswers(userId);
        setAnswers([]);
        setLatestResult(res);
        setHistory((prev) => [res, ...prev]);
        setView('result');
      } catch (err: unknown) {
        setError(err instanceof Error ? err.message : 'Failed to submit quiz');
      } finally {
        setSubmitting(false);
      }
    }
  };

  const handleBack = () => {
    if (answers.length === 0) {
      setView('welcome');
      return;
    }
    const trimmed = answers.slice(0, -1);
    setAnswers(trimmed);
    saveDraftAnswers(userId, trimmed);
    setError('');
  };

  const handleRetrySubmit = async () => {
    if (!isReadyToSubmit) return;
    setSubmitting(true);
    setError('');
    try {
      const res = await submitQuizAnswers(userId, answers);
      clearDraftAnswers(userId);
      setAnswers([]);
      setLatestResult(res);
      setHistory((prev) => [res, ...prev]);
      setView('result');
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Failed to submit quiz');
    } finally {
      setSubmitting(false);
    }
  };

  if (loading) {
    return (
      <div className="app-shell">
        <div className="card center-box">Loading Recovery Check-In...</div>
      </div>
    );
  }

  return (
    <div className="app-shell">
      <header className="top-bar">
        <div className="brand" onClick={() => setView('welcome')} role="button" tabIndex={0}>
          <span className="brand-dot" />
          <span>Recovery Check-In</span>
        </div>
      </header>

      {error && <div className="alert-error">{error}</div>}

      <main className="main-content">
        {view === 'welcome' && quiz && (
          <section className="card hero-card">
            <span className="pill-badge">Training • Sleep • Feelings • Stress</span>
            <h1>{quiz.title}</h1>
            <p className="hero-desc">{quiz.description}</p>

            <div className="disclaimer-box">
              <strong>Not Doctor&apos;s Advice:</strong> {quiz.disclaimer}
            </div>

            <div className="hero-actions">
              {answers.length > 0 && (
                <button className="btn-primary" onClick={handleResume}>
                  Resume Check-In ({answers.length} answered)
                </button>
              )}
              <button
                className={answers.length > 0 ? 'btn-secondary' : 'btn-primary'}
                onClick={handleStartFresh}
              >
                {answers.length > 0 ? 'Start Fresh' : 'Start Recovery Check-In'}
              </button>
            </div>
          </section>
        )}

        {view === 'quiz' && quiz && (
          <section className="card quiz-card">
            <div className="quiz-meta">
              <span className="step-counter">
                Question {answers.length + (currentQuestion ? 1 : 0)}
                {currentQuestion?.isConditional ? ' (Follow-up)' : ''}
              </span>
              {currentQuestion && (
                <span className={`cat-badge cat-${currentQuestion.category}`}>
                  {CATEGORY_LABELS[currentQuestion.category]}
                </span>
              )}
            </div>

            <div className="progress-track">
              <div
                className="progress-fill"
                style={{
                  width: `${Math.min(100, Math.round((answers.length / quiz.coreQuestionCount) * 100))}%`,
                }}
              />
            </div>

            {submitting ? (
              <div className="center-box">Calculating your 0–100 recovery score...</div>
            ) : currentQuestion ? (
              <>
                <h2 className="question-prompt">{currentQuestion.prompt}</h2>

                <div
                  className={
                    currentQuestion.id === 'q_workout_rating'
                      ? 'options-grid rating-grid'
                      : 'options-list'
                  }
                >
                  {currentQuestion.options.map((opt) => (
                    <button
                      key={opt.id}
                      className="option-card"
                      onClick={() => handleSelectOption(currentQuestion, opt.id)}
                    >
                      <span className="option-label">{opt.label}</span>
                      {opt.description && (
                        <span className="option-desc">{opt.description}</span>
                      )}
                    </button>
                  ))}
                </div>
              </>
            ) : isReadyToSubmit ? (
              <div className="center-box">
                <p>All questions answered. Ready to submit your check-in.</p>
                <button className="btn-primary" onClick={handleRetrySubmit}>
                  Submit &amp; Calculate Score
                </button>
              </div>
            ) : null}

            <div className="quiz-footer">
              <button className="btn-ghost" onClick={handleBack} disabled={submitting}>
                ← Back
              </button>
              <span className="saved-hint">Answers saved locally in browser</span>
            </div>
          </section>
        )}

        {view === 'result' && latestResult && (
          <section className="card result-card">
            <div className="result-header">
              <div
                className="score-ring"
                style={{
                  borderColor: scoreColor(latestResult.score),
                  color: scoreColor(latestResult.score),
                }}
              >
                <span className="score-value">{latestResult.score}</span>
                <span className="score-max">/ 100</span>
              </div>

              <div className="result-summary">
                <span className={`tier-badge tier-${latestResult.tier.key}`}>
                  {latestResult.tier.label}
                </span>
                <h2>Recovery Score: {latestResult.score} / 100</h2>
                <p>{latestResult.tier.summary}</p>
                <p className="muted-meta">
                  Completed {formatDate(latestResult.completedAt)} • {latestResult.questionsTaken}{' '}
                  questions answered
                </p>
              </div>
            </div>

            <div className="pillars-grid">
              {(['training', 'sleep', 'feelings', 'stress'] as Category[]).map((cat) => {
                const val = latestResult.categoryScores[cat];
                if (val === undefined) return null;
                return (
                  <div key={cat} className="pillar-item">
                    <div className="pillar-row">
                      <span>{CATEGORY_LABELS[cat]}</span>
                      <strong>{val}%</strong>
                    </div>
                    <div className="pillar-bar-track">
                      <div
                        className="pillar-bar-fill"
                        style={{ width: `${val}%`, backgroundColor: scoreColor(val) }}
                      />
                    </div>
                  </div>
                );
              })}
            </div>

            <div className="suggestions-box">
              <h3>General Wellness Suggestions</h3>
              <ul>
                {latestResult.tier.suggestions.map((tip, i) => (
                  <li key={i}>{tip}</li>
                ))}
              </ul>
            </div>

            <div className="disclaimer-box">
              <strong>Not Doctor&apos;s Advice:</strong> {latestResult.disclaimer}
            </div>

            <div className="hero-actions">
              <button className="btn-primary" onClick={handleStartFresh}>
                Take Another Check-In
              </button>
              <button className="btn-secondary" onClick={() => setView('welcome')}>
                Back to Overview
              </button>
            </div>
          </section>
        )}

        <section className="card history-card">
          <div className="history-header">
            <h3>Your Previous Check-Ins</h3>
            <span className="muted-meta">{history.length} saved</span>
          </div>

          {history.length === 0 ? (
            <p className="muted-meta">
              No completed check-ins yet. Complete the quiz to save your first recovery score.
            </p>
          ) : (
            <div className="history-list">
              {history.map((item) => {
                const isExpanded = expandedHistoryId === item.id;
                return (
                  <div key={item.id} className="history-item">
                    <button
                      className="history-row"
                      onClick={() => setExpandedHistoryId(isExpanded ? null : item.id)}
                    >
                      <div className="history-left">
                        <span
                          className="history-score"
                          style={{ color: scoreColor(item.score) }}
                        >
                          {item.score}/100
                        </span>
                        <div>
                          <div className="history-tier">{item.tier.label}</div>
                          <div className="muted-meta">
                            {formatDate(item.completedAt)} • {item.questionsTaken} questions
                          </div>
                        </div>
                      </div>
                      <span className="chevron">{isExpanded ? '▲' : '▼'}</span>
                    </button>

                    {isExpanded && (
                      <div className="history-details">
                        {item.answers.map((a) => (
                          <div key={a.questionId} className="history-qa">
                            <span className="qa-q">
                              {a.order}. {a.prompt}
                            </span>
                            <span className="qa-a">{a.optionLabel}</span>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </section>
      </main>

      <footer className="site-footer">
        <strong>Medical Disclaimer:</strong> This app is for personal wellness tracking only and
        does not constitute medical or doctor&apos;s advice.
      </footer>
    </div>
  );
}
