<!-- Compares two versions of a picture: next to each other, with a slider, or by fading. -->
<script lang="ts" module>
  export const isPicture = (path: string) => /\.(png|apng|jpe?g|jfif|gif|webp|avif|bmp|ico|svg)$/i.test(path)

  type Way = 'beside' | 'slide' | 'fade'
  // The way someone likes to compare pictures stays the same from one to the next.
  const shared = $state<{ way: Way }>({ way: 'beside' })
</script>

<script lang="ts">
  import { untrack } from 'svelte'
  import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import { appear } from './motion'
  import { store } from './store.svelte'
  import Swap from './Swap.svelte'
  import Tabs from './Tabs.svelte'

  type Shown = { url: string; size: number; w: number; h: number }

  let { path, before, after }: { path: string; before: string; after: string } = $props()

  let shown = $state.raw<{ old: Shown | null; now: Shown | null } | null>(null)
  let problem = $state('')
  let at = $state(50)
  let mix = $state(50)
  let width = $state(0)
  let height = $state(0)

  async function load(blob: string): Promise<Shown | null> {
    if (!blob) return null
    const p = await api.Picture(store.repo!.path, path, blob)
    const url = `data:${p!.type};base64,${p!.data}`
    const img = new Image()
    img.src = url
    await img.decode().catch(() => { throw new Error('This picture is damaged, or of a kind that can’t be shown.') })
    // Vector pictures may not say how big they are.
    return { url, size: p!.size, w: img.naturalWidth || 300, h: img.naturalHeight || 300 }
  }

  $effect(() => {
    const [a, b] = [before, after]
    let current = true
    untrack(() => {
      Promise.all([load(a), load(b)]).then(([old, now]) => {
        if (!current) return
        problem = ''
        shown = { old, now }
      }, (e) => { if (current) problem = e instanceof Error ? e.message : String(e) })
    })
    return () => (current = false)
  })

  const both = $derived(!!shown?.old && !!shown.now)
  const way = $derived(both ? shared.way : 'beside')
  const list = $derived([shown?.old, shown?.now].filter((p) => !!p))
  const wide = $derived(Math.max(1, ...list.map((p) => p.w)))
  const tall = $derived(Math.max(1, ...list.map((p) => p.h)))
  // Both versions share one scale, so that a change of size shows. Icons are enlarged.
  function scale(way: Way) {
    const room = way === 'beside' && both ? (width - 24) / 2 : width
    return Math.max(0.01, Math.min(room / wide, (height - (way === 'beside' ? 28 : 0)) / tall, Math.max(wide, tall) <= 64 ? 4 : 1))
  }

  const kb = (n: number) => (n < 1024 ? `${n} B` : n < 1024 * 1024 ? `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB` : `${(n / 1024 / 1024).toFixed(1)} MB`)
  const about = (p: Shown) => `${p.w} × ${p.h}, ${kb(p.size)}`
  const change = $derived.by(() => {
    if (!both) return ''
    const { old, now } = shown as { old: Shown; now: Shown }
    const by = Math.round((now.size / old.size - 1) * 100)
    return by === 0 ? 'About the same size' : `${Math.abs(by)}% ${by < 0 ? 'smaller' : 'bigger'} file`
  })
</script>

