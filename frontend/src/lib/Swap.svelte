<!--
  Fades one value out, then the next one in. They barely overlap, so two screens of
  text never show through each other. The old one keeps its content while it leaves.
-->
<script lang="ts" generics="T">
  import type { Snippet } from 'svelte'
  import { MOVE, appear, drift } from './motion'

  let { value, id, y = 0, duration = MOVE, children }:
    { value: T; id: (value: T) => string; y?: number; duration?: number; children: Snippet<[T]> } = $props()
</script>

<div class="swap">
  {#each [value] as v (id(v))}
    <div class="layer" in:drift={{ y, duration: duration * 0.75, delay: duration * 0.25 }} out:appear={{ duration: duration * 0.35 }}>
      {@render children(v)}
    </div>
  {/each}
</div>

<style>
  .swap { position: relative; height: 100%; min-width: 0; overflow: hidden; }
  .layer { position: absolute; inset: 0; }
</style>
