import { describe, it, expect } from 'vitest'
import { safeExternalUrl } from './safeUrl'

describe('safeExternalUrl', () => {
  it('accepts absolute https URLs', () => {
    expect(safeExternalUrl('https://github.com/kimiko88/Domus')).toBe('https://github.com/kimiko88/Domus')
  })
  it('rejects dangerous or non-https schemes', () => {
    for (const bad of [
      'javascript:alert(1)',
      'data:text/html,<script>alert(1)</script>',
      'http://example.com/repo',
      '//example.com/repo',
      '/relative/path',
      'https://user:pass@example.com/',
      '',
      null,
      undefined,
      42
    ]) {
      expect(safeExternalUrl(bad)).toBeUndefined()
    }
  })
})
