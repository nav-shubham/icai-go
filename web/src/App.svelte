<script lang="ts">
  import { onMount } from 'svelte';
  import Login from './lib/Login.svelte';
  import PdfViewer from './lib/PdfViewer.svelte';
  import VirtualList from './lib/VirtualList.svelte';
  import {
    UnauthorizedError,
    fetchIndex,
    fetchReadStatus,
    logout,
    savePage,
    toggleRead,
  } from './lib/api';
  import {
    MONTH_NAMES,
    MONTH_SHORT,
    getLastPage,
    isEntryRead,
    type Category,
    type JournalEntry,
    type JournalIndex,
    type ReadStateMap,
  } from './lib/types';

  const TABS: { id: Category; label: string }[] = [
    { id: 'student', label: '🎓 Student Journal' },
    { id: 'member', label: '💼 Member Journal' },
    { id: 'cs_member', label: '🏢 CS Journal' },
    { id: 'expert', label: '⚖️ Expert Advisory' },
  ];

  let authState: 'checking' | 'login' | 'ready' = $state('checking');
  let loadError = $state('');

  let db: JournalIndex = $state({ student: [], member: [], cs_member: [], expert: [] });
  let readMap: ReadStateMap = $state({});

  let activeCategory: Category = $state('student');
  let searchQuery = $state('');
  let selectedYear = $state('');
  let selectedMonth = $state('');
  let selectedVolume = $state('');
  let selectedRead = $state('');
  let directOpen = $state(false);
  let sidebarCollapsed = $state(false);

  let activeItem: JournalEntry | null = $state(null);
  let activePdfUrl = $state('');
  let viewerPage = $state<{ current: number; total: number } | null>(null);

  let categoryItems = $derived(db[activeCategory] ?? []);

  let availableYears = $derived.by(() => {
    if (activeCategory === 'expert') return [];
    const set = new Set<string>();
    for (const item of categoryItems) {
      if (item.year) set.add(item.year);
    }
    return [...set].sort((a, b) => b.localeCompare(a));
  });

  let availableMonths = $derived.by(() => {
    if (activeCategory === 'expert') return [];
    const set = new Set<string>();
    for (const item of categoryItems) {
      if (item.month) set.add(item.month);
    }
    return [...set].sort();
  });

  let availableVolumes = $derived.by(() => {
    if (activeCategory !== 'expert') return [];
    const set = new Set<string>();
    for (const item of categoryItems) {
      if (item.volume) set.add(item.volume);
    }
    return [...set].sort();
  });

  let filteredItems = $derived.by(() => {
    const q = searchQuery.trim().toLowerCase();
    const list = categoryItems.filter((item) => {
      if (q) {
        const hitTitle = item.title.toLowerCase().includes(q);
        const hitFile = item.filename.toLowerCase().includes(q);
        if (!hitTitle && !hitFile) return false;
      }
      if (activeCategory === 'expert') {
        if (selectedVolume && item.volume !== selectedVolume) return false;
      } else {
        if (selectedYear && item.year !== selectedYear) return false;
        if (selectedMonth && item.month !== selectedMonth) return false;
      }
      if (selectedRead === 'read' && !isEntryRead(readMap, item.filename)) return false;
      if (selectedRead === 'unread' && isEntryRead(readMap, item.filename)) return false;
      return true;
    });

    if (activeCategory === 'expert') {
      list.sort((a, b) => {
        const volCmp = (a.volume ?? '').localeCompare(b.volume ?? '');
        if (volCmp !== 0) return volCmp;
        return (a.query_num ?? 0) - (b.query_num ?? 0);
      });
    } else {
      list.sort((a, b) => {
        const yearCmp = (b.year ?? '').localeCompare(a.year ?? '');
        if (yearCmp !== 0) return yearCmp;
        const monthCmp = (b.month ?? '').localeCompare(a.month ?? '');
        if (monthCmp !== 0) return monthCmp;
        return (a.page ?? 0) - (b.page ?? 0);
      });
    }
    return list;
  });

  let readCountInCategory = $derived.by(() => {
    let count = 0;
    for (const item of categoryItems) {
      if (isEntryRead(readMap, item.filename)) count += 1;
    }
    return count;
  });

  let filterResetKey = $derived(
    `${activeCategory}|${searchQuery}|${selectedYear}|${selectedMonth}|${selectedVolume}|${selectedRead}`,
  );

  async function loadLibrary() {
    loadError = '';
    try {
      const [status, index] = await Promise.all([fetchReadStatus(), fetchIndex()]);
      readMap = status;
      db = index;
      authState = 'ready';
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        authState = 'login';
        return;
      }
      loadError = err instanceof Error ? err.message : 'Failed to load library database.';
      authState = 'ready';
    }
  }

  onMount(() => {
    directOpen = sessionStorage.getItem('directOpen') === 'true';
    void loadLibrary();
  });

  function switchCategory(cat: Category) {
    activeCategory = cat;
    searchQuery = '';
    selectedYear = '';
    selectedMonth = '';
    selectedVolume = '';
    selectedRead = '';
    closeViewer();
  }

  function handleDirectOpenChange() {
    sessionStorage.setItem('directOpen', String(directOpen));
  }

  function openArticle(item: JournalEntry) {
    const pdfUrl = `/pdf/${activeCategory}/${encodeURIComponent(item.filename)}?t=${Date.now()}`;
    if (directOpen) {
      window.open(pdfUrl, '_blank', 'noopener');
      return;
    }
    activeItem = item;
    activePdfUrl = pdfUrl;
    viewerPage = null;
    sidebarCollapsed = true;
  }

  function closeViewer() {
    activeItem = null;
    activePdfUrl = '';
    viewerPage = null;
    sidebarCollapsed = false;
  }

  async function handleToggleRead(item: JournalEntry, e: MouseEvent) {
    e.stopPropagation();
    const currentlyRead = isEntryRead(readMap, item.filename);
    const nextRead = !currentlyRead;
    const page = getLastPage(readMap, item.filename);
    readMap = { ...readMap, [item.filename]: { isRead: nextRead, page } };

    try {
      if (nextRead) {
        await savePage(item.filename, page, true);
      } else {
        const serverRead = await toggleRead(item.filename);
        readMap = { ...readMap, [item.filename]: { isRead: serverRead, page } };
      }
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        authState = 'login';
        return;
      }
      // Revert on failure
      readMap = { ...readMap, [item.filename]: { isRead: currentlyRead, page } };
      console.error('Failed to toggle read status', err);
    }
  }

  function updateReadEntry(filename: string, page: number, isRead: boolean) {
    const alreadyRead = isEntryRead(readMap, filename);
    readMap = { ...readMap, [filename]: { isRead: alreadyRead || isRead, page } };
  }

  async function handleLogout() {
    try {
      await logout();
    } catch (err) {
      console.error('Logout failed', err);
    }
    closeViewer();
    authState = 'login';
  }
