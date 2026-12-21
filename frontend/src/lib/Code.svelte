<!-- One line of code, in colour once that is ready. -->
<script lang="ts">
  import type { Painted } from './highlight'

  let { text, painted }: { text: string; painted?: Painted | null } = $props()
</script>

{#if painted}{#each painted as part, i}{#if i % 2}{#if painted[i - 1]}<span class="c-{painted[i - 1]}">{part}</span>{:else}{part}{/if}{/if}{/each}{:else}{text}{/if}
