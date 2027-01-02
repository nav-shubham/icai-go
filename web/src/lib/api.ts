import type {
  ArticleMeta,
  Category,
  ItemRef,
  JournalIndex,
  OpenTab,
  PageBookmark,
  ReadStateMap,
  StudyState,
} from './types';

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

export async function fetchStudyState(): Promise<StudyState> {
  const res = await fetch('/api/study');
  return checkOK<StudyState>(res);
}

export async function savePage(
  filename: string,
  page: number,
  isRead: boolean,
  category?: Category,
): Promise<void> {
  const params = new URLSearchParams({
    filename,
    page: String(page),
    is_read: isRead ? 'true' : 'false',
  });
  if (category) params.set('category', category);
  const res = await fetch(`/api/save_page?${params.toString()}`);
  await checkOK<{ success: boolean }>(res);
}

export async function setStudyRead(
  category: Category,
  filename: string,
  isRead: boolean,
  page: number,
): Promise<{ isRead: boolean; page: number; readAt: string }> {
  const res = await fetch('/api/study/read', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ category, filename, isRead, page }),
  });
  return checkOK<{ success: boolean; isRead: boolean; page: number; readAt: string }>(res);
}

export async function saveArticleMeta(payload: {
  category: Category;
  filename: string;
  bookmarked: boolean;
  pageBookmarks: PageBookmark[];
  tags: string[];
  notes: string;
}): Promise<{ key: string; meta: ArticleMeta }> {
  const res = await fetch('/api/study/meta', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  return checkOK<{ success: boolean; key: string; meta: ArticleMeta }>(res);
}

export async function saveReadingList(items: ItemRef[]): Promise<ItemRef[]> {
  const res = await fetch('/api/study/reading_list', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ items }),
  });
  const data = await checkOK<{ success: boolean; items: ItemRef[] }>(res);
  return data.items;
}

export async function saveOpenTabs(tabs: OpenTab[], activeTab: ItemRef | null): Promise<void> {
  const res = await fetch('/api/study/tabs', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ tabs, activeTab }),
  });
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
