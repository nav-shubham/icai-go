export type Category = 'student' | 'member' | 'cs_member' | 'expert';

export interface JournalEntry {
  filename: string;
  title: string;
  category: Category;
  year?: string;
  month?: string;
  page?: number;
  volume?: string;
  query_num?: number;
}

export interface JournalIndex {
  student: JournalEntry[];
  member: JournalEntry[];
  cs_member: JournalEntry[];
  expert: JournalEntry[];
}

export interface ReadEntry {
  isRead: boolean;
  page: number;
}

export type ReadStateMap = Record<string, ReadEntry | boolean>;

export interface PageBookmark {
  page: number;
  label: string;
}

export interface ArticleMeta {
  bookmarked?: boolean;
  pageBookmarks?: PageBookmark[];
  tags?: string[];
  notes?: string;
  readAt?: string;
  lastOpenedAt?: string;
}

export interface ItemRef {
  category: Category;
  filename: string;
}

export interface OpenTab {
  category: Category;
  filename: string;
  page: number;
}

export interface StudyState {
  articles: Record<string, ArticleMeta>;
  readingList: ItemRef[];
  openTabs: OpenTab[];
  activeTab?: ItemRef | null;
}

export const CATEGORIES: { id: Category; label: string; fullLabel: string }[] = [
  { id: 'student', label: 'Student', fullLabel: 'Student Journal' },
  { id: 'member', label: 'Member', fullLabel: 'Member Journal' },
  { id: 'cs_member', label: 'CS', fullLabel: 'CS Journal' },
  { id: 'expert', label: 'Expert', fullLabel: 'Expert Advisory' },
];

export const MONTH_NAMES: Record<string, string> = {
  '01': 'January',
  '02': 'February',
  '03': 'March',
  '04': 'April',
  '05': 'May',
  '06': 'June',
  '07': 'July',
  '08': 'August',
  '09': 'September',
  '10': 'October',
  '11': 'November',
  '12': 'December',
};

export const MONTH_SHORT: Record<string, string> = {
  '01': 'Jan',
  '02': 'Feb',
  '03': 'Mar',
  '04': 'Apr',
  '05': 'May',
  '06': 'Jun',
  '07': 'Jul',
  '08': 'Aug',
  '09': 'Sep',
  '10': 'Oct',
  '11': 'Nov',
  '12': 'Dec',
};

export function itemKey(category: Category, filename: string): string {
  return `${category}/${filename}`;
}

export function isEntryRead(map: ReadStateMap, filename: string): boolean {
  const entry = map[filename];
  if (!entry) return false;
  return typeof entry === 'object' ? Boolean(entry.isRead) : Boolean(entry);
}

export function getLastPage(map: ReadStateMap, filename: string): number {
  const entry = map[filename];
  if (entry && typeof entry === 'object' && entry.page > 0) {
    return entry.page;
  }
  return 1;
}

export function detailLine(item: JournalEntry): string {
  if (item.category === 'expert') {
    return `${item.volume ?? 'Expert'} · Q${item.query_num ?? 0}`;
  }
  const m = MONTH_SHORT[item.month ?? ''] ?? item.month ?? '';
  if (item.category === 'cs_member') {
    return `${m} ${item.year ?? ''}`.trim();
  }
  const pg = item.page ? ` · p. ${item.page}` : '';
  return `${m} ${item.year ?? ''}${pg}`.trim();
}

export function isoWeekKey(date: Date): string {
  const d = new Date(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()));
  const day = d.getUTCDay() || 7;
  d.setUTCDate(d.getUTCDate() + 4 - day);
  const yearStart = new Date(Date.UTC(d.getUTCFullYear(), 0, 1));
  const weekNo = Math.ceil(((d.getTime() - yearStart.getTime()) / 86400000 + 1) / 7);
  return `${d.getUTCFullYear()}-W${String(weekNo).padStart(2, '0')}`;
}
