<script lang="ts">
  import { untrack } from 'svelte'
  import Icon from '../lib/Icon.svelte'
  import MotionList from '../lib/MotionList.svelte'
  import PullView from '../lib/PullView.svelte'
  import Swap from '../lib/Swap.svelte'
  import Tabs from '../lib/Tabs.svelte'
  import { pulls, type Filter } from '../lib/pulls.svelte'
  import { store } from '../lib/store.svelte'
  import { ago } from '../lib/time'

  $effect(() => {
    const repo = store.repo?.path
    const login = store.account?.login ?? ''
    if (repo) untrack(() => void pulls.open(repo, login))
  })

  const items = (filter: Filter) => (pulls.lists[filter]?.pulls ?? []).map((pull) => ({ key: String(pull.number), height: 58, pull }))
  const screen = $derived(!store.account ? 'signed-out' : pulls.slug === null ? 'elsewhere' : pulls.slug ? 'list' : 'loading')
  const reviews: Record<string, string> = { approved: 'Approved', changes: 'Changes requested' }
  const checks: Record<string, string> = { passed: 'Checks passed', failed: 'Checks failed', running: 'Checks running' }
  const listState = (f: Filter) => (pulls.lists[f]?.pulls.length ? 'rows' : pulls.lists[f] ? 'none' : pulls.listError ? 'failed' : 'loading')
</script>

<svelte:window onfocus={() => pulls.refreshIfStale()} />

<Swap value={screen} id={(s) => s}>
  {#snippet children(s)}
    {#if s === 'signed-out'}
      <div class="empty">
        <strong>Sign in to see pull requests</strong>Read the conversation, checks and changes without leaving Slipstream.
        <button class="btn first" onclick={() => (store.signingIn = true)}>Sign in to GitHub</button>
      </div>
    {:else if s === 'elsewhere'}
      <div class="empty"><strong>This repository isn't on GitHub</strong>Pull requests show up here once it is.
        {#if store.status && !store.status.hasRemote}<button class="btn first" onclick={() => (store.publishing = true)}>Publish to GitHub</button>{/if}
      </div>
    {:else if s === 'list'}
      <div class="view">
        <section class="side">
          <div class="top">
            <Tabs label="Show" value={pulls.filter} onchange={(f) => pulls.setFilter(f)} options={[
              { key: 'open', label: 'Open', count: pulls.lists.open?.total }, { key: 'closed', label: 'Closed', count: pulls.lists.closed?.total }]} />
            <button class="refresh new" aria-label="New pull request" title="New pull request" onclick={() => (pulls.creating = true)}><Icon name="plus" /></button>
            <button class={['refresh', { busy: pulls.loading }]} aria-label="Refresh" title="Refresh" disabled={pulls.loading}
              onclick={() => pulls.refresh(true)}><Icon name="fetch" /></button>
          </div>
          <div class="list">
            <Swap value={`${pulls.filter}|${listState(pulls.filter)}`} id={(v) => v} duration={140}>
              {#snippet children(v)}
                {const filter = $derived(v.split('|')[0] as Filter)}
                {const state = $derived(v.split('|')[1])}
                {#if state === 'rows'}
                  <MotionList items={items(filter)} selected={pulls.selected === null ? null : String(pulls.selected)} label="Pull requests" anchored
                    onselect={(i) => pulls.select(i.pull.number)} onend={() => pulls.loadMore()}>
                    {#snippet row({ pull })}
                      <div class="pull">
                        <span class="state {pull.state}" title={pull.state}><Icon name="pulls" /></span>
                        <div class="words">
                          <div class="line">
                            <span class="truncate title">{pull.title}</span>
                            {#if checks[pull.checks]}
                              <span class="check {pull.checks}" role="img" aria-label={checks[pull.checks]} title={checks[pull.checks]}>
                                {#if pull.checks === 'running'}<span class="dot"></span>{:else}<Icon name={pull.checks === 'passed' ? 'check' : 'close'} size={14} />{/if}
                              </span>
                            {/if}
                          </div>
                          <div class="line muted">
                            <span class="truncate title">#{pull.number} by {pull.author.login}, {ago(String(pull.updated))}</span>
                            {#if pull.state === 'draft'}<span>Draft</span>{:else if reviews[pull.review]}<span class={pull.review}>{reviews[pull.review]}</span>{/if}
                          </div>
                        </div>
                      </div>
                    {/snippet}
                  </MotionList>
                {:else if state === 'none'}
                  <div class="empty">{filter === 'open' ? 'No open pull requests' : 'No closed pull requests'}</div>
                {:else if state === 'failed'}
                  <div class="empty" role="alert">{pulls.listError}<button class="btn first" onclick={() => pulls.refresh()}>Try again</button></div>
                {:else}
                  <div class="empty waiting" role="status">Loading pull requests</div>
                {/if}
              {/snippet}
            </Swap>
          </div>
        </section>
        <section class="detail">
          <Swap value={pulls.selected} id={String} duration={140}>
            {#snippet children(n)}{#if n !== null}<PullView {pulls} number={n} />{/if}{/snippet}
          </Swap>
        </section>
      </div>
    {/if}
  {/snippet}
</Swap>

<style>
  .view { height: 100%; display: flex; }
  .side { width: 330px; flex: none; display: flex; flex-direction: column; border-right: 1px solid var(--line); }
  .top { flex: none; padding: 10px 10px 8px 12px; display: flex; align-items: center; justify-content: space-between; }
  .new { margin-left: auto; }
  .refresh { width: 30px; height: 30px; display: grid; place-items: center; border-radius: 7px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .refresh:hover { background: var(--accent-soft); color: var(--text); }
  .busy :global(svg) { animation: spin 0.9s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  .list { flex: 1; min-height: 0; }
  .detail { flex: 1; min-width: 0; }
  .pull { height: 100%; padding: 0 16px 0 14px; display: flex; align-items: center; gap: 10px; }
  .state { align-self: flex-start; margin-top: 11px; color: var(--muted); }
  .open { color: var(--add); }
  .closed { color: var(--del); }
  .merged { color: var(--accent); }
  .words { flex: 1; min-width: 0; }
  .line { display: flex; align-items: center; gap: 8px; }
  .title { flex: 1; min-width: 0; }
  .line:first-child .title { font-weight: 500; }
  .check { flex: none; width: 14px; display: grid; place-items: center; }
  .passed, .approved { color: var(--add); }
  .failed { color: var(--del); }
  .changes { color: var(--warn); }
  .dot { width: 7px; height: 7px; border-radius: 50%; background: var(--warn); }
  .first { margin-top: 14px; }
  /* Quick answers should not flash a loading message. */
  .waiting { animation: late 200ms 300ms both; }
  @keyframes late { from { opacity: 0; } }
</style>
