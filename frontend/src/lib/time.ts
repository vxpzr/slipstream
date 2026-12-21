const relative = new Intl.RelativeTimeFormat('en', { numeric: 'auto' })
const units = [['year', 31536000], ['month', 2592000], ['week', 604800], ['day', 86400], ['hour', 3600], ['minute', 60]] as const

/** "3 days ago", from seconds since 1970 or a date as text. */
export function ago(time: number | string) {
  const s = (typeof time === 'number' ? time : Date.parse(time) / 1000) - Date.now() / 1000
  for (const [unit, size] of units) {
    if (Math.abs(s) >= size) return relative.format(Math.trunc(s / size), unit)
  }
  return 'just now'
}
