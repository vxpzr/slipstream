<!-- Small questions about a commit or a branch: a name, where to copy it, or whether to delete it. -->
<script lang="ts">
  import { onMount, tick, untrack } from 'svelte'
  import Dialog from './Dialog.svelte'
  import Picker, { type Choice } from './Picker.svelte'
  import { store } from './store.svelte'
  import { work, type Ask } from './work.svelte'

  let { ask }: { ask: Ask } = $props()
  const uid = $props.id()
  let name = $state(untrack(() => (ask.kind === 'rename' ? ask.branch : '')))
  let remote = $state(false)
  let input = $state<HTMLInputElement | null>(null)

  const clean = $derived(name.trim().replace(/\s+/g, '-'))
  const taken = $derived(ask.kind !== 'tag' && store.branches.some((b) => !b.remote && b.name === clean) && !(ask.kind === 'rename' && clean === ask.branch))
  const title = $derived({ branch: 'New branch', tag: 'Add a tag', copy: 'Copy to another branch', rename: 'Rename branch', delete: `Delete ${ask.kind === 'delete' ? ask.branch : ''}?` }[ask.kind])
  const places = $derived(store.branches.filter((b) => !b.remote && !b.current).map((b): Choice => ({
    key: b.name, label: b.name, icon: 'branch', run: () => { if (ask.kind === 'copy') void work.copyTo(ask.commit, b.name) },
  })))

  onMount(() => void tick().then(() => input?.select()))

  const close = () => { if (!work.busy) work.asking = null }

  function submit(e: SubmitEvent) {
    e.preventDefault()
    if (!clean || taken) return
    if (ask.kind === 'branch') void work.newBranch(clean, ask.commit)
    else if (ask.kind === 'tag') void work.tag(clean, ask.commit)
    else if (ask.kind === 'rename') {
      if (clean === ask.branch) close()
      else void work.rename(ask.branch, clean)
    }
  }
</script>

<Dialog {title} width={ask.kind === 'copy' ? 440 : 400} onclose={close}>
  {#if ask.kind === 'copy'}
    <p>Adds a copy of “{ask.commit.subject}”. You stay on {store.status?.branch || 'this commit'}, and your files aren't touched.</p>
    <div class="list"><Picker choices={places} placeholder="Find a branch" onpick={() => {}} height={204} /></div>
  {:else if ask.kind === 'delete'}
    <p>{ask.info.only ? `${ask.info.only === 1 ? 'One commit is' : `${ask.info.only} commits are`} on no other branch. You can bring the branch back from the timeline for 30 days.` : 'All of its commits are on other branches too, so nothing is lost.'}</p>
    {#if ask.info.upstream}
      <label class="also"><input type="checkbox" bind:checked={remote} disabled={work.busy} /><span>Also delete {ask.info.upstream}<br /><small>This removes it for everyone, and the timeline can't bring that back.</small></span></label>
    {/if}
    <div class="acts">
      <button class="btn" disabled={work.busy} onclick={close}>Cancel</button>
      <button class="btn primary" disabled={work.busy} onclick={() => ask.kind === 'delete' && work.delete(ask.branch, remote)}>{work.busy ? 'Deleting' : 'Delete'}</button>
    </div>
  {:else}
    <form onsubmit={submit}>
      <p>{ask.kind === 'rename' ? 'The remote keeps the old name, if it has this branch.' : ask.kind === 'tag' ? `Names “${ask.commit.subject}”, such as v1.0.` : `Starts at “${ask.commit.subject}” and switches to it.`}</p>
      <input class="field" bind:this={input} bind:value={name} aria-label={ask.kind === 'tag' ? 'Tag name' : 'Branch name'} placeholder={ask.kind === 'tag' ? 'Tag name' : 'Branch name'}
        aria-describedby="{uid}-note" spellcheck="false" autocomplete="off" disabled={work.busy} />
      <div class="note" id="{uid}-note">{taken ? 'There is already a branch with that name.' : clean !== name.trim() ? `It will be called ${clean}.` : ''}</div>
      <div class="acts">
        <button type="button" class="btn" disabled={work.busy} onclick={close}>Cancel</button>
        <button class="btn primary" disabled={!clean || taken || work.busy}>{ask.kind === 'branch' ? 'Create branch' : ask.kind === 'tag' ? 'Add tag' : 'Rename'}</button>
      </div>
    </form>
  {/if}
</Dialog>

<style>
  p { margin: 10px 0 16px; line-height: 1.5; color: var(--muted); overflow-wrap: anywhere; }
  .list { height: 262px; margin: 0 -8px; }
  .note { height: 18px; margin: 6px 2px 12px; font-size: 12px; color: var(--muted); }
  .also { display: flex; align-items: flex-start; gap: 10px; margin-bottom: 20px; line-height: 1.5; }
  .also input { margin: 3px 0 0; accent-color: var(--accent); }
  small { color: var(--muted); font-size: 12px; }
  .acts { display: flex; justify-content: flex-end; gap: 8px; }
</style>
