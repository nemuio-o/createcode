export function isTransientFailure(error: unknown): boolean {
  if (!error || typeof error !== "object") return true;
  const status = (error as { status?: unknown }).status;
  if (typeof status !== "number" || status === 0) return true;
  return status >= 500 && status !== 501;
}

export type RetryOptions = {

  delays?: number[];
  sleep?: (ms: number) => Promise<void>;

  shouldContinue?: () => boolean;
};

export const DEFAULT_RETRY_DELAYS = [500, 1500, 4000];

const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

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

