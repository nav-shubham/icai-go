<script lang="ts">
  import { detailLine, itemKey, type ArticleMeta, type ItemRef, type JournalEntry, type PageBookmark } from './types';

  interface Props {
    panelTab: 'organise' | 'reading-list';
    onPanelTabChange: (tab: 'organise' | 'reading-list') => void;
    activeItem: JournalEntry | null;
    activePage: number;
    activeMeta: ArticleMeta;
    allTags: string[];
    readingList: ItemRef[];
    resolveItem: (ref: ItemRef) => JournalEntry | undefined;
    onUpdateMeta: (
      item: JournalEntry,
      patch: {
        bookmarked: boolean;
        pageBookmarks: PageBookmark[];
        tags: string[];
        notes: string;
      },
    ) => void;
    onJumpPage: (page: number) => void;
    onOpenRef: (ref: ItemRef) => void;
    onToggleReadingList: (ref: ItemRef) => void;
    onMoveReadingList: (index: number, delta: -1 | 1) => void;
    onClose: () => void;
  }

  let {
    panelTab,
    onPanelTabChange,
    activeItem,
    activePage,
    activeMeta,
    allTags,
    readingList,
    resolveItem,
    onUpdateMeta,
    onJumpPage,
    onOpenRef,
    onToggleReadingList,
    onMoveReadingList,
    onClose,
  }: Props = $props();

  let bmLabel = $state('');
  let tagInput = $state('');
  let notesDraft = $state('');
  let lastNotesKey = '';
  let notesTimer: ReturnType<typeof setTimeout> | undefined;

  // Keep notes draft synced when switching active articles without clobbering typing.
  $effect(() => {
    const k = activeItem ? itemKey(activeItem.category, activeItem.filename) : '';
    if (k !== lastNotesKey) {
      if (notesTimer) {
        clearTimeout(notesTimer);
        notesTimer = undefined;
      }
      lastNotesKey = k;
      notesDraft = activeMeta.notes ?? '';
      bmLabel = '';
      tagInput = '';
    }
  });

  let tagSuggestions = $derived.by(() => {
    const cur = new Set(activeMeta.tags ?? []);
    const q = tagInput.trim().toLowerCase();
    return allTags.filter((t) => !cur.has(t) && (!q || t.includes(q))).slice(0, 6);
  });

  let activeInReadingList = $derived.by(() => {
    if (!activeItem) return false;
    return readingList.some(
      (r) => r.category === activeItem.category && r.filename === activeItem.filename,
    );
  });

  function emitPatch(
    overrides: Partial<{
      bookmarked: boolean;
      pageBookmarks: PageBookmark[];
      tags: string[];
      notes: string;
    }>,
  ) {
    if (!activeItem) return;
    onUpdateMeta(activeItem, {
      bookmarked: overrides.bookmarked ?? Boolean(activeMeta.bookmarked),
      pageBookmarks: overrides.pageBookmarks ?? [...(activeMeta.pageBookmarks ?? [])],
      tags: overrides.tags ?? [...(activeMeta.tags ?? [])],
      notes: overrides.notes ?? notesDraft,
    });
  }

  function addPageBookmark() {
    if (!activeItem) return;
    const label = bmLabel.trim() || `Page ${activePage}`;
    const list = [...(activeMeta.pageBookmarks ?? []), { page: activePage, label }];
    bmLabel = '';
    emitPatch({ pageBookmarks: list });
  }

  function removePageBookmark(idx: number) {
    const list = [...(activeMeta.pageBookmarks ?? [])];
    list.splice(idx, 1);
    emitPatch({ pageBookmarks: list });
  }

  function addTag(raw?: string) {
    const tag = (raw ?? tagInput).trim().toLowerCase();
    if (!tag) return;
    const cur = activeMeta.tags ?? [];
    if (!cur.includes(tag)) {
      emitPatch({ tags: [...cur, tag] });
    }
    tagInput = '';
  }

  function removeTag(tag: string) {
    emitPatch({ tags: (activeMeta.tags ?? []).filter((t) => t !== tag) });
  }

  function handleNotesInput(val: string) {
    notesDraft = val;
    if (notesTimer) clearTimeout(notesTimer);
    notesTimer = setTimeout(() => {
      emitPatch({ notes: val });
    }, 350);
  }

  function flushNotes() {
    if (notesTimer) {
      clearTimeout(notesTimer);
      notesTimer = undefined;
      emitPatch({ notes: notesDraft });
    }
  }
</script>

