<!-- GitHub Actions: how each build went, and what a failed step printed. -->
<script lang="ts">
  import { slide } from 'svelte/transition'
  import { PullService } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Icon from '../lib/Icon.svelte'
  import Mark from '../lib/Mark.svelte'
  import MotionList from '../lib/MotionList.svelte'
  import Swap from '../lib/Swap.svelte'
  import { builds, going, type StepLog } from '../lib/builds.svelte'
  import { MOVE, ms } from '../lib/motion'
  import { store } from '../lib/store.svelte'
  import { ago } from '../lib/time'

  const items = $derived((builds.list ?? []).map((build) => ({ key: String(build.id), height: 54, build })))
  const id = $derived(builds.build?.id)

  $effect(() => {
    void id
    if (builds.build) void builds.loadJobs(builds.build)
  })

  let now = $state(Date.now())
  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 1000)
    return () => clearInterval(timer)
  })

  /** "1m 20s", or nothing if it has not started. */
  function took(from: string, to: string, state: string) {
    const start = Date.parse(from)
    const end = going(state) ? now : Date.parse(to)
    if (!(start > 0) || !(end > 0) || state === 'waiting' || state === 'skipped') return ''
    const s = Math.max(0, Math.round((end - start) / 1000))
    return s < 60 ? `${s}s` : s < 3600 ? `${Math.floor(s / 60)}m ${s % 60}s` : `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`
  }

  /** The end of a log is the part that matters. */
  const end = (node: HTMLElement) => void (node.scrollTop = node.scrollHeight)

  const blank = $derived.by(() => {
    if (!store.account) return ['Sign in to see builds', 'Slipstream shows how GitHub Actions is getting on with your commits.']
    if (builds.slug === null) return ['This repository isn’t on GitHub', 'Builds come from GitHub Actions.']
    if (builds.error && !builds.list) return ['Builds could not be loaded', builds.error]
    if (builds.build) return null
    if (builds.list && !builds.list.length) return ['No builds yet', builds.every ? 'This repository has not run GitHub Actions.' : `GitHub Actions has not run on ${store.status?.branch || 'this commit'}.`]
    return null
  })
</script>

