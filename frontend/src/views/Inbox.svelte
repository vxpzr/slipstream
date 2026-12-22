<script lang="ts">
  import { untrack } from 'svelte'
  import { slide } from 'svelte/transition'
  import Icon, { type IconName } from '../lib/Icon.svelte'
  import { follow, opensHere } from '../lib/links'
  import MotionList from '../lib/MotionList.svelte'
  import PageView from '../lib/PageView.svelte'
  import PullView from '../lib/PullView.svelte'
  import Swap from '../lib/Swap.svelte'
  import { inbox, type InboxPull, type Notice } from '../lib/inbox.svelte'
  import { MOVE, appear, ms } from '../lib/motion'
  import { store } from '../lib/store.svelte'
  import { ago } from '../lib/time'

  const screen = $derived(!store.account ? 'signed-out' : inbox.items.length || inbox.shown ? 'list'
    : inbox.box ? (inbox.box.problem ? 'failed' : 'clear') : inbox.error ? 'failed' : 'loading')

  $effect(() => {
    if (store.account) untrack(() => inbox.refreshIfStale())
  })
  $effect(() => {
    const first = inbox.items.find((i) => !i.header)
    if (first) untrack(() => { if (!inbox.shown) inbox.select(first) })
  })

  /** The one thing worth knowing about a pull request, most pressing first. */
  function status(p: InboxPull, mine: boolean): { text: string; tone: string } {
    if (p.state === 'merged') return { text: 'Merged', tone: '' }
    if (p.state === 'closed') return { text: 'Closed', tone: '' }
    if (p.state === 'draft') return { text: 'Draft', tone: '' }
    if (p.conflicts) return { text: 'Has conflicts', tone: 'warn' }
    if (p.checks === 'failed') return { text: 'Checks failed', tone: 'bad' }
    if (p.review === 'changes') return { text: 'Changes requested', tone: 'warn' }
    if (p.checks === 'running') return { text: 'Checks running', tone: '' }
    if (p.review === 'approved') return { text: 'Approved', tone: 'good' }
    if (mine && p.review === 'needed') return { text: 'Waiting for review', tone: '' }
    return p.checks === 'passed' ? { text: 'Checks passed', tone: 'good' } : { text: '', tone: '' }
  }

  const reasons: Record<string, string> = {
    mention: 'You were mentioned', team_mention: 'Your team was mentioned', review_requested: 'Your review was requested', assign: 'Assigned to you',
    author: 'You opened this', comment: 'You commented on this', ci_activity: 'Workflow run', state_change: 'You closed or reopened this',
    subscribed: "You're watching this", manual: "You're following this", security_alert: 'Security alert', approval_requested: 'Waiting for your approval',
    invitation: 'You accepted an invitation',
  }
  const icons: Record<string, IconName> = { PullRequest: 'pulls', CheckSuite: 'builds', WorkflowRun: 'builds', Commit: 'history', Release: 'tag' }

  function open(n: Notice) {
    follow(n.url)
    void inbox.markRead(n, false)
  }
</script>

