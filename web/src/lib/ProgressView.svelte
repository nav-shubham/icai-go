<script lang="ts">
  import {
    CATEGORIES,
    detailLine,
    getLastPage,
    isEntryRead,
    isoWeekKey,
    itemKey,
    type Category,
    type JournalEntry,
    type JournalIndex,
    type OpenTab,
    type ReadStateMap,
    type StudyState,
  } from './types';

  interface Props {
    db: JournalIndex;
    readMap: ReadStateMap;
    study: StudyState;
    openTabs: OpenTab[];
    onOpenArticle: (category: Category, filename: string) => void;
    onBack: () => void;
  }

  let { db, readMap, study, openTabs, onOpenArticle, onBack }: Props = $props();

  let perCategory = $derived.by(() =>
    CATEGORIES.map((c) => {
      const items = db[c.id] ?? [];
      let read = 0;
      for (const it of items) {
        if (isEntryRead(readMap, it.filename)) read += 1;
      }
      const pct = items.length > 0 ? Math.round((read / items.length) * 1000) / 10 : 0;
      return { ...c, total: items.length, read, pct };
    }),
  );

  let weeklyStats = $derived.by(() => {
    // Map filename -> readAt from study.articles (only real dated entries).
    const readAtByFile = new Map<string, string>();
    const indexedFiles = new Set<string>();
    for (const c of CATEGORIES) {
      for (const it of db[c.id] ?? []) {
        indexedFiles.add(it.filename);
        const k = itemKey(c.id, it.filename);
        const dt = study.articles[k]?.readAt;
        if (dt && isEntryRead(readMap, it.filename)) {
          readAtByFile.set(it.filename, dt);
        }
      }
    }

    const counts = new Map<string, number>();
    let undatedRead = 0;
    let legacyUnmatched = 0;
    for (const [filename, entry] of Object.entries(readMap)) {
      const isRead = typeof entry === 'object' ? Boolean(entry.isRead) : Boolean(entry);
      if (!isRead) continue;
      if (!indexedFiles.has(filename)) legacyUnmatched += 1;
      const dtStr = readAtByFile.get(filename);
      if (!dtStr) {
        undatedRead += 1;
        continue;
      }
      const dt = new Date(dtStr);
      if (Number.isNaN(dt.getTime())) {
        undatedRead += 1;
        continue;
      }
      const wk = isoWeekKey(dt);
      counts.set(wk, (counts.get(wk) ?? 0) + 1);
    }

    const weeks: { key: string; label: string; count: number }[] = [];
    const now = new Date();
    for (let i = 7; i >= 0; i -= 1) {
      const d = new Date(now.getTime() - i * 7 * 86400000);
      const wk = isoWeekKey(d);
      const label = d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
      weeks.push({ key: wk, label, count: counts.get(wk) ?? 0 });
    }
    const maxCount = Math.max(1, ...weeks.map((w) => w.count));
    return { weeks, maxCount, undatedRead, legacyUnmatched };
  });

  let continueReading = $derived.by(() => {
    const byKey = new Map<string, JournalEntry>();
    for (const c of CATEGORIES) {
      for (const it of db[c.id] ?? []) {
        byKey.set(itemKey(c.id, it.filename), it);
      }
    }

    const seen = new Set<string>();
    const list: { item: JournalEntry; page: number; isOpenTab: boolean }[] = [];
    for (const t of openTabs) {
      const k = itemKey(t.category, t.filename);
      const item = byKey.get(k);
      if (item && !seen.has(k)) {
        seen.add(k);
        list.push({ item, page: t.page || getLastPage(readMap, item.filename), isOpenTab: true });
      }
    }
    for (const c of CATEGORIES) {
      for (const item of db[c.id] ?? []) {
        const k = itemKey(c.id, item.filename);
        if (seen.has(k)) continue;
        const page = getLastPage(readMap, item.filename);
        if (page > 1) {
          seen.add(k);
          list.push({ item, page, isOpenTab: false });
        }
        if (list.length >= 12) return list;
      }
    }
    return list;
  });
</script>

