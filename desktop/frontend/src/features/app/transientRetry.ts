/**
 * Recovery from short server faults: a 5xx answer (other than 501, which
 * means "not available here" and must fail closed) or a request that never
 * got an answer. Client errors (4xx) are never retried.
 */
export function isTransientFailure(error: unknown): boolean {
  if (!error || typeof error !== "object") return true;
  const status = (error as { status?: unknown }).status;
  if (typeof status !== "number" || status === 0) return true;
  return status >= 500 && status !== 501;
}

export type RetryOptions = {
  /** Waits between attempts, in order; their count is the number of retries. */
  delays?: number[];
  sleep?: (ms: number) => Promise<void>;
  /** Stop retrying (and rethrow the last error) once this returns false. */
  shouldContinue?: () => boolean;
};

export const DEFAULT_RETRY_DELAYS = [500, 1500, 4000];

const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

/** Run task, retrying transient failures with the given delays. */
export async function retryTransient<T>(task: () => Promise<T>, options: RetryOptions = {}): Promise<T> {
  const delays = options.delays ?? DEFAULT_RETRY_DELAYS;
  const sleep = options.sleep ?? wait;
  for (let attempt = 0; ; attempt++) {
    try {
      return await task();
    } catch (error) {
      if (attempt >= delays.length || !isTransientFailure(error)) throw error;
      if (options.shouldContinue && !options.shouldContinue()) throw error;
      await sleep(delays[attempt]);
      if (options.shouldContinue && !options.shouldContinue()) throw error;
    }
  }
}

/**
 * Reopens an event stream the browser closed for good. EventSource retries on
 * its own only while readyState is CONNECTING; an HTTP error answer (such as
 * a 500) moves it to CLOSED and it never retries again.
 */
export function createStreamReopener(reopen: () => void, options: { base?: number; max?: number } = {}) {
  const base = options.base ?? 1000;
  const max = options.max ?? 30000;
  let attempts = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let stopped = false;
  const cancel = () => {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
  };
  return {
    /** Schedule one reopen with exponential backoff; returns the delay, or undefined when one is already pending. */
    schedule(): number | undefined {
      if (stopped || timer !== undefined) return undefined;
      const delay = Math.min(base * 2 ** Math.min(attempts, 5), max);
      attempts++;
      timer = setTimeout(() => {
        timer = undefined;
        if (!stopped) reopen();
      }, delay);
      return delay;
    },
    /** The stream opened: the next failure starts the backoff again. */
    reset() {
      attempts = 0;
    },
    cancel,
    stop() {
      stopped = true;
      cancel();
    },
  };
}
