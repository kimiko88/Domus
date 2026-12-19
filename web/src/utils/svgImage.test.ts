import { describe, expect, it } from 'vitest'
import { MAX_PLAN_SVG_BYTES, svgToImageSrc } from './svgImage'

describe('svgToImageSrc (stored-XSS regression: user SVG must never reach v-html)', () => {
  it('encodes a benign SVG as an image data URI', () => {
    const src = svgToImageSrc('<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>')
    expect(src).toMatch(/^data:image\/svg\+xml;charset=utf-8,/)
    expect(decodeURIComponent(src!.split(',', 2)[1])).toContain('<rect')
  })

  it('neutralizes script and event handlers by keeping them inside the encoded image payload', () => {
    const payload =
      '<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><script>alert(2)</script>' +
      '<a xlink:href="javascript:alert(3)"><text>x</text></a></svg>'
    const src = svgToImageSrc(payload)
    expect(src).not.toBeNull()
    // The dangerous markup must not appear unescaped in the attribute value:
    // it can only ever be parsed by the browser as an <img> document, where
    // SVG script/handlers do not run.
    expect(src).not.toContain('<script>')
    expect(src).not.toContain('onload=')
    expect(src).not.toContain('javascript:')
  })

  it('accepts an XML prolog before the svg root', () => {
    expect(svgToImageSrc('<?xml version="1.0"?>\n<svg xmlns="http://www.w3.org/2000/svg"/>')).not.toBeNull()
  })

  it('rejects non-SVG markup instead of rendering it', () => {
    expect(svgToImageSrc('<script>alert(1)</script>')).toBeNull()
    expect(svgToImageSrc('<img src=x onerror=alert(1)>')).toBeNull()
    expect(svgToImageSrc('not markup at all')).toBeNull()
    expect(svgToImageSrc('')).toBeNull()
    expect(svgToImageSrc(null)).toBeNull()
    expect(svgToImageSrc(undefined)).toBeNull()
  })

  it('rejects oversized SVG payloads', () => {
    const big = `<svg xmlns="http://www.w3.org/2000/svg"><!--${'a'.repeat(MAX_PLAN_SVG_BYTES)}--></svg>`
    expect(svgToImageSrc(big)).toBeNull()
  })
})
