<!-- A thin bar that fills up. While `waiting`, a light runs along it instead of a number. -->
<script lang="ts">
  let { percent, waiting = false, label }: { percent: number; waiting?: boolean; label: string } = $props()
</script>

<div class={['track', { waiting }]} role="progressbar" aria-label={label} aria-valuemin="0" aria-valuemax="100" aria-valuenow={waiting ? undefined : percent}>
  <span style:transform="scaleX({waiting ? 1 : percent / 100})"></span>
</div>

<style>
  .track { position: relative; height: 4px; border-radius: 2px; overflow: hidden; background: color-mix(in srgb, var(--accent), transparent 80%); }
  span { position: absolute; inset: 0; border-radius: 2px; background: var(--accent); transform-origin: 0 50%; transition: transform 260ms var(--ease); }
  .waiting::after { content: ''; position: absolute; inset: 0; background: linear-gradient(90deg, transparent, var(--panel), transparent); opacity: 0.65; animation: run 1.1s linear infinite; }
  @keyframes run { from { transform: translateX(-100%); } to { transform: translateX(100%); } }
</style>
