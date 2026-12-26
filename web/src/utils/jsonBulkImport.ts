export interface JsonBulkImportResult {
  created: number
  updated: number
  skipped: number
  failed: Array<{ index: number; error: string }>
}

export interface JsonBulkImportOptions<T extends { id?: string }> {
  existing: T[]
  identity: (record: Partial<T>) => string
  create: (record: Partial<T>) => Promise<unknown>
  update: (id: string, record: Partial<T>) => Promise<unknown>
  maxRecords?: number
}

/**
 * Imports JSON records through the same validated CRUD operations used by the UI.
 * Existing IDs are updated; natural-key duplicates are skipped. Failures are
 * isolated per record so a single invalid entry does not discard the whole batch.
 */
export async function importJsonRecords<T extends { id?: string }>(
  input: unknown,
  options: JsonBulkImportOptions<T>
): Promise<JsonBulkImportResult> {
  if (!Array.isArray(input) || input.length === 0) {
    throw new Error('Il JSON deve contenere un array di record non vuoto.')
  }
  const maxRecords = options.maxRecords ?? 500
  if (input.length > maxRecords) {
    throw new Error(`Il file contiene troppi record: massimo ${maxRecords}.`)
  }

  const byId = new Map<string, T>()
  const identities = new Set<string>()
  for (const record of options.existing) {
    if (record.id) byId.set(record.id, record)
    const key = options.identity(record)
    if (key) identities.add(key)
  }

  const result: JsonBulkImportResult = { created: 0, updated: 0, skipped: 0, failed: [] }
  for (let index = 0; index < input.length; index += 1) {
    const raw = input[index]
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
      result.failed.push({ index, error: 'Il record deve essere un oggetto JSON.' })
      continue
    }
    const record = raw as Partial<T>
    const id = typeof record.id === 'string' ? record.id : ''
    const key = options.identity(record)
    try {
      if (id && byId.has(id)) {
        const previous = byId.get(id)
        const previousKey = previous ? options.identity(previous) : ''
        await options.update(id, record)
        if (previousKey) identities.delete(previousKey)
        byId.set(id, Object.assign({}, previous, record) as T)
        result.updated += 1
        if (key) identities.add(key)
        continue
      }
      if (key && identities.has(key)) {
        result.skipped += 1
        continue
      }
      await options.create(record)
      result.created += 1
      if (id) byId.set(id, record as T)
      if (key) identities.add(key)
    } catch (error) {
      result.failed.push({
        index,
        error: error instanceof Error ? error.message : String(error)
      })
    }
  }
  return result
}
