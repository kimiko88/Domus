import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { escape, minimatch, Minimatch } from 'minimatch'
import { minify } from 'terser'

describe('security dependency regressions', () => {
const packageLock = JSON.parse(
  readFileSync(new URL('../package-lock.json', import.meta.url), 'utf8')
) as { packages: Record<string, { version: string }> }

  it('keeps Vue I18n and all Intlify runtime packages on the patched release', () => {
    const packages = [
      'node_modules/vue-i18n',
      'node_modules/@intlify/core-base',
      'node_modules/@intlify/devtools-types',
      'node_modules/@intlify/message-compiler',
      'node_modules/@intlify/shared'
    ]

    for (const packagePath of packages) {
      expect(packageLock.packages[packagePath]?.version, packagePath).toBe('11.4.26')
    }

    const intlifyCopies = Object.entries(packageLock.packages).filter(([packagePath]) =>
      /node_modules\/(?:vue-i18n|@intlify\/(?:core-base|devtools-types|message-compiler|shared))$/.test(packagePath)
    )
    expect(intlifyCopies.length).toBe(packages.length)
    expect(intlifyCopies.every(([, metadata]) => metadata.version === '11.4.26')).toBe(true)
  })

  it('locks every minimatch copy to the first release that fixes the shared cache-key issue', () => {
    const copies = Object.entries(packageLock.packages).filter(([packagePath]) =>
      packagePath === 'node_modules/minimatch' || packagePath.endsWith('/node_modules/minimatch')
    )

    expect(copies.length).toBeGreaterThan(0)
    expect(copies.map(([, metadata]) => metadata.version)).toEqual(
      Array(copies.length).fill('11.0.10')
    )
  })


  it('keeps escaped leading ! and # literal instead of negating or commenting the pattern', () => {
    for (const literal of ['!private.txt', '#notes.md']) {
      const pattern = escape(literal)
      expect(minimatch(literal, pattern)).toBe(true)
      expect(minimatch('public.txt', pattern)).toBe(false)
      expect(minimatch('passwd', pattern)).toBe(false)
    }
  })

  it('preserves escaped backslashes when the escaped text is followed by a brace group', () => {
    const pattern = `${escape('x\\*')}.{js,ts}`
    expect(minimatch('x\\*.js', pattern)).toBe(true)
    expect(minimatch('x\\*.ts', pattern)).toBe(true)
    expect(minimatch('x\\anything.js', pattern)).toBe(false)
    expect(minimatch('xanything.js', pattern)).toBe(false)
  })

  it('escapes braces safely with windowsPathsNoEscape and magicalBraces', () => {
    const options = { windowsPathsNoEscape: true, magicalBraces: true }
    const pattern = escape('x{a,b}', options)
    expect(minimatch('x{a,b}', pattern, options)).toBe(true)
    expect(minimatch('xa', pattern, options)).toBe(false)
    expect(minimatch('xb', pattern, options)).toBe(false)
  })

  it('does not turn a leading exclamation mark into a Windows negated pattern', () => {
    const options = { windowsPathsNoEscape: true }
    const pattern = escape('!a', options)
    expect(minimatch('!a', pattern, options)).toBe(true)
    expect(minimatch('b', pattern, options)).toBe(false)
  })

  it('does not lose literal backslashes around an empty brace expansion', () => {
    const pattern = escape('x\\*{,}')
    expect(minimatch('x\\*', pattern)).toBe(true)
    expect(minimatch('x\\anything', pattern)).toBe(false)
  })

  it('does not expose private-use sentinel collisions during brace expansion', () => {
    const literal = Array.from({ length: 0x1900 }, (_, index) =>
      String.fromCharCode(0xe000 + index)
    ).join('')
    const pattern = `${escape(literal)}.{js,ts}`
    expect(minimatch(`${literal}.js`, pattern)).toBe(true)
    expect(minimatch('wildcard.js', pattern)).toBe(false)
  }, 10000)

  it('compiles a maximum-length wildcard-only pattern without quadratic blow-up', () => {
    // About 60 KiB: stays within minimatch's default pattern-length limit but
    // makes the old mergeRows implementation take several seconds.
    const pattern = Array.from({ length: 30000 }, () => '*').join('/')
    const matcher = new Minimatch(pattern)
    expect(matcher.set.length).toBeGreaterThan(0)
  }, 10000)

  it('does not copy input sourcesContent into output maps when includeSources is false', async () => {
    const secretSource = 'const apiToken = "DOMUS_SOURCE_MAP_MUST_NOT_LEAK_93f7";\nconsole.log(apiToken);'
    const inputMap = JSON.stringify({
      version: 3,
      file: 'generated.js',
      sources: ['private/original.ts'],
      sourcesContent: [secretSource],
      names: [],
      mappings: ''
    })

    const result = await minify(secretSource, {
      compress: false,
      mangle: false,
      sourceMap: {
        content: inputMap,
        filename: 'output.js',
        url: 'output.js.map',
        includeSources: false
      }
    })

    expect(result.map).toBeTruthy()
    const outputMap = JSON.parse(result.map as string) as { sourcesContent?: string[] }
    expect(outputMap.sourcesContent || []).not.toContain(secretSource)
    expect(result.map).not.toContain('DOMUS_SOURCE_MAP_MUST_NOT_LEAK_93f7')
  })
})
