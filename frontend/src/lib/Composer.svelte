<!-- Where the user writes a comment, or approves or asks for changes. -->
<script lang="ts">
  import Tabs from './Tabs.svelte'
  import { keys } from './keys.svelte'
  import type { Pulls, Verdict } from './pulls.svelte'

  let { pulls, number, canReview }: { pulls: Pulls; number: number; canReview: boolean } = $props()

  let box: HTMLTextAreaElement
  let root: HTMLElement
  const draft = $derived(pulls.draft(number))
  const verdict = $derived<Verdict>(canReview ? draft.verdict : 'comment')
  const ready = $derived(!pulls.busy && (verdict === 'approve' || draft.text.trim() !== ''))
  const words: Record<Verdict, { hint: string; send: string }> = {
    comment: { hint: 'Write a comment', send: 'Comment' },
    approve: { hint: 'Add a note (optional)', send: 'Approve' },
    changes: { hint: 'Say what should change', send: 'Request changes' },
  }

  export function focus() {
    root.scrollIntoView({ block: 'end', behavior: document.documentElement.dataset.motion === 'reduced' ? 'auto' : 'smooth' })
    box.focus({ preventScroll: true })
  }

  function send() {
    if (!ready) return
    // A verdict kept from before the pull request closed must not be sent as one.
    if (!canReview) pulls.setDraft(number, { verdict: 'comment' })
    void pulls.send(number)
  }
</script>

<section class="composer" bind:this={root} aria-label="Reply">
  {#if canReview}
    <div class="pick">
      <Tabs label="What to send" value={verdict} onchange={(v) => pulls.setDraft(number, { verdict: v })}
        options={[{ key: 'comment', label: 'Comment' }, { key: 'approve', label: 'Approve' }, { key: 'changes', label: 'Request changes' }]} />
    </div>
  {/if}
  <textarea class="field" rows="4" bind:this={box} value={draft.text} placeholder={words[verdict].hint} aria-label={words[verdict].hint} readonly={pulls.busy}
    oninput={(e) => pulls.setDraft(number, { text: e.currentTarget.value })}
    onkeydown={(e) => { if (keys.matches(e, 'submit')) { e.preventDefault(); send() } }}></textarea>
  <div class="foot">
    <span class="muted">Markdown works here.</span>
    <button class="btn primary" disabled={!ready} title={keys.label('submit')} onclick={send}>{pulls.busy ? 'Sending' : words[verdict].send}</button>
  </div>
</section>

<style>
  .composer { padding: 14px 16px; border: 1px solid var(--line); border-radius: 10px; }
  .pick { width: fit-content; margin-bottom: 10px; }
  textarea { display: block; resize: vertical; min-height: 84px; line-height: 1.55; }
  .foot { margin-top: 10px; display: flex; align-items: center; justify-content: space-between; }
  .foot .btn { min-width: 130px; }
</style>
