<script lang="ts">
  let { login, src, size = 22 }: { login: string; src: string; size?: number } = $props()
</script>

<span class="avatar" style:width="{size}px" style:height="{size}px" aria-hidden="true">{(login[0] ?? '?').toUpperCase()}
  {#if src}<img {src} alt="" onerror={(e) => ((e.currentTarget as HTMLElement).style.display = 'none')} />{/if}</span>

<style>
  .avatar { position: relative; flex: none; display: grid; place-items: center; border-radius: 50%; overflow: hidden; background: var(--accent); color: var(--on-accent); font-size: 11px; font-weight: 600; }
  img { position: absolute; inset: 0; width: 100%; height: 100%; }
</style>
