import type { Answer, QuizDefinition, QuizResult, ResultsResponse, Session } from './types';

const API_BASE = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/+$/, '');
const SESSION_KEY = 'recovery_quiz_session';
const DRAFT_PREFIX = 'recovery_quiz_draft_';
const CACHE_TTL_MS = 60_000;

interface CacheEntry<T> {
  value: T;
  expiresAt: number;
}

let quizCache: CacheEntry<QuizDefinition> | null = null;
const resultsCache = new Map<string, CacheEntry<ResultsResponse>>();
let inFlightSession: Promise<Session> | null = null;

function isFresh<T>(entry: CacheEntry<T> | null | undefined): entry is CacheEntry<T> {
  return Boolean(entry && Date.now() < entry.expiresAt);
}

function loadStoredSession(): Session | null {
  try {
    const raw = localStorage.getItem(SESSION_KEY);
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (
      parsed &&
      typeof parsed === 'object' &&
      'userId' in parsed &&
      'token' in parsed &&
      typeof parsed.userId === 'string' &&
      typeof parsed.token === 'string' &&
      /^[a-zA-Z0-9_-]{1,64}$/.test(parsed.userId) &&
      parsed.token.length > 0
    ) {
      return { userId: parsed.userId, token: parsed.token };
    }
    return null;
  } catch {
    return null;
  }
}

export function clearSession(): void {
  localStorage.removeItem(SESSION_KEY);
}

export async function ensureSession(): Promise<Session> {
  const existing = loadStoredSession();
  if (existing) {
    return existing;
  }
  if (!inFlightSession) {
    inFlightSession = (async () => {
      const res = await fetch(`${API_BASE}/api/session`, { method: 'POST' });
      if (!res.ok) {
        throw new Error(`Failed to initialize session (${res.status})`);
      }
      const session: Session = await res.json();
      localStorage.setItem(SESSION_KEY, JSON.stringify(session));
      return session;
    })().finally(() => {
      inFlightSession = null;
    });
  }
  return inFlightSession;
}

export function loadDraftAnswers(userId: string): Answer[] {
  try {
    const raw = localStorage.getItem(DRAFT_PREFIX + userId);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

export function saveDraftAnswers(userId: string, answers: Answer[]): void {
  localStorage.setItem(DRAFT_PREFIX + userId, JSON.stringify(answers));
}

export function clearDraftAnswers(userId: string): void {
  localStorage.removeItem(DRAFT_PREFIX + userId);
}

export async function fetchQuizDefinition(): Promise<QuizDefinition> {
  if (isFresh(quizCache)) {
    return quizCache.value;
  }
  const res = await fetch(`${API_BASE}/api/quiz`);
  if (!res.ok) {
    throw new Error(`Failed to load quiz (${res.status})`);
  }
  const data: QuizDefinition = await res.json();
  quizCache = { value: data, expiresAt: Date.now() + CACHE_TTL_MS };
  return data;
}

export async function submitQuizAnswers(
  session: Session,
  answers: Answer[],
): Promise<QuizResult> {
  const res = await fetch(`${API_BASE}/api/users/${encodeURIComponent(session.userId)}/submit`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${session.token}`,
    },
    body: JSON.stringify({ answers }),
  });
  if (!res.ok) {
    if (res.status === 401) {
      clearSession();
    }
    const body = await res.json().catch(() => ({ error: 'Submission failed' }));
    throw new Error(body.error || `Submission failed (${res.status})`);
  }
  const result: QuizResult = await res.json();
  resultsCache.delete(session.userId);
  return result;
}

export async function fetchUserResults(session: Session): Promise<ResultsResponse> {
  const cached = resultsCache.get(session.userId);
  if (isFresh(cached)) {
    return cached.value;
  }
  const res = await fetch(`${API_BASE}/api/users/${encodeURIComponent(session.userId)}/results`, {
    headers: {
      Authorization: `Bearer ${session.token}`,
    },
  });
  if (!res.ok) {
    if (res.status === 401) {
      clearSession();
    }
    const body = await res.json().catch(() => ({ error: 'Failed to load history' }));
    throw new Error(body.error || `Failed to load history (${res.status})`);
  }
  const data: ResultsResponse = await res.json();
  resultsCache.set(session.userId, { value: data, expiresAt: Date.now() + CACHE_TTL_MS });
  return data;
}
