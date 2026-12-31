/**
 * Fetch and download a static Domus JSON template.
 *
 * Fetching first prevents a PWA navigation fallback from being saved as a
 * misleading .json.html file. The payload and MIME type are both verified
 * before a JSON Blob with an explicit .json filename is created.
 */
export async function downloadJsonTemplate(url: string, filename: string): Promise<void> {
  const safeFilename = filename.toLowerCase().endsWith('.json') ? filename : `${filename}.json`
  const response = await fetch(url, {
    method: 'GET',
    credentials: 'same-origin',
    headers: { Accept: 'application/json' }
  })

  if (!response.ok) {
    throw new Error(`Template download failed with HTTP ${response.status}.`)
  }

  const contentType = (response.headers.get('content-type') ?? '')
    .split(';', 1)[0]
    .trim()
    .toLowerCase()
  if (contentType !== 'application/json' && !contentType.endsWith('+json')) {
    throw new Error('The template endpoint did not return JSON.')
  }

  const source = await response.text()
  let parsed: unknown
  try {
    parsed = JSON.parse(source) as unknown
  } catch {
    throw new Error('The template response is not valid JSON.')
  }

  const serialized = JSON.stringify(parsed, null, 2)
  if (serialized === undefined) {
    throw new Error('The template response cannot be serialized as JSON.')
  }

  const blob = new Blob([`${serialized}\n`], { type: 'application/json;charset=utf-8' })
  const objectUrl = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = objectUrl
  anchor.download = safeFilename
  anchor.rel = 'noopener'
  anchor.hidden = true
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()

  // Delay revocation so Safari has time to consume the Blob URL.
  window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000)
}
