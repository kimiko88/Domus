import { describe, expect, it, vi } from 'vitest'
import { importJsonRecords } from './jsonBulkImport'

describe('importJsonRecords', () => {
  it('updates matching IDs, skips natural-key duplicates and creates new records', async () => {
    const create = vi.fn(async () => undefined)
    const update = vi.fn(async () => undefined)
    const result = await importJsonRecords(
      [
        { id: 'existing', name: 'Renamed' },
        { id: 'different-id', name: 'Already here' },
        { id: 'new', name: 'New record' },
        { id: 'new-old', name: 'Old name' }
      ],
      {
        existing: [{ id: 'existing', name: 'Old name' }, { id: 'other', name: 'Already here' }],
        identity: record => String(record.name ?? '').toLowerCase(),
        create,
        update
      }
    )
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith('existing', { id: 'existing', name: 'Renamed' })
    expect(create).toHaveBeenCalledOnce()
    expect(result).toEqual({ created: 2, updated: 1, skipped: 1, failed: [] })
  })

  it('isolates a failed record and rejects oversized batches', async () => {
    const result = await importJsonRecords([{ name: 'bad' }, { name: 'ok' }], {
      existing: [],
      identity: record => String(record.name ?? ''),
      create: async record => {
        if (record.name === 'bad') throw new Error('invalid')
      },
      update: async () => undefined
    })
    expect(result.created).toBe(1)
    expect(result.failed).toEqual([{ index: 0, error: 'invalid' }])
    await expect(importJsonRecords(Array.from({ length: 3 }, () => ({})), {
      existing: [], identity: () => '', create: async () => undefined, update: async () => undefined, maxRecords: 2
    })).rejects.toThrow('massimo 2')
  })
})
