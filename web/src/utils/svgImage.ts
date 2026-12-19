/**
 * Renders user-supplied SVG markup without ever inserting it into the DOM.
 *
 * The markup is handed to an <img> as a data: URI. In that context browsers
 * run SVG in "secure static mode": <script>, event-handler attributes,
 * javascript: links and external subresource loads inside the SVG do not
 * execute. This replaces the previous `v-html="plan_svg"` rendering, which
 * was a stored-XSS sink for anyone able to create/import a floorplan.
 *
 * Returns null for empty, oversized or non-SVG input so callers can simply
 * not render anything (fail closed) instead of falling back to raw HTML.
 */
export const MAX_PLAN_SVG_BYTES = 512 * 1024

export function svgToImageSrc(svg: string | null | undefined): string | null {
  if (!svg) return null
  const trimmed = svg.trim()
  if (!trimmed) return null
  if (new TextEncoder().encode(trimmed).length > MAX_PLAN_SVG_BYTES) return null

  // Accept an optional XML prolog / comments / doctype before the root
  // element, but require the document to actually be an <svg> document.
  // Anything else (HTML fragments, <script>, plain text) is rejected.
  const withoutProlog = trimmed
    .replace(/^<\?xml[\s\S]*?\?>\s*/i, '')
    .replace(/^(<!--[\s\S]*?-->\s*)+/, '')
    .replace(/^<!DOCTYPE[^>]*>\s*/i, '')
  if (!/^<svg[\s>]/i.test(withoutProlog)) return null

  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(trimmed)}`
}
