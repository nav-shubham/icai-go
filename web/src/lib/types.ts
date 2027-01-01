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
