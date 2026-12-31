import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { downloadJsonTemplate } from './jsonTemplateDownload'

describe('downloadJsonTemplate', () => {
  let originalCreateObjectURL: PropertyDescriptor | undefined
  let originalRevokeObjectURL: PropertyDescriptor | undefined

  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn())
    vi.useFakeTimers()
    originalCreateObjectURL = Object.getOwnPropertyDescriptor(URL, 'createObjectURL')
    originalRevokeObjectURL = Object.getOwnPropertyDescriptor(URL, 'revokeObjectURL')
    Object.defineProperty(URL, 'createObjectURL', {
      configurable: true,
      value: vi.fn().mockReturnValue('blob:domus-template')
    })
    Object.defineProperty(URL, 'revokeObjectURL', {
      configurable: true,
      value: vi.fn()
    })
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined)
  })

  afterEach(() => {
    vi.runOnlyPendingTimers()
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    if (originalCreateObjectURL) Object.defineProperty(URL, 'createObjectURL', originalCreateObjectURL)
    else Reflect.deleteProperty(URL, 'createObjectURL')
    if (originalRevokeObjectURL) Object.defineProperty(URL, 'revokeObjectURL', originalRevokeObjectURL)
    else Reflect.deleteProperty(URL, 'revokeObjectURL')
    document.body.innerHTML = ''
  })

  function jsonResponse(body: string, contentType = 'application/json', ok = true): Response {
    return {
      ok,
      status: ok ? 200 : 404,
      headers: new Headers({ 'content-type': contentType }),
      text: vi.fn().mockResolvedValue(body)
    } as unknown as Response
  }

  it('downloads a validated JSON Blob with the exact .json filename', async () => {
    vi.mocked(fetch).mockResolvedValue(jsonResponse('{"format":"domus.meal-plan-import","version":1}'))

    await downloadJsonTemplate('/templates/household-meals-import.template.json', 'household-meals-import.template.json')

    expect(fetch).toHaveBeenCalledWith('/templates/household-meals-import.template.json', {
      method: 'GET',
      credentials: 'same-origin',
      headers: { Accept: 'application/json' }
    })
    expect(HTMLAnchorElement.prototype.click).toHaveBeenCalledOnce()
    const blob = vi.mocked(URL.createObjectURL).mock.calls[0][0] as Blob
    expect(blob.type).toBe('application/json;charset=utf-8')
    expect(JSON.parse(await blob.text())).toMatchObject({
      format: 'domus.meal-plan-import',
      version: 1
    })
  })

  it('rejects an HTML response instead of downloading it as a .json.html file', async () => {
    vi.mocked(fetch).mockResolvedValue(jsonResponse('<!doctype html><html>Domus</html>', 'text/html'))

    await expect(downloadJsonTemplate('/templates/household-meals-import.template.json', 'household-meals-import.template.json'))
      .rejects.toThrow('did not return JSON')
    expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled()
    expect(URL.createObjectURL).not.toHaveBeenCalled()
  })

  it('rejects malformed JSON even when the response MIME type claims JSON', async () => {
    vi.mocked(fetch).mockResolvedValue(jsonResponse('{broken'))

    await expect(downloadJsonTemplate('/templates/recipe-import.template.json', 'recipe-import.template.json'))
      .rejects.toThrow('not valid JSON')
    expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled()
  })

  it('rejects missing template responses', async () => {
    vi.mocked(fetch).mockResolvedValue(jsonResponse('not found', 'text/plain', false))

    await expect(downloadJsonTemplate('/templates/missing.template.json', 'missing.template.json'))
      .rejects.toThrow('HTTP 404')
  })
})
