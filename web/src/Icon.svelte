<script>
  // Small outline icons, 16px grid. Shape carries the meaning; colour only supports it.
  let { name } = $props()
  const paths = {
    merged: 'M4 3v6a3 3 0 0 0 3 3h5M4 3a1.5 1.5 0 1 0 0 .01M12 12a1.5 1.5 0 1 0 0 .01M4 13V9',
    draft: 'M2.5 13.5l.7-3L11 2.7a1.4 1.4 0 0 1 2 2L5.5 12.8z',
    train: 'M3 3h10v7H3zM3 7h10M5 13l1.5-3M11 13l-1.5-3',
    ready: 'M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13zM5 8.2l2.2 2.2L11 6',
    pipeline_failed: 'M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13zM5.8 5.8l4.4 4.4M10.2 5.8l-4.4 4.4',
    conflict: 'M8 2l6.5 11.5h-13zM8 6.5v3M8 11.6v.01',
    approval: 'M4 2h8M4 14h8M5 2c0 3 3 4 3 6s-3 3-3 6M11 2c0 3-3 4-3 6s3 3 3 6',
    threads: 'M2.5 3h11v7.5H7L4 13.5v-3H2.5z',
    running: 'M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13zM8 4.5V8l2.5 1.5',
    unknown: 'M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13zM6.2 6.3a1.9 1.9 0 1 1 2.7 1.7c-.6.3-.9.7-.9 1.3M8 11.6v.01',
    copy: 'M5.5 5.5h7v8h-7zM3.5 10.5v-8h7',
    check: 'M3.5 8.5l3 3 6-7',
    automerge: 'M9 1.5L3.5 9H8l-1 5.5L12.5 7H8z',
  }
</script>

<svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d={paths[name] ?? paths.unknown} /></svg>
