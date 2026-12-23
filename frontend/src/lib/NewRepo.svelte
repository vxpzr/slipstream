<!-- Makes a repository, either new or out of a folder that is already there. -->
<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Dialog from './Dialog.svelte'
  import { store } from './store.svelte'

  let { folder }: { folder: string } = $props()
  // A folder that was picked stays where it is.
  const picked = untrack(() => folder)
  const cut = Math.max(picked.lastIndexOf('/'), picked.lastIndexOf('\\'))

  let parent = $state(picked.slice(0, cut) || (picked ? picked.slice(0, cut + 1) : ''))
  let name = $state(picked.slice(cut + 1))
  let readme = $state(true)
  let ignore = $state('')
  let kinds = $state.raw<string[]>([])
  let busy = $state(false)
  let problem = $state('')
  let input = $state<HTMLInputElement>()
  const slash = $derived(parent.includes('\\') ? '\\' : '/')

  onMount(() => {
    input?.focus()
    if (!picked) void api.CloneFolder().then((f) => (parent = f))
    void api.IgnoreKinds().then((k) => (kinds = k ?? []))
  })

  const close = () => { if (!busy) store.creating = null }

  async function change() {
    const next = await api.PickFolder(parent).catch((e) => { store.fail(e); return '' })
    if (next) parent = next
  }

  async function create(e: SubmitEvent) {
    e.preventDefault()
    if (busy || !name.trim() || !parent) return
    busy = true
    problem = ''
    try {
      const repo = await api.Create(parent, name.trim(), readme, ignore)
      if (repo) {
        await store.showCloned(repo)
        store.toast(`${repo.name} is ready`, { label: 'Publish to GitHub', run: () => { if (store.repo?.path === repo.path && !store.status?.hasRemote) store.publishing = true } })
      }
      store.creating = null
    } catch (e) {
      problem = e instanceof Error ? e.message : String(e)
    }
    busy = false
  }
</script>

<Dialog title={picked ? 'Make this folder a repository?' : 'New repository'} width={480} onclose={close}>
  <form onsubmit={create}>
    {#if picked}
      <p class="muted">{picked} doesn’t use Git yet. Its files stay as they are, and you choose what goes in the first commit.</p>
    {:else}
      <label class="name">Name<input class="field" bind:this={input} bind:value={name} spellcheck="false" autocomplete="off" placeholder="my-project" disabled={busy} /></label>
      <div class="where"><span class="muted truncate" title={parent}><bdi>{parent}{slash}{name.trim()}</bdi></span><button type="button" class="btn" disabled={busy} onclick={change}>Change</button></div>
    {/if}
    <label class="tick"><input type="checkbox" bind:checked={readme} disabled={busy} /><span>Add a README<br /><small>A page that says what the project is for.</small></span></label>
    <label class="kind"><span>Ignore files made by<br /><small>Keeps clutter and .env files out of your commits.</small></span>
      <select class="field" bind:value={ignore} disabled={busy}><option value="">Nothing</option>{#each kinds as k}<option value={k}>{k}</option>{/each}</select></label>
    <p class="warn" role="alert">{problem}</p>
    <div class="acts">
      <button type="button" class="btn" disabled={busy} onclick={close}>Cancel</button>
      <button class="btn primary" disabled={busy || !name.trim() || !parent}>{picked ? 'Make it a repository' : 'Create'}</button>
    </div>
  </form>
</Dialog>

<style>
  form { margin-top: 16px; display: flex; flex-direction: column; gap: 16px; }
  p { margin: 0; line-height: 1.5; overflow-wrap: anywhere; }
  .name { display: flex; flex-direction: column; gap: 6px; }
  .where { display: flex; align-items: center; gap: 12px; }
  .where span { flex: 1; direction: rtl; text-align: left; }
  .tick { display: flex; align-items: flex-start; gap: 10px; line-height: 1.5; }
  .tick input { margin: 3px 0 0; accent-color: var(--accent); }
  .kind { display: flex; align-items: center; justify-content: space-between; gap: 16px; line-height: 1.5; }
  .kind select { width: 140px; }
  small { color: var(--muted); font-size: 12px; }
  .warn { min-height: 20px; color: var(--warn); }
  .acts { display: flex; justify-content: flex-end; gap: 8px; }
</style>
