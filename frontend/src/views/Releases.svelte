<!-- Releases on GitHub: what each version brought, and writing and publishing the next one. -->
<script lang="ts">
  import { untrack } from 'svelte'
  import { slide } from 'svelte/transition'
  import Icon from '../lib/Icon.svelte'
  import MakeRelease from '../lib/MakeRelease.svelte'
  import MotionList from '../lib/MotionList.svelte'
  import Progress from '../lib/Progress.svelte'
  import Prose from '../lib/Prose.svelte'
  import Swap from '../lib/Swap.svelte'
  import { builds } from '../lib/builds.svelte'
  import { keys } from '../lib/keys.svelte'
  import { making } from '../lib/making.svelte'
  import { MOVE, ms } from '../lib/motion'
  import { releases, type Release } from '../lib/releases.svelte'
  import { store } from '../lib/store.svelte'
  import { ago } from '../lib/time'

  const NEW = 'new'
  const form = $derived(releases.form)
  const items = $derived([
    ...(form && !form.id ? [{ key: NEW, height: 54, release: null as Release | null }] : []),
    ...(releases.list ?? []).map((release) => ({ key: String(release.id), height: 54, release: release as Release | null })),
  ])
  /** The new release is shown while it is written, unless the user picks another. */
  const writing = $derived(!!form && (form.id ? form.id === releases.release?.id : releases.picked === null))
  let sure = $state<number | null>(null) // the draft that is about to be deleted

  $effect(() => {
    const slug = builds.slug ?? null
    untrack(() => void releases.start(slug))
  })
  $effect(() => {
    void releases.release?.id
    sure = null
  })

  const size = (n: number) => (n < 1024 ? `${n} bytes` : n < 1024 ** 2 ? `${Math.round(n / 1024)} KB` : n < 1024 ** 3 ? `${(n / 1024 ** 2).toFixed(1)} MB` : `${(n / 1024 ** 3).toFixed(2)} GB`)
  const going = (r: Release) => making.of(r)?.state === 'running'
  const isCommit = (c: string) => /^[0-9a-f]{40}$/.test(c)

  async function write() {
    releases.picked = null
    await releases.write()
  }

  function edit(r: Release) {
    releases.picked = r.id
    releases.edit(r)
  }

  const blank = $derived.by(() => {
    if (writing) return null
    if (!store.account) return ['Sign in to see releases', 'Slipstream can write and publish them for you.']
    if (builds.slug === null) return ['This repository isn’t on GitHub', 'Releases are published on GitHub.']
    if (releases.error && !releases.list) return ['Releases could not be loaded', releases.error]
    if (releases.list && !releases.list.length) return ['No releases yet', releases.canWrite ? 'A release gives people a version to download, with notes on what changed.' : 'Nothing has been published here.']
    return null
  })
</script>

