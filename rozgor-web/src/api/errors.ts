import type { ApiErrorBody } from './types';

/** An HTTP error from the API, carrying the contract's machine-readable `code`. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details: Record<string, unknown> | undefined;

  constructor(status: number, code: string, message: string, details?: Record<string, unknown>) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

function isErrorBody(value: unknown): value is ApiErrorBody {
  if (!value || typeof value !== 'object' || !('error' in value)) return false;
  const inner = value.error;
  return !!inner && typeof inner === 'object' && 'code' in inner;
}

export function toApiError(status: number, body: unknown): ApiError {
  if (isErrorBody(body)) {
    const { code, message, details } = body.error;
    return new ApiError(status, code, message, details);
  }
  // 502–504 without the contract's body: the proxy answered, the server did not (offline/server.ts).
  const code = status === 401 ? 'unauthorized' : status >= 502 && status <= 504 ? 'unavailable' : 'internal';
  return new ApiError(status, code, `HTTP ${status}`);
}

export async function errorFromResponse(res: Response): Promise<ApiError> {
  let body: unknown = null;
  try {
    body = await res.json();
  } catch {
    // Non-JSON error body (proxy page, empty 502): fall back to the status.
  }
  return toApiError(res.status, body);
}

/** Unwraps an openapi-fetch result: returns data or throws ApiError. */
export function unwrap<D>(result: { data?: D; error?: unknown; response: Response }): D {
  if (result.response.ok) return result.data as D;
  throw toApiError(result.response.status, result.error);
}

/**
 * The server was not reached: fetch() itself failed, or the proxy answered in its place. A write may
 * still have been applied (the answer was lost on the way back).
 */
export function isNetworkError(error: unknown): boolean {
  return error instanceof TypeError || (error instanceof ApiError && error.code === 'unavailable');
}

export function isUnauthorized(err: unknown): boolean {
  return err instanceof ApiError && err.status === 401;
}
