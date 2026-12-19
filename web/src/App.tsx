import { useEffect, useMemo, useState } from 'react';
import {
  clearDraftAnswers,
  ensureSession,
  fetchQuizDefinition,
  fetchUserResults,
  loadDraftAnswers,
  saveDraftAnswers,
  submitQuizAnswers,
} from './api';
import type { Answer, Category, Question, QuizDefinition, QuizResult, Session } from './types';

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

function ChevronIcon({ open }: { open: boolean }) {
  return (
    <svg
      className={`chevron-icon${open ? ' is-open' : ''}`}
      width="16"
      height="16"
      viewBox="0 0 16 16"
      fill="none"
      aria-hidden="true"
    >
      <path
        d="M4 6l4 4 4-4"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function WelcomeSkeleton() {
  return (
    <section className="card" aria-busy="true" aria-label="Loading check-in">
      <div className="skeleton-stack">
        <div className="skeleton-block" style={{ width: '96px', height: '12px' }} />
        <div className="skeleton-block" style={{ width: '75%', height: '28px' }} />
        <div className="skeleton-block" style={{ width: '100%', height: '16px' }} />
        <div className="skeleton-block" style={{ width: '82%', height: '16px' }} />
        <div
          className="skeleton-block"
          style={{ width: '168px', height: '40px', marginTop: '12px' }}
        />
      </div>
    </section>
  );
}

function ResultSkeleton() {
  return (
    <div className="skeleton-stack" aria-busy="true" aria-label="Calculating recovery score">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
        <div className="skeleton-block" style={{ width: '110px', height: '44px' }} />
        <div className="skeleton-block" style={{ width: '140px', height: '20px' }} />
      </div>
      <div className="skeleton-block" style={{ width: '90%', height: '16px', marginTop: '8px' }} />
      <div className="pillars-grid" style={{ marginTop: '12px', marginBottom: 0 }}>
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="skeleton-stack" style={{ gap: '8px' }}>
            <div className="skeleton-block" style={{ width: '60%', height: '14px' }} />
            <div className="skeleton-block" style={{ width: '100%', height: '4px' }} />
          </div>
        ))}
      </div>
    </div>
  );
}

function HistorySkeleton() {
  return (
    <div aria-busy="true" aria-label="Loading previous check-ins">
      {[0, 1].map((i) => (
        <div key={i} className="skeleton-row">
          <div style={{ display: 'flex', gap: '16px', alignItems: 'center', width: '70%' }}>
            <div className="skeleton-block" style={{ width: '48px', height: '20px' }} />
            <div className="skeleton-stack" style={{ gap: '6px', flex: 1 }}>
              <div className="skeleton-block" style={{ width: '45%', height: '14px' }} />
              <div className="skeleton-block" style={{ width: '65%', height: '12px' }} />
            </div>
          </div>
          <div className="skeleton-block" style={{ width: '16px', height: '16px' }} />
        </div>
      ))}
    </div>
  );
}