{#snippet picture(p: Shown, k: number, extra = '')}
  <img src={p.url} alt="" draggable="false" class={{ crisp: k > 1 }} style="width:{p.w * k}px;height:{p.h * k}px;{extra}" />
{/snippet}

{#if problem}
  <div class="empty" role="alert">{problem}</div>
{:else if shown}
  <div class="view" in:appear>
    <div class="room" bind:clientWidth={width} bind:clientHeight={height}>
      {#if width}
        <Swap value={way} id={String}>
          {#snippet children(way)}
            {const k = $derived(scale(way))}
            {#if way === 'beside'}
              <div class="beside">
                {#if shown?.old}<figure><div class="check">{@render picture(shown.old, k)}</div><figcaption><b class="minus">{shown.now ? 'Before' : 'Deleted'}</b>{about(shown.old)}</figcaption></figure>{/if}
                {#if shown?.now}<figure><div class="check">{@render picture(shown.now, k)}</div><figcaption><b class="plus">{shown.old ? 'After' : 'Added'}</b>{about(shown.now)}</figcaption></figure>{/if}
              </div>
            {:else if shown?.old && shown.now}
              <div class="middle">
                <div class="check stack" style:width="{wide * k}px" style:height="{tall * k}px">
                  {#if way === 'slide'}
                    <div class="layer" style:clip-path="inset(0 {100 - at}% 0 0)">{@render picture(shown.old, k)}</div>
                    <div class="layer" style:clip-path="inset(0 0 0 {at}%)">{@render picture(shown.now, k)}</div>
                    <div class="line" style:left="{at}%"></div>
                    <input class="over" type="range" min="0" max="100" step="0.1" bind:value={at} aria-label="How much of the old picture to show" />
                  {:else}
                    <div class="layer">{@render picture(shown.old, k, `opacity:${1 - mix / 100}`)}</div>
                    <div class="layer add">{@render picture(shown.now, k, `opacity:${mix / 100}`)}</div>
                  {/if}
                </div>
              </div>
            {/if}
          {/snippet}
        </Swap>
      {/if}
    </div>
    {#if both}
      <footer>
        <Tabs label="How to compare" value={shared.way} onchange={(w) => (shared.way = w)}
          options={[{ key: 'beside', label: 'Side by side' }, { key: 'slide', label: 'Slider' }, { key: 'fade', label: 'Fade' }]} />
        {#if way === 'fade'}<label transition:appear>Before<input type="range" min="0" max="100" bind:value={mix} aria-label="Fade from before to after" />After</label>{/if}
        <span class="muted">{change}</span>
      </footer>
    {/if}
  </div>
{/if}

<style>
  .view { height: 100%; padding: 20px; display: flex; flex-direction: column; gap: 16px; }
  .room { flex: 1; min-height: 0; }
  .beside, .middle { height: 100%; display: flex; align-items: center; justify-content: center; gap: 24px; }
  figure { margin: 0; display: flex; flex-direction: column; align-items: center; gap: 8px; }
  figcaption { height: 20px; color: var(--muted); font-size: 12px; white-space: nowrap; font-variant-numeric: tabular-nums; }
  b { margin-right: 8px; font-weight: 500; }
  .plus { color: var(--add); }
  .minus { color: var(--del); }
  /* Squares behind see-through parts. */
  .check { border-radius: 4px; overflow: hidden; }
  img { display: block; background: repeating-conic-gradient(color-mix(in srgb, var(--text), transparent 90%) 0 25%, transparent 0 50%) 0 0 / 16px 16px; }
  .crisp { image-rendering: pixelated; }
  .stack { position: relative; isolation: isolate; }
  .layer { position: absolute; inset: 0; }
  /* Adds the two up, so that halfway through a fade nothing shows through solid pictures. */
  .add { mix-blend-mode: plus-lighter; }
  .line { position: absolute; top: 0; bottom: 0; width: 2px; margin-left: -1px; background: var(--accent); box-shadow: 0 0 0 1px rgb(0 0 0 / 0.35); }
  .over { position: absolute; inset: 0; width: 100%; height: 100%; margin: 0; opacity: 0; cursor: ew-resize; }
  .stack:has(.over:focus-visible) { outline: 2px solid var(--accent); }
  .over::-webkit-slider-thumb { width: 1px; }
  footer { flex: none; display: flex; flex-wrap: wrap; align-items: center; gap: 12px 20px; }
  footer > :global(*) { flex: none; }
  footer > span { margin-left: auto; }
  label { display: flex; align-items: center; gap: 10px; color: var(--muted); }
  label input { width: 160px; accent-color: var(--accent); }
</style>
