<!--
  Shows text written by other people on GitHub. This window can run Git, so the
  text is never trusted: it is cleaned here as well as by GitHub, loses anything
  interactive, and its links only ever open in the user's browser.
-->
<script lang="ts" module>
  import DOMPurify from 'dompurify'

  function clean(html: string): DocumentFragment {
    const out = DOMPurify.sanitize(html, {
      USE_PROFILES: { html: true },
      FORBID_TAGS: ['style', 'form', 'button', 'textarea', 'select', 'option', 'video', 'audio', 'picture', 'source', 'dialog'],
      FORBID_ATTR: ['style', 'class', 'id', 'name', 'srcset', 'tabindex', 'popover', 'popovertarget', 'background'],
      ALLOW_DATA_ATTR: false,
      ALLOW_ARIA_ATTR: false,
      RETURN_DOM_FRAGMENT: true,
    })
    if (!out) return new DocumentFragment()
    for (const box of out.querySelectorAll('input')) {
      if (box.type === 'checkbox') box.replaceWith(box.hasAttribute('checked') ? '☑ ' : '☐ ')
      else box.remove()
    }
    for (const img of out.querySelectorAll('img')) {
      if (!/^https:\/\//i.test(img.getAttribute('src') ?? '')) img.remove()
      else img.loading = 'lazy'
    }
    for (const a of out.querySelectorAll('a')) {
      const url = webLink(a)
      if (url) a.title = url
      else a.removeAttribute('href')
      a.removeAttribute('target')
    }
    return out
  }

  function webLink(a: Element): string | null {
    const href = a.getAttribute('href')
    if (!href || href.startsWith('#')) return null
    try {
      const url = new URL(href, 'https://github.com')
      return url.protocol === 'https:' || url.protocol === 'http:' ? url.href : null
    } catch {
      return null
    }
  }
</script>

<script lang="ts">
  import { PullService } from '../../bindings/github.com/vxpzr/slipstream'
  import { store } from './store.svelte'

  let { html }: { html: string } = $props()
  let root: HTMLDivElement

  $effect(() => root.replaceChildren(clean(html)))

  function follow(e: MouseEvent) {
    const link = (e.target as Element).closest('a')
    if (!link) return
    e.preventDefault()
    const url = webLink(link)
    if (url && e.button < 2) PullService.OpenLink(url).catch((err) => store.fail(err))
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="prose" bind:this={root} onclick={follow} onauxclick={follow}></div>

<style>
  .prose { line-height: 1.6; overflow-wrap: anywhere; user-select: text; cursor: text; }
  .prose :global(:first-child) { margin-top: 0; }
  .prose :global(:last-child) { margin-bottom: 0; }
  .prose :global(:is(p, ul, ol, pre, blockquote, table, details)) { margin: 0 0 10px; }
  .prose :global(:is(h1, h2, h3, h4, h5, h6)) { margin: 18px 0 8px; font-size: 14px; font-weight: 600; }
  .prose :global(:is(h1, h2)) { font-size: 15px; }
  .prose :global(:is(ul, ol)) { padding-left: 22px; }
  .prose :global(a[href]) { color: var(--accent); text-underline-offset: 2px; cursor: pointer; }
  .prose :global(:is(code, pre, tt)) { font: 12px/1.6 var(--mono); }
  .prose :global(:is(code, tt)) { padding: 1px 5px; border-radius: 4px; background: color-mix(in srgb, var(--text), transparent 92%); }
  .prose :global(pre) { padding: 10px 12px; overflow-x: auto; border-radius: 7px; background: color-mix(in srgb, var(--text), transparent 95%); }
  .prose :global(pre code) { padding: 0; background: none; }
  .prose :global(blockquote) { padding-left: 12px; border-left: 2px solid var(--line); color: var(--muted); }
  .prose :global(img) { max-width: 100%; height: auto; border-radius: 6px; }
  .prose :global(table) { display: block; overflow-x: auto; border-collapse: collapse; }
  .prose :global(:is(td, th)) { padding: 5px 10px; border: 1px solid var(--line); text-align: left; }
  .prose :global(hr) { border: 0; border-top: 1px solid var(--line); margin: 14px 0; }
  .prose :global(summary) { cursor: pointer; }
</style>
