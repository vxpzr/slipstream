<script lang="ts">
  import { onMount } from 'svelte'
  import { Clipboard } from '@wailsio/runtime'
  import { AccountService as api } from '../../bindings/github.com/vxpzr/slipstream'
  import Icon from './Icon.svelte'
  import Swap from './Swap.svelte'
  import { appear, grow } from './motion'
  import { store } from './store.svelte'

  type Step = { name: 'loading' } | { name: 'code'; code: string } | { name: 'failed'; reason: string }

  let step = $state.raw<Step>({ name: 'loading' })
  let copied = $state(false)
  let opened = $state(false)
  let panel: HTMLDivElement
  let attempt = 0

  onMount(() => {
    const before = document.activeElement as HTMLElement | null
    panel.focus()
    void begin()
    return () => {
      attempt++
      void api.CancelSignIn()
      before?.focus()
    }
  })

  async function begin() {
    const mine = ++attempt
    step = { name: 'loading' }
    copied = opened = false
    try {
      const code = await api.StartSignIn()
      if (mine !== attempt) return
      step = { name: 'code', code }
      const account = await api.FinishSignIn()
      if (mine !== attempt || !account) return
      store.signedIn(account)
    } catch (e) {
      if (mine === attempt) step = { name: 'failed', reason: e instanceof Error ? e.message : String(e) }
    }
  }

  async function copy(code: string) {
    try {
      await Clipboard.SetText(code)
      copied = true
    } catch (e) {
      store.fail(e)
    }
  }

  async function openGitHub(code: string) {
    await copy(code)
    try {
      await api.OpenSignInPage()
      opened = true
    } catch (e) {
      store.fail(e)
    }
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.stopPropagation()
      store.signingIn = false
    } else if (e.key === 'Tab') {
      // Keep focus inside while the dialog is open.
      const stops = [...panel.querySelectorAll<HTMLElement>('button:not(:disabled)')]
      const at = stops.indexOf(document.activeElement as HTMLElement)
      const next = stops.at((at + (e.shiftKey ? -1 : 1)) % stops.length)
      e.preventDefault()
      next?.focus()
    }
  }
</script>

<div class="backdrop" transition:appear={{ duration: 140 }} role="presentation" {onkeydown}>
  <div class="panel" bind:this={panel} role="dialog" aria-modal="true" aria-labelledby="sign-in-title" tabindex="-1" transition:grow>
    <h1 id="sign-in-title">Sign in to GitHub</h1>
    <div class="steps">
      <Swap value={step} id={(s) => s.name}>
        {#snippet children(s)}
          <div class="step">
            {#if s.name === 'code'}
              <p>Enter this code on GitHub to connect your account.</p>
              <button class="code" title="Copy code" aria-label="Copy code {s.code}" onclick={() => copy(s.code)}>
                {s.code}<span class="copied">{copied ? 'Copied' : 'Click to copy'}</span>
              </button>
              <button class="btn primary" onclick={() => openGitHub(s.code)}>{opened ? 'Open GitHub again' : 'Copy code and open GitHub'}</button>
              <p class="muted wait" role="status"><span class="pulse"></span>Waiting for you to approve it on GitHub</p>
            {:else if s.name === 'failed'}
              <p class="reason" role="alert">{s.reason}</p>
              <button class="btn primary" onclick={begin}>Try again</button>
            {:else}
              <p class="muted wait" role="status"><span class="pulse"></span>Getting a code from GitHub</p>
            {/if}
          </div>
        {/snippet}
      </Swap>
    </div>
    <button class="close" aria-label="Cancel" title="Cancel" onclick={() => (store.signingIn = false)}><Icon name="close" /></button>
  </div>
</div>

<style>
  .backdrop { position: fixed; inset: 0; z-index: 40; display: grid; place-items: center; background: rgb(0 0 0 / 0.4); }
  .panel { position: relative; width: 400px; padding: 24px; background: var(--raised); border: 1px solid var(--line); border-radius: 12px; box-shadow: var(--shadow); outline: none; }
  h1 { margin: 0; font-size: 16px; font-weight: 600; }
  p { margin: 0; }
  /* A fixed height, so moving between steps never makes the dialog jump. */
  .steps { height: 212px; margin-top: 6px; }
  .step { height: 100%; display: flex; flex-direction: column; justify-content: center; gap: 14px; }
  .code {
    position: relative; padding: 14px 0 26px; border-radius: 9px; background: var(--bg); border: 1px solid var(--line);
    font: 600 26px var(--mono); letter-spacing: 0.08em; transition: border-color var(--quick);
  }
  .code:hover { border-color: var(--muted); }
  .copied { position: absolute; inset: auto 0 7px; font: 12px var(--sans); letter-spacing: 0; color: var(--muted); }
  .wait { display: flex; align-items: center; justify-content: center; gap: 9px; }
  .pulse { width: 7px; height: 7px; border-radius: 50%; background: var(--accent); animation: pulse 1.2s ease-in-out infinite alternate; }
  @keyframes pulse { from { opacity: 0.25; } }
  .reason { text-align: center; user-select: text; overflow-wrap: anywhere; }
  .close { position: absolute; top: 18px; right: 18px; width: 28px; height: 28px; display: grid; place-items: center; border-radius: 7px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .close:hover { background: var(--line); color: var(--text); }
  @media (prefers-reduced-motion: reduce) { .pulse { animation: none; } }
</style>