<aside class="side-panel" aria-label="Study panel">
  <div class="sp-head">
    <div class="sp-tabs">
      <button
        type="button"
        class={['sp-tab', { active: panelTab === 'organise' }]}
        onclick={() => onPanelTabChange('organise')}
      >
        Organise
      </button>
      <button
        type="button"
        class={['sp-tab', { active: panelTab === 'reading-list' }]}
        onclick={() => onPanelTabChange('reading-list')}
      >
        Reading List ({readingList.length})
      </button>
    </div>
    <button type="button" class="sp-close" title="Close panel" onclick={onClose}>×</button>
  </div>

  <div class="sp-body">
    {#if panelTab === 'reading-list'}
      <div class="sp-section">
        <div class="sp-label">
          <span>Reading List</span>
          <span class="mono">{readingList.length}</span>
        </div>

        {#if activeItem}
          <button
            type="button"
            class={['sp-btn', { on: activeInReadingList }]}
            onclick={() =>
              onToggleReadingList({
                category: activeItem.category,
                filename: activeItem.filename,
              })}
          >
            {activeInReadingList ? '✓ In reading list' : '+ Add current article'}
          </button>
        {/if}

        {#if readingList.length === 0}
          <div class="sp-empty">
            No articles queued yet. Hover any article row and click + to add it.
          </div>
        {:else}
          <div class="sp-list">
            {#each readingList as ref, idx (itemKey(ref.category, ref.filename))}
              {@const item = resolveItem(ref)}
              <div class="rl-item">
                <button
                  type="button"
                  class="rl-main"
                  onclick={() => onOpenRef(ref)}
                  title={item?.title ?? ref.filename}
                >
                  <div class="rl-title">{item?.title ?? ref.filename}</div>
                  <div class="rl-meta">
                    {item ? detailLine(item) : `${ref.category} · ${ref.filename}`}
                  </div>
                </button>
                <div class="rl-actions">
                  <button
                    type="button"
                    class="mini-btn"
                    disabled={idx === 0}
                    title="Move up"
                    onclick={() => onMoveReadingList(idx, -1)}
                  >
                    ↑
                  </button>
                  <button
                    type="button"
                    class="mini-btn"
                    disabled={idx === readingList.length - 1}
                    title="Move down"
                    onclick={() => onMoveReadingList(idx, 1)}
                  >
                    ↓
                  </button>
                  <button
                    type="button"
                    class="mini-btn del"
                    title="Remove"
                    onclick={() => onToggleReadingList(ref)}
                  >
                    ×
                  </button>
                </div>
              </div>
            {/each}
          </div>
        {/if}
      </div>
    {:else if !activeItem}
      <div class="sp-empty">Open an article to manage its bookmarks, tags, and notes.</div>
    {:else}
      <div class="sp-section">
        <div class="sp-label"><span>Bookmarks</span></div>
        <button
          type="button"
          class={['sp-btn', { on: Boolean(activeMeta.bookmarked) }]}
          onclick={() => emitPatch({ bookmarked: !activeMeta.bookmarked })}
        >
          <svg
            viewBox="0 0 24 24"
            width="13"
            height="13"
            fill={activeMeta.bookmarked ? 'currentColor' : 'none'}
            stroke="currentColor"
            stroke-width="2"
          >
            <path d="M6 4h12a1 1 0 0 1 1 1v15l-7-4-7 4V5a1 1 0 0 1 1-1z" />
          </svg>
          <span>{activeMeta.bookmarked ? 'Article bookmarked' : 'Bookmark article'}</span>
        </button>

        <div class="sp-input-row">
          <input
            type="text"
            class="sp-input"
            placeholder="Bookmark p.{activePage} label…"
            bind:value={bmLabel}
            onkeydown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                addPageBookmark();
              }
            }}
          />
          <button type="button" class="sp-btn-sm" onclick={addPageBookmark}>Add</button>
        </div>

        {#if (activeMeta.pageBookmarks?.length ?? 0) === 0}
          <div class="sp-empty">No page bookmarks yet.</div>
        {:else}
          <div class="sp-list">
            {#each activeMeta.pageBookmarks ?? [] as bm, i (`${bm.page}-${i}`)}
              <div class="bm-item">
                <span class="bm-page">p.{bm.page}</span>
                <button
                  type="button"
                  class="bm-text"
                  onclick={() => onJumpPage(bm.page)}
                  title="Jump to page {bm.page}"
                >
                  {bm.label || `Page ${bm.page}`}
                </button>
                <button
                  type="button"
                  class="mini-btn del"
                  title="Remove bookmark"
                  onclick={() => removePageBookmark(i)}
                >
                  ×
                </button>
              </div>
            {/each}
          </div>
        {/if}
      </div>

      <div class="sp-section">
        <div class="sp-label"><span>Tags</span></div>
        <div class="sp-input-row">
          <input
            type="text"
            class="sp-input"
            placeholder="Add tag (Enter)…"
            bind:value={tagInput}
            onkeydown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                addTag();
              }
            }}
          />
          <button type="button" class="sp-btn-sm" onclick={() => addTag()}>Add</button>
        </div>

        {#if tagSuggestions.length > 0 && tagInput.trim().length > 0}
          <div class="tag-suggestions">
            {#each tagSuggestions as sug (sug)}
              <button type="button" class="sug-btn" onclick={() => addTag(sug)}>+ {sug}</button>
            {/each}
          </div>
        {/if}

        <div class="tag-list">
          {#each activeMeta.tags ?? [] as tg (tg)}
            <span class="tag-pill">
              {tg}
              <button type="button" title="Remove tag" onclick={() => removeTag(tg)}>×</button>
            </span>
          {:else}
            <span class="sp-empty">No tags. Tags are searchable from the top bar.</span>
          {/each}
        </div>
      </div>

      <div class="sp-section">
        <div class="sp-label">
          <span>Notes</span>
          <span class="sp-sub">Auto-saved</span>
        </div>
        <textarea
          class="sp-textarea"
          placeholder="Plain-text study notes (searchable from top bar)…"
          value={notesDraft}
          oninput={(e) => handleNotesInput((e.currentTarget as HTMLTextAreaElement).value)}
          onblur={flushNotes}
        ></textarea>
      </div>
    {/if}
  </div>
</aside>

<style>
  .side-panel {
    width: 280px;
    min-width: 240px;
    max-width: 360px;
    background: var(--bg-surface);
    border-left: 1px solid var(--border);
    display: flex;
    flex-direction: column;
    flex-shrink: 0;
    overflow: hidden;
  }

  .sp-head {
    height: var(--tabbar-h);
    min-height: var(--tabbar-h);
    display: flex;
    align-items: stretch;
    border-bottom: 1px solid var(--border);
  }

  .sp-tabs {
    flex: 1;
    display: flex;
  }

  .sp-tab {
    flex: 1;
    font-size: 11.5px;
    font-weight: 500;
    color: var(--text-muted);
    border-bottom: 2px solid transparent;
    transition: color 0.1s;
  }

  .sp-tab:hover {
    color: var(--text);
  }

  .sp-tab.active {
    color: var(--accent);
    border-bottom-color: var(--accent);
  }

  .sp-close {
    width: 30px;
    font-size: 16px;
    color: var(--text-muted);
    border-left: 1px solid var(--border);
  }

  .sp-close:hover {
    color: var(--text);
    background: var(--bg-hover);
  }

  .sp-body {
    flex: 1;
    overflow-y: auto;
    padding: var(--s3);
    display: flex;
    flex-direction: column;
    gap: var(--s4);
  }

  .sp-section {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }

  .sp-label {
    font-size: 10.5px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  .sp-sub {
    font-weight: 400;
    text-transform: none;
    letter-spacing: 0;
  }

  .mono {
    font-family: var(--font-mono);
  }

  .sp-btn {
    height: 28px;
    padding: 0 10px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border);
    background: var(--bg-base);
    color: var(--text-secondary);
    font-size: 12px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
  }

  .sp-btn:hover {
    border-color: var(--border-strong);
    color: var(--text);
  }

  .sp-btn.on {
    border-color: var(--accent-border);
    background: var(--accent-dim);
    color: var(--accent);
  }

  .sp-input-row {
    display: flex;
    gap: 5px;
  }

  .sp-input {
    flex: 1;
    min-width: 0;
    height: 28px;
    background: var(--bg-base);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    padding: 0 8px;
    font-size: 12px;
  }

  .sp-input:focus {
    border-color: var(--accent);
    outline: none;
  }

  .sp-btn-sm {
    height: 28px;
    padding: 0 10px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    font-size: 12px;
    color: var(--text-secondary);
  }

  .sp-btn-sm:hover {
    color: var(--text);
    border-color: var(--border-strong);
  }

  .sp-textarea {
    width: 100%;
    min-height: 190px;
    resize: vertical;
    background: var(--bg-base);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 8px 10px;
    font-size: 12.5px;
    line-height: 1.5;
    color: var(--text);
  }

  .sp-textarea:focus {
    border-color: var(--accent);
    outline: none;
  }

  .sp-list {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .bm-item,
  .rl-item {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 8px;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    font-size: 12px;
  }

  .bm-item:hover,
  .rl-item:hover {
    border-color: var(--border-strong);
  }

  .bm-page {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent);
    flex-shrink: 0;
  }

  .bm-text {
    flex: 1;
    min-width: 0;
    text-align: left;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .rl-main {
    flex: 1;
    min-width: 0;
    text-align: left;
  }

  .rl-title {
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .rl-meta {
    font-size: 10.5px;
    color: var(--text-muted);
    margin-top: 1px;
  }

  .rl-actions {
    display: flex;
    align-items: center;
    gap: 1px;
    flex-shrink: 0;
  }

  .mini-btn {
    width: 20px;
    height: 20px;
    border-radius: 3px;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    font-size: 11px;
  }

  .mini-btn:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text);
  }

  .mini-btn:disabled {
    opacity: 0.35;
    cursor: default;
  }

  .mini-btn.del:hover {
    color: var(--danger);
    background: var(--danger-dim);
  }

  .tag-suggestions {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }

  .sug-btn {
    font-size: 11px;
    padding: 1px 6px;
    border-radius: 3px;
    border: 1px dashed var(--accent-border);
    color: var(--accent);
  }

  .tag-list {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }

  .tag-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 22px;
    padding: 0 7px;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .tag-pill button {
    color: var(--text-muted);
    font-size: 12px;
    line-height: 1;
  }

  .tag-pill button:hover {
    color: var(--danger);
  }

  .sp-empty {
    font-size: 11.5px;
    color: var(--text-muted);
    line-height: 1.45;
  }
</style>
