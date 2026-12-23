<script lang="ts" module>
  const paths = {
    inbox: 'M3 13h5l1.5 3h5L16 13h5M5 5h14l2 8v6H3v-6z',
    changes: 'M12 4v10M7 9h10M7 20h10',
    history: 'M12 7v5l3 2M3.5 12a8.5 8.5 0 1 0 2.6-6.1L3 9M3 4v5h5',
    pulls: 'M6 8.5v7M6 8.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM6 20.500a2.500 2.500 0 1 0 0-5 2.500 2.500 0 0 0 0 5zM18 15.500V9a3 3 0 0 0-3-3h-3M14.500 3.500 12 6l2.500 2.500M18 20.500a2.500 2.500 0 1 0 0-5 2.500 2.500 0 0 0 0 5z',
    branch: 'M6 4v11M6 20a2.500 2.500 0 1 0 0-5 2.500 2.500 0 0 0 0 5zM18 9a2.500 2.500 0 1 0 0-5 2.500 2.500 0 0 0 0 5zM18 9c0 4-4 5.500-9.500 7',
    repo: 'M5 19V5a2 2 0 0 1 2-2h12v18H7a2 2 0 0 1 0-4h12',
    chevron: 'm7 10 5 5 5-5',
    check: 'm6 12.500 4 4 8-9',
    plus: 'M12 5v14M5 12h14',
    fetch: 'M20 11a8 8 0 0 0-14.500-3.500L3 10M3 5v5h5M4 13a8 8 0 0 0 14.500 3.500L21 14M21 19v-5h-5',
    pull: 'M12 4v15M6 13l6 6 6-6',
    push: 'M12 20V5M6 11l6-6 6 6',
    close: 'M6 6l12 12M18 6 6 18',
    user: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4.500 20.500c.8-4 3.800-6 7.500-6s6.700 2 7.500 6',
    settings: 'M4 7.500h8M18 7.500h2M4 16.500h2M12 16.500h8M15 10.500a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM9 19.500a3 3 0 1 0 0-6 3 3 0 0 0 0 6z',
    external: 'M14 4h6v6M20 4l-9 9M18 14v6H4V6h6',
    undo: 'M4 9h10a5.500 5.500 0 0 1 0 11H8M8 5 4 9l4 4',
    stash: 'M4 4h16v5H4zM5.500 9v11h13V9M10 13h4',
    copy: 'M9 9h11v11H9zM5 15H4V4h11v1',
    more: 'M4.500 12h1M11.500 12h1M18.500 12h1',
    tag: 'M4 4h8l8.500 8.500-8 8L4 12zM8.500 8.500h.01',
    edit: 'M4 20l1-4.500L16 4.500 19.500 8 8.500 19zM14 6.500l3.500 3.500',
    builds: 'M12 20.500a8.500 8.500 0 1 0 0-17 8.500 8.500 0 0 0 0 17zM10 8.800v6.400l5.200-3.200z',
    releases: 'M4 8l8-4.5L20 8v8l-8 4.5L4 16zM4 8l8 4.5L20 8M12 12.5v8',
    grip: 'M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01',
    search: 'M10.500 17a6.500 6.500 0 1 0 0-13 6.500 6.500 0 0 0 0 13zM15.500 15.500 20 20',
    picture: 'M4 5h16v14H4zM4 16l5-5 4 4 2.500-2.500L20 17M15.500 9h.01',
    terminal: 'M3 5h18v14H3zM7 9.500l3 2.500-3 2.500M12.500 15h4',
    split: 'M4 6h16M4 18h16M12 10V3M9 5.500 12 3l3 2.500M12 14v7M9 18.500l3 2.500 3-2.500',
    hide: 'M4 4l16 16M9.900 5.700A9.500 9.500 0 0 1 12 5.500c4.500 0 7.700 3.300 9 6.500a11 11 0 0 1-2.700 3.900M6.500 7.700A11 11 0 0 0 3 12c1.300 3.200 4.500 6.500 9 6.500 1.700 0 3.200-.5 4.500-1.200M10 10a2.900 2.900 0 0 0 4 4',
    folder: 'M3 6h6l2 2.500h10V19H3z',
  }
  export type IconName = keyof typeof paths
</script>

<script lang="ts">
  let { name, size = 16 }: { name: IconName; size?: number } = $props()
</script>

<svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"
  stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d={paths[name]} /></svg>

<style>
  svg { flex: none; display: block; }
</style>
