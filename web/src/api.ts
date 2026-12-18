import type { Answer, QuizDefinition, QuizResult, ResultsResponse } from './types';

const API_BASE = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/+$/, '');
const USER_ID_KEY = 'recovery_quiz_user_id';
const DRAFT_PREFIX = 'recovery_quiz_draft_';
const CACHE_TTL_MS = 60_000;

interface CacheEntry<T> {
  value: T;
  expiresAt: number;
}

let quizCache: CacheEntry<QuizDefinition> | null = null;
const resultsCache = new Map<string, CacheEntry<ResultsResponse>>();

function isFresh<T>(entry: CacheEntry<T> | null | undefined): entry is CacheEntry<T> {
  return Boolean(entry && Date.now() < entry.expiresAt);
}

function generateUUID(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `user_${Math.random().toString(36).slice(2, 12)}`;
}

export function loadOrCreateUserId(): string {
  const existing = localStorage.getItem(USER_ID_KEY);
  if (existing && /^[a-zA-Z0-9_-]{1,64}$/.test(existing)) {
    return existing;
  }
  const generated = generateUUID();
  localStorage.setItem(USER_ID_KEY, generated);
  return generated;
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
  userId: string,
  answers: Answer[],
): Promise<QuizResult> {
  const res = await fetch(`${API_BASE}/api/users/${encodeURIComponent(userId)}/submit`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ answers }),
  });
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: 'Submission failed' }));
    throw new Error(body.error || `Submission failed (${res.status})`);
  }
  const result: QuizResult = await res.json();
  resultsCache.delete(userId);
  return result;
}

export async function fetchUserResults(userId: string): Promise<ResultsResponse> {
  const cached = resultsCache.get(userId);
  if (isFresh(cached)) {
    return cached.value;
  }
  const res = await fetch(`${API_BASE}/api/users/${encodeURIComponent(userId)}/results`);
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: 'Failed to load history' }));
    throw new Error(body.error || `Failed to load history (${res.status})`);
  }
  const data: ResultsResponse = await res.json();
  resultsCache.set(userId, { value: data, expiresAt: Date.now() + CACHE_TTL_MS });
  return data;
}