{#snippet logBox(log: StepLog)}
  <pre {@attach end}>{#if log.cut}<span class="muted">Earlier lines are on GitHub.
</span>{/if}{#each log.lines ?? [] as l, i (i)}<span class={l.kind}>{l.text}
</span>{:else}<span class="muted">This step printed nothing.</span>{/each}</pre>
{/snippet}

<div class="view">
  <section class="side">
    <div class="head">
      <span>{builds.every ? 'Every branch' : (store.status?.branch || 'No branch')}</span>
      <button class={['every', { on: builds.every }]} aria-pressed={builds.every} aria-label="Show builds of every branch" title={builds.every ? 'Show only this branch' : 'Show every branch'}
        onclick={() => builds.setEvery(!builds.every)}><Icon name="branch" /></button>
    </div>
    <div class="list">
      <MotionList {items} selected={id ? String(id) : null} label="Builds" onselect={(i) => (builds.picked = i.build.id)}>
        {#snippet row({ build: b })}
          <div class="build">
            <Mark state={b.state} />
            <div class="text">
              <div class="truncate title">{b.title}</div>
              <div class="muted truncate">{b.name}{builds.every ? ` on ${b.branch}` : ''}, {ago(b.started)}</div>
            </div>
          </div>
        {/snippet}
      </MotionList>
    </div>
  </section>
  <section class="detail">
    <Swap value={{ blank, build: builds.build }} id={(v) => v.blank?.[0] ?? String(v.build?.id ?? 'none')} duration={140}>
      {#snippet children({ blank, build: b })}
        {#if blank}
          <div class="empty"><strong>{blank[0]}</strong>{blank[1]}
            {#if !store.account}<button class="btn primary first" onclick={() => (store.signingIn = true)}>Sign in to GitHub</button>
            {:else if builds.slug === null && store.status && !store.status.hasRemote}<button class="btn first" onclick={() => (store.publishing = true)}>Publish to GitHub</button>{/if}
          </div>
        {:else if b}
          {const jobs = $derived(builds.jobs[b.id])}
          <div class="scroll"><div class="column">
            <h1>{b.title}</h1>
            <div class="muted">{b.name} #{b.number}{b.attempt > 1 ? `, try ${b.attempt}` : ''}, on {b.branch} at <span class="hash">{b.sha.slice(0, 7)}</span>. {took(b.started, b.updated, b.state) && `${going(b.state) ? 'Running for' : 'Took'} ${took(b.started, b.updated, b.state)}.`}</div>
            <div class="acts">
              {#if going(b.state)}
                <button class="btn" disabled={builds.asked} onclick={() => builds.stop(b)}>Stop</button>
              {:else}
                {#if b.state === 'failed'}<button class="btn primary" disabled={builds.asked} onclick={() => builds.rerun(b, true)}><Icon name="fetch" />Run failed jobs again</button>{/if}
                <button class="btn" disabled={builds.asked} onclick={() => builds.rerun(b, false)}>Run it all again</button>
              {/if}
              <button class="btn" onclick={() => store.browse(b.url)}><Icon name="external" />Open on GitHub</button>
              <button class="btn" onclick={() => store.showCommit(b.sha)}><Icon name="history" />Show commit</button>
            </div>
            {#if builds.error}<p class="bad">{builds.error}</p>{/if}
            {#each jobs ?? [] as j (j.id)}
              {const open = $derived(builds.isOpen(j))}
              <div class="job" transition:slide={{ duration: ms(MOVE) }}>
                <button class="line" aria-expanded={open} onclick={() => builds.toggle(j)}>
                  <Mark state={j.state} /><strong class="truncate grow">{j.name}</strong><span class="muted time">{took(j.started, j.finished, j.state)}</span>
                  <span class={['turn', { up: open }]}><Icon name="chevron" size={14} /></span>
                </button>
                {#if open}
                  <div class="steps" transition:slide={{ duration: ms(MOVE) }}>
                    {#each j.steps ?? [] as s (s.number)}
                      {const shown = $derived(builds.isOpen(j, s) && !going(s.state) && s.state !== 'skipped')}
                      {const log = $derived(builds.logs[builds.keyOf(j, s)])}
                      <button class="line step" aria-expanded={shown} disabled={going(s.state) || s.state === 'skipped'} onclick={() => builds.toggle(j, s)}>
                        <Mark state={s.state} /><span class="truncate grow">{s.name}</span><span class="muted time">{took(s.started, s.finished, s.state)}</span>
                      </button>
                      {#if shown}
                        <div class="log" transition:slide={{ duration: ms(MOVE) }}>
                          {#if typeof log === 'object'}{@render logBox(log)}
                          {:else}<p class="muted wait">{log ?? (going(j.state) ? 'The log will be ready when this job finishes.' : 'Loading the log')}</p>{/if}
                        </div>
                      {/if}
                    {/each}
                  </div>
                {/if}
              </div>
            {/each}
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
  .every { width: 30px; height: 30px; display: grid; place-items: center; border-radius: 8px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .every:hover { color: var(--text); background: color-mix(in srgb, var(--text), transparent 94%); }
  .every.on { color: var(--accent); background: var(--accent-soft); }
  .list { flex: 1; min-height: 0; }
  .build { height: 100%; padding: 0 18px; display: flex; align-items: center; gap: 13px; }
  .text, .grow { flex: 1; min-width: 0; }
  .title { font-weight: 500; }
  .detail { flex: 1; min-width: 0; }
  .scroll { height: 100%; overflow: auto; }
  .column { max-width: 900px; padding: 20px 28px 40px; }
  h1 { margin: 0 0 4px; font-size: 16px; line-height: 1.35; font-weight: 600; overflow-wrap: anywhere; user-select: text; }
  .hash { font-family: var(--mono); font-size: 12px; }
  .acts { display: flex; flex-wrap: wrap; gap: 8px; margin: 16px 0 20px; }
  .job { margin-bottom: 10px; border: 1px solid var(--line); border-radius: 9px; overflow: hidden; }
  .line { width: 100%; height: 40px; padding: 0 14px; display: flex; align-items: center; gap: 12px; text-align: left; transition: background var(--quick), opacity var(--quick); }
  .line:hover:not(:disabled) { background: color-mix(in srgb, var(--text), transparent 95%); }
  strong { font-weight: 600; }
  .steps { border-top: 1px solid var(--line); padding: 4px 0; }
  .step { height: 32px; padding-left: 28px; }
  .step:disabled { opacity: 0.6; }
  .time { font-size: 12px; font-variant-numeric: tabular-nums; }
  .turn { color: var(--muted); transition: transform var(--move) var(--ease); }
  .up { transform: rotate(180deg); }
  .log { margin: 2px 14px 8px 28px; border-radius: 8px; background: var(--panel); }
  .wait { margin: 0; padding: 12px 14px; }
  pre { margin: 0; max-height: 360px; padding: 12px 14px; overflow: auto; font: 12px/1.6 var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .error, .bad { color: var(--del); }
  .warning { color: var(--warn); }
  .command { color: var(--accent); }
  .first { margin-top: 14px; }
</style>
