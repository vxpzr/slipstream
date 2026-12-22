<!-- A dot for how a build is doing. -->
<script lang="ts">
  let { state }: { state: string } = $props()
  const words: Record<string, string> = { passed: 'Passed', failed: 'Failed', running: 'Running', waiting: 'Waiting', stopped: 'Stopped', skipped: 'Skipped' }
</script>

<span class="mark {state}" role="img" aria-label={words[state] ?? state} title={words[state] ?? state}></span>

<style>
  .mark { display: block; flex: none; width: 9px; height: 9px; border-radius: 50%; background: var(--muted); transition: background var(--move); }
  .passed { background: var(--add); }
  .failed { background: var(--del); }
  .running, .waiting { background: var(--warn); }
  .running { animation: pulse 1.1s ease-in-out infinite alternate; }
  .skipped, .stopped { opacity: 0.6; }
  @keyframes pulse { to { opacity: 0.35; } }
</style>
