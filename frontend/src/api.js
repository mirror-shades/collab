// The Go backend, bound by Wails.
export const api = () => (typeof window !== 'undefined' ? window.go?.main?.App : undefined)

// errText turns a rejected Wails call into a sentence.
export const errText = (e) => String(e?.message ?? e)

// ago formats a unix-ms timestamp relative to now.
export function ago(ms, now = Date.now()) {
  const s = Math.max(0, Math.round((now - ms) / 1000))
  if (s < 60) return `${s}s ago`
  const m = Math.round(s / 60)
  if (m < 60) return `${m}m ago`
  return `${Math.round(m / 60)}h ago`
}

// stamp formats an RFC 3339 time as a date and time on this computer's
// clock, e.g. "Dec 13, 2026, 2:05 PM", or returns it as it is if it isn't one.
export function stamp(iso) {
  const d = new Date(iso)
  return isNaN(d) ? iso : d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}