<main class="progress-view">
  <div class="prog-container">
    <div class="prog-header">
      <div>
        <h1>Reading Progress</h1>
        <p>Read totals across all categories and weekly activity from dated completions.</p>
      </div>
      <button type="button" class="btn-accent" onclick={onBack}>Back to Reader</button>
    </div>

    <section class="prog-kpis">
      {#each perCategory as cat (cat.id)}
        <div class="kpi-card">
          <div class="kpi-top">
            <span class="kpi-label">{cat.fullLabel}</span>
            <span class="kpi-pct">{cat.pct}%</span>
          </div>
          <div class="kpi-val">
            {cat.read} <span>/ {cat.total.toLocaleString()}</span>
          </div>
          <div class="bar-track">
            <div class="bar-fill" style="width: {Math.max(cat.read > 0 ? 2 : 0, cat.pct)}%"></div>
          </div>
        </div>
      {/each}
    </section>

    <section class="prog-grid">
      <div class="panel-card">
        <h2>Articles read per week</h2>
        <div class="week-chart">
          {#each weeklyStats.weeks as wk (wk.key)}
            {@const h = wk.count > 0 ? Math.max(10, Math.round((wk.count / weeklyStats.maxCount) * 116)) : 2}
            <div class="week-col">
              <span class="week-val">{wk.count || ''}</span>
              <div class={['week-bar', { nonzero: wk.count > 0 }]} style="height: {h}px"></div>
            </div>
          {/each}
        </div>
        <div class="week-labels">
          {#each weeklyStats.weeks as wk (wk.key)}
            <span>{wk.label}</span>
          {/each}
        </div>

        <div class="undated-note">
          <strong>
            {weeklyStats.undatedRead} read item{weeklyStats.undatedRead === 1 ? '' : 's'} without a read
            date
          </strong>
          (imported from legacy state) count toward Read/Total above and stay excluded from weekly stats
          — no dates are invented.
          {#if weeklyStats.legacyUnmatched > 0}
            <div class="muted-line">
              {weeklyStats.legacyUnmatched} legacy filename{weeklyStats.legacyUnmatched === 1 ? '' : 's'}
              not present in the current index.
            </div>
          {/if}
        </div>
      </div>

      <div class="panel-card">
        <h2>Continue reading</h2>
        {#if continueReading.length === 0}
          <div class="empty-msg">Open an article or read past page 1 to resume it here.</div>
        {:else}
          <div class="continue-list">
            {#each continueReading as entry (itemKey(entry.item.category, entry.item.filename))}
              <button
                type="button"
                class="continue-item"
                onclick={() => onOpenArticle(entry.item.category, entry.item.filename)}
              >
                <div class="continue-body">
                  <div class="continue-title">{entry.item.title}</div>
                  <div class="continue-meta">
                    {detailLine(entry.item)} · p. {entry.page}{entry.isOpenTab ? ' · open tab' : ''}
                  </div>
                </div>
                <span class="continue-arrow">→</span>
              </button>
            {/each}
          </div>
        {/if}
      </div>
    </section>
  </div>
</main>

<style>
  .progress-view {
    flex: 1;
    overflow-y: auto;
    background: var(--bg-base);
    padding: 28px 36px 48px;
  }

  .prog-container {
    max-width: 960px;
    margin: 0 auto;
    display: flex;
    flex-direction: column;
    gap: 24px;
  }

  .prog-header {
    display: flex;
    justify-content: space-between;
    align-items: flex-end;
    gap: 16px;
    border-bottom: 1px solid var(--border);
    padding-bottom: 16px;
  }

  .prog-header h1 {
    font-size: 18px;
    font-weight: 600;
    letter-spacing: -0.015em;
  }

  .prog-header p {
    font-size: 12.5px;
    color: var(--text-muted);
    margin-top: 3px;
  }

  .btn-accent {
    height: 30px;
    padding: 0 12px;
    border-radius: var(--radius-sm);
    background: var(--accent);
    color: #0b1114;
    font-weight: 600;
    font-size: 12px;
  }

  .btn-accent:hover {
    filter: brightness(1.08);
  }

  .prog-kpis {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 12px;
  }

  .kpi-card {
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    padding: 14px 16px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .kpi-top {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
  }

  .kpi-label {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-secondary);
  }

  .kpi-pct {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--accent);
  }

  .kpi-val {
    font-family: var(--font-mono);
    font-size: 20px;
    font-weight: 600;
    color: var(--text);
  }

  .kpi-val span {
    font-size: 12.5px;
    color: var(--text-muted);
    font-weight: 400;
  }

  .bar-track {
    height: 5px;
    background: var(--bg-elevated);
    border-radius: 3px;
    overflow: hidden;
  }

  .bar-fill {
    height: 100%;
    background: var(--accent);
    border-radius: 3px;
  }

  .prog-grid {
    display: grid;
    grid-template-columns: 1.2fr 1fr;
    gap: 16px;
  }

  .panel-card {
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    padding: 16px 18px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .panel-card h2 {
    font-size: 13px;
    font-weight: 600;
  }

  .week-chart {
    height: 148px;
    display: flex;
    align-items: flex-end;
    gap: 10px;
    padding: 10px 4px 0;
    border-bottom: 1px solid var(--border);
  }

  .week-col {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 6px;
    height: 100%;
    justify-content: flex-end;
  }

  .week-val {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .week-bar {
    width: 100%;
    max-width: 36px;
    background: var(--bg-elevated);
    border-radius: 3px 3px 0 0;
    min-height: 2px;
  }

  .week-bar.nonzero {
    background: var(--accent);
  }

  .week-labels {
    display: flex;
    gap: 10px;
    padding: 0 4px;
  }

  .week-labels span {
    flex: 1;
    text-align: center;
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
  }

  .undated-note {
    font-size: 11.5px;
    color: var(--text-secondary);
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    padding: 8px 10px;
    line-height: 1.45;
  }

  .muted-line {
    color: var(--text-muted);
    margin-top: 3px;
  }

  .continue-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .continue-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 8px 10px;
    border-radius: var(--radius-md);
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    text-align: left;
  }

  .continue-item:hover {
    border-color: var(--accent-border);
  }

  .continue-body {
    min-width: 0;
    flex: 1;
  }

  .continue-title {
    font-size: 12.5px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .continue-meta {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    margin-top: 2px;
  }

  .continue-arrow {
    color: var(--accent);
    font-size: 12px;
  }

  .empty-msg {
    font-size: 12px;
    color: var(--text-muted);
    padding: 8px 0;
  }

  @media (max-width: 960px) {
    .prog-kpis {
      grid-template-columns: repeat(2, 1fr);
    }

    .prog-grid {
      grid-template-columns: 1fr;
    }
  }
</style>
