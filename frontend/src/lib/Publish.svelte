<!-- Makes a home on GitHub for a repository that is only on this computer. -->
<script lang="ts">
  import { onMount } from 'svelte'
  import { PullService } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Dialog from './Dialog.svelte'
  import Tabs from './Tabs.svelte'
  import { store } from './store.svelte'

  let owner = $state(store.account?.login ?? '')
  let owners = $state.raw<string[]>([])
  let name = $state(store.repo?.name ?? '')
  let about = $state('')
  let who = $state<'private' | 'public'>('private')
  let problem = $state('')
  let input = $state<HTMLInputElement>()
  const busy = $derived(store.syncing)
  const clean = $derived(name.trim().replace(/[^\w.-]+/g, '-'))

  onMount(() => {
    input?.select()
    // Without this list, their own account still works.
    if (store.account) void PullService.Owners().then((o) => (owners = o ?? []), (e) => console.warn(e))
  })

  const close = () => { if (!busy) store.publishing = false }

  async function publish(e: SubmitEvent) {
    e.preventDefault()
    if (busy || !clean) return
    problem = ''
    problem = await store.publish(owner, clean, about.trim(), who === 'private')
  }
</script>

<Dialog title="Publish to GitHub" width={460} onclose={close}>
  {#if store.account}
    <form onsubmit={publish}>
      {#if owners.length > 1}
        <label>Owner<select class="field" bind:value={owner} disabled={busy}>{#each owners as o}<option value={o}>{o}</option>{/each}</select></label>
      {/if}
      <label>Name<input class="field" bind:this={input} bind:value={name} spellcheck="false" autocomplete="off" disabled={busy} /></label>
      <label>Description (optional)<input class="field" bind:value={about} autocomplete="off" disabled={busy} /></label>
      <Tabs label="Who can see it" value={who} onchange={(w) => { if (!busy) who = w }} options={[{ key: 'private', label: 'Private' }, { key: 'public', label: 'Public' }]} />
      <p class="muted">{who === 'private' ? 'Only you and people you invite can see it.' : 'Anyone on the internet can see it, with every commit you have made on this branch.'}</p>
      <p class="warn" role="alert">{problem || (clean && clean !== name.trim() ? `It will be called ${clean}.` : '')}</p>
      <div class="acts">
        <button type="button" class="btn" disabled={busy} onclick={close}>Cancel</button>
        <button class="btn primary" disabled={busy || !clean}>{busy ? 'Publishing' : `Publish to ${owner}/${clean}`}</button>
      </div>
    </form>
  {:else}
    <p class="first">Sign in to GitHub to publish {store.repo?.name}.</p>
    <div class="acts"><button class="btn primary" onclick={() => { close(); store.signingIn = true }}>Sign in to GitHub</button></div>
  {/if}
</Dialog>

<style>
  form { margin-top: 16px; display: flex; flex-direction: column; gap: 14px; }
  label { display: flex; flex-direction: column; gap: 6px; }
  p { margin: 0; line-height: 1.5; overflow-wrap: anywhere; }
  .first { margin: 14px 0 20px; }
  .warn { min-height: 20px; color: var(--warn); }
  .acts { display: flex; justify-content: flex-end; gap: 8px; }
  .acts .btn { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
</style>
