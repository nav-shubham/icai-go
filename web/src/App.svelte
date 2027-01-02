<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import Login from './lib/Login.svelte';
  import PdfViewer from './lib/PdfViewer.svelte';
  import ProgressView from './lib/ProgressView.svelte';
  import SidePanel from './lib/SidePanel.svelte';
  import VirtualList from './lib/VirtualList.svelte';
  import {
    UnauthorizedError,
    fetchIndex,
    fetchReadStatus,
    fetchStudyState,
    logout,
    saveArticleMeta,
    saveOpenTabs,
    savePage,
    saveReadingList,
    setStudyRead,
  } from './lib/api';
  import {
    CATEGORIES,
    MONTH_NAMES,
    detailLine,
    getLastPage,
    isEntryRead,
    itemKey,
    type ArticleMeta,
    type Category,
    type ItemRef,
    type JournalEntry,
    type JournalIndex,
    type OpenTab,
    type PageBookmark,
    type ReadStateMap,
    type StudyState,
  } from './lib/types';

  const MAX_LOADED_VIEWERS = 3;
  const UI_PREFS_KEY = 'icai_reader_ui_prefs_v1';

  interface TabRuntime extends OpenTab {
    key: string;
    totalPages: number;
    pdfUrl: string;
  }

  let authState: 'checking' | 'login' | 'ready' = $state('checking');
  let loadError = $state('');

  let db: JournalIndex = $state({ student: [], member: [], cs_member: [], expert: [] });
  let readMap: ReadStateMap = $state({});
  let study: StudyState = $state({ articles: {}, readingList: [], openTabs: [], activeTab: null });

  let view: 'reader' | 'progress' = $state('reader');
  let activeCategory: Category = $state('member');
  let searchQuery = $state('');
  let selectedYear = $state('');
  let selectedMonth = $state('');
  let selectedVolume = $state('');
  let selectedRead = $state('');
  let filterBookmarked = $state(false);
  let filterHasNotes = $state(false);
  let filterHasTags = $state(false);
  let filterPopoverOpen = $state(false);

  let sidebarWidth = $state(340);
  let sidebarCollapsed = $state(false);
  let sidePanelOpen = $state(false);
  let sidePanelTab: 'organise' | 'reading-list' = $state('organise');
  let focusMode = $state(false);

  let tabs: TabRuntime[] = $state([]);
  let activeTabKey: string | null = $state(null);
  let loadedOrder: string[] = $state([]); // most-recently-used keys
  let dirtyMap: Record<string, boolean> = $state({});
  let closeModalKey: string | null = $state(null);
  let highlightActive = $state(false);

  let toast: { kind: 'info' | 'success' | 'error'; text: string } | null = $state(null);
  let toastTimer: ReturnType<typeof setTimeout> | undefined;
  let tabsSaveTimer: ReturnType<typeof setTimeout> | undefined;
  const pageSaveTimers = new Map<string, ReturnType<typeof setTimeout>>();

  let searchInputEl: HTMLInputElement | undefined = $state();
  const viewerRefs: Record<string, PdfViewer | undefined> = {};

  function showToast(kind: 'info' | 'success' | 'error', text: string, ms = 3200) {
    toast = { kind, text };
    if (toastTimer) clearTimeout(toastTimer);
    if (ms > 0) {
      toastTimer = setTimeout(() => {
        toast = null;
      }, ms);
    }
  }

  function loadUIPrefs() {
    try {
      const raw = JSON.parse(localStorage.getItem(UI_PREFS_KEY) || 'null');
      if (raw && typeof raw === 'object') {
        if (typeof raw.sidebarWidth === 'number') {
          sidebarWidth = Math.max(240, Math.min(560, raw.sidebarWidth));
        }
        if (typeof raw.sidebarCollapsed === 'boolean') sidebarCollapsed = raw.sidebarCollapsed;
        if (typeof raw.activeCategory === 'string') {
          if (CATEGORIES.some((c) => c.id === raw.activeCategory)) {
            activeCategory = raw.activeCategory as Category;
          }
        }
      }
    } catch {
      // ignore storage errors
    }
  }

  function saveUIPrefs() {
    try {
      localStorage.setItem(
        UI_PREFS_KEY,
        JSON.stringify({ sidebarWidth, sidebarCollapsed, activeCategory }),
      );
    } catch {
      // ignore
    }
  }

  let itemByKey = $derived.by(() => {
    const map = new Map<string, JournalEntry>();
    for (const c of CATEGORIES) {
      for (const it of db[c.id] ?? []) {
        map.set(itemKey(c.id, it.filename), it);
      }
    }
    return map;
  });

  function resolveItem(ref: ItemRef): JournalEntry | undefined {
    return itemByKey.get(itemKey(ref.category, ref.filename));
  }

  let allTags = $derived.by(() => {
    const set = new Set<string>();
    for (const meta of Object.values(study.articles)) {
      for (const tg of meta.tags ?? []) set.add(tg);
    }
    return [...set].sort();
  });

  let categoryItems = $derived(db[activeCategory] ?? []);

  let availableYears = $derived.by(() => {
    if (activeCategory === 'expert') return [];
    const set = new Set<string>();
    for (const it of categoryItems) {
      if (it.year) set.add(it.year);
    }
    return [...set].sort((a, b) => b.localeCompare(a));
  });

  let availableMonths = $derived.by(() => {
    if (activeCategory === 'expert') return [];
    const set = new Set<string>();
    for (const it of categoryItems) {
      if (it.month) set.add(it.month);
    }
    return [...set].sort();
  });

  let availableVolumes = $derived.by(() => {
    if (activeCategory !== 'expert') return [];
    const set = new Set<string>();
    for (const it of categoryItems) {
      if (it.volume) set.add(it.volume);
    }
    return [...set].sort();
  });

  let filteredItems = $derived.by(() => {
    const words = searchQuery.trim().toLowerCase().split(/\s+/).filter(Boolean);
    const out = categoryItems.filter((item) => {
      const k = itemKey(item.category, item.filename);
      const meta = study.articles[k];
      const read = isEntryRead(readMap, item.filename);

      if (activeCategory === 'expert') {
        if (selectedVolume && item.volume !== selectedVolume) return false;
      } else {
        if (selectedYear && item.year !== selectedYear) return false;
        if (selectedMonth && item.month !== selectedMonth) return false;
      }
      if (selectedRead === 'read' && !read) return false;
      if (selectedRead === 'unread' && read) return false;
      if (filterBookmarked && !meta?.bookmarked) return false;
      if (filterHasNotes && !(meta?.notes && meta.notes.trim())) return false;
      if (filterHasTags && !(meta?.tags && meta.tags.length > 0)) return false;

      if (words.length > 0) {
        const hay = [
          item.title,
          item.filename,
          item.category,
          item.year ?? '',
          item.month ?? '',
          item.month ? (MONTH_NAMES[item.month] ?? '') : '',
          item.page ?? '',
          item.volume ?? '',
          item.query_num !== undefined ? `query ${item.query_num}` : '',
          (meta?.tags ?? []).join(' '),
          meta?.notes ?? '',
        ]
          .join(' ')
          .toLowerCase();
        for (const w of words) {
          if (!hay.includes(w)) return false;
        }
      }
      return true;
    });

    if (activeCategory === 'expert') {
      out.sort((a, b) => {
        const vCmp = (a.volume ?? '').localeCompare(b.volume ?? '');
        if (vCmp !== 0) return vCmp;
        return (a.query_num ?? 0) - (b.query_num ?? 0);
      });
    } else {
      out.sort((a, b) => {
        const yCmp = (b.year ?? '').localeCompare(a.year ?? '');
        if (yCmp !== 0) return yCmp;
        const mCmp = (b.month ?? '').localeCompare(a.month ?? '');
        if (mCmp !== 0) return mCmp;
        return (a.page ?? 0) - (b.page ?? 0);
      });
    }
    return out;
  });

  let activeChips = $derived.by(() => {
    const chips: { id: string; label: string }[] = [];
    if (activeCategory === 'expert' && selectedVolume) {
      chips.push({ id: 'volume', label: `Volume: ${selectedVolume}` });
    }
    if (activeCategory !== 'expert' && selectedYear) {
      chips.push({ id: 'year', label: `Year: ${selectedYear}` });
    }
    if (activeCategory !== 'expert' && selectedMonth) {
      chips.push({ id: 'month', label: `Month: ${MONTH_NAMES[selectedMonth] ?? selectedMonth}` });
    }
    if (selectedRead) {
      chips.push({ id: 'read', label: selectedRead === 'read' ? 'Read' : 'Unread' });
    }
    if (filterBookmarked) chips.push({ id: 'bookmarked', label: 'Bookmarked' });
    if (filterHasNotes) chips.push({ id: 'hasNotes', label: 'Has notes' });
    if (filterHasTags) chips.push({ id: 'hasTags', label: 'Has tags' });
    return chips;
  });

  let filterResetKey = $derived(
    `${activeCategory}|${searchQuery}|${selectedYear}|${selectedMonth}|${selectedVolume}|${selectedRead}|${filterBookmarked}|${filterHasNotes}|${filterHasTags}`,
  );

  let activeTab = $derived(tabs.find((t) => t.key === activeTabKey) ?? null);
  let activeItem = $derived(activeTab ? (itemByKey.get(activeTab.key) ?? null) : null);
  let activeMeta: ArticleMeta = $derived(activeTab ? (study.articles[activeTab.key] ?? {}) : {});
  let loadedSet = $derived(new Set(loadedOrder));
  let loadedTabs = $derived(tabs.filter((t) => loadedSet.has(t.key)));

  function touchViewerLRU(key: string) {
    const nextOrder = [key, ...loadedOrder.filter((k) => k !== key)];
    const keep: string[] = [];
    for (const k of nextOrder) {
      if (!tabs.some((t) => t.key === k)) continue;
      // Never unload any viewer with unsaved highlights.
      if (dirtyMap[k] || keep.length < MAX_LOADED_VIEWERS) {
        keep.push(k);
      }
    }
    loadedOrder = keep;
  }

  function scheduleSaveTabs() {
    if (tabsSaveTimer) clearTimeout(tabsSaveTimer);
    tabsSaveTimer = setTimeout(() => {
      const payloadTabs: OpenTab[] = tabs.map((t) => ({
        category: t.category,
        filename: t.filename,
        page: t.page,
      }));
      const act = activeTab
        ? { category: activeTab.category, filename: activeTab.filename }
        : null;
      void saveOpenTabs(payloadTabs, act).catch((err) => {
        if (err instanceof UnauthorizedError) {
          authState = 'login';
          return;
        }
        console.error('Failed to persist open tabs', err);
      });
    }, 300);
  }

  async function loadLibrary() {
    loadError = '';
    try {
      const [status, index, studyData] = await Promise.all([
        fetchReadStatus(),
        fetchIndex(),
        fetchStudyState(),
      ]);
      readMap = status;
      db = index;
      study = {
        articles: studyData.articles ?? {},
        readingList: studyData.readingList ?? [],
        openTabs: studyData.openTabs ?? [],
        activeTab: studyData.activeTab ?? null,
      };

      // Restore saved article tabs & remembered pages after restart.
      const restored: TabRuntime[] = [];
      for (const t of study.openTabs) {
        const key = itemKey(t.category, t.filename);
        if (!index[t.category]?.some((it) => it.filename === t.filename)) continue;
        restored.push({
          key,
          category: t.category,
          filename: t.filename,
          page: t.page > 0 ? t.page : getLastPage(status, t.filename),
          totalPages: 0,
          pdfUrl: `/pdf/${t.category}/${encodeURIComponent(t.filename)}?v=${Date.now()}`,
        });
      }
      tabs = restored;
      const wantedActive = study.activeTab
        ? itemKey(study.activeTab.category, study.activeTab.filename)
        : null;
      activeTabKey =
        wantedActive && restored.some((t) => t.key === wantedActive)
          ? wantedActive
          : (restored[0]?.key ?? null);
      if (activeTabKey) {
        loadedOrder = [activeTabKey];
      }
      authState = 'ready';
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        authState = 'login';
        return;
      }
      loadError = err instanceof Error ? err.message : 'Failed to load library.';
      authState = 'ready';
    }
  }

  function handleGlobalKeydown(e: KeyboardEvent) {
    if (authState !== 'ready') return;
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
      e.preventDefault();
      if (activeTabKey) {
        void viewerRefs[activeTabKey]?.save();
      }
      return;
    }
    const target = e.target as HTMLElement | null;
    const tag = target?.tagName ?? '';
    const typing = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT';
    if (e.key === 'Escape') {
      if (closeModalKey) {
        closeModalKey = null;
        return;
      }
      if (filterPopoverOpen) {
        filterPopoverOpen = false;
        return;
      }
      if (focusMode) {
        focusMode = false;
        return;
      }
      return;
    }
    if (typing) return;
    if (e.key === '/') {
      e.preventDefault();
      focusMode = false;
      view = 'reader';
      searchInputEl?.focus();
    } else if (e.key.toLowerCase() === 'f' && view === 'reader' && activeTab) {
      e.preventDefault();
      focusMode = !focusMode;
    }
  }

  function handleBeforeUnload(e: BeforeUnloadEvent) {
    if (Object.values(dirtyMap).some(Boolean)) {
      e.preventDefault();
      e.returnValue = '';
    }
  }

  function handleOutsideClick(e: MouseEvent) {
    if (!filterPopoverOpen) return;
    const target = e.target as HTMLElement | null;
    if (!target?.closest('#filterPopover') && !target?.closest('#filterTriggerBtn')) {
      filterPopoverOpen = false;
    }
  }

  onMount(() => {
    loadUIPrefs();
    void loadLibrary();
    window.addEventListener('keydown', handleGlobalKeydown);
    window.addEventListener('beforeunload', handleBeforeUnload);
    document.addEventListener('click', handleOutsideClick);
  });

  onDestroy(() => {
    window.removeEventListener('keydown', handleGlobalKeydown);
    window.removeEventListener('beforeunload', handleBeforeUnload);
    document.removeEventListener('click', handleOutsideClick);
    if (toastTimer) clearTimeout(toastTimer);
    if (tabsSaveTimer) clearTimeout(tabsSaveTimer);
    for (const timer of pageSaveTimers.values()) clearTimeout(timer);
  });

  function switchCategory(cat: Category) {
    activeCategory = cat;
    view = 'reader';
    clearFilter('all');
    saveUIPrefs();
  }

  function clearFilter(id: string) {
    if (id === 'all') {
      selectedYear = '';
      selectedMonth = '';
      selectedVolume = '';
      selectedRead = '';
      filterBookmarked = false;
      filterHasNotes = false;
      filterHasTags = false;
    } else if (id === 'year') selectedYear = '';
    else if (id === 'month') selectedMonth = '';
    else if (id === 'volume') selectedVolume = '';
    else if (id === 'read') selectedRead = '';
    else if (id === 'bookmarked') filterBookmarked = false;
    else if (id === 'hasNotes') filterHasNotes = false;
    else if (id === 'hasTags') filterHasTags = false;
  }

  function openArticle(category: Category, filename: string) {
    const key = itemKey(category, filename);
    const existing = tabs.find((t) => t.key === key);
    if (!existing) {
      tabs = [
        ...tabs,
        {
          key,
          category,
          filename,
          page: getLastPage(readMap, filename),
          totalPages: 0,
          pdfUrl: `/pdf/${category}/${encodeURIComponent(filename)}?v=${Date.now()}`,
        },
      ];
    }
    activeTabKey = key;
    view = 'reader';
    highlightActive = false;
    touchViewerLRU(key);
    scheduleSaveTabs();
  }

  function switchTab(key: string) {
    activeTabKey = key;
    view = 'reader';
    highlightActive = false;
    touchViewerLRU(key);
    scheduleSaveTabs();
  }

  function requestCloseTab(key: string) {
    if (dirtyMap[key]) {
      closeModalKey = key;
      return;
    }
    actuallyCloseTab(key);
  }

  function actuallyCloseTab(key: string) {
    const idx = tabs.findIndex((t) => t.key === key);
    if (idx < 0) return;
    tabs = tabs.filter((t) => t.key !== key);
    loadedOrder = loadedOrder.filter((k) => k !== key);
    const nextDirty = { ...dirtyMap };
    delete nextDirty[key];
    dirtyMap = nextDirty;
    delete viewerRefs[key];
    if (activeTabKey === key) {
      const nextTab = tabs[Math.min(idx, tabs.length - 1)] ?? null;
      activeTabKey = nextTab?.key ?? null;
      if (activeTabKey) touchViewerLRU(activeTabKey);
    }
    if (!activeTabKey) focusMode = false;
    closeModalKey = null;
    scheduleSaveTabs();
  }

  async function saveAndCloseModalTab() {
    if (!closeModalKey) return;
    const key = closeModalKey;
    const saved = await viewerRefs[key]?.save();
    if (saved) {
      actuallyCloseTab(key);
    }
  }

  function handleTabPageChange(tab: TabRuntime, current: number, total: number) {
    tab.page = current;
    if (total > 0) tab.totalPages = total;

    const reachedEnd = total > 0 && current === total;
    const alreadyRead = isEntryRead(readMap, tab.filename);
    if (reachedEnd && !alreadyRead) {
      readMap = { ...readMap, [tab.filename]: { isRead: true, page: current } };
      void setStudyRead(tab.category, tab.filename, true, current)
        .then((res) => {
          const cur = study.articles[tab.key] ?? {};
          study = {
            ...study,
            articles: {
              ...study.articles,
              [tab.key]: { ...cur, readAt: res.readAt },
            },
          };
        })
        .catch(() => {});
    }

    const prevTimer = pageSaveTimers.get(tab.key);
    if (prevTimer) clearTimeout(prevTimer);
    pageSaveTimers.set(
      tab.key,
      setTimeout(() => {
        pageSaveTimers.delete(tab.key);
        const nowRead = isEntryRead(readMap, tab.filename) || reachedEnd;
        readMap = { ...readMap, [tab.filename]: { isRead: nowRead, page: current } };
        void savePage(tab.filename, current, reachedEnd, tab.category).catch((err) => {
          if (err instanceof UnauthorizedError) authState = 'login';
        });
        scheduleSaveTabs();
      }, 650),
    );
  }

  async function handleToggleRead(category: Category, filename: string, e?: MouseEvent) {
    e?.stopPropagation();
    const curRead = isEntryRead(readMap, filename);
    const nextRead = !curRead;
    const page = getLastPage(readMap, filename);
    const k = itemKey(category, filename);

    readMap = { ...readMap, [filename]: { isRead: nextRead, page } };
    try {
      const res = await setStudyRead(category, filename, nextRead, page);
      const curMeta = study.articles[k] ?? {};
      study = {
        ...study,
        articles: {
          ...study.articles,
          [k]: { ...curMeta, readAt: res.readAt || undefined },
        },
      };
    } catch (err) {
      readMap = { ...readMap, [filename]: { isRead: curRead, page } };
      if (err instanceof UnauthorizedError) {
        authState = 'login';
        return;
      }
      showToast('error', 'Failed to update read status');
    }
  }

  async function handleUpdateMeta(
    item: JournalEntry,
    patch: {
      bookmarked: boolean;
      pageBookmarks: PageBookmark[];
      tags: string[];
      notes: string;
    },
  ) {
    const k = itemKey(item.category, item.filename);
    const prev = study.articles[k];
    study = {
      ...study,
      articles: {
        ...study.articles,
        [k]: {
          ...prev,
          ...patch,
        },
      },
    };
    try {
      const res = await saveArticleMeta({
        category: item.category,
        filename: item.filename,
        ...patch,
      });
      study = {
        ...study,
        articles: {
          ...study.articles,
          [res.key]: res.meta,
        },
      };
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        authState = 'login';
        return;
      }
      showToast('error', 'Failed to save study metadata');
    }
  }

  async function handleToggleReadingList(ref: ItemRef, e?: MouseEvent) {
    e?.stopPropagation();
    const k = itemKey(ref.category, ref.filename);
    const exists = study.readingList.some((r) => itemKey(r.category, r.filename) === k);
    const nextList = exists
      ? study.readingList.filter((r) => itemKey(r.category, r.filename) !== k)
      : [...study.readingList, ref];
    study = { ...study, readingList: nextList };
    try {
      const saved = await saveReadingList(nextList);
      study = { ...study, readingList: saved };
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        authState = 'login';
        return;
      }
      showToast('error', 'Failed to update reading list');
    }
  }

  async function handleMoveReadingList(index: number, delta: -1 | 1) {
    const target = index + delta;
    if (target < 0 || target >= study.readingList.length) return;
    const next = [...study.readingList];
    const tmp = next[index];
    next[index] = next[target];
    next[target] = tmp;
    study = { ...study, readingList: next };
    try {
      await saveReadingList(next);
    } catch {
      showToast('error', 'Failed to reorder reading list');
    }
  }

  function togglePageBookmarkQuick() {
    if (!activeItem || !activeTab) return;
    const cur = [...(activeMeta.pageBookmarks ?? [])];
    const idx = cur.findIndex((b) => b.page === activeTab.page);
    if (idx >= 0) cur.splice(idx, 1);
    else cur.push({ page: activeTab.page, label: `Page ${activeTab.page}` });
    void handleUpdateMeta(activeItem, {
      bookmarked: Boolean(activeMeta.bookmarked),
      pageBookmarks: cur,
      tags: [...(activeMeta.tags ?? [])],
      notes: activeMeta.notes ?? '',
    });
  }

  function startSidebarResize(e: MouseEvent) {
    e.preventDefault();
    const onMove = (ev: MouseEvent) => {
      sidebarWidth = Math.max(240, Math.min(560, ev.clientX));
    };
    const onUp = () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
      saveUIPrefs();
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  }

  async function handleLogout() {
    if (Object.values(dirtyMap).some(Boolean)) {
      const ok = window.confirm('You have unsaved highlights. Log out and discard them?');
      if (!ok) return;
    }
    try {
      await logout();
    } catch {
      // ignore
    }
    tabs = [];
    activeTabKey = null;
    loadedOrder = [];
    dirtyMap = {};
    focusMode = false;
    authState = 'login';
  }