<Swap value={screen} id={(s) => s}>
  {#snippet children(s)}
    {#if s === 'signed-out'}
      <div class="empty">
        <strong>Sign in to see your inbox</strong>Review requests, your pull requests and notifications from every repository, in one place.
        <button class="btn first" onclick={() => (store.signingIn = true)}>Sign in to GitHub</button>
      </div>
    {:else if s === 'clear'}
      <div class="empty"><strong>You're all caught up</strong>Review requests, your open pull requests and notifications show up here.
        <button class="btn first" disabled={inbox.loading} onclick={() => inbox.refresh(true)}>Check again</button></div>
    {:else if s === 'failed'}
      <div class="empty" role="alert">{inbox.error || inbox.box?.problem}<button class="btn first" disabled={inbox.loading} onclick={() => inbox.refresh()}>Try again</button></div>
    {:else if s === 'loading'}
      <div class="empty waiting" role="status">Loading your inbox</div>
    {:else}
      <div class="view">
        <section class="side">
          <div class="top">
            <h1>Inbox</h1>
            <button class={['refresh', { busy: inbox.loading }]} aria-label="Refresh" title="Refresh" disabled={inbox.loading}
              onclick={() => inbox.refresh(true)}><Icon name="fetch" /></button>
          </div>
          {#if inbox.box?.problem}<div class="problem" role="alert" transition:appear>Some of your inbox is missing. {inbox.box.problem}</div>{/if}
          <div class="list">
            {#if !inbox.items.length}<div class="empty over" transition:appear>You're all caught up</div>{/if}
            <MotionList items={inbox.items} selected={inbox.selected} label="Inbox" anchored
              onselect={(i) => inbox.select(i)} onactivate={(i) => i.notice && inbox.markRead(i.notice)}>
              {#snippet row(i)}
                {#if i.header}
                  <div class="head">
                    <span>{i.title} <span class="muted">{i.count}</span></span>
                    {#if i.clear}<button title={inbox.box?.more ? 'Also marks older ones that are not shown here' : undefined} onclick={() => inbox.markAllRead()}>Mark all as read</button>{/if}
                  </div>
                {:else if i.pull}
                  {const p = $derived(i.pull)}
                  {const now = $derived(status(p, !!i.mine))}
                  <div class="item">
                    <span class="icon {p.state}"><Icon name="pulls" /></span>
                    <div class="words">
                      <div class="line"><span class="truncate title">{p.title}</span></div>
                      <div class="line muted">
                        <span class="truncate title" title="{p.repo.owner}/{p.repo.name}">{p.repo.name} #{p.number}{i.mine ? '' : ` by ${p.author.login}`}, {ago(String(p.updated))}</span>
                        {#if now.text}<span class={now.tone}>{now.text}</span>{/if}
                      </div>
                    </div>
                  </div>
                {:else if i.notice}
                  {const n = $derived(i.notice)}
                  {const runs = $derived(n.ids?.length ?? 1)}
                  <div class="item notice">
                    <span class="icon"><Icon name={icons[n.type] ?? 'inbox'} /></span>
                    <div class="words">
                      <div class="line"><span class="truncate title">{n.title}</span>{#if runs > 1}<span class="times muted" title="{runs} notifications">{runs}</span>{/if}</div>
                      <div class="line muted"><span class="truncate title">{n.repo.name}{n.number ? ` #${n.number}` : ''}, {ago(String(n.updated))}</span></div>
                    </div>
                    <button class="done" tabindex="-1" aria-label="Mark as read" title="Mark as read (Enter)"
                      onclick={(e) => { e.stopPropagation(); void inbox.markRead(n) }}><Icon name="check" size={14} /></button>
                  </div>
                {/if}
              {/snippet}
            </MotionList>
          </div>
        </section>
        <section class="detail">
          {#if inbox.trail.length}<div class="trail" transition:slide={{ duration: ms(MOVE) }}><button onclick={() => inbox.back()}><Icon name="chevron" size={14} />Back</button></div>{/if}
          <div class="shown">
          <Swap value={inbox.shown} id={(v) => v?.id ?? ''} duration={140}>
            {#snippet children(v)}
              {#if v && 'pulls' in v}<PullView pulls={v.pulls} number={v.number} repo />
              {:else if v && 'page' in v}<PageView of={v.page} notice={v.notice} />
              {:else if v}
                {const n = $derived(v.notice)}
                <div class="empty">
                  <strong>{n.title}</strong>
                  {n.repo.owner}/{n.repo.name}{n.number ? ` #${n.number}` : ''}. {reasons[n.reason] ?? 'Notification'}, {ago(String(n.updated))}.
                  <div class="acts">
                    <button class="btn primary" onclick={() => open(n)}>{!opensHere(n.url) ? 'Open on GitHub' : n.type === 'Commit' ? 'Show the commit' : 'Show builds'}</button>
                    <button class="btn" disabled={inbox.isRead(n)} onclick={() => inbox.markRead(n)}>Mark as read</button>
                  </div>
                </div>
              {/if}
            {/snippet}
          </Swap>
          </div>
        </section>
      </div>
    {/if}
  {/snippet}
</Swap>

<style>
  .view { height: 100%; display: flex; }
  .side { width: 330px; flex: none; display: flex; flex-direction: column; border-right: 1px solid var(--line); }
  .top { flex: none; height: 50px; padding: 0 10px 0 16px; display: flex; align-items: center; justify-content: space-between; }
  h1 { margin: 0; font-size: 15px; font-weight: 600; }
  .refresh { width: 30px; height: 30px; display: grid; place-items: center; border-radius: 7px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .refresh:hover { background: var(--accent-soft); color: var(--text); }
  .busy :global(svg) { animation: spin 0.9s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  .problem { flex: none; margin: 0 12px 8px; padding: 8px 11px; border-radius: 8px; color: var(--warn); background: color-mix(in srgb, var(--warn), transparent 88%); overflow-wrap: anywhere; }
  .list { position: relative; flex: 1; min-height: 0; }
  .over { position: absolute; inset: 0; }
  .detail { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .shown { flex: 1; min-height: 0; }
  .trail { flex: none; padding: 8px 12px 0; }
  .trail button { height: 28px; padding: 0 10px 0 6px; display: flex; align-items: center; gap: 4px; border-radius: 7px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .trail button:hover { background: var(--accent-soft); color: var(--text); }
  .trail :global(svg) { transform: rotate(90deg); }
  .head { height: 100%; padding: 6px 16px 0; display: flex; align-items: center; justify-content: space-between; font-weight: 600; }
  .head .muted { font-weight: 400; margin-left: 4px; }
  .head button { color: var(--muted); font-weight: 400; transition: color var(--quick); }
  .head button:hover { color: var(--accent); }
  .item { position: relative; height: 100%; padding: 0 16px 0 14px; display: flex; align-items: center; gap: 10px; }
  .icon { align-self: flex-start; margin-top: 11px; color: var(--muted); }
  .open { color: var(--add); }
  .closed { color: var(--del); }
  .merged { color: var(--accent); }
  .words { flex: 1; min-width: 0; }
  .line { display: flex; align-items: center; gap: 8px; }
  .title { flex: 1; min-width: 0; }
  .line:first-child .title { font-weight: 500; }
  .good { color: var(--add); }
  .bad { color: var(--del); }
  .warn { color: var(--warn); }
  .times { flex: none; min-width: 20px; padding: 0 6px; border-radius: 9px; background: var(--accent-soft); font-size: 12px; text-align: center; font-variant-numeric: tabular-nums; }
  .notice .words { transition: padding var(--quick); }
  .notice:hover .words { padding-right: 32px; }
  .done { position: absolute; right: 14px; width: 28px; height: 28px; display: grid; place-items: center; border-radius: 7px; color: var(--muted); opacity: 0; transition: opacity var(--quick), background var(--quick), color var(--quick); }
  .notice:hover .done { opacity: 1; }
  .done:hover { background: var(--accent-soft); color: var(--text); }
  .acts { margin-top: 16px; display: flex; justify-content: center; gap: 8px; }
  .first { margin-top: 14px; }
  .waiting { animation: late 200ms 300ms both; }
  @keyframes late { from { opacity: 0; } }
</style>
