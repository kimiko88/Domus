/**
 * Validate a server-supplied URL before using it as a link target or
 * navigating to it. Only absolute https: URLs are accepted: javascript:,
 * data:, blob:, http: and protocol-relative URLs are rejected so a hostile
 * manifest/repository/OAuth response cannot inject a dangerous scheme
 * through a dynamic :href binding or window.open (audit W4).
 */
export function safeExternalUrl(raw: unknown): string | undefined {
  if (typeof raw !== 'string' || raw.trim() === '') return undefined
  let url: URL
  try {
    url = new URL(raw.trim())
  } catch {
    return undefined
  }
  if (url.protocol !== 'https:' || !url.hostname) return undefined
  if (url.username || url.password) return undefined
  return url.toString()
}
