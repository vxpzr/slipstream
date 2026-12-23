<!-- Copies a repository to this computer: one of the user's own, or any address. -->
<script lang="ts">
  import { onMount } from 'svelte'
  import { PullService, RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { Slug } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
  import type { RepoSummary } from '../../bindings/github.com/vxpzr/slipstream/internal/github'
  import Dialog from './Dialog.svelte'
  import Icon from './Icon.svelte'
  import MotionList from './MotionList.svelte'
  import Swap from './Swap.svelte'
  import { appear } from './motion'
  import { store } from './store.svelte'
  import { ago } from './time'

  let text = $state('')
  let repos = $state.raw<RepoSummary[] | null>(null)
  let listProblem = $state('')
  let picked = $state.raw<RepoSummary | null>(null)
  let folder = $state('')
  let name = $state('')
  let problem = $state('')
  let step = $state('')
  let percent = $state(0)
  /** The repository an address leads to, if it is somebody else's on GitHub. */
  let theirs = $state.raw<Slug | null>(null)
  let fork = $state(false)
  let stopped = false
  let input = $state<HTMLInputElement>()

  const full = (r: RepoSummary) => `${r.slug.owner}/${r.slug.name}`
  const isAddress = $derived(/^(https?|ssh|git|file):\/\/.|^[\w.-]+@[\w.-]+:./.test(text.trim()))
  const rows = $derived.by(() => {
    const words = isAddress ? [] : text.toLowerCase().split(/\s+/).filter(Boolean)
    return (repos ?? []).filter((r) => words.every((w) => full(r).toLowerCase().includes(w))).map((repo) => ({ key: full(repo), height: 46, repo }))
  })
  const address = $derived(picked ? `https://github.com/${full(picked)}` : isAddress || /^[\w-]+\/[\w.-]+$/.test(text.trim()) ? text.trim() : '')
  const ready = $derived(address !== '' && folder !== '' && name.trim() !== '' && !store.cloning.busy)
  const slash = $derived(folder.includes('\\') ? '\\' : '/')

  onMount(() => {
    input?.focus()
    void api.CloneFolder().then((f) => (folder = f))
  })
  $effect(() => {
    if (!store.account) return
    void PullService.Repos().then((r) => (repos = r ?? []), (e) => (listProblem = e instanceof Error ? e.message : String(e)))
  })

  async function typed() {
    picked = null
    problem = ''
    const now = address
    const [found, other] = now ? await Promise.all([api.CloneName(now).catch(() => ''), store.account ? PullService.Forkable(now).catch(() => null) : null]) : ['', null]
    if (now !== address) return
    name = found
    theirs = other && !repos?.some((r) => same(r.slug, other)) ? other : null
  }

  const same = (a: Slug, b: Slug) => `${a.owner}/${a.name}`.toLowerCase() === `${b.owner}/${b.name}`.toLowerCase()

  function pick(r: RepoSummary) {
    picked = r
    theirs = null
    problem = ''
    name = r.slug.name
  }

  async function change() {
    const next = await api.PickFolder(folder).catch((e) => { store.fail(e); return '' })
    if (next) folder = next
  }

  // Each step counts to 100 on its own, so give each a share of one bar.
  const shares: Record<string, [string, number, number]> = {
    'Receiving objects': ['Downloading', 3, 77], 'Resolving deltas': ['Unpacking', 80, 12], 'Updating files': ['Writing files', 92, 8],
  }

  async function clone() {
    if (!ready) return
    problem = ''
    stopped = false
    const forked = fork && !!theirs
    step = forked ? 'Making your fork' : 'Connecting'
    percent = 0
    store.cloning = { open: true, busy: true }
    const timer = setInterval(async () => {
      const now = await api.CloneProgress().catch(() => null)
      const share = now && shares[now.step]
      if (!share || !store.cloning.busy) return
      step = share[0]
      percent = Math.max(percent, share[1] + (share[2] * now.percent) / 100)
    }, 200)
    try {
      const from = forked ? await PullService.ForkAddress(address) : address
      if (stopped) return void (store.cloning = { open: true, busy: false })
      const repo = await api.Clone(from, folder, name.trim())
      if (repo) {
        await store.showCloned(repo)
        store.cloning = { open: false, busy: false }
        store.toast(forked ? `Forked and cloned ${repo.name}` : `Cloned ${repo.name}`)
        void store.linkUpstream(repo, forked)
        return
      }
    } catch (e) {
      problem = e instanceof Error ? e.message : String(e)
    } finally {
      clearInterval(timer)
    }
    store.cloning = { open: true, busy: false }
  }

  function close() {
    if (store.cloning.busy) {
      stopped = true
      step = 'Stopping'
      void api.CancelClone()
    } else store.cloning = { open: false, busy: false }
  }
</script>

<Dialog title="Clone a repository" width={540} onclose={close}>
  <div class="body">
    <Swap value={store.cloning.busy} id={String}>
      {#snippet children(busy)}
        {#if busy}
          <div class="empty">
            <strong>Cloning {name}</strong><span role="status">{step}</span>
            <div class="track" role="progressbar" aria-valuenow={Math.round(percent)} aria-valuemin={0} aria-valuemax={100} aria-label="Cloning"><div class="fill" style:transform="scaleX({percent / 100})"></div></div>
            <button class="btn" onclick={close}>Cancel</button>
          </div>
        {:else}
          <form onsubmit={(e) => { e.preventDefault(); void clone() }}>
            <input class="field" bind:this={input} bind:value={text} oninput={typed} spellcheck="false" placeholder={store.account ? 'Find one of yours, or paste an address' : 'https://github.com/owner/name'} aria-label="Repository" />
            <div class="list">
              {#if !store.account}
                <div class="empty">Sign in to pick from your own repositories.<button type="button" class="btn again" onclick={() => { close(); store.signingIn = true }}>Sign in to GitHub</button></div>
              {:else if listProblem}<div class="empty" role="alert">{listProblem}</div>
              {:else if !repos}<div class="empty waiting" role="status">Loading your repositories</div>
              {:else if !rows.length}<div class="empty">{address ? `Ready to clone ${address}` : 'None of your repositories match. You can also paste an address.'}</div>
              {:else}
                <MotionList items={rows} label="Your repositories" selected={picked ? full(picked) : null} onselect={(i) => pick(i.repo)} onactivate={() => clone()}>
                  {#snippet row({ repo })}
                    <div class="repo"><Icon name="repo" />
                      <div class="words"><div class="truncate">{full(repo)}</div><div class="truncate muted about">{repo.about || `Updated ${ago(String(repo.pushed))}`}</div></div>
                      {#if repo.private}<span class="muted tag">Private</span>{:else if repo.fork}<span class="muted tag">Fork</span>{/if}
                    </div>
                  {/snippet}
                </MotionList>
              {/if}
            </div>
            <div class="where">
              <span class="muted truncate" title={folder}><bdi>{folder}{slash}</bdi></span>
              <input class="field" bind:value={name} spellcheck="false" placeholder="name" aria-label="Folder name" />
              <button type="button" class="btn" onclick={change}>Change</button>
            </div>
            <div class="foot">
              {#if problem}<p class="warn" role="alert">{problem}</p>
              {:else if theirs}<label transition:appear><input type="checkbox" bind:checked={fork} /> Fork it to my account first</label>
              {:else}<span></span>{/if}
              <button class="btn primary" disabled={!ready}>Clone</button></div>
          </form>
        {/if}
      {/snippet}
    </Swap>
  </div>
</Dialog>

<style>
  .body { height: 440px; margin: 16px -4px 0; }
  form { height: 100%; padding: 4px; display: flex; flex-direction: column; gap: 12px; }
  .list { flex: 1; min-height: 0; border: 1px solid var(--line); border-radius: 9px; overflow: hidden; }
  .repo { height: 100%; padding: 0 16px; display: flex; align-items: center; gap: 11px; }
  .words { flex: 1; min-width: 0; line-height: 1.35; }
  .about, .tag { font-size: 12px; }
  .where { display: flex; align-items: center; gap: 8px; }
  /* Reading right to left cuts off the start of a long path instead of its end. */
  .where span { flex: 0 1 auto; min-width: 60px; direction: rtl; text-align: left; }
  .where .field { flex: 1; min-width: 140px; }
  .foot { min-height: 38px; display: flex; align-items: center; justify-content: space-between; gap: 14px; }
  p { margin: 0; max-height: 58px; overflow: auto; overflow-wrap: anywhere; }
  label { display: flex; align-items: center; gap: 8px; cursor: pointer; }
  label input { width: 15px; height: 15px; margin: 0; accent-color: var(--accent); }
  .warn { color: var(--warn); }
  .foot .btn { flex: none; min-width: 120px; }
  .track { width: 280px; height: 6px; margin: 14px 0 18px; border-radius: 3px; overflow: hidden; background: var(--line); }
  .fill { height: 100%; background: var(--accent); transform-origin: 0 0; transition: transform 250ms linear; }
  .again { margin-top: 12px; }
  .waiting { animation: late 200ms 300ms both; }
  @keyframes late { from { opacity: 0; } }
</style>