export function App() {
  const [session, setSession] = useState<Session | null>(null);

  const [quiz, setQuiz] = useState<QuizDefinition | null>(null);
  const [answers, setAnswers] = useState<Answer[]>([]);
  const [view, setView] = useState<View>('welcome');
  const [latestResult, setLatestResult] = useState<QuizResult | null>(null);
  const [history, setHistory] = useState<QuizResult[]>([]);
  const [historyLoading, setHistoryLoading] = useState<boolean>(true);
  const [expandedHistoryId, setExpandedHistoryId] = useState<string | null>(null);

  const [loading, setLoading] = useState<boolean>(true);
  const [submitting, setSubmitting] = useState<boolean>(false);
  const [error, setError] = useState<string>('');

  useEffect(() => {
    let active = true;
    setLoading(true);
    Promise.all([fetchQuizDefinition(), ensureSession()])
      .then(([def, sess]) => {
        if (active) {
          setQuiz(def);
          setSession(sess);
        }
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
    if (!quiz || !session) return;
    setAnswers(validateDraftPrefix(quiz, loadDraftAnswers(session.userId)));
  }, [quiz, session]);

  useEffect(() => {
    if (!session) return;
    let active = true;
    setHistoryLoading(true);
    fetchUserResults(session)
      .then((resp) => {
        if (active) setHistory(resp.results ?? []);
      })
      .catch(() => {
        if (active) setHistory([]);
      })
      .finally(() => {
        if (active) setHistoryLoading(false);
      });
    return () => {
      active = false;
    };
  }, [session]);

  const currentQuestion: Question | null = useMemo(() => {
    if (!quiz) return null;
    const nextId = resolveNextQuestionId(quiz, answers);
    return nextId ? quiz.questions[nextId] ?? null : null;
  }, [quiz, answers]);

  const isReadyToSubmit = Boolean(
    quiz && answers.length >= quiz.coreQuestionCount && !currentQuestion,
  );

  const handleStartFresh = () => {
    if (session) {
      clearDraftAnswers(session.userId);
    }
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
    if (!quiz || !session || submitting) return;
    const nextAnswers: Answer[] = [...answers, { questionId: question.id, optionId }];
    setAnswers(nextAnswers);
    saveDraftAnswers(session.userId, nextAnswers);

    const opt = question.options.find((o) => o.id === optionId);
    if (opt && opt.nextQuestionId === '') {
      setSubmitting(true);
      setError('');
      try {
        const res = await submitQuizAnswers(session, nextAnswers);
        clearDraftAnswers(session.userId);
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
    if (session) {
      saveDraftAnswers(session.userId, trimmed);
    }
    setError('');
  };

  const handleRetrySubmit = async () => {
    if (!isReadyToSubmit || !session) return;
    setSubmitting(true);
    setError('');
    try {
      const res = await submitQuizAnswers(session, answers);
      clearDraftAnswers(session.userId);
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

  return (
    <div className="app-shell">
      <header className="top-bar">
        <button type="button" className="brand" onClick={() => setView('welcome')}>
          Recovery Check-In
        </button>
        {!historyLoading && history.length > 0 && (
          <span className="top-meta">
            {history.length} {history.length === 1 ? 'entry' : 'entries'}
          </span>
        )}
      </header>

      {error && (
        <div className="alert-error" role="alert">
          {error}
        </div>
      )}

      <main className="main-content">
        {loading ? (
          <WelcomeSkeleton />
        ) : (
          <>
            {view === 'welcome' && quiz && (
              <section className="card hero-card">
                <span className="eyebrow">Daily Check-In</span>
                <h1>{quiz.title}</h1>
                <p className="hero-desc">{quiz.description}</p>

                <div className="actions-row">
                  {answers.length > 0 && (
                    <button type="button" className="btn-primary" onClick={handleResume}>
                      Resume Check-In ({answers.length} answered)
                    </button>
                  )}
                  <button
                    type="button"
                    className={answers.length > 0 ? 'btn-secondary' : 'btn-primary'}
                    onClick={handleStartFresh}
                  >
                    {answers.length > 0 ? 'Start Fresh' : 'Start Check-In'}
                  </button>
                </div>
              </section>
            )}

            {view === 'quiz' && quiz && (
              <section className="card quiz-card">
                <div className="quiz-meta">
                  <span className="step-counter">
                    Question {answers.length + (currentQuestion ? 1 : 0)}
                    {currentQuestion?.isConditional ? ' · Follow-up' : ''}
                  </span>
                  {currentQuestion && (
                    <span className="cat-tag">{CATEGORY_LABELS[currentQuestion.category]}</span>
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
                  <ResultSkeleton />
                ) : currentQuestion ? (
                  <>
                    <h2 className="question-prompt">{currentQuestion.prompt}</h2>

                    {currentQuestion.id === 'q_workout_rating' ? (
                      <div>
                        <div className="rating-scale" role="group" aria-label="Workout rating 1 to 10">
                          {currentQuestion.options.map((opt, idx) => (
                            <button
                              key={opt.id}
                              type="button"
                              className="rating-btn"
                              title={opt.description || opt.label}
                              onClick={() => handleSelectOption(currentQuestion, opt.id)}
                            >
                              {idx + 1}
                            </button>
                          ))}
                        </div>
                        <div className="rating-anchors">
                          <span>1 — Drained</span>
                          <span>5 — Average</span>
                          <span>10 — Peak</span>
                        </div>
                      </div>
                    ) : (
                      <div className="options-list">
                        {currentQuestion.options.map((opt) => (
                          <button
                            key={opt.id}
                            type="button"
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
                    )}
                  </>
                ) : isReadyToSubmit ? (
                  <div className="ready-box">
                    <p>All questions answered. Ready to calculate your score.</p>
                    <button type="button" className="btn-primary" onClick={handleRetrySubmit}>
                      Submit &amp; Calculate Score
                    </button>
                  </div>
                ) : null}

                <div className="quiz-footer">
                  <button
                    type="button"
                    className="btn-ghost"
                    onClick={handleBack}
                    disabled={submitting}
                  >
                    ← Back
                  </button>
                </div>
              </section>
            )}

            {view === 'result' && latestResult && (
              <section className="card result-card">
                <div className="result-top">
                  <div className="score-display">
                    <span className="score-number">{latestResult.score}</span>
                    <span className="score-denom">/ 100</span>
                  </div>

                  <span className="tier-indicator">
                    <span className={`tier-dot tier-dot-${latestResult.tier.key}`} />
                    {latestResult.tier.label}
                  </span>
                </div>

                <div className="result-copy">
                  <p className="result-summary-text">{latestResult.tier.summary}</p>
                  <p className="muted-meta" style={{ margin: 0 }}>
                    {formatDate(latestResult.completedAt)} · {latestResult.questionsTaken} questions
                  </p>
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
                            className={`pillar-bar-fill${val >= 80 ? ' is-strong' : ''}`}
                            style={{ width: `${val}%` }}
                          />
                        </div>
                      </div>
                    );
                  })}
                </div>

                <div className="suggestions-section">
                  <h3>Suggestions</h3>
                  <ul>
                    {latestResult.tier.suggestions.map((tip, i) => (
                      <li key={i}>{tip}</li>
                    ))}
                  </ul>
                </div>

                <p className="result-footnote">
                  For self-reflection only — not medical advice.
                </p>

                <div className="actions-row">
                  <button type="button" className="btn-primary" onClick={handleStartFresh}>
                    New Check-In
                  </button>
                  <button
                    type="button"
                    className="btn-secondary"
                    onClick={() => setView('welcome')}
                  >
                    Overview
                  </button>
                </div>
              </section>
            )}
          </>
        )}

        <section className="card history-card">
          <div className="history-header">
            <h3>Previous Check-Ins</h3>
            {!historyLoading && <span className="muted-meta">{history.length} saved</span>}
          </div>

          {historyLoading ? (
            <HistorySkeleton />
          ) : history.length === 0 ? (
            <p className="muted-meta" style={{ margin: 0 }}>
              No completed check-ins yet.
            </p>
          ) : (
            <div className="history-list">
              {history.map((item) => {
                const isExpanded = expandedHistoryId === item.id;
                return (
                  <div key={item.id} className="history-item">
                    <button
                      type="button"
                      className="history-row"
                      aria-expanded={isExpanded}
                      onClick={() => setExpandedHistoryId(isExpanded ? null : item.id)}
                    >
                      <div className="history-left">
                        <span
                          className={`history-score${item.score >= 80 ? ' is-strong' : ''}`}
                        >
                          {item.score}/100
                        </span>
                        <div>
                          <div className="history-tier">{item.tier.label}</div>
                          <div className="muted-meta">
                            {formatDate(item.completedAt)} · {item.questionsTaken} questions
                          </div>
                        </div>
                      </div>
                      <ChevronIcon open={isExpanded} />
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
        {quiz?.disclaimer ??
          'For personal wellness tracking only. Not medical advice, diagnosis, or treatment.'}
      </footer>
    </div>
  );
}
