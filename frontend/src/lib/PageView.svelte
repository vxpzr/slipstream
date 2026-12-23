<!-- An issue with its conversation, or the notes of a release. -->
<script lang="ts">
  import { PullService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { Page } from '../../bindings/github.com/vxpzr/slipstream/internal/github'
  import Avatar from './Avatar.svelte'
  import Icon from './Icon.svelte'
  import Prose from './Prose.svelte'
  import { inbox, type Notice, type PageRef } from './inbox.svelte'
  import { keys } from './keys.svelte'
  import { MOVE, appear } from './motion'
  import { shared } from './pulls.svelte'
  import { store } from './store.svelte'
  import { ago } from './time'

  let { of, notice }: { of: PageRef; notice?: Notice } = $props()

  let page = $state.raw<Page | null>(null)
  let error = $state('')
  let sending = $state(false)
  const { repo, number = 0, tag = '', release = 0 } = $derived(of)
  const name = $derived(`${repo.owner}/${repo.name}`)
  const key = $derived(`${name}#${number}`)
  const text = $derived(shared.drafts[key]?.text ?? '')

  async function load() {
    error = ''
    try {
      const found = await (number ? api.Issue(repo, number) : api.Release(repo, tag, release))
      if (found?.pull) inbox.visit(repo, number)
      else page = found
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }
  void load()

  function write(next: string) {
    const { [key]: _, ...rest } = shared.drafts
    shared.drafts = next ? { ...rest, [key]: { text: next, verdict: 'comment' } } : rest
  }

  async function send() {
    if (sending || !text.trim()) return
    sending = true
    try {
      await api.Comment(repo, number, text)
      write('')
      await load()
    } catch (e) {
      store.fail(e)
    }
    sending = false
  }
</script>

{#if page}
  <div class="view" in:appear>
    <header>
      <div class="heading">
        <h1>{page.title}{#if number}{' '}<span class="muted">#{number}</span>{/if}</h1>
        <div class="actions">
          <button class="btn only" aria-label="Open on GitHub" title="Open on GitHub" onclick={() => store.browse(page!.url)}><Icon name="external" /></button>
          {#if notice}<button class="btn" disabled={inbox.isRead(notice)} onclick={() => inbox.markRead(notice)}>Mark as read</button>{/if}
        </div>
      </div>
      <div class="facts muted">
        <span class="pill {page.state}">{page.state === 'open' ? 'Open' : page.state === 'closed' ? 'Closed' : 'Release'}</span>
        <span class="from">{name}</span><span class="truncate">{page.author.login} {number ? 'opened this' : 'published this'} {ago(String(page.created))}</span>
      </div>
    </header>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="scroll" role="region" aria-label={page.title} tabindex="0">
      <div class="column">
        <article class="card">
          {#if number}<div class="who"><Avatar login={page.author.login} src={page.author.avatar} /><strong>{page.author.login}</strong></div>{/if}
          {#if page.body}<Prose html={page.body} />{:else}<span class="muted">{number ? 'No description.' : 'This release has no notes.'}</span>{/if}
        </article>
        {#if page.partial}<div class="muted">Older comments aren't shown. Open it on GitHub to see everything.</div>{/if}
        {#each page.events ?? [] as e, i (i)}
          <article class="card" in:appear={{ duration: MOVE }}>
            <div class="who"><Avatar login={e.author.login} src={e.author.avatar} /><strong>{e.author.login}</strong><span class="muted">commented {ago(String(e.time))}</span></div>
            <Prose html={e.body} />
          </article>
        {/each}
        {#if number}
          <textarea class="field" rows="4" value={text} placeholder="Write a comment" aria-label="Write a comment" readonly={sending}
            oninput={(e) => write(e.currentTarget.value)} onkeydown={(e) => { if (keys.matches(e, 'submit')) { e.preventDefault(); void send() } }}></textarea>
          <button class="btn primary send" title={keys.label('submit')} disabled={sending || !text.trim()} onclick={send}>{sending ? 'Sending' : 'Comment'}</button>
        {/if}
      </div>
    </div>
  </div>
{:else if error}<div class="empty" role="alert">{error}<button class="btn again" onclick={load}>Try again</button></div>
{:else}<div class="empty waiting" role="status">{number ? 'Loading conversation' : 'Loading release notes'}</div>{/if}

<style>
  .view { height: 100%; display: flex; flex-direction: column; }
  header { flex: none; padding: 16px 20px 12px; border-bottom: 1px solid var(--line); }
  .heading { display: flex; flex-wrap: wrap; align-items: flex-start; gap: 8px 16px; min-height: 32px; }
  .actions { flex: none; display: flex; gap: 8px; }
  .only { width: 32px; padding: 0; }
  h1 { flex: 1 1 240px; min-width: 0; margin: 0; font-size: 16px; line-height: 1.35; font-weight: 600; overflow-wrap: anywhere; user-select: text; }
  h1 .muted { font-weight: 400; }
  .facts { display: flex; align-items: center; gap: 10px; height: 24px; margin-top: 4px; }
  .from { flex: none; color: var(--text); }
  .pill { flex: none; padding: 1px 9px; border-radius: 10px; font-size: 12px; color: var(--accent); background: color-mix(in srgb, currentColor, transparent 86%); }
  .open { color: var(--add); }
  .closed { color: var(--muted); }
  .scroll { flex: 1; min-height: 0; overflow: auto; outline: none; }
  .column { max-width: 860px; padding: 16px 20px 32px; display: flex; flex-direction: column; gap: 12px; }
  .card { padding: 14px 16px; border: 1px solid var(--line); border-radius: 10px; background: var(--panel); }
  .who { display: flex; align-items: center; gap: 8px; margin-bottom: 10px; }
  .who strong { font-weight: 600; }
  .send { align-self: flex-end; }
  .again { margin-top: 14px; }
  .waiting { animation: late 200ms 300ms both; }
  @keyframes late { from { opacity: 0; } }
</style>
