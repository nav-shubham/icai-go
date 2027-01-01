import type { Category, JournalIndex, ReadStateMap } from './types';

export class UnauthorizedError extends Error {
  constructor() {
    super('Unauthorized');
    this.name = 'UnauthorizedError';
  }
}

async function checkOK<T>(res: Response): Promise<T> {
  if (res.status === 401) {
    throw new UnauthorizedError();
  }
  if (!res.ok) {
    let msg = `Request failed (${res.status})`;
    try {
      const data = (await res.json()) as { message?: string };
      if (data?.message) msg = data.message;
    } catch {
      // ignore non-JSON body
    }
    throw new Error(msg);
  }
  return (await res.json()) as T;
}

export async function login(username: string, password: string): Promise<void> {
  const body = new URLSearchParams({ username, password });
  const res = await fetch('/api/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body,
  });
  if (!res.ok) {
    let msg = 'Invalid username or password';
    try {
      const data = (await res.json()) as { message?: string };
      if (data?.message) msg = data.message;
    } catch {
      // ignore
    }
    throw new Error(msg);
  }
}

export async function logout(): Promise<void> {
  await fetch('/api/logout', { method: 'POST' });
}

export async function fetchReadStatus(): Promise<ReadStateMap> {
  const res = await fetch('/api/read_status');
  return checkOK<ReadStateMap>(res);
}

export async function fetchIndex(): Promise<JournalIndex> {
  const res = await fetch('/api/index');
  return checkOK<JournalIndex>(res);
}

export async function markRead(filename: string): Promise<void> {
  const res = await fetch(`/api/mark_read?filename=${encodeURIComponent(filename)}`);
  await checkOK<{ success: boolean }>(res);
}

export async function toggleRead(filename: string): Promise<boolean> {
  const res = await fetch(`/api/toggle_read?filename=${encodeURIComponent(filename)}`);
  const data = await checkOK<{ success: boolean; isRead: boolean }>(res);
  return data.isRead;
}

export async function savePage(filename: string, page: number, isRead: boolean): Promise<void> {
  const url = `/api/save_page?filename=${encodeURIComponent(filename)}&page=${encodeURIComponent(String(page))}&is_read=${isRead ? 'true' : 'false'}`;
  const res = await fetch(url);
  await checkOK<{ success: boolean }>(res);
}

export async function overwritePDF(
  category: Category,
  filename: string,
  bytes: Uint8Array,
): Promise<void> {
  const copy = new Uint8Array(bytes);
  const blob = new Blob([copy], { type: 'application/pdf' });
  const res = await fetch(
    `/api/overwrite_pdf?category=${encodeURIComponent(category)}&filename=${encodeURIComponent(filename)}`,
    {
      method: 'POST',
      body: blob,
    },
  );
  await checkOK<{ success: boolean }>(res);
}
