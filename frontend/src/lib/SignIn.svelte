<script lang="ts">
  import { onMount } from 'svelte'
  import { Clipboard } from '@wailsio/runtime'
  import { AccountService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Dialog from './Dialog.svelte'
  import Swap from './Swap.svelte'
  import { store } from './store.svelte'

  type Step = { name: 'loading' } | { name: 'code'; code: string } | { name: 'failed'; reason: string }

  let step = $state.raw<Step>({ name: 'loading' })
  let copied = $state(false)
  let opened = $state(false)
  let attempt = 0

  onMount(() => {
    void begin()
    return () => {
      attempt++
      void api.CancelSignIn()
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
</script>

<Dialog title="Sign in to GitHub" onclose={() => (store.signingIn = false)}>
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
</Dialog>

<style>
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
</style>