</script>

{#if authState === 'checking'}
  <div class="boot-screen">Loading ICAI Reader…</div>
{:else if authState === 'login'}
  <Login onSuccess={() => void loadLibrary()} />
{:else}
  <div class={['app', { 'focus-mode': focusMode }]}>
    <header class="topbar">
      <div class="brand">
        <span class="brand-dot"></span>
        <span>ICAI Reader</span>
      </div>

      <nav class="cat-tabs" role="tablist" aria-label="Categories">
        {#each CATEGORIES as cat (cat.id)}
          <button
            type="button"
            class={['cat-tab', { active: view === 'reader' && activeCategory === cat.id }]}
            role="tab"
            aria-selected={view === 'reader' && activeCategory === cat.id}
            onclick={() => switchCategory(cat.id)}
          >
            <span>{cat.label}</span>
            <span class="cat-count">{(db[cat.id]?.length ?? 0).toLocaleString()}</span>
          </button>
        {/each}
      </nav>

      <div class="search-wrap">
        <svg class="search-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="11" cy="11" r="7" />
          <path d="m20 20-3.5-3.5" />
        </svg>
        <input
          bind:this={searchInputEl}
          type="text"
          class="search-input"
          placeholder="Search title, year, volume, tags, notes…"
          bind:value={searchQuery}
          onfocus={() => {
            if (view !== 'reader') view = 'reader';
          }}
        />
        {#if searchQuery}
          <button
            type="button"
            class="search-clear"
            title="Clear search"
            onclick={() => (searchQuery = '')}
          >
            ×
          </button>
        {/if}
        <span class="search-kbd">/</span>
      </div>

      <div class="top-actions">
        <button
          type="button"
          class={['icon-btn', { active: view === 'reader' && !sidebarCollapsed }]}
          title="Toggle article list"
          onclick={() => {
            if (view !== 'reader') {
              view = 'reader';
              sidebarCollapsed = false;
            } else {
              sidebarCollapsed = !sidebarCollapsed;
            }
            saveUIPrefs();
          }}
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <rect x="3" y="4" width="18" height="16" rx="2" />
            <path d="M9 4v16" />
          </svg>
        </button>

        <button
          type="button"
          class={['icon-btn', { active: view === 'reader' && sidePanelOpen && sidePanelTab === 'reading-list' }]}
          title="Reading list"
          onclick={() => {
            view = 'reader';
            if (sidePanelOpen && sidePanelTab === 'reading-list') {
              sidePanelOpen = false;
            } else {
              sidePanelOpen = true;
              sidePanelTab = 'reading-list';
            }
          }}
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01" />
          </svg>
          <span class="btn-badge">{study.readingList.length}</span>
        </button>

        <button
          type="button"
          class={['icon-btn', { active: view === 'progress' }]}
          title="Reading progress"
          onclick={() => {
            view = view === 'progress' ? 'reader' : 'progress';
            filterPopoverOpen = false;
          }}
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M4 20h16M7 16v-5M12 16V7M17 16v-3" />
          </svg>
          <span>Progress</span>
        </button>

        <button type="button" class="icon-btn" title="Logout" onclick={handleLogout}>
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9" />
          </svg>
        </button>
      </div>
    </header>

    {#if view === 'progress'}
      <ProgressView
        {db}
        {readMap}
        {study}
        openTabs={tabs}
        onOpenArticle={openArticle}
        onBack={() => (view = 'reader')}
      />
    {:else}
      <div class="workspace">
        <aside class={['sidebar', { collapsed: sidebarCollapsed }]} style="width: {sidebarWidth}px">
          <div class="sidebar-head">
            <div class="sidebar-row">
              {#if loadError}
                <span class="err-text">{loadError}</span>
              {:else}
                <span class="result-summary">{filteredItems.length.toLocaleString()} articles</span>
              {/if}
              <button
                id="filterTriggerBtn"
                type="button"
                class={['filter-trigger', { 'has-filters': activeChips.length > 0 }]}
                onclick={() => (filterPopoverOpen = !filterPopoverOpen)}
              >
                <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2">
                  <path d="M4 6h16M7 12h10M10 18h4" />
                </svg>
                <span>Filters{activeChips.length > 0 ? ` (${activeChips.length})` : ''}</span>
              </button>
            </div>

            {#if activeChips.length > 0}
              <div class="chips">
                {#each activeChips as chip (chip.id)}
                  <span class="chip">
                    {chip.label}
                    <button type="button" title="Remove filter" onclick={() => clearFilter(chip.id)}>
                      ×
                    </button>
                  </span>
                {/each}
                {#if activeChips.length > 1}
                  <button type="button" class="chip-clear" onclick={() => clearFilter('all')}>
                    Clear all
                  </button>
                {/if}
              </div>
            {/if}

            {#if filterPopoverOpen}
              <div id="filterPopover" class="filter-popover">
                <div class="filter-grid">
                  {#if activeCategory === 'expert'}
                    <div class="filter-field full">
                      <label for="fVolume">Volume</label>
                      <select id="fVolume" bind:value={selectedVolume}>
                        <option value="">All Volumes</option>
                        {#each availableVolumes as vol (vol)}
                          <option value={vol}>{vol}</option>
                        {/each}
                      </select>
                    </div>
                  {:else}
                    <div class="filter-field">
                      <label for="fYear">Year</label>
                      <select id="fYear" bind:value={selectedYear}>
                        <option value="">All</option>
                        {#each availableYears as y (y)}
                          <option value={y}>{y}</option>
                        {/each}
                      </select>
                    </div>
                    <div class="filter-field">
                      <label for="fMonth">Month</label>
                      <select id="fMonth" bind:value={selectedMonth}>
                        <option value="">All</option>
                        {#each availableMonths as m (m)}
                          <option value={m}>{MONTH_NAMES[m] ?? m}</option>
                        {/each}
                      </select>
                    </div>
                  {/if}

                  <div class="filter-field full">
                    <label for="fRead">Status</label>
                    <select id="fRead" bind:value={selectedRead}>
                      <option value="">All articles</option>
                      <option value="unread">Unread only</option>
                      <option value="read">Read only</option>
                    </select>
                  </div>
                </div>

                <div class="filter-checks">
                  <button
                    type="button"
                    class={['check-pill', { on: filterBookmarked }]}
                    onclick={() => (filterBookmarked = !filterBookmarked)}
                  >
                    Bookmarked
                  </button>
                  <button
                    type="button"
                    class={['check-pill', { on: filterHasNotes }]}
                    onclick={() => (filterHasNotes = !filterHasNotes)}
                  >
                    Has notes
                  </button>
                  <button
                    type="button"
                    class={['check-pill', { on: filterHasTags }]}
                    onclick={() => (filterHasTags = !filterHasTags)}
                  >
                    Has tags
                  </button>
                </div>

                <div class="popover-foot">
                  <button type="button" class="chip-clear" onclick={() => clearFilter('all')}>
                    Reset filters
                  </button>
                  <button
                    type="button"
                    class="filter-trigger has-filters"
                    onclick={() => (filterPopoverOpen = false)}
                  >
                    Done
                  </button>
                </div>
              </div>
            {/if}
          </div>

          <VirtualList
            items={filteredItems}
            itemHeight={54}
            resetKey={filterResetKey}
            keyOf={(item) => itemKey(item.category, item.filename)}
          >
            {#snippet children(item)}
              {@const k = itemKey(item.category, item.filename)}
              {@const read = isEntryRead(readMap, item.filename)}
              {@const meta = study.articles[k]}
              {@const inList = study.readingList.some((r) => itemKey(r.category, r.filename) === k)}
              <div
                class={['vlist-row', { active: activeTabKey === k, 'is-read': read }]}
                role="button"
                tabindex="0"
                onclick={() => openArticle(item.category, item.filename)}
                onkeydown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    openArticle(item.category, item.filename);
                  }
                }}
              >
                <div class="row-markers">
                  <button
                    type="button"
                    class={['marker-btn', { read }]}
                    title={read ? 'Mark unread' : 'Mark read'}
                    onclick={(e) => void handleToggleRead(item.category, item.filename, e)}
                  >
                    <span class="marker-dot"></span>
                  </button>
                  {#if meta?.bookmarked}
                    <span class="bm-marker" title="Bookmarked">
                      <svg viewBox="0 0 24 24" width="11" height="11" fill="currentColor">
                        <path d="M6 4h12a1 1 0 0 1 1 1v15l-7-4-7 4V5a1 1 0 0 1 1-1z" />
                      </svg>
                    </span>
                  {/if}
                </div>

                <div class="row-body">
                  <div class="row-title" title={item.title}>{item.title}</div>
                  <div class="row-meta">
                    <span>{detailLine(item)}</span>
                    {#if (meta?.tags?.length ?? 0) > 0}
                      <span class="row-tag">
                        {meta!.tags![0]}{meta!.tags!.length > 1 ? ` +${meta!.tags!.length - 1}` : ''}
                      </span>
                    {/if}
                    {#if meta?.notes?.trim()}
                      <span class="row-tag">note</span>
                    {/if}
                  </div>
                </div>

                <div class="row-hover-actions">
                  <button
                    type="button"
                    class={['row-action-btn', { 'in-list': inList }]}
                    title={inList ? 'Remove from reading list' : 'Add to reading list'}
                    onclick={(e) =>
                      void handleToggleReadingList(
                        { category: item.category, filename: item.filename },
                        e,
                      )}
                  >
                    {inList ? '✓' : '+'}
                  </button>
                </div>
              </div>
            {/snippet}
          </VirtualList>
        </aside>

        {#if !sidebarCollapsed}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div class="resizer" title="Drag to resize" onmousedown={startSidebarResize}></div>
        {/if}

        <main class="reader-pane">
          {#if tabs.length > 0}
            <div class="tabbar" role="tablist" aria-label="Open articles">
              {#each tabs as tab (tab.key)}
                {@const info = itemByKey.get(tab.key)}
                {@const dirty = Boolean(dirtyMap[tab.key])}
                <div
                  class={['doc-tab', { active: tab.key === activeTabKey }]}
                  role="tab"
                  aria-selected={tab.key === activeTabKey}
                  tabindex="0"
                  title="{info?.title ?? tab.filename} (p.{tab.page}{dirty ? ' · Unsaved highlights' : ''})"
                  onclick={() => switchTab(tab.key)}
                  onkeydown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      switchTab(tab.key);
                    }
                  }}
                >
                  {#if dirty}
                    <span class="unsaved-dot" title="Unsaved highlights"></span>
                  {/if}
                  <span class="doc-tab-title">{info?.title ?? tab.filename}</span>
                  <span class="doc-tab-page">p.{tab.page}</span>
                  <button
                    type="button"
                    class="doc-tab-close"
                    title="Close tab"
                    onclick={(e) => {
                      e.stopPropagation();
                      requestCloseTab(tab.key);
                    }}
                  >
                    ×
                  </button>
                </div>
              {/each}
              <div
                class="tabbar-meta"
                title="At most {MAX_LOADED_VIEWERS} PDF viewers stay loaded; tabs with unsaved highlights are never unloaded."
              >
                {loadedTabs.length} loaded
              </div>
            </div>
          {/if}

          {#if activeTab && activeItem}
            {@const activeDirty = Boolean(dirtyMap[activeTab.key])}
            {@const activeRead = isEntryRead(readMap, activeTab.filename)}
            {@const pageIsBookmarked = (activeMeta.pageBookmarks ?? []).some(
              (b) => b.page === activeTab.page,
            )}
            <div class="context-bar">
              <span class="ctx-title" title={activeItem.title}>{activeItem.title}</span>
              <span class="ctx-meta">
                p.{activeTab.page}{activeTab.totalPages > 0 ? ` / ${activeTab.totalPages}` : ''}
              </span>

              <div class="ctx-actions">
                <button
                  type="button"
                  class={['tb-btn', { active: highlightActive }]}
                  title="Toggle PDF highlight tool"
                  onclick={() => {
                    highlightActive = viewerRefs[activeTab.key]?.toggleHighlightTool() ?? false;
                  }}
                >
                  <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2">
                    <path d="m9 11-6 6v3h9l3-3" />
                    <path d="m22 12-4.6 4.6a2 2 0 0 1-2.8 0l-5.2-5.2a2 2 0 0 1 0-2.8L14 4" />
                  </svg>
                  <span>Highlight</span>
                </button>

                <button
                  type="button"
                  class={['tb-btn', { 'primary-save': activeDirty }]}
                  title="Save highlights to PDF (Ctrl/Cmd+S)"
                  onclick={() => void viewerRefs[activeTab.key]?.save()}
                >
                  <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2">
                    <path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z" />
                    <path d="M17 21v-8H7v8M7 3v5h8" />
                  </svg>
                  <span>{activeDirty ? 'Save*' : 'Save'}</span>
                </button>

                <span class="ctx-sep"></span>

                <button
                  type="button"
                  class={['tb-btn', { active: activeRead }]}
                  title={activeRead ? 'Mark unread' : 'Mark read'}
                  onclick={() => void handleToggleRead(activeTab.category, activeTab.filename)}
                >
                  {activeRead ? 'Read' : 'Mark read'}
                </button>

                <button
                  type="button"
                  class={['tb-btn', { active: pageIsBookmarked }]}
                  title={pageIsBookmarked ? 'Remove page bookmark' : 'Bookmark current page'}
                  onclick={togglePageBookmarkQuick}
                >
                  <svg
                    viewBox="0 0 24 24"
                    width="13"
                    height="13"
                    fill={pageIsBookmarked ? 'currentColor' : 'none'}
                    stroke="currentColor"
                    stroke-width="2"
                  >
                    <path d="M6 4h12a1 1 0 0 1 1 1v15l-7-4-7 4V5a1 1 0 0 1 1-1z" />
                  </svg>
                </button>

                <button
                  type="button"
                  class={['tb-btn', { active: sidePanelOpen && sidePanelTab === 'organise' }]}
                  title="Bookmarks, tags & notes"
                  onclick={() => {
                    if (sidePanelOpen && sidePanelTab === 'organise') {
                      sidePanelOpen = false;
                    } else {
                      sidePanelOpen = true;
                      sidePanelTab = 'organise';
                    }
                  }}
                >
                  <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2">
                    <rect x="3" y="4" width="18" height="16" rx="2" />
                    <path d="M15 4v16" />
                  </svg>
                </button>

                <a
                  href={activeTab.pdfUrl}
                  target="_blank"
                  rel="noopener"
                  class="tb-btn"
                  title="Open raw PDF in new tab"
                >
                  ↗
                </a>

                <button
                  type="button"
                  class={['tb-btn', { active: focusMode }]}
                  title={focusMode ? 'Exit focus mode (Esc)' : 'Focus mode (F)'}
                  onclick={() => (focusMode = !focusMode)}
                >
                  {focusMode ? 'Exit Focus' : 'Focus'}
                </button>
              </div>
            </div>
          {/if}

          <div class="viewer-stage">
            {#if !activeTab}
              <div class="empty-state">
                <h3>Select an article to start reading</h3>
                <p>
                  Open any article from the list. Tabs remember their pages and return after a
                  restart.
                </p>
                <div class="empty-shortcuts">
                  <span><kbd>/</kbd> Search</span>
                  <span><kbd>F</kbd> Focus mode</span>
                  <span><kbd>Ctrl+S</kbd> Save highlights</span>
                </div>
              </div>
            {/if}

            {#each loadedTabs as tab (tab.key)}
              <PdfViewer
                bind:this={viewerRefs[tab.key]}
                category={tab.category}
                filename={tab.filename}
                title={itemByKey.get(tab.key)?.title ?? tab.filename}
                pdfUrl={tab.pdfUrl}
                initialPage={tab.page}
                active={tab.key === activeTabKey}
                onPageChange={(cur, total) => handleTabPageChange(tab, cur, total)}
                onDirtyChange={(dirty) => {
                  dirtyMap = { ...dirtyMap, [tab.key]: dirty };
                }}
                onToggleFocus={() => (focusMode = !focusMode)}
                onExitFocus={() => {
                  if (focusMode) focusMode = false;
                }}
                onFocusSearch={() => {
                  focusMode = false;
                  view = 'reader';
                  searchInputEl?.focus();
                }}
                onToast={(kind, text) => showToast(kind, text)}
                onUnauthorized={() => {
                  authState = 'login';
                }}
              />
            {/each}
          </div>
        </main>

        {#if sidePanelOpen}
          <SidePanel
            panelTab={sidePanelTab}
            onPanelTabChange={(t) => (sidePanelTab = t)}
            {activeItem}
            activePage={activeTab?.page ?? 1}
            {activeMeta}
            {allTags}
            readingList={study.readingList}
            {resolveItem}
            onUpdateMeta={(item, patch) => void handleUpdateMeta(item, patch)}
            onJumpPage={(pg) => {
              if (activeTabKey) viewerRefs[activeTabKey]?.goToPage(pg);
            }}
            onOpenRef={(ref) => openArticle(ref.category, ref.filename)}
            onToggleReadingList={(ref) => void handleToggleReadingList(ref)}
            onMoveReadingList={(idx, delta) => void handleMoveReadingList(idx, delta)}
            onClose={() => (sidePanelOpen = false)}
          />
        {/if}
      </div>
    {/if}

    {#if closeModalKey}
      {@const closingItem = itemByKey.get(closeModalKey)}
      <div class="modal-backdrop">
        <div class="modal" role="dialog" aria-modal="true">
          <h3>Unsaved highlights</h3>
          <p>
            <strong>{closingItem?.title ?? closeModalKey}</strong> has unsaved highlights. Closing
            without saving will discard them.
          </p>
          <div class="modal-actions">
            <button type="button" class="btn-secondary" onclick={() => (closeModalKey = null)}>
              Cancel
            </button>
            <button
              type="button"
              class="btn-danger"
              onclick={() => {
                if (closeModalKey) actuallyCloseTab(closeModalKey);
              }}
            >
              Discard &amp; close
            </button>
            <button type="button" class="btn-accent" onclick={() => void saveAndCloseModalTab()}>
              Save &amp; close
            </button>
          </div>
        </div>
      </div>
    {/if}

    {#if toast}
      <div class={['toast', `toast-${toast.kind}`]} role="status" aria-live="polite">
        {toast.text}
      </div>
    {/if}
  </div>
{/if}

<style>
  .boot-screen {
    height: 100vh;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    font-size: 13px;
  }

  .app {
    display: flex;
    flex-direction: column;
    height: 100vh;
    width: 100vw;
    overflow: hidden;
  }

  /* ---------- Top bar ---------- */
  .topbar {
    height: var(--topbar-h);
    min-height: var(--topbar-h);
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border);
    display: flex;
    align-items: center;
    padding: 0 var(--s3);
    gap: var(--s3);
    z-index: 20;
    user-select: none;
  }

  .brand {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-weight: 600;
    font-size: 13px;
    letter-spacing: -0.01em;
    white-space: nowrap;
    padding-right: var(--s3);
    border-right: 1px solid var(--border);
  }

  .brand-dot {
    width: 8px;
    height: 8px;
    border-radius: 2px;
    background: var(--accent);
  }

  .cat-tabs {
    display: flex;
    align-items: center;
    gap: 2px;
    height: 100%;
  }

  .cat-tab {
    position: relative;
    height: 100%;
    padding: 0 var(--s3);
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
    font-weight: 500;
    color: var(--text-secondary);
    white-space: nowrap;
  }

  .cat-tab:hover {
    color: var(--text);
  }

  .cat-tab.active {
    color: var(--text);
  }

  .cat-tab.active::after {
    content: '';
    position: absolute;
    left: var(--s2);
    right: var(--s2);
    bottom: 0;
    height: 2px;
    background: var(--accent);
    border-radius: 2px 2px 0 0;
  }

  .cat-count {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .cat-tab.active .cat-count {
    color: var(--accent);
  }

  .search-wrap {
    flex: 1;
    max-width: 440px;
    min-width: 140px;
    margin-left: auto;
    position: relative;
    display: flex;
    align-items: center;
  }

  .search-icon {
    position: absolute;
    left: 9px;
    width: 14px;
    height: 14px;
    color: var(--text-muted);
    pointer-events: none;
  }

  .search-input {
    width: 100%;
    height: 28px;
    background: var(--bg-base);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 0 50px 0 30px;
    font-size: 12.5px;
  }

  .search-input::placeholder {
    color: var(--text-muted);
  }

  .search-input:focus {
    border-color: var(--accent);
    outline: none;
  }

  .search-clear {
    position: absolute;
    right: 26px;
    color: var(--text-muted);
    padding: 2px 4px;
    font-size: 14px;
    line-height: 1;
  }

  .search-clear:hover {
    color: var(--text);
  }

  .search-kbd {
    position: absolute;
    right: 6px;
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    border: 1px solid var(--border);
    border-radius: 3px;
    padding: 0 5px;
    line-height: 16px;
    pointer-events: none;
  }

  .top-actions {
    display: flex;
    align-items: center;
    gap: 4px;
  }

  .icon-btn {
    height: 28px;
    padding: 0 var(--s2);
    border-radius: var(--radius-md);
    border: 1px solid transparent;
    color: var(--text-secondary);
    font-size: 12px;
    font-weight: 500;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    white-space: nowrap;
  }

  .icon-btn:hover {
    background: var(--bg-hover);
    color: var(--text);
  }

  .icon-btn.active {
    background: var(--accent-dim);
    color: var(--accent);
    border-color: var(--accent-border);
  }

  .icon-btn svg {
    width: 14px;
    height: 14px;
    flex-shrink: 0;
  }

  .btn-badge {
    font-family: var(--font-mono);
    font-size: 10px;
    padding: 0 4px;
    border-radius: 8px;
    background: var(--bg-elevated);
    color: var(--text-secondary);
    line-height: 15px;
  }

  .icon-btn.active .btn-badge {
    background: rgba(45, 212, 191, 0.22);
    color: var(--accent);
  }

  /* ---------- Workspace ---------- */
  .workspace {
    flex: 1;
    display: flex;
    min-height: 0;
    overflow: hidden;
  }

  /* ---------- Sidebar ---------- */
  .sidebar {
    min-width: 240px;
    max-width: 560px;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    border-right: 1px solid var(--border);
    flex-shrink: 0;
    overflow: hidden;
  }

  .sidebar.collapsed {
    display: none;
  }

  .resizer {
    width: 5px;
    cursor: col-resize;
    flex-shrink: 0;
    margin-left: -2px;
    margin-right: -3px;
    z-index: 15;
  }

  .resizer:hover {
    background: var(--accent);
    opacity: 0.45;
  }

  .sidebar-head {
    padding: var(--s2) var(--s3);
    border-bottom: 1px solid var(--border);
    display: flex;
    flex-direction: column;
    gap: 6px;
    position: relative;
  }

  .sidebar-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
  }

  .result-summary {
    font-size: 11.5px;
    color: var(--text-muted);
    font-family: var(--font-mono);
  }

  .err-text {
    font-size: 11.5px;
    color: var(--danger);
  }

  .filter-trigger {
    height: 26px;
    padding: 0 8px;
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    font-size: 11.5px;
    color: var(--text-secondary);
    display: inline-flex;
    align-items: center;
    gap: 5px;
    background: var(--bg-base);
  }

  .filter-trigger:hover {
    border-color: var(--border-strong);
    color: var(--text);
  }

  .filter-trigger.has-filters {
    border-color: var(--accent-border);
    color: var(--accent);
    background: var(--accent-dim);
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    align-items: center;
  }

  .chip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 20px;
    padding: 0 6px;
    font-size: 11px;
    border-radius: var(--radius-sm);
    background: var(--accent-dim);
    border: 1px solid var(--accent-border);
    color: var(--accent);
  }

  .chip button {
    font-size: 12px;
    line-height: 1;
    color: var(--accent);
    opacity: 0.75;
  }

  .chip button:hover {
    opacity: 1;
  }

  .chip-clear {
    font-size: 11px;
    color: var(--text-muted);
    padding: 0 4px;
  }

  .chip-clear:hover {
    color: var(--text);
  }

  .filter-popover {
    position: absolute;
    top: 40px;
    left: var(--s3);
    right: var(--s3);
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-lg);
    padding: var(--s3);
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.55);
    z-index: 30;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }

  .filter-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--s2);
  }

  .filter-field {
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .filter-field.full {
    grid-column: 1 / -1;
  }

  .filter-field label {
    font-size: 10.5px;
    color: var(--text-muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .filter-field select {
    height: 28px;
    background: var(--bg-base);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    padding: 0 6px;
    font-size: 12px;
  }

  .filter-checks {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .check-pill {
    display: inline-flex;
    align-items: center;
    height: 24px;
    padding: 0 8px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border);
    background: var(--bg-base);
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .check-pill.on {
    border-color: var(--accent-border);
    background: var(--accent-dim);
    color: var(--accent);
  }

  .popover-foot {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding-top: 6px;
    border-top: 1px solid var(--border);
  }

  /* ---------- Virtualized list rows ---------- */
  .vlist-row {
    height: 100%;
    padding: 7px 12px;
    border-bottom: 1px solid rgba(37, 43, 54, 0.55);
    display: flex;
    align-items: center;
    gap: 8px;
    cursor: pointer;
  }

  .vlist-row:hover {
    background: var(--bg-hover);
  }

  .vlist-row.active {
    background: var(--bg-active);
    box-shadow: inset 2px 0 0 var(--accent);
  }

  .row-markers {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 4px;
    width: 18px;
    flex-shrink: 0;
  }

  .marker-btn {
    width: 16px;
    height: 16px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 3px;
  }

  .marker-btn:hover {
    background: rgba(255, 255, 255, 0.08);
  }

  .marker-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    border: 1.5px solid var(--text-muted);
  }

  .marker-btn.read .marker-dot {
    background: var(--accent);
    border-color: var(--accent);
  }

  .bm-marker {
    color: var(--accent);
    display: flex;
  }

  .row-body {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .row-title {
    font-size: 12.5px;
    font-weight: 500;
    color: var(--text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .vlist-row.is-read .row-title {
    color: var(--text-secondary);
  }

  .row-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
    color: var(--text-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .row-tag {
    font-size: 10px;
    padding: 0 4px;
    border-radius: 3px;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    color: var(--text-secondary);
  }

  .row-hover-actions {
    display: none;
    flex-shrink: 0;
  }

  .vlist-row:hover .row-hover-actions {
    display: flex;
  }

  .row-action-btn {
    width: 22px;
    height: 22px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: var(--radius-sm);
    color: var(--text-secondary);
  }

  .row-action-btn:hover {
    background: var(--bg-elevated);
    color: var(--accent);
  }

  .row-action-btn.in-list {
    color: var(--accent);
  }

  /* ---------- Reader pane & tabs ---------- */
  .reader-pane {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg-base);
    overflow: hidden;
  }

  .tabbar {
    height: var(--tabbar-h);
    min-height: var(--tabbar-h);
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border);
    display: flex;
    align-items: stretch;
    overflow-x: auto;
    padding: 0 4px;
    gap: 1px;
  }

  .doc-tab {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 10px;
    max-width: 230px;
    min-width: 110px;
    border-right: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-secondary);
    font-size: 12px;
    cursor: pointer;
    flex-shrink: 0;
    user-select: none;
  }

  .doc-tab:hover {
    background: var(--bg-hover);
    color: var(--text);
  }

  .doc-tab.active {
    background: var(--bg-base);
    color: var(--text);
    box-shadow: inset 0 2px 0 var(--accent);
  }

  .doc-tab-title {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .doc-tab-page {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .unsaved-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--warn);
    flex-shrink: 0;
  }

  .doc-tab-close {
    width: 16px;
    height: 16px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 3px;
    color: var(--text-muted);
    font-size: 13px;
    flex-shrink: 0;
  }

  .doc-tab-close:hover {
    background: var(--bg-elevated);
    color: var(--text);
  }

  .tabbar-meta {
    margin-left: auto;
    display: flex;
    align-items: center;
    padding: 0 8px;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    white-space: nowrap;
    flex-shrink: 0;
  }

  .context-bar {
    height: var(--toolbar-h);
    min-height: var(--toolbar-h);
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border);
    display: flex;
    align-items: center;
    padding: 0 var(--s3);
    gap: 8px;
    user-select: none;
  }

  .ctx-title {
    font-size: 12px;
    font-weight: 500;
    color: var(--text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
    flex: 1;
  }

  .ctx-meta {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
    white-space: nowrap;
  }

  .ctx-actions {
    display: flex;
    align-items: center;
    gap: 3px;
    flex-shrink: 0;
  }

  .ctx-sep {
    width: 1px;
    height: 16px;
    background: var(--border);
    margin: 0 3px;
  }

  .tb-btn {
    height: 24px;
    min-width: 24px;
    padding: 0 7px;
    border-radius: var(--radius-sm);
    color: var(--text-secondary);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    font-size: 11.5px;
    border: 1px solid transparent;
    text-decoration: none;
    white-space: nowrap;
  }

  .tb-btn:hover {
    background: var(--bg-hover);
    color: var(--text);
  }

  .tb-btn.active {
    background: var(--accent-dim);
    color: var(--accent);
    border-color: var(--accent-border);
  }

  .tb-btn.primary-save {
    background: var(--accent);
    color: #0b1114;
    font-weight: 600;
  }

  .viewer-stage {
    flex: 1;
    position: relative;
    min-height: 0;
    background: #0a0c0f;
  }

  .empty-state {
    height: 100%;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    padding: var(--s6);
    gap: var(--s2);
  }

  .empty-state h3 {
    font-size: 15px;
    font-weight: 600;
  }

  .empty-state p {
    max-width: 360px;
    font-size: 12.5px;
    color: var(--text-muted);
    line-height: 1.5;
  }

  .empty-shortcuts {
    display: flex;
    gap: var(--s3);
    margin-top: var(--s2);
    font-size: 11.5px;
    color: var(--text-muted);
  }

  /* ---------- Focus mode ---------- */
  .app.focus-mode .topbar,
  .app.focus-mode .sidebar,
  .app.focus-mode .resizer,
  .app.focus-mode .tabbar,
  .app.focus-mode :global(.side-panel) {
    display: none !important;
  }

  /* ---------- Modal & toast ---------- */
  .modal-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.65);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 100;
  }

  .modal {
    width: 390px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-lg);
    padding: 20px;
    box-shadow: 0 20px 60px rgba(0, 0, 0, 0.6);
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .modal h3 {
    font-size: 14.5px;
    font-weight: 600;
  }

  .modal p {
    font-size: 12.5px;
    color: var(--text-secondary);
    line-height: 1.5;
  }

  .modal-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }

  .btn-secondary {
    height: 30px;
    padding: 0 12px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    font-size: 12px;
  }

  .btn-secondary:hover {
    color: var(--text);
    background: var(--bg-hover);
  }

  .btn-danger {
    height: 30px;
    padding: 0 12px;
    border-radius: var(--radius-sm);
    background: var(--danger-dim);
    border: 1px solid rgba(248, 113, 113, 0.4);
    color: var(--danger);
    font-size: 12px;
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

  .toast {
    position: fixed;
    bottom: 18px;
    right: 18px;
    z-index: 120;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text);
    padding: 8px 14px;
    border-radius: var(--radius-md);
    font-size: 12px;
    box-shadow: 0 8px 28px rgba(0, 0, 0, 0.5);
  }

  .toast-success {
    border-color: var(--accent-border);
  }

  .toast-error {
    border-color: rgba(248, 113, 113, 0.55);
    color: var(--danger);
  }
</style>
