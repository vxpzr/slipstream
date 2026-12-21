<!--
  The logo as a progress bar: a branch line that draws itself, ending in a commit.
  `drawn` goes from 0 to 1, and the commit lands when `landed` is set.
-->
<script lang="ts">
  let { drawn, landed, time = 700 }: { drawn: number; landed: boolean; time?: number } = $props()
  const line = 'M274 732H594a110 110 0 0 0 0-220H430a110 110 0 0 1 0-220H580'
</script>

<svg viewBox="140 180 740 664" aria-hidden="true">
  <defs>
    <linearGradient id="stone" gradientUnits="userSpaceOnUse" x1="0" y1="212" x2="0" y2="784">
      <stop offset="0" stop-color="#ebe6dc" /><stop offset="1" stop-color="#b9b1a3" />
    </linearGradient>
  </defs>
  <path class="groove" d={line} />
  <circle class="groove-dot" cx="746" cy="292" r="80" />
  <path class={['line', { none: drawn === 0 }]} d={line} pathLength="100" style:stroke-dashoffset={100 - drawn * 100} style:--time="{time}ms" />
  <circle class={['ring', { landed }]} cx="746" cy="292" r="80" />
  <circle class={['dot', { landed }]} cx="746" cy="292" r="80" />
</svg>

<style>
  svg { width: 132px; height: 118px; display: block; overflow: visible; }
  path { fill: none; stroke-width: 104; stroke-linecap: round; }
  .groove { stroke: #313030; }
  .groove-dot { fill: #313030; }
  .line {
    stroke: url(#stone); stroke-dasharray: 100 200;
    transition: stroke-dashoffset var(--time) cubic-bezier(0.3, 0.6, 0.2, 1), opacity 160ms;
  }
  /* A round end would still show as a dot when nothing is drawn. */
  .line.none { opacity: 0; transition: stroke-dashoffset var(--time) cubic-bezier(0.3, 0.6, 0.2, 1), opacity 160ms calc(var(--time) * 0.75); }
  .dot, .ring { transform-box: fill-box; transform-origin: center; }
  .dot { fill: url(#stone); transform: scale(0); transition: transform 220ms ease-in; }
  .dot.landed { transform: scale(1); transition: transform 460ms cubic-bezier(0.3, 1.7, 0.5, 1); }
  .ring { fill: none; stroke: var(--accent); stroke-width: 10; opacity: 0; }
  .ring.landed { animation: ripple 800ms 120ms ease-out; }
  @keyframes ripple { from { opacity: 0.7; transform: scale(0.9); } to { opacity: 0; transform: scale(2); } }
</style>
