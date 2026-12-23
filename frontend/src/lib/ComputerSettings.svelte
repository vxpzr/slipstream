<!-- Pairing this computer with others, so that they can build for each other. -->
<script lang="ts">
  import { onDestroy } from 'svelte'
  import { slide } from 'svelte/transition'
  import Icon from './Icon.svelte'
  import { computers, type Peer } from './computers.svelte'
  import { MOVE, ms } from './motion'

  const names: Record<string, string> = { windows: 'Windows', mac: 'Mac', linux: 'Linux' }
  let joining = $state(false)
  let picked = $state('') // an address
  let typed = $state('')
  let code = $state('')
  let sure = $state('')
  let now = $state(Date.now())

  void computers.load()
  const address = $derived(picked || typed.trim())
  const left = $derived(computers.code ? Math.min(300, Math.max(0, Math.ceil((Date.parse(String(computers.code.until)) - now) / 1000))) : 0)

  const timer = setInterval(() => {
    now = Date.now()
    if (joining && !computers.busy && Math.floor(now / 1000) % 3 === 0) void computers.look()
  }, 1000)
  onDestroy(() => {
    clearInterval(timer)
    computers.hide() // nothing waits for a computer while nobody is looking
    computers.error = ''
  })

  function join() {
    computers.hide()
    computers.error = ''
    picked = typed = code = ''
    joining = !joining
    computers.found = []
    if (joining) void computers.look()
  }

  function show() {
    joining = false
    void computers.show()
  }

  async function pair(e: SubmitEvent) {
    e.preventDefault()
    if (address && code.trim() && await computers.pair(address, code)) joining = false
  }

  const word = (p: Peer) => (p.online ? 'Connected' : p.problem || 'Not connected. Slipstream has to be open there, on the same network.')
</script>

<div class="row">
  <div><strong>Pair your computers</strong>
    <p>Connect your PC and your Mac, so that one can build releases on the other. Everything between them is encrypted, and only computers you pair can connect.</p></div>
  <div class="pair">
    <button class="btn" disabled={!!computers.busy || !!computers.code} onclick={show}>Show a code</button>
    <button class="btn" aria-expanded={joining} disabled={!!computers.busy} onclick={join}>Enter a code</button>
  </div>
</div>

{#if computers.code}
  <div transition:slide={{ duration: ms(MOVE) }}><div class="card">
    <div class="code" aria-label="Code">{computers.code.text.slice(0, 5)}<span>-</span>{computers.code.text.slice(5)}</div>
    <p>On the other computer, open <b>Settings &gt; Computers</b> in Slipstream and press <b>Enter a code</b>. {computers.code.address ? `If it can't find this one, the address is ${computers.code.address}.` : ''}</p>
    <p>It works once, for {Math.floor(left / 60)}:{String(left % 60).padStart(2, '0')} more. Your firewall may ask whether Slipstream can use your private network.</p>
    <button class="btn" onclick={() => computers.hide()}>Cancel</button>
  </div></div>
{:else if joining}
  <div transition:slide={{ duration: ms(MOVE) }}><form class="card" onsubmit={pair}>
    <p>Press <b>Show a code</b> on the other computer first.</p>
    {#each computers.found as f (f.id)}
      <button type="button" class={['found', { on: picked === f.address }]} aria-pressed={picked === f.address} onclick={() => (picked = picked === f.address ? '' : f.address)} transition:slide={{ duration: ms(MOVE) }}>
        <Icon name="check" /><span class="truncate">{f.name}</span><span class="muted">{names[f.system] ?? ''} at {f.address}</span>
      </button>
    {/each}
    {#if !picked}
      <label transition:slide={{ duration: ms(MOVE) }}>{computers.found.length ? 'Or type its address' : 'Looking for it. You can also type its address.'}
        <input class="field" bind:value={typed} placeholder="192.168.1.20" spellcheck="false" autocomplete="off" disabled={!!computers.busy} /></label>
    {/if}
    <label>Code<input class="field big" bind:value={code} placeholder="XXXXX-XXXXX" spellcheck="false" autocomplete="off" maxlength="16" disabled={!!computers.busy} /></label>
    <button class="btn primary" disabled={!address || !code.trim() || !!computers.busy}>{computers.busy === 'pair' ? 'Pairing' : 'Pair'}</button>
  </form></div>
{/if}
{#if computers.error}<p class="problem" role="alert" transition:slide={{ duration: ms(MOVE) }}>{computers.error}</p>{/if}

{#each computers.list ?? [] as p (p.id)}
  <div class="row" transition:slide={{ duration: ms(MOVE) }}>
    <div class="who"><span class={['dot', { online: p.online }]}></span>
      <div><strong>{p.name}</strong><p class={{ problem: !p.online && p.problem }}>{p.system ? `${names[p.system]}. ` : ''}{word(p)}</p></div></div>
    {#if sure === p.id}<button class="btn bad" disabled={!!computers.busy} onclick={() => computers.unpair(p)}>Unpair for good</button>
    {:else}<button class="btn" disabled={!!computers.busy} onclick={() => (sure = p.id)}>Unpair</button>{/if}
  </div>
{/each}

<style>
  .row { min-height: 68px; padding: 14px 0; display: flex; align-items: center; justify-content: space-between; gap: 28px; border-bottom: 1px solid var(--line); }
  .row > :last-child { flex: none; }
  strong { font-weight: 500; }
  p { margin: 2px 0 0; line-height: 1.5; color: var(--muted); }
  b { font-weight: 500; color: var(--text); }
  .pair { display: flex; gap: 8px; }
  .card { margin-top: 16px; padding: 18px; display: flex; flex-direction: column; align-items: flex-start; gap: 12px; border: 1px solid var(--line); border-radius: 10px; }
  .card p { margin: 0; }
  .code { font: 600 30px/1.2 var(--mono); letter-spacing: 0.08em; user-select: text; }
  .code span { color: var(--muted); }
  .found { width: 100%; height: 42px; padding: 0 14px; display: flex; align-items: center; gap: 12px; border-radius: 8px; box-shadow: inset 0 0 0 1px var(--line); transition: background var(--quick), box-shadow var(--quick); }
  .found :global(svg) { opacity: 0; transition: opacity var(--quick); }
  .found:hover, .on { background: var(--accent-soft); }
  .on { box-shadow: inset 0 0 0 1.5px var(--accent); }
  .on :global(svg) { opacity: 1; }
  .found .muted { margin-left: auto; flex: none; font-size: 12px; }
  label { width: 260px; display: flex; flex-direction: column; gap: 6px; color: var(--muted); }
  .field { color: var(--text); }
  .big { font-family: var(--mono); text-transform: uppercase; }
  .big::placeholder { text-transform: none; }
  .problem { color: var(--warn); }
  p.problem { margin-top: 12px; }
  .who { min-width: 0; display: flex; align-items: center; gap: 14px; }
  .who p { margin: 2px 0 0; }
  .dot { flex: none; width: 9px; height: 9px; border-radius: 50%; background: var(--muted); opacity: 0.6; transition: background var(--move), opacity var(--move); }
  .online { background: var(--add); opacity: 1; }
  .bad { color: var(--del); }
</style>
