/**
 * The offline outbox: simple expenses and incomes recorded without a connection, kept on this device
 * until the server has them. Each item carries the `clientId` of its createTransaction body, so a
 * replay that is cut off and repeated still writes the transaction once (contract: clientId).
 *
 * Rules (CLAUDE.md, "Bolalar rejimi va aqlli kiritish"): it belongs to one user — wiped on logout
 * and when another user signs in on this device; nothing is ever dropped silently — a refused item
 * stays, marked failed with the reason, until the user retries or deletes it. Storage is best-effort
 * localStorage (lib/storage): where it is blocked, the outbox lives in memory for this session.
 *
 * The replay itself (sending) is in replay.ts, loaded only when there is something to send.
 */
import { useSyncExternalStore } from 'react';
import type { TransactionCreate } from '../api/types';
import { storageGet, storageRemove, storageSet } from '../lib/storage';

export const OUTBOX_KEY = 'rozgor.outbox';

export interface OutboxItem {
  clientId: string;
  householdId: number;
  body: TransactionCreate;
  /** Names to show while it waits (the snapshot or lookups may change meanwhile). */
  label: { account: string; category: string | null; currency: string };
  queuedAt: string;
  status: 'queued' | 'failed';
  /** Why the server refused it (status and the contract's error code). */
  error?: { status: number; code: string; details?: Record<string, unknown> };
}

export interface OutboxData {
  v: 1;
  userId: number;
  /** A 401 during replay: nothing is sent until the user has signed in again. */
  paused: boolean;
  items: OutboxItem[];
}

const EMPTY: OutboxData = { v: 1, userId: 0, paused: false, items: [] };
let memory: OutboxData | null = null;
let cachedRaw: string | null | undefined;
let cached: OutboxData = EMPTY;
const listeners = new Set<() => void>();

function parse(raw: string | null): OutboxData {
  if (!raw) return EMPTY;
  try {
    const value = JSON.parse(raw) as OutboxData;
    return value && value.v === 1 && Array.isArray(value.items) && typeof value.userId === 'number' ? value : EMPTY;
  } catch {
    return EMPTY;
  }
}

/** The current outbox (the same object between changes, for useSyncExternalStore). */
export function readOutbox(): OutboxData {
  if (memory) return memory;
  const raw = storageGet('local', OUTBOX_KEY);
  if (raw !== cachedRaw) {
    cachedRaw = raw;
    cached = parse(raw);
  }
  return cached;
}

function write(next: OutboxData | null) {
  if (next === null || (next.items.length === 0 && !next.paused)) {
    storageRemove('local', OUTBOX_KEY);
    memory = null;
  } else {
    const raw = JSON.stringify(next);
    storageSet('local', OUTBOX_KEY, raw);
    // Storage blocked or full: keep it in memory rather than lose it.
    memory = storageGet('local', OUTBOX_KEY) === raw ? null : next;
  }
  listeners.forEach((l) => l());
}

export function subscribeOutbox(listener: () => void): () => void {
  listeners.add(listener);
  // Another tab changed it.
  const onStorage = (event: StorageEvent) => {
    if (event.key === OUTBOX_KEY || event.key === null) listener();
  };
  window.addEventListener('storage', onStorage);
  return () => {
    listeners.delete(listener);
    window.removeEventListener('storage', onStorage);
  };
}

export function useOutbox(): OutboxData {
  return useSyncExternalStore(subscribeOutbox, readOutbox, readOutbox);
}

export function enqueue(userId: number, item: Omit<OutboxItem, 'status' | 'queuedAt'>): void {
  const current = readOutbox();
  const base = current.userId === userId ? current : { ...EMPTY, userId };
  if (base.items.some((i) => i.clientId === item.clientId)) return;
  write({ ...base, items: [...base.items, { ...item, queuedAt: new Date().toISOString(), status: 'queued' }] });
}

export function updateItem(clientId: string, patch: Partial<Pick<OutboxItem, 'status' | 'error'>>): void {
  const current = readOutbox();
  write({
    ...current,
    items: current.items.map((i) => {
      if (i.clientId !== clientId) return i;
      const next = { ...i, ...patch };
      if (patch.status === 'queued') delete next.error;
      return next;
    }),
  });
}

export function removeItem(clientId: string): void {
  const current = readOutbox();
  write({ ...current, items: current.items.filter((i) => i.clientId !== clientId) });
}

export function setPaused(paused: boolean): void {
  const current = readOutbox();
  if (current.paused === paused) return;
  write({ ...current, paused });
}

/** Items waiting to be sent for this user (failed ones wait for the user's retry). */
export function pendingFor(userId: number): OutboxItem[] {
  const data = readOutbox();
  return data.userId === userId && !data.paused ? data.items.filter((i) => i.status === 'queued') : [];
}

export function wipeOutbox(): void {
  write(null);
}
