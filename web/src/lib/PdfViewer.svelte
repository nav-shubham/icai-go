<script lang="ts">
  import { onDestroy } from 'svelte';
  import { UnauthorizedError, overwritePDF, savePage } from './api';
  import type { Category } from './types';

  interface PDFEventBus {
    on(event: string, listener: (evt: { pageNumber: number }) => void): void;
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
    };
    eventBus?: PDFEventBus;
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
    onPageChange: (current: number, total: number) => void;
    onAutoRead: (filename: string, page: number) => void;
    onSavePageSynced: (filename: string, page: number, isRead: boolean) => void;
    onUnauthorized: () => void;
  }

  let {
    category,
    filename,
    title,
    pdfUrl,
    initialPage,
    onPageChange,
    onAutoRead,
    onSavePageSynced,
    onUnauthorized,
  }: Props = $props();

  let iframeEl: HTMLIFrameElement | undefined = $state();
  let toast: { kind: 'info' | 'success' | 'error'; text: string } | null = $state(null);
  let saving = $state(false);

  let readyTimer: ReturnType<typeof setInterval> | undefined;
  let savePageTimer: ReturnType<typeof setTimeout> | undefined;
  let toastTimer: ReturnType<typeof setTimeout> | undefined;
  let cleanupKeydown: (() => void) | undefined;

  let viewerSrc = $derived(
    `/pdfjs/web/viewer.html?file=${encodeURIComponent(pdfUrl)}`,
  );

  function showToast(kind: 'info' | 'success' | 'error', text: string, durationMs = 3500) {
    toast = { kind, text };
    if (toastTimer) clearTimeout(toastTimer);
    if (durationMs > 0) {
      toastTimer = setTimeout(() => {
        toast = null;
      }, durationMs);
    }
  }

  function clearHooks() {
    if (readyTimer) {
      clearInterval(readyTimer);
      readyTimer = undefined;
    }
    if (savePageTimer) {
      clearTimeout(savePageTimer);
      savePageTimer = undefined;
    }
    if (cleanupKeydown) {
      cleanupKeydown();
      cleanupKeydown = undefined;
    }
  }

  onDestroy(() => {
    clearHooks();
    if (toastTimer) clearTimeout(toastTimer);
  });

  async function saveAnnotatedPdf(pdfApp: PDFViewerApplicationLike, iframeWin: PDFWindow) {
    if (saving || !pdfApp.pdfDocument) return;
    saving = true;

    const btn = iframeWin.document.getElementById('download');
    const secBtn = iframeWin.document.getElementById('secondaryDownload');
    if (btn) {
      btn.style.pointerEvents = 'none';
      btn.style.opacity = '0.5';
    }
    if (secBtn) {
      secBtn.style.pointerEvents = 'none';
      secBtn.style.opacity = '0.5';
    }

    showToast('info', 'Saving annotations to server…', 0);
    try {
      const data = await pdfApp.pdfDocument.saveDocument();
      await overwritePDF(category, filename, data);
      showToast('success', 'Annotations saved directly to server disk.');
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      const msg = err instanceof Error ? err.message : 'Failed to save annotations';
      showToast('error', `Failed to save: ${msg}`, 6000);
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

  function attachButtonOverride(
    iframeWin: PDFWindow,
    id: string,
    pdfApp: PDFViewerApplicationLike,
  ) {
    const existing = iframeWin.document.getElementById(id);
    if (!existing || !existing.parentNode) return;
    const replacement = existing.cloneNode(true) as HTMLElement;
    existing.parentNode.replaceChild(replacement, existing);
    replacement.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      void saveAnnotatedPdf(pdfApp, iframeWin);
    });
  }

  function onViewerReady(pdfApp: PDFViewerApplicationLike, iframeWin: PDFWindow) {
    // 1. Override primary and secondary toolbar download buttons.
    attachButtonOverride(iframeWin, 'download', pdfApp);
    attachButtonOverride(iframeWin, 'secondaryDownload', pdfApp);

    // 2. Capture Ctrl+S / Cmd+S before PDF.js handles it.
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault();
        e.stopPropagation();
        void saveAnnotatedPdf(pdfApp, iframeWin);
      }
    };
    iframeWin.addEventListener('keydown', onKeyDown, true);
    cleanupKeydown = () => iframeWin.removeEventListener('keydown', onKeyDown, true);

    const activeFile = filename;
    const targetPage = initialPage;

    const restorePage = () => {
      const total = pdfApp.pagesCount || pdfApp.pdfViewer?.pagesCount || 0;
      if (targetPage > 1 && targetPage <= total && pdfApp.pdfViewer) {
        setTimeout(() => {
          if (pdfApp.pdfViewer) {
            pdfApp.pdfViewer.currentPageNumber = targetPage;
          }
        }, 100);
        onPageChange(targetPage, total);
      } else if (total > 0) {
        onPageChange(1, total);
      }
    };

    pdfApp.eventBus?.on('pagesinit', () => restorePage());
    if (pdfApp.pdfViewer?.pagesCount) {
      restorePage();
    }

    pdfApp.eventBus?.on('pagechanging', (evt) => {
      const pageNum = evt.pageNumber;
      const total = pdfApp.pagesCount || pdfApp.pdfViewer?.pagesCount || 0;
      onPageChange(pageNum, total);

      const reachedEnd = total > 0 && pageNum === total;
      if (reachedEnd) {
        onAutoRead(activeFile, pageNum);
      }
      if (savePageTimer) clearTimeout(savePageTimer);
      savePageTimer = setTimeout(() => {
        onSavePageSynced(activeFile, pageNum, reachedEnd);
        void savePage(activeFile, pageNum, reachedEnd).catch((err) => {
          if (err instanceof UnauthorizedError) {
            onUnauthorized();
            return;
          }
          console.error('Failed to save page position', err);
        });
      }, 750);
    });
  }

  function handleIframeLoad() {
    clearHooks();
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
        } else if (attempts > 200) {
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

<div class="viewer-body">
  {#if toast}
    <div class={['save-toast', `toast-${toast.kind}`]} role="status" aria-live="polite">
      {toast.text}
    </div>
  {/if}
  <iframe
    bind:this={iframeEl}
    {title}
    src={viewerSrc}
    class="pdf-frame"
    onload={handleIframeLoad}
  ></iframe>
</div>

<style>
  .viewer-body {
    flex: 1;
    position: relative;
    display: flex;
    min-height: 0;
  }

  .pdf-frame {
    flex: 1;
    width: 100%;
    height: 100%;
    border: none;
  }

  .save-toast {
    position: absolute;
    top: 0.75rem;
    right: 1rem;
    z-index: 20;
    padding: 0.55rem 0.9rem;
    border-radius: 8px;
    font-size: 0.82rem;
    font-weight: 500;
    backdrop-filter: blur(12px);
    box-shadow: 0 6px 24px rgba(0, 0, 0, 0.4);
  }

  .toast-info {
    background: hsla(210, 40%, 16%, 0.92);
    border: 1px solid hsla(210, 75%, 55%, 0.45);
    color: hsl(210, 90%, 82%);
  }

  .toast-success {
    background: hsla(142, 45%, 14%, 0.94);
    border: 1px solid hsla(142, 70%, 48%, 0.55);
    color: hsl(142, 80%, 72%);
  }

  .toast-error {
    background: hsla(0, 50%, 16%, 0.95);
    border: 1px solid hsla(0, 80%, 58%, 0.6);
    color: hsl(0, 90%, 78%);
  }
</style>