{#snippet tags(r: Release)}
  {#if r.draft}<span class="tag draft">Draft</span>{:else if r.latest}<span class="tag">Latest</span>{:else if r.early}<span class="tag draft">Early</span>{/if}
{/snippet}

<div class="view">
  <section class="side">
    <div class="head">
      <span>Releases</span>
      {#if releases.canWrite}<button class="add" aria-label="New release" title="New release" disabled={!!releases.busy} onclick={write}><Icon name="plus" /></button>{/if}
    </div>
    <div class="list">
      <MotionList {items} selected={writing && !form?.id ? NEW : releases.release ? String(releases.release.id) : null} label="Releases" onselect={(i) => (releases.picked = i.release?.id ?? null)}>
        {#snippet row({ release: r })}
          <div class="row">
            <Icon name={r && !r.draft ? 'tag' : 'edit'} />
            <div class="text">
              <div class="truncate title">{r ? r.title : form?.tag || 'New release'}</div>
              <div class="muted truncate">{r ? `${r.title === r.tag ? '' : `${r.tag}, `}${ago(r.draft ? r.created : r.published)}` : 'Not saved yet'}</div>
            </div>
            {#if r}{@render tags(r)}{/if}
          </div>
        {/snippet}
      </MotionList>
    </div>
    {#if releases.more}<p class="muted older">Older ones are on GitHub.</p>{/if}
  </section>
  <section class="detail">
    <Swap value={{ blank, writing, release: releases.release }} id={(v) => v.blank?.[0] ?? (v.writing ? `form${form?.id}` : String(v.release?.id ?? 'none'))} duration={140}>
      {#snippet children({ blank, writing, release: r })}
        {#if blank}
          <div class="empty"><strong>{blank[0]}</strong>{blank[1]}
            {#if !store.account}<button class="btn primary first" onclick={() => (store.signingIn = true)}>Sign in to GitHub</button>
            {:else if builds.slug === null && store.status && !store.status.hasRemote}<button class="btn first" onclick={() => (store.publishing = true)}>Publish to GitHub</button>
            {:else if releases.canWrite}<button class="btn primary first" disabled={!!releases.busy} onclick={write}>New release</button>{/if}
          </div>
        {:else if writing && form}
          <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
          <form onsubmit={(e) => { e.preventDefault(); void releases.save() }}
            onkeydown={(e) => { if (keys.matches(e, 'submit')) { e.preventDefault(); void releases.save() } }}>
            <h1>{form.id ? `Edit ${form.tag}` : 'New release'}</h1>
            <div class="names">
              <label>Version<input class="field" bind:value={form.tag} onchange={() => releases.suggest()} placeholder="v1.0.0" spellcheck="false" autocomplete="off" disabled={form.published || !!releases.busy} /></label>
              <label class="grow">Title<input class="field" bind:value={form.title} placeholder={form.tag || 'The same as the version'} disabled={!!releases.busy} /></label>
            </div>
            <label class="notes">What changed<textarea class="field" bind:value={form.notes} placeholder="Markdown works here." disabled={!!releases.busy}></textarea></label>
            <label class="check"><input type="checkbox" bind:checked={form.early} disabled={!!releases.busy} /><span>This is an early version<small>GitHub won't offer it as the latest one.</small></span></label>
            <p class={{ warn: releases.twin }} role={releases.twin ? 'alert' : undefined}>
              {#if releases.twin}There is already a {releases.twin.draft ? 'draft' : 'release'} called {releases.twin.tag}.
              {:else if form.source}From {form.source.branch}, at “{form.source.subject}”.{#if store.status?.ahead}{' '}{store.status.ahead === 1 ? "One commit isn't" : `${store.status.ahead} commits aren't`} pushed, so {store.status.ahead === 1 ? "it's" : "they're"} left out.{/if}
              {:else if form.published}People see the changes as soon as you save.{/if}
            </p>
            <div class="acts">
              <button class="btn primary" disabled={!!releases.busy || !form.tag.trim() || !!releases.twin} title={keys.label('submit')}>{releases.busy === 'save' ? 'Saving' : form.published ? 'Save' : 'Save draft'}</button>
              <button type="button" class="btn" disabled={!!releases.busy} onclick={() => releases.discard()}>{form.id ? 'Cancel' : 'Discard'}</button>
              {#if !form.id}<span class="muted">Only you and others who can push see a draft.</span>{/if}
            </div>
          </form>
        {:else if r}
          <div class="scroll"><div class="column">
            <h1>{r.title}{@render tags(r)}</h1>
            <div class="muted">{r.title === r.tag ? '' : `${r.tag}. `}{r.draft ? `Draft by ${r.author.login || 'someone'}, started ${ago(r.created)}` : `Published by ${r.author.login || 'someone'} ${ago(r.published)}`}{#if r.draft && r.commit}, for <span class="hash">{isCommit(r.commit) ? r.commit.slice(0, 7) : r.commit}</span>{/if}.</div>
            <div class="acts top">
              {#if releases.canWrite && r.draft}<button class="btn primary" disabled={!!releases.busy || going(r)} title={going(r) ? 'Wait until the build is done' : undefined} onclick={() => (releases.asking = r)}>Publish…</button>{/if}
              {#if releases.canWrite}<button class="btn" disabled={!!releases.busy || (r.draft && going(r))} onclick={() => edit(r)}><Icon name="edit" />Edit</button>{/if}
              <button class="btn" onclick={() => store.browse(r.url)}><Icon name="external" />Open on GitHub</button>
              {#if r.draft && isCommit(r.commit)}<button class="btn" onclick={() => store.showCommit(r.commit)}><Icon name="history" />Show commit</button>{/if}
              {#if releases.canWrite && r.draft}
                {#if sure === r.id}<button class="btn danger" disabled={!!releases.busy} onclick={() => releases.deleteDraft(r)}>{releases.busy === 'delete' ? 'Deleting' : 'Delete it for good'}</button>
                {:else}<button class="btn" disabled={!!releases.busy || going(r)} onclick={() => (sure = r.id)}>Delete draft</button>{/if}
              {/if}
            </div>
            {#if releases.error}<p class="bad">{releases.error}</p>{/if}

            {#if releases.canWrite && r.draft}<h2>Build</h2><MakeRelease release={r} />{/if}

            <h2>Files</h2>
            {#each r.files ?? [] as f (f.id)}
              <div class="file" transition:slide={{ duration: ms(MOVE) }}>
                <span class="truncate grow">{f.name}</span>
                <span class="muted">{!f.whole ? 'Still arriving' : `${size(f.size)}${r.draft ? '' : `, ${f.downloads} ${f.downloads === 1 ? 'download' : 'downloads'}`}`}</span>
                {#if releases.canWrite && r.draft}<button class="remove" aria-label="Remove {f.name}" title="Remove" disabled={!!releases.busy} onclick={() => releases.removeFile(f)}><Icon name="close" size={14} /></button>{/if}
              </div>
            {:else}<p class="muted none">{releases.sending?.release === r.id ? 'The first file is on its way.' : r.draft ? 'No files yet. GitHub adds the source code by itself.' : 'Only the source code, which GitHub adds.'}</p>{/each}
            {#if releases.sending?.release === r.id}
              <div class="sending" transition:slide={{ duration: ms(MOVE) }}>
                <div class="line"><span class="truncate grow">{releases.sending.name}{releases.sending.of > 1 ? `, ${releases.sending.number} of ${releases.sending.of}` : ''}</span><span class="muted">{releases.sending.percent}%</span>
                  <button class="btn" onclick={() => releases.stopFiles()}>Stop</button></div>
                <Progress percent={releases.sending.percent} waiting={releases.sending.percent === 100} label="Sending {releases.sending.name}" />
              </div>
            {:else if releases.canWrite && r.draft}
              <button class="btn" disabled={!!releases.busy} onclick={() => releases.addFiles(r)}><Icon name="plus" />Add files</button>
            {/if}

            <h2>What changed</h2>
            {#if r.html}<Prose html={r.html} />{:else if r.notes}<pre>{r.notes}</pre>{:else}<p class="muted none">There are no notes.</p>{/if}
          </div></div>
        {/if}
      {/snippet}
    </Swap>
  </section>
</div>

<style>
  .view { height: 100%; display: flex; }
  .side { width: 330px; flex: none; display: flex; flex-direction: column; border-right: 1px solid var(--line); }
  .head { flex: none; height: 48px; padding: 0 12px 0 18px; display: flex; align-items: center; justify-content: space-between; font-weight: 600; }
  .add, .remove { width: 30px; height: 30px; flex: none; display: grid; place-items: center; border-radius: 8px; color: var(--muted); transition: background var(--quick), color var(--quick), opacity var(--quick); }
  .add:hover, .remove:hover { color: var(--text); background: color-mix(in srgb, var(--text), transparent 94%); }
  .add:disabled, .remove:disabled { opacity: 0.5; }
  .list { flex: 1; min-height: 0; }
  .older { flex: none; margin: 0; padding: 12px 18px; font-size: 12px; }
  .row { height: 100%; padding: 0 18px; display: flex; align-items: center; gap: 13px; }
  .text, .grow { flex: 1; min-width: 0; }
  .title { font-weight: 500; }
  .tag { flex: none; padding: 2px 9px; border-radius: 10px; font-size: 12px; line-height: 1.4; font-weight: 500; color: var(--accent); background: var(--accent-soft); }
  .draft { color: var(--muted); background: color-mix(in srgb, var(--text), transparent 92%); }
  .detail { flex: 1; min-width: 0; }
  .scroll { height: 100%; overflow: auto; }
  .column { max-width: 900px; padding: 20px 28px 40px; }
  h1 { margin: 0 0 4px; font-size: 16px; line-height: 1.35; font-weight: 600; overflow-wrap: anywhere; user-select: text; }
  h1 .tag { margin-left: 10px; }
  h2 { margin: 28px 0 10px; font-size: 13px; font-weight: 600; color: var(--muted); }
  .hash { font-family: var(--mono); font-size: 12px; }
  .acts { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .top { margin: 16px 0 0; }
  .danger { color: var(--del); }
  .file { height: 40px; padding: 0 6px 0 14px; display: flex; align-items: center; gap: 12px; margin-bottom: 6px; border: 1px solid var(--line); border-radius: 9px; font-variant-numeric: tabular-nums; }
  .file span:last-child { padding-right: 8px; }
  .none { margin: 0 0 12px; }
  .sending { padding: 10px 14px 14px; border: 1px solid var(--line); border-radius: 9px; }
  .line { display: flex; align-items: center; gap: 12px; margin-bottom: 10px; font-variant-numeric: tabular-nums; }
  pre { margin: 0; white-space: pre-wrap; font: inherit; line-height: 1.6; user-select: text; }
  form { height: 100%; max-width: 900px; padding: 20px 28px 24px; display: flex; flex-direction: column; gap: 14px; }
  .names { display: flex; gap: 14px; }
  .names label, .notes { display: flex; flex-direction: column; gap: 6px; color: var(--muted); }
  .names label:first-child { width: 170px; }
  .field { color: var(--text); }
  .notes { flex: 1; min-height: 120px; }
  textarea { flex: 1; min-height: 0; resize: none; line-height: 1.6; }
  .check { display: flex; align-items: flex-start; gap: 10px; cursor: pointer; line-height: 1.45; }
  .check input { width: 15px; height: 15px; margin: 2px 0 0; accent-color: var(--accent); }
  small { display: block; font-size: 12px; color: var(--muted); }
  form p { margin: 0; min-height: 20px; color: var(--muted); overflow-wrap: anywhere; }
  form .muted { margin-left: 6px; font-size: 12px; }
  form .warn { color: var(--warn); }
  .bad { color: var(--del); }
  .first { margin-top: 14px; }
</style>