</script>

{#if authState === 'checking'}
  <div class="boot-screen">Loading ICAI Knowledge Hub…</div>
{:else if authState === 'login'}
  <Login onSuccess={() => void loadLibrary()} />
{:else}
  <div class={['shell', { 'viewer-active': activeItem !== null }]}>
    <header>
      <div class="logo-section">
        <h1>ICAI Knowledge Hub</h1>
        <span>Research &amp; Reading Vault</span>
      </div>

      <div class="header-right">
        <div class="tabs" role="tablist" aria-label="Library categories">
          {#each TABS as tab (tab.id)}
            <button
              type="button"
              class={['tab-btn', { active: activeCategory === tab.id }]}
              role="tab"
              aria-selected={activeCategory === tab.id}
              onclick={() => switchCategory(tab.id)}
            >
              <span>{tab.label}</span>
              <span class="tab-count">{db[tab.id]?.length ?? 0}</span>
            </button>
          {/each}
        </div>

        <button type="button" class="logout-btn" onclick={handleLogout}>🚪 Logout</button>
      </div>
    </header>

    <div class={['workspace', { 'sidebar-collapsed': sidebarCollapsed }]}>
      <aside class="library-panel">
        <div class="search-area">
          <div class="search-box">
            <input
              type="text"
              class="search-input"
              placeholder="Search by article title or keywords..."
              bind:value={searchQuery}
            />
          </div>

          <div class="filter-controls">
            {#if activeCategory === 'expert'}
              <select class="filter-select" aria-label="Filter by volume" bind:value={selectedVolume}>
                <option value="">All Volumes</option>
                {#each availableVolumes as vol (vol)}
                  <option value={vol}>{vol}</option>
                {/each}
              </select>
            {:else}
              <select class="filter-select" aria-label="Filter by year" bind:value={selectedYear}>
                <option value="">All Years</option>
                {#each availableYears as y (y)}
                  <option value={y}>{y}</option>
                {/each}
              </select>
              <select class="filter-select" aria-label="Filter by month" bind:value={selectedMonth}>
                <option value="">All Months</option>
                {#each availableMonths as m (m)}
                  <option value={m}>{MONTH_NAMES[m] ?? m}</option>
                {/each}
              </select>
            {/if}

            <select class="filter-select" aria-label="Filter by read status" bind:value={selectedRead}>
              <option value="">All Statuses</option>
              <option value="unread">Unread Only</option>
              <option value="read">Read Only</option>
            </select>
          </div>

          <div class="toggle-row">
            <span>🚀 Open in New Tab directly</span>
            <label class="switch">
              <input type="checkbox" bind:checked={directOpen} onchange={handleDirectOpenChange} />
              <span class="slider"></span>
            </label>
          </div>
        </div>

        <div class="list-counter">
          {#if loadError}
            <span class="error-text">{loadError}</span>
          {:else}
            <span>Showing {filteredItems.length} entries</span>
            <span class="counter-muted">• {readCountInCategory} read</span>
          {/if}
        </div>

        <VirtualList
          items={filteredItems}
          itemHeight={104}
          gap={10}
          resetKey={filterResetKey}
          keyOf={(item) => `${activeCategory}:${item.filename}`}
        >
          {#snippet children(item)}
            <div
              class={['card', { active: activeItem?.filename === item.filename }]}
              role="button"
              tabindex="0"
              onclick={() => openArticle(item)}
              onkeydown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  openArticle(item);
                }
              }}
            >
              <div class="card-meta">
                <button
                  type="button"
                  class={['badge', isEntryRead(readMap, item.filename) ? 'badge-read' : 'badge-unread']}
                  onclick={(e) => void handleToggleRead(item, e)}
                >
                  {isEntryRead(readMap, item.filename) ? '✓ Read' : '● Unread'}
                </button>

                {#if activeCategory === 'expert'}
                  <span class="badge badge-expert">EAC Compendium</span>
                  <span class="badge badge-date">{item.volume}</span>
                  <span class="badge badge-date">Query {item.query_num}</span>
                {:else if activeCategory === 'cs_member'}
                  <span class="badge badge-cs">CS Member Journal</span>
                  <span class="badge badge-date">
                    {MONTH_SHORT[item.month ?? ''] ?? item.month} {item.year}
                  </span>
                {:else}
                  <span class="badge {activeCategory === 'student' ? 'badge-student' : 'badge-member'}">
                    {activeCategory === 'student' ? 'Student Journal' : 'Member Journal'}
                  </span>
                  <span class="badge badge-date">
                    {MONTH_SHORT[item.month ?? ''] ?? item.month} {item.year}
                  </span>
                  <span class="badge badge-date">Page {item.page}</span>
                {/if}
              </div>
              <div class="card-title" title={item.title}>{item.title}</div>
            </div>
          {/snippet}
        </VirtualList>
      </aside>

      <main class="reader-panel">
        {#if !activeItem}
          <div class="empty-state">
            <div class="empty-icon">📚</div>
            <h3>Welcome to your Library</h3>
            <p>
              Select any split topic, article, or expert query from the list on the left to read it
              in the integrated panel.
            </p>
          </div>
        {:else}
          <div class="viewer-container">
            <div class="viewer-header">
              <div class="viewer-title-area">
                <h2 class="viewer-title" title={activeItem.title}>{activeItem.title}</h2>
                <div class="viewer-meta">
                  {#if activeCategory === 'expert'}
                    <span class="badge badge-expert">Expert Advisory Opinion</span>
                    <span class="badge badge-date">{activeItem.volume}</span>
                    <span class="badge badge-date">Query No. {activeItem.query_num}</span>
                  {:else if activeCategory === 'cs_member'}
                    <span class="badge badge-cs">CS Member Journal</span>
                    <span class="badge badge-date">{activeItem.month}/{activeItem.year}</span>
                  {:else}
                    <span class="badge {activeCategory === 'student' ? 'badge-student' : 'badge-member'}">
                      {activeCategory === 'student' ? 'Student Journal' : 'Member Journal'}
                    </span>
                    <span class="badge badge-date">{activeItem.month}/{activeItem.year}</span>
                    <span class="badge badge-date">Starts at Page {activeItem.page}</span>
                  {/if}
                  {#if viewerPage}
                    <span class="badge badge-page-live">
                      Page {viewerPage.current} / {viewerPage.total}
                    </span>
                  {/if}
                </div>
              </div>
              <div class="viewer-actions">
                <button
                  type="button"
                  class="viewer-btn btn-sidebar"
                  onclick={() => (sidebarCollapsed = !sidebarCollapsed)}
                >
                  📖 Sidebar
                </button>
                <button type="button" class="viewer-btn btn-close" onclick={closeViewer}>
                  ✕ Close
                </button>
                <a href={activePdfUrl} target="_blank" rel="noopener" class="viewer-btn">
                  ↗️ New Tab
                </a>
              </div>
            </div>

            <PdfViewer
              category={activeCategory}
              filename={activeItem.filename}
              title={activeItem.title}
              pdfUrl={activePdfUrl}
              initialPage={getLastPage(readMap, activeItem.filename)}
              onPageChange={(current, total) => {
                viewerPage = { current, total };
              }}
              onAutoRead={(file, page) => updateReadEntry(file, page, true)}
              onSavePageSynced={(file, page, isRead) => updateReadEntry(file, page, isRead)}
              onUnauthorized={() => {
                closeViewer();
                authState = 'login';
              }}
            />
          </div>
        {/if}
      </main>
    </div>
  </div>
{/if}

<style>
  .boot-screen {
    height: 100vh;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--text-secondary);
    font-family: var(--font-display);
  }

  .shell {
    height: 100vh;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  header {
    background: var(--bg-card);
    border-bottom: 1px solid var(--border-color);
    padding: 0 1.5rem;
    height: 60px;
    display: flex;
    justify-content: space-between;
    align-items: center;
    backdrop-filter: blur(10px);
    flex-shrink: 0;
    overflow: hidden;
    transition: height 0.25s ease, opacity 0.25s ease, border-bottom-width 0.25s ease;
  }

  .shell.viewer-active header {
    height: 0;
    opacity: 0;
    border-bottom-width: 0;
  }

  .logo-section h1 {
    font-family: var(--font-display);
    font-size: 1.35rem;
    font-weight: 800;
    letter-spacing: -0.02em;
    background: var(--accent-gradient);
    -webkit-background-clip: text;
    background-clip: text;
    -webkit-text-fill-color: transparent;
  }

  .logo-section span {
    font-size: 0.68rem;
    font-weight: 500;
    letter-spacing: 0.1em;
    text-transform: uppercase;
    color: var(--text-muted);
    display: block;
  }

  .header-right {
    display: flex;
    gap: 1.25rem;
    align-items: center;
  }

  .tabs {
    display: flex;
    background: hsla(223, 25%, 5%, 0.45);
    border: 1px solid var(--border-color);
    border-radius: 30px;
    padding: 0.2rem;
    gap: 0.2rem;
  }

  .tab-btn {
    background: transparent;
    border: none;
    color: var(--text-secondary);
    font-family: var(--font-display);
    font-size: 0.84rem;
    font-weight: 600;
    padding: 0.42rem 0.95rem;
    border-radius: 25px;
    cursor: pointer;
    transition: var(--transition-smooth);
    display: flex;
    align-items: center;
    gap: 0.45rem;
    white-space: nowrap;
  }

  .tab-btn:hover {
    color: var(--text-primary);
    background: hsla(223, 20%, 25%, 0.3);
  }

  .tab-btn.active {
    color: var(--bg-main);
    background: var(--accent-gradient);
    box-shadow: var(--accent-glow);
  }

  .tab-count {
    font-size: 0.7rem;
    font-weight: 600;
    opacity: 0.75;
    padding: 0.05rem 0.38rem;
    border-radius: 10px;
    background: hsla(0, 0%, 0%, 0.18);
  }

  .logout-btn {
    background: hsla(0, 70%, 45%, 0.12);
    color: hsl(0, 85%, 65%);
    border: 1px solid hsla(0, 70%, 45%, 0.3);
    padding: 0.48rem 0.85rem;
    border-radius: 6px;
    cursor: pointer;
    font-family: var(--font-sans);
    font-size: 0.8rem;
    font-weight: 600;
    transition: var(--transition-smooth);
  }

  .logout-btn:hover {
    background: hsla(0, 70%, 45%, 0.22);
  }

  .workspace {
    display: flex;
    flex: 1;
    overflow: hidden;
  }

  .library-panel {
    width: 420px;
    border-right: 1px solid var(--border-color);
    display: flex;
    flex-direction: column;
    background: hsla(222, 28%, 9%, 0.55);
    flex-shrink: 0;
    overflow: hidden;
    transition: width 0.28s cubic-bezier(0.4, 0, 0.2, 1), opacity 0.22s ease,
      border-right-width 0.28s ease;
  }

  .workspace.sidebar-collapsed .library-panel {
    width: 0;
    opacity: 0;
    border-right-width: 0;
  }

  .search-area {
    padding: 1rem 1rem 0.85rem;
    border-bottom: 1px solid var(--border-color);
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
  }

  .search-box {
    position: relative;
  }

  .search-box::before {
    content: '🔍';
    position: absolute;
    left: 0.8rem;
    top: 50%;
    transform: translateY(-50%);
    font-size: 0.85rem;
    opacity: 0.65;
    pointer-events: none;
  }

  .search-input {
    width: 100%;
    background: hsla(223, 25%, 5%, 0.65);
    border: 1px solid var(--border-color);
    border-radius: 8px;
    color: var(--text-primary);
    font-family: var(--font-sans);
    font-size: 0.88rem;
    padding: 0.7rem 0.9rem 0.7rem 2.3rem;
    outline: none;
    transition: var(--transition-smooth);
  }

  .search-input:focus {
    border-color: var(--accent-primary);
    box-shadow: 0 0 10px hsla(180, 75%, 48%, 0.16);
  }

  .filter-controls {
    display: flex;
    gap: 0.45rem;
  }

  .filter-select {
    flex: 1;
    min-width: 0;
    background: hsla(223, 25%, 5%, 0.65);
    border: 1px solid var(--border-color);
    border-radius: 8px;
    color: var(--text-secondary);
    font-family: var(--font-sans);
    font-size: 0.82rem;
    padding: 0.52rem 0.6rem;
    outline: none;
    cursor: pointer;
  }

  .filter-select:focus {
    border-color: var(--accent-primary);
  }

  .filter-select option {
    background-color: var(--bg-main);
    color: var(--text-primary);
  }

  .toggle-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0.4rem 0.6rem;
    background: hsla(223, 25%, 5%, 0.35);
    border-radius: 8px;
    border: 1px solid var(--border-color);
    font-size: 0.8rem;
    color: var(--text-secondary);
  }

  .switch {
    position: relative;
    display: inline-block;
    width: 34px;
    height: 18px;
  }

  .switch input {
    opacity: 0;
    width: 0;
    height: 0;
  }

  .slider {
    position: absolute;
    cursor: pointer;
    inset: 0;
    background-color: hsla(223, 20%, 30%, 0.6);
    transition: 0.25s;
    border-radius: 20px;
    border: 1px solid var(--border-color);
  }

  .slider::before {
    position: absolute;
    content: '';
    height: 12px;
    width: 12px;
    left: 2px;
    bottom: 2px;
    background-color: var(--text-primary);
    transition: 0.25s;
    border-radius: 50%;
  }

  .switch input:checked + .slider {
    background-color: var(--accent-primary);
    box-shadow: 0 0 8px hsla(180, 75%, 48%, 0.4);
  }

  .switch input:checked + .slider::before {
    transform: translateX(16px);
  }

  .list-counter {
    font-size: 0.78rem;
    color: var(--text-muted);
    font-weight: 500;
    padding: 0.65rem 1.1rem 0.5rem;
    display: flex;
    gap: 0.45rem;
    align-items: center;
  }

  .counter-muted {
    opacity: 0.8;
  }

  .error-text {
    color: hsl(0, 82%, 66%);
  }

  .card {
    height: 100%;
    background: var(--bg-card);
    border: 1px solid var(--border-color);
    border-radius: 12px;
    padding: 0.85rem 0.95rem;
    cursor: pointer;
    transition: var(--transition-smooth);
    position: relative;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 0.45rem;
  }

  .card::before {
    content: '';
    position: absolute;
    left: 0;
    top: 0;
    bottom: 0;
    width: 4px;
    background: transparent;
  }

  .card:hover {
    background: var(--bg-card-hover);
    border-color: var(--border-hover);
  }

  .card.active {
    background: hsla(223, 25%, 20%, 0.92);
    border-color: var(--accent-primary);
  }

  .card.active::before {
    background: var(--accent-gradient);
  }

  .card-meta {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    flex-wrap: nowrap;
    overflow: hidden;
  }

  .card-title {
    font-size: 0.9rem;
    font-weight: 500;
    line-height: 1.35;
    color: var(--text-primary);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    word-break: break-word;
  }

  .reader-panel {
    flex: 1;
    display: flex;
    flex-direction: column;
    background: var(--bg-reader);
    min-width: 0;
  }

  .empty-state {
    flex: 1;
    display: flex;
    flex-direction: column;
    justify-content: center;
    align-items: center;
    gap: 1.2rem;
    padding: 3rem;
    text-align: center;
  }

  .empty-icon {
    font-size: 4rem;
    opacity: 0.8;
  }

  .empty-state h3 {
    font-family: var(--font-display);
    font-size: 1.5rem;
    color: var(--text-secondary);
  }

  .empty-state p {
    color: var(--text-muted);
    max-width: 400px;
    font-size: 0.9rem;
    line-height: 1.5;
  }

  .viewer-container {
    display: flex;
    flex-direction: column;
    height: 100%;
    width: 100%;
  }

  .viewer-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 1rem;
    padding: 0.65rem 1rem;
    background: var(--bg-card);
    border-bottom: 1px solid var(--border-color);
    flex-shrink: 0;
  }

  .viewer-title-area {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    overflow: hidden;
  }

  .viewer-title {
    font-family: var(--font-display);
    font-size: 0.95rem;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .viewer-meta {
    display: flex;
    gap: 0.35rem;
    align-items: center;
    flex-shrink: 0;
  }

  .viewer-actions {
    display: flex;
    gap: 0.45rem;
    align-items: center;
    flex-shrink: 0;
  }

  .viewer-btn {
    background: var(--bg-card);
    border: 1px solid var(--border-color);
    color: var(--text-primary);
    font-family: var(--font-sans);
    font-size: 0.78rem;
    font-weight: 500;
    padding: 0.35rem 0.7rem;
    border-radius: 6px;
    cursor: pointer;
    text-decoration: none;
    white-space: nowrap;
    transition: var(--transition-smooth);
  }

  .viewer-btn:hover {
    border-color: var(--accent-primary);
    background: var(--bg-card-hover);
  }

  .btn-sidebar {
    background: hsla(180, 75%, 48%, 0.14);
    color: var(--accent-primary);
    border-color: hsla(180, 75%, 48%, 0.32);
  }

  .btn-close {
    background: hsla(0, 70%, 45%, 0.14);
    color: hsl(0, 85%, 66%);
    border-color: hsla(0, 70%, 45%, 0.32);
  }

  @media (max-width: 900px) {
    .library-panel {
      width: 100%;
    }
    .header-right {
      gap: 0.5rem;
    }
    .tab-btn {
      padding: 0.35rem 0.6rem;
      font-size: 0.76rem;
    }
  }
</style>
