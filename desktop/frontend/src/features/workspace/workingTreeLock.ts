export type WorkingTreeLock = {
  server: string;
  cwd: string;
  operationId: string;
  action: string;
  phase: "running" | "unknown";
  detail: string;
};

const locks = new Map<string, WorkingTreeLock>();
const listeners = new Set<() => void>();

export const workingTreeKey = (server: string, cwd: string) =>
  JSON.stringify([server, cwd]);

export function subscribeWorkingTreeLocks(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function getWorkingTreeLock(key: string) {
  return locks.get(key) || null;
}

function notify() {
  for (const listener of listeners) listener();
}

export function acquireWorkingTreeLock(lock: WorkingTreeLock) {
  const key = workingTreeKey(lock.server, lock.cwd);
  if (locks.has(key)) return false;
  locks.set(key, lock);
  notify();
  return true;
}

export function updateWorkingTreeLock(
  lock: WorkingTreeLock,
  update: Partial<WorkingTreeLock>,
) {
  const key = workingTreeKey(lock.server, lock.cwd);
  const current = locks.get(key);
  if (current?.operationId !== lock.operationId) return false;
  locks.set(key, { ...current, ...update });
  notify();
  return true;
}

export function releaseWorkingTreeLock(lock: WorkingTreeLock) {
  const key = workingTreeKey(lock.server, lock.cwd);
  if (locks.get(key)?.operationId !== lock.operationId) return false;
  locks.delete(key);
  notify();
  return true;
}

