<script lang="ts">
  import DiffPane from '../lib/DiffPane.svelte'
  import FileRow from '../lib/FileRow.svelte'
  import MotionList from '../lib/MotionList.svelte'
  import Swap from '../lib/Swap.svelte'
  import { store } from '../lib/store.svelte'

  const items = $derived(store.commits.map((commit) => ({ key: commit.hash, height: 54, commit })))
  const files = $derived(store.commitFiles?.files.map((file) => ({ key: `${store.commitFiles!.hash}:${file.path}`, height: 30, file })) ?? [])

  $effect(() => {
    if (!store.commit && store.commits[0]) void store.selectCommit(store.commits[0])
  })

  const relative = new Intl.RelativeTimeFormat('en', { numeric: 'auto' })
  function ago(seconds: number) {
    const s = seconds - Date.now() / 1000
    for (const [unit, size] of [['year', 31536000], ['month', 2592000], ['week', 604800], ['day', 86400], ['hour', 3600], ['minute', 60]] as const) {
      if (Math.abs(s) >= size) return relative.format(Math.trunc(s / size), unit)
    }
    return 'just now'
  }
  const refName = (ref: string) => ref.replace(/^HEAD -> /, '').replace(/^tag: /, '')
</script>

{#if items.length === 0}
  <div class="empty"><strong>No commits yet</strong>Your first commit will show up here.</div>
{:else}
  <div class="view">
    <section class="side">
      <MotionList {items} selected={store.commit?.hash ?? null} label="Commits" anchored
        onselect={(i) => store.selectCommit(i.commit)} onend={() => store.loadMoreCommits()}>
        {#snippet row({ commit })}
          <div class="commit">
            <div class="line">
              <span class="truncate subject">{commit.subject}</span>
              {#each (commit.refs ?? []).filter((r) => r !== 'HEAD' && !r.endsWith('/HEAD')).slice(0, 2) as ref}<span class="ref truncate">{refName(ref)}</span>{/each}
            </div>
            <div class="muted truncate">{commit.author}, {ago(commit.time)}</div>
          </div>
        {/snippet}
      </MotionList>
    </section>
    <section class="detail">
      <div class="about">
        <Swap value={store.commit} id={(c) => c?.hash ?? 'none'} duration={140}>
          {#snippet children(c)}
            {#if c}
              <div class="info">
                <h1>{c.subject}</h1>
                {#if c.body}<p>{c.body}</p>{/if}
                <div class="muted">{c.author} committed <span class="hash">{c.hash.slice(0, 7)}</span> on {new Date(c.time * 1000).toLocaleString()}</div>
              </div>
            {/if}
          {/snippet}
        </Swap>
      </div>
      <div class="split">
        <div class="files">
          <MotionList items={files} label="Files in this commit" onselect={(i) => store.selectCommitFile(i.file)}
            selected={store.commitFile && store.commitFiles ? `${store.commitFiles.hash}:${store.commitFile.path}` : null}>
            {#snippet row({ file })}<div class="file"><FileRow {file} /></div>{/snippet}
          </MotionList>
        </div>
        <div class="diff"><DiffPane loaded={store.commitDiff} empty="This commit changes no files" /></div>
      </div>
    </section>
  </div>
{/if}

<style>
  .view { height: 100%; display: flex; }
  .side { width: 330px; flex: none; padding: 6px 0; border-right: 1px solid var(--line); }
  .commit { height: 100%; padding: 0 16px; display: flex; flex-direction: column; justify-content: center; gap: 1px; }
  .line { display: flex; align-items: center; gap: 6px; }
  .subject { flex: 1; min-width: 0; font-weight: 500; }
  .ref { flex: none; max-width: 110px; padding: 0 6px; border-radius: 4px; font-size: 11px; color: var(--accent); background: var(--accent-soft); }
  .detail { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .about { flex: none; height: 128px; border-bottom: 1px solid var(--line); }
  .info { height: 100%; padding: 16px 20px; overflow: auto; user-select: text; }
  h1 { margin: 0 0 4px; font-size: 16px; line-height: 1.35; font-weight: 600; }
  p { margin: 0 0 6px; white-space: pre-wrap; }
  .hash { font-family: var(--mono); font-size: 12px; }
  .split { flex: 1; min-height: 0; display: flex; }
  .files { width: 230px; flex: none; padding: 6px 0; border-right: 1px solid var(--line); }
  .file { height: 100%; padding: 0 14px; display: flex; align-items: center; gap: 8px; }
  .diff { flex: 1; min-width: 0; }
</style>
