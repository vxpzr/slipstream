<!-- Asks before a commit that holds a secret, or a file GitHub would refuse. -->
<script lang="ts">
  import { slide } from 'svelte/transition'
  import Dialog from './Dialog.svelte'
  import { MOVE, ms } from './motion'
  import { store } from './store.svelte'

  // What is shown stays put while the window fades away.
  let last = store.guard!
  const found = $derived((last = store.guard ?? last))
  const files = $derived([...new Set(found.map((f) => f.path))])
  const secrets = $derived(found.some((f) => f.kind === 'secret' || f.kind === 'private'))
  const large = $derived(found.some((f) => f.kind === 'large' || f.kind === 'refused'))
  // Ignoring a file only helps if it isn't in the history yet.
  const fresh = $derived(new Set((store.status?.staged ?? []).filter((f) => f.kind === 'added').map((f) => f.path)))
  const ignorable = $derived(files.filter((p) => fresh.has(p)))
  // Code with a key in it needs the key taken out. The others don't belong here at all.
  const never = $derived(ignorable.length === files.length && found.every((f) => f.kind !== 'secret'))
  const many = $derived(files.length > 1)
  const close = () => (store.guard = null)
  const size = (n: number) => `${Math.round(n / 1048576).toLocaleString()} MB`
</script>

<Dialog title={secrets && large ? 'Check these files first' : secrets ? 'This commit may hold a secret' : many ? 'These files are very large' : 'This file is very large'} width={540} onclose={close}>
  <p>{#if secrets}Anyone who can see the repository could read it, and it stays in the history even if you delete it later.{/if}
    {#if large}A large file also stays in the history, which can stop you from pushing.{/if}</p>
  <ul>
    {#each files as path (path)}
      <li transition:slide|local={{ duration: ms(MOVE) }}>
        <div class="about">
          <div class="path" title={path}>{path}</div>
          {#each found.filter((f) => f.path === path) as f}
            <div class="muted">
              {#if f.kind === 'secret'}Line {f.line} looks like {f.what}{#if f.hint}, <code>{f.hint}</code>{/if}
              {:else if f.kind === 'private'}A file like this {f.what}
              {:else}{size(f.size)}. {f.what}.{/if}
            </div>
          {/each}
        </div>
        {#if many}
          <button class="btn" onclick={() => store.leaveOut([path])}>Leave out</button>
          {#if fresh.has(path)}<button class="btn" title="Add it to .gitignore" onclick={() => store.ignoreFound([path])}>Ignore</button>{/if}
        {/if}
      </li>
    {/each}
  </ul>
  {#if ignorable.length}<p>Ignoring adds {many ? 'a file' : 'the file'} to .gitignore, so Git won't offer it again. It stays on your computer.</p>{/if}
  <div class="acts">
    <button class="btn apart" onclick={() => store.commitStaged(true)}>Commit anyway</button>
    <button class={['btn', { primary: !never }]} onclick={() => store.leaveOut(files)}>{many ? 'Leave all out' : 'Leave it out'}</button>
    {#if ignorable.length === files.length}
      <button class={['btn', { primary: never }]} onclick={() => store.ignoreFound(files)}>{many ? 'Ignore all' : 'Add to .gitignore'}</button>
    {/if}
  </div>
</Dialog>

<style>
  p { margin: 12px 0 14px; line-height: 1.5; color: var(--muted); }
  ul { max-height: 40vh; margin: 0; padding: 0; overflow: auto; list-style: none; border: 1px solid var(--line); border-radius: 8px; }
  li { padding: 9px 12px; display: flex; align-items: center; gap: 8px; }
  li + li { border-top: 1px solid var(--line); }
  li .btn { flex: none; height: 28px; padding: 0 11px; }
  .about { flex: 1; min-width: 0; }
  .path { overflow-wrap: anywhere; font-weight: 500; }
  li .muted { margin-top: 2px; font-size: 12px; }
  code { font-family: var(--mono); }
  .acts { display: flex; gap: 8px; margin-top: 20px; }
  .apart { margin-right: auto; }
</style>
