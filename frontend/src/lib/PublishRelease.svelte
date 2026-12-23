<!-- The last look before everybody can see a release. -->
<script lang="ts">
  import { onMount } from 'svelte'
  import { ReleaseService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Dialog from './Dialog.svelte'
  import { builds } from './builds.svelte'
  import { releases, type Release } from './releases.svelte'

  let { release: r }: { release: Release } = $props()
  /** The commit the tag is on already, nothing if there is no such tag, or null until known. */
  let tagged = $state<string | null>(null)
  let problem = $state('')

  const short = (commit: string) => (/^[0-9a-f]{40}$/.test(commit) ? commit.slice(0, 7) : commit)
  const elsewhere = $derived(!!tagged && /^[0-9a-f]{40}$/.test(r.commit) && tagged !== r.commit)
  const files = $derived(r.files?.length ?? 0)
  const close = () => { if (!releases.busy) releases.asking = null }

  onMount(() => {
    if (builds.slug) api.TagCommit(builds.slug, r.tag).then((c) => (tagged = c), (e) => (problem = String(e instanceof Error ? e.message : e)))
  })
</script>

<Dialog title="Publish {r.title}?" width={460} onclose={close}>
  <dl>
    <dt>Version</dt><dd>{r.tag}{r.early ? ', marked as an early version' : ''}</dd>
    <dt>Commit</dt><dd><code>{short(tagged || r.commit)}</code></dd>
    <dt>Files</dt><dd>{files ? (r.files ?? []).map((f) => f.name).join(', ') : 'Only the source code, which GitHub adds'}</dd>
  </dl>
  <p class={{ warn: elsewhere || problem }} role={elsewhere || problem ? 'alert' : undefined}>
    {#if problem}{problem}
    {:else if elsewhere}The tag {r.tag} already exists on another commit, {short(tagged!)}, and not on {short(r.commit)}. The release would use that one.
    {:else if tagged === null}Looking for the tag
    {:else if tagged}The tag {r.tag} is already there.
    {:else}GitHub makes the tag {r.tag} now.{/if}
  </p>
  <p>Everybody who can see this repository can download it straight away.</p>
  <div class="acts">
    <button class="btn" disabled={!!releases.busy} onclick={close}>Cancel</button>
    <button class="btn primary" disabled={!!releases.busy || tagged === null || elsewhere} onclick={() => releases.publish(r)}>{releases.busy === 'publish' ? 'Publishing' : 'Publish'}</button>
  </div>
</Dialog>

<style>
  dl { margin: 16px 0; display: grid; grid-template-columns: 76px minmax(0, 1fr); gap: 8px 12px; line-height: 1.45; }
  dt { color: var(--muted); }
  dd { margin: 0; overflow-wrap: anywhere; }
  code { font: 12px var(--mono); }
  p { margin: 0 0 8px; min-height: 20px; line-height: 1.5; color: var(--muted); }
  .warn { color: var(--warn); }
  .acts { margin-top: 18px; display: flex; justify-content: flex-end; gap: 8px; }
</style>
