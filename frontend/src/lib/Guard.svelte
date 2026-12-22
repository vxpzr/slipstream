<!-- Asks before a commit that holds a secret, or a file GitHub would refuse. -->
<script lang="ts">
  import { untrack } from 'svelte'
  import Dialog from './Dialog.svelte'
  import { store } from './store.svelte'

  const found = untrack(() => store.guard!)
  const secrets = found.some((f) => f.kind === 'secret' || f.kind === 'private')
  const large = found.some((f) => f.kind === 'large' || f.kind === 'refused')
  const files = new Set(found.map((f) => f.path)).size
  const close = () => (store.guard = null)
  const size = (n: number) => `${Math.round(n / 1048576).toLocaleString()} MB`
</script>

<Dialog title={secrets && large ? 'Check these files first' : secrets ? 'This commit may hold a secret' : files === 1 ? 'This file is very large' : 'These files are very large'} width={520} onclose={close}>
  <p>{#if secrets}Anyone who can see the repository could read it, and it stays in the history even if you delete it later.{/if}
    {#if large}A large file also stays in the history, which can stop you from pushing.{/if}</p>
  <ul>
    {#each found as f, i (i)}
      <li>
        <div class="path" title={f.path}>{f.path}{f.line ? `:${f.line}` : ''}</div>
        <div class="muted">
          {#if f.kind === 'secret'}Looks like {f.what}{#if f.hint}, <code>{f.hint}</code>{/if}
          {:else if f.kind === 'private'}A file like this {f.what}
          {:else}{size(f.size)}. {f.what}.{/if}
        </div>
      </li>
    {/each}
  </ul>
  <div class="acts">
    <button class="btn" onclick={() => store.commitStaged(true)}>Commit anyway</button>
    <button class="btn primary" onclick={() => store.leaveOut()}>{files === 1 ? 'Leave this file out' : `Leave these ${files} files out`}</button>
  </div>
</Dialog>

<style>
  p { margin: 12px 0 14px; line-height: 1.5; color: var(--muted); }
  ul { max-height: 40vh; margin: 0 0 20px; padding: 0; overflow: auto; list-style: none; border: 1px solid var(--line); border-radius: 8px; }
  li { padding: 9px 12px; }
  li + li { border-top: 1px solid var(--line); }
  .path { overflow-wrap: anywhere; font-weight: 500; }
  li .muted { margin-top: 2px; font-size: 12px; }
  code { font-family: var(--mono); }
  .acts { display: flex; justify-content: flex-end; gap: 8px; }
</style>
