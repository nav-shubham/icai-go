<script lang="ts">
  import { onDestroy } from 'svelte';
  import { UnauthorizedError, overwritePDF } from './api';
  import type { Category } from './types';

  interface PDFEventBus {
    on(event: string, listener: (evt: { pageNumber: number }) => void): void;
  }

  interface AnnotationStorageLike {
    onSetModified?: (() => void) | null;
    onResetModified?: (() => void) | null;
    resetModified?: () => void;
    modified?: boolean;
  }

  interface PDFViewerApplicationLike {
    initialized?: boolean;
    pagesCount: number;
    pdfViewer?: {
      currentPageNumber: number;
      pagesCount: number;
    };
    pdfDocument?: {
      saveDocument(): Promise<Uint8Array>;
      annotationStorage?: AnnotationStorageLike;
    };
    eventBus?: PDFEventBus;
    _annotationStorageModified?: boolean;
  }

  interface PDFWindow extends Window {
    PDFViewerApplication?: PDFViewerApplicationLike;
  }

  interface Props {
    category: Category;
    filename: string;
    title: string;
    pdfUrl: string;
    initialPage: number;
    active: boolean;
    onPageChange: (current: number, total: number) => void;
    onDirtyChange: (dirty: boolean) => void;
    onToggleFocus: () => void;
    onExitFocus: () => void;
    onFocusSearch: () => void;
    onToast: (kind: 'info' | 'success' | 'error', text: string) => void;
    onUnauthorized: () => void;
  }

  let {
    category,
    filename,
    title,
    pdfUrl,
    initialPage,
    active,
    onPageChange,
    onDirtyChange,
    onToggleFocus,
    onExitFocus,
    onFocusSearch,
    onToast,
    onUnauthorized,
  }: Props = $props();

  let iframeEl: HTMLIFrameElement | undefined = $state();
  let pdfAppRef: PDFViewerApplicationLike | null = null;
  let iframeWinRef: PDFWindow | null = null;
  let saving = $state(false);
  let readyTimer: ReturnType<typeof setInterval> | undefined;
  let pollDirtyTimer: ReturnType<typeof setInterval> | undefined;
  let cleanupKeydown: (() => void) | undefined;
  let lastDirty = false;
  let restoredOnce = false;

  let viewerSrc = $derived(`/pdfjs/web/viewer.html?file=${encodeURIComponent(pdfUrl)}`);

  function emitDirty(next: boolean) {
    if (next !== lastDirty) {
      lastDirty = next;
      onDirtyChange(next);
    }
  }

  function clearHooks() {
    if (readyTimer) {
      clearInterval(readyTimer);
      readyTimer = undefined;
    }
    if (pollDirtyTimer) {
      clearInterval(pollDirtyTimer);
      pollDirtyTimer = undefined;
    }
    if (cleanupKeydown) {
      cleanupKeydown();
      cleanupKeydown = undefined;
    }
    pdfAppRef = null;
    iframeWinRef = null;
  }

  onDestroy(() => {
    clearHooks();
  });

  export async function save(): Promise<boolean> {
    const app = pdfAppRef;
    const win = iframeWinRef;
    if (saving || !app?.pdfDocument) return false;
    saving = true;

    const btn = win?.document.getElementById('downloadButton');
    const secBtn = win?.document.getElementById('secondaryDownload');
    if (btn) {
      btn.style.pointerEvents = 'none';
      btn.style.opacity = '0.5';
    }
    if (secBtn) {
      secBtn.style.pointerEvents = 'none';
      secBtn.style.opacity = '0.5';
    }

    onToast('info', 'Saving PDF annotations…');
    try {
      const data = await app.pdfDocument.saveDocument();
      await overwritePDF(category, filename, data);
      // Reset PDF.js modified flag after a confirmed atomic server write.
      app.pdfDocument.annotationStorage?.resetModified?.();
      delete app._annotationStorageModified;
      emitDirty(false);
      onToast('success', 'Highlights saved to disk.');
      return true;
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return false;
      }
      const msg = err instanceof Error ? err.message : 'Failed to save PDF';
      onToast('error', `Save failed: ${msg}`);
      return false;
    } finally {
      saving = false;
      if (btn) {
        btn.style.pointerEvents = 'auto';
        btn.style.opacity = '1';
      }
      if (secBtn) {
        secBtn.style.pointerEvents = 'auto';
        secBtn.style.opacity = '1';
      }
    }
  }

  export function goToPage(page: number) {
    const app = pdfAppRef;
    if (!app?.pdfViewer) return;
    const total = app.pagesCount || app.pdfViewer.pagesCount || 0;
    const clamped = Math.max(1, total > 0 ? Math.min(total, page) : page);
    app.pdfViewer.currentPageNumber = clamped;
  }

  export function toggleHighlightTool(): boolean {
    const win = iframeWinRef;
    if (!win) return false;
    const btn = win.document.getElementById('editorHighlightButton') as HTMLButtonElement | null;
    if (btn) {
      btn.click();
      return btn.getAttribute('aria-pressed') === 'true';
    }
    return false;
  }

  export function isSaving(): boolean {
    return saving;
  }

  function attachButtonOverride(iframeWin: PDFWindow, id: string) {
    const existing = iframeWin.document.getElementById(id);
    if (!existing || !existing.parentNode) return;
    const replacement = existing.cloneNode(true) as HTMLElement;
    existing.parentNode.replaceChild(replacement, existing);
    replacement.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      void save();
    });
  }

  function hookAnnotationStorage(app: PDFViewerApplicationLike) {
    const storage = app.pdfDocument?.annotationStorage;
    if (!storage) return;
    const origSet = storage.onSetModified;
    const origReset = storage.onResetModified;
    storage.onSetModified = () => {
      origSet?.();
      emitDirty(true);
    };
    storage.onResetModified = () => {
      origReset?.();
      emitDirty(false);
    };
  }

  function onViewerReady(pdfApp: PDFViewerApplicationLike, iframeWin: PDFWindow) {
    pdfAppRef = pdfApp;
    iframeWinRef = iframeWin;

    // PDF.js 6.x uses #downloadButton (legacy 3.x used #download).
    attachButtonOverride(iframeWin, 'downloadButton');
    attachButtonOverride(iframeWin, 'download');
    attachButtonOverride(iframeWin, 'secondaryDownload');

    // Keyboard shortcuts forwarded from inside the PDF.js iframe.
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault();
        e.stopPropagation();
        void save();
        return;
      }
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName ?? '';
      const typing =
        tag === 'INPUT' ||
        tag === 'TEXTAREA' ||
        tag === 'SELECT' ||
        Boolean(target?.isContentEditable);
      if (e.key === 'Escape' && !typing) {
        onExitFocus();
        return;
      }
      if (typing) return;
      if (e.key.toLowerCase() === 'f') {
        e.preventDefault();
        onToggleFocus();
      } else if (e.key === '/') {
        e.preventDefault();
        onFocusSearch();
      }
    };
    iframeWin.addEventListener('keydown', onKeyDown, true);
    cleanupKeydown = () => iframeWin.removeEventListener('keydown', onKeyDown, true);

    const restorePage = () => {
      const total = pdfApp.pagesCount || pdfApp.pdfViewer?.pagesCount || 0;
      hookAnnotationStorage(pdfApp);
      if (!restoredOnce && total > 0) {
        restoredOnce = true;
        if (initialPage > 1 && initialPage <= total && pdfApp.pdfViewer) {
          setTimeout(() => {
            if (pdfApp.pdfViewer) {
              pdfApp.pdfViewer.currentPageNumber = initialPage;
            }
          }, 80);
          onPageChange(initialPage, total);
        } else {
          onPageChange(1, total);
        }
      }
    };

    pdfApp.eventBus?.on('documentloaded', () => hookAnnotationStorage(pdfApp));
    pdfApp.eventBus?.on('pagesinit', () => restorePage());
    if (pdfApp.pdfViewer?.pagesCount) {
      restorePage();
    }

    pdfApp.eventBus?.on('pagechanging', (evt) => {
      const total = pdfApp.pagesCount || pdfApp.pdfViewer?.pagesCount || 0;
      onPageChange(evt.pageNumber, total);
    });

    // Fallback check in case PDF.js replaces annotationStorage after load.
    pollDirtyTimer = setInterval(() => {
      if (pdfAppRef?._annotationStorageModified) {
        emitDirty(true);
      }
    }, 800);
  }

  function handleIframeLoad() {
    clearHooks();
    restoredOnce = false;
    const iframeWin = iframeEl?.contentWindow as PDFWindow | null;
    if (!iframeWin) return;

    let attempts = 0;
    readyTimer = setInterval(() => {
      attempts += 1;
      try {
        const app = iframeWin.PDFViewerApplication;
        if (app && app.initialized) {
          if (readyTimer) clearInterval(readyTimer);
          readyTimer = undefined;
          onViewerReady(app, iframeWin);
        } else if (attempts > 250) {
          if (readyTimer) clearInterval(readyTimer);
          readyTimer = undefined;
        }
      } catch {
        if (readyTimer) clearInterval(readyTimer);
        readyTimer = undefined;
      }
    }, 50);
  }
</script>

<div class={['viewer-slot', { hidden: !active }]}>
  <iframe
    bind:this={iframeEl}
    {title}
    src={viewerSrc}
    class="pdf-frame"
    onload={handleIframeLoad}
  ></iframe>
</div>

<style>
  .viewer-slot {
    position: absolute;
    inset: 0;
    display: flex;
  }

  .viewer-slot.hidden {
    display: none;
  }

  .pdf-frame {
    flex: 1;
    width: 100%;
    height: 100%;
    border: none;
    background: #0a0c0f;
  }
</style>
