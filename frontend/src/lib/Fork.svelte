<!-- Copies the open repository to the user's own account, and pushes there from then on. -->
<script lang="ts">
  import { untrack } from 'svelte'
  import Dialog from './Dialog.svelte'
  import { store } from './store.svelte'

  const { from, push } = untrack(() => store.forking!)
  const name = `${from.owner}/${from.name}`
  const close = () => { if (!store.makingFork) store.forking = null }
</script>

<Dialog title={push ? `You can't push to ${name}` : `Fork ${name}?`} width={440} onclose={close}>
  <p>{push ? "You don't have permission to change it, but you can push to a copy of your own." : 'This makes a copy of it on your GitHub account.'}
    Your commits will go to the copy. New work from {name} still arrives when you fetch, and your pull requests go there.</p>
  <div class="acts">
    <span class="muted" role="status">{store.makingFork ? 'Making your fork. This can take a minute.' : ''}</span>
    <button class="btn" disabled={store.makingFork} onclick={close}>Cancel</button>
    <button class="btn primary" disabled={store.makingFork} onclick={() => store.fork()}>{push ? 'Fork and push' : 'Fork'}</button>
  </div>
</Dialog>

<style>
  p { margin: 12px 0 20px; line-height: 1.5; color: var(--muted); overflow-wrap: anywhere; }
  .acts { display: flex; align-items: center; justify-content: flex-end; gap: 8px; }
  .acts span { flex: 1; font-size: 12px; }
</style>
