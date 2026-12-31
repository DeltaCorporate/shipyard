export const NONE = '–'

// Same units as paas.yaml: 1000m is one core.
export function formatCpu(millicores: number | null) {
  if (millicores === null) return NONE
  return millicores < 1000 ? `${Math.round(millicores)}m` : `${(millicores / 1000).toFixed(1)} cores`
}

export function formatMemory(bytes: number | null) {
  if (bytes === null) return NONE
  const megabytes = bytes / 1024 ** 2
  return megabytes < 1024 ? `${Math.round(megabytes)} MB` : `${(megabytes / 1024).toFixed(1)} GB`
}

export function formatAge(date: string | null) {
  if (!date) return NONE
  const seconds = Math.max(0, (Date.now() - new Date(date).getTime()) / 1000)
  if (seconds < 60) return 'just now'
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min ago`
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} h ago`
  if (seconds < 30 * 86400) return `${Math.floor(seconds / 86400)} d ago`
  return new Date(date).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })
}

export function formatDate(date: string) {
  return new Date(date).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}

export function plural(count: number, word: string) {
  return `${count} ${word}${count === 1 ? '' : 's'}`
}
