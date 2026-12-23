<!-- Building a draft's files on this computer, with what each step prints. -->
<script lang="ts">
  import { onDestroy, untrack } from 'svelte'
  import { slide } from 'svelte/transition'
  import Icon from './Icon.svelte'
  import Mark from './Mark.svelte'
  import Progress from './Progress.svelte'
  import { making, systemName } from './making.svelte'
  import { MOVE, ms } from './motion'
  import type { Release } from './releases.svelte'
  import { store } from './store.svelte'

  let { release: r }: { release: Release } = $props()
  const known = $derived(making.plan?.id === making.idOf(r) ? making.plan.plan : null)
  const job = $derived(making.of(r))
  const going = $derived(job?.state === 'running')
  let sure = $state(false)

  // Fetching or committing can change what there is to build.
  $effect(() => {
    void [r.id, r.commit, store.status]
    untrack(() => void making.look(r))
  })
  $effect(() => {
    void r.id
    sure = false
  })

  let now = $state(Date.now())
  const timer = setInterval(() => (now = Date.now()), 1000)
  onDestroy(() => clearInterval(timer))

  function took(from: number, to: number) {
    if (!from) return ''
    const s = Math.max(0, Math.round(((to || now) - from) / 1000))
    return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`
  }

  /** Keeps a log at its end, unless the reader scrolled up. */
  function follow(node: HTMLElement) {
    let end = true
    const look = () => (end = node.scrollHeight - node.scrollTop - node.clientHeight < 30)
    node.addEventListener('scroll', look)
    const watch = new MutationObserver(() => { if (end) node.scrollTop = node.scrollHeight })
    watch.observe(node, { childList: true, subtree: true, characterData: true })
    node.scrollTop = node.scrollHeight
    return () => { watch.disconnect(); node.removeEventListener('scroll', look) }
  }

  const files = $derived(r.files?.length ?? 0)
</script>

{#if known?.newest}
  <div class="card note" transition:slide={{ duration: ms(MOVE) }}>
    <span class="grow">There is a newer commit on {known.newest.branch}: “{known.newest.subject}”.</span>
    {#if sure && files}<button class="btn danger" disabled={making.busy || going} onclick={() => making.move(r, known.newest!.commit)}>Remove {files === 1 ? 'the file' : `${files} files`} and use it</button>
    {:else}<button class="btn" disabled={making.busy || going} onclick={() => (files ? (sure = true) : making.move(r, known.newest!.commit))}>Use the newest commit</button>{/if}
  </div>
{/if}

{#if known?.problem}<p class="bad">{known.problem}</p>
{:else if known?.missing}
  <div class="card note">
    <span class="grow">{known.written ? 'Your release file isn’t in this commit. Commit and push it, then use the newest commit.' : 'Slipstream can build the files on this computer. It needs a small file that says which commands to run.'}</span>
    <button class="btn" disabled={making.busy} onclick={() => making.setUp(r)}>{known.written ? 'Open the file' : 'Set up building'}</button>
  </div>
{/if}

{#each known?.systems ?? [] as s (s.system)}
  <div class="card">
    <div class="line top">
      {#if s.here && job}<Mark state={job.state} />{/if}
      <div class="grow"><strong>{systemName(s.system)}</strong>
        <div class="muted truncate">{s.here ? (s.files ?? []).map((f) => f.replaceAll('{version}', r.tag.replace(/^v/, ''))).join(', ') : `Open this draft in Slipstream on a ${s.system === 'mac' ? 'Mac' : `${systemName(s.system)} computer`} to build it there.`}</div>
      </div>
      {#if s.here}
        {#if going}<button class="btn" onclick={() => making.stop()}>Stop</button>
        {:else}<button class="btn" disabled={making.busy || making.state?.state === 'running'} onclick={() => making.start(r, known!)}>{job?.ready ? 'Send again' : job?.state === 'passed' ? 'Build again' : job ? 'Try again' : 'Build here'}</button>{/if}
      {/if}
    </div>
    {#if s.here && job}
      <div class="steps" transition:slide={{ duration: ms(MOVE) }}>
        {#each job.steps as step, i (i)}
          {const lines = $derived(making.logs[i])}
          {const shown = $derived(making.isOpen(i) && !!lines?.length)}
          <button class="line step" aria-expanded={shown} disabled={!lines?.length} onclick={() => making.toggle(i)}>
            <Mark state={step.state} /><span class={['truncate grow', { code: step.command }]}>{step.name}</span><span class="muted time">{['waiting', 'skipped'].includes(step.state) ? '' : took(step.started, step.finished)}</span>
          </button>
          {#if i === job.steps.length - 1 && step.state === 'running'}
            <div class="bar" transition:slide={{ duration: ms(MOVE) }}><Progress percent={job.percent} waiting={job.percent === 100} label="Sending the files" /></div>
          {/if}
          {#if shown}
            <div class="log" transition:slide={{ duration: ms(MOVE) }}><pre {@attach follow}>{lines!.join('\n')}</pre></div>
          {/if}
        {/each}
        {#if job.error}<p class="bad why" transition:slide={{ duration: ms(MOVE) }}>{job.error}</p>{/if}
      </div>
    {/if}
  </div>
{/each}

<style>
  .card { margin-bottom: 8px; border: 1px solid var(--line); border-radius: 9px; overflow: hidden; }
  .note { padding: 10px 14px; display: flex; align-items: center; gap: 14px; line-height: 1.45; color: var(--muted); }
  .note .btn { flex: none; color: var(--text); }
  .note .danger { color: var(--del); }
  .grow { flex: 1; min-width: 0; }
  .line { width: 100%; padding: 0 14px; display: flex; align-items: center; gap: 12px; text-align: left; }
  .top { min-height: 56px; }
  .top .muted { font-size: 12px; }
  strong { font-weight: 600; }
  .steps { padding: 4px 0; border-top: 1px solid var(--line); }
  .step { height: 32px; transition: background var(--quick); }
  .step:hover:not(:disabled) { background: color-mix(in srgb, var(--text), transparent 95%); }
  .code { font: 12px var(--mono); }
  .time { font-size: 12px; font-variant-numeric: tabular-nums; }
  .bar { padding: 4px 14px 12px 35px; }
  .log { margin: 2px 14px 8px 35px; border-radius: 8px; background: var(--panel); }
  pre { margin: 0; max-height: 300px; padding: 12px 14px; overflow: auto; font: 12px/1.6 var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .bad { margin: 0 0 12px; color: var(--del); overflow-wrap: anywhere; }
  .why { margin: 6px 14px 10px 35px; }
</style>
