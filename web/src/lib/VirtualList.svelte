<script lang="ts" generics="T">
  import type { Snippet } from 'svelte';

  interface Props {
    items: T[];
    itemHeight: number;
    gap?: number;
    overscan?: number;
    resetKey?: string;
    keyOf: (item: T) => string;
    children: Snippet<[T]>;
  }

  let {
    items,
    itemHeight,
    gap = 0,
    overscan = 6,
    resetKey = '',
    keyOf,
    children,
  }: Props = $props();

  let viewport: HTMLDivElement | undefined = $state();
  let scrollTop = $state(0);
  let viewportHeight = $state(600);

  let stride = $derived(itemHeight + gap);
  let totalHeight = $derived(items.length === 0 ? 0 : items.length * stride - gap);
  let startIndex = $derived(Math.max(0, Math.floor(scrollTop / stride) - overscan));
  let visibleCount = $derived(Math.ceil(viewportHeight / stride) + overscan * 2);
  let endIndex = $derived(Math.min(items.length, startIndex + visibleCount));
  let visibleItems = $derived(items.slice(startIndex, endIndex));

  function handleScroll() {
    if (viewport) {
      scrollTop = viewport.scrollTop;
    }
  }

  $effect(() => {
    const el = viewport;
    if (!el) return;
    viewportHeight = el.clientHeight || 600;
    const ro = new ResizeObserver(() => {
      viewportHeight = el.clientHeight || 600;
    });
    ro.observe(el);
    return () => ro.disconnect();
  });

  let lastResetKey = '';
  $effect(() => {
    const rk = resetKey;
    if (rk !== lastResetKey) {
      lastResetKey = rk;
      if (viewport) {
        viewport.scrollTop = 0;
        scrollTop = 0;
      }
    }
  });
</script>

<div class="vlist-viewport" bind:this={viewport} onscroll={handleScroll}>
  {#if items.length === 0}
    <div class="vlist-empty">No articles match your search and filters.</div>
  {:else}
    <div class="vlist-spacer" style="height: {totalHeight}px;">
      {#each visibleItems as item, i (keyOf(item))}
        <div
          class="vlist-row-wrap"
          style="transform: translateY({(startIndex + i) * stride}px); height: {itemHeight}px;"
        >
          {@render children(item)}
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .vlist-viewport {
    flex: 1;
    overflow-y: auto;
    position: relative;
  }

  .vlist-spacer {
    position: relative;
    width: 100%;
  }

  .vlist-row-wrap {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
  }

  .vlist-empty {
    text-align: center;
    padding: 28px 16px;
    color: var(--text-muted);
    font-size: 12px;
  }
</style>
