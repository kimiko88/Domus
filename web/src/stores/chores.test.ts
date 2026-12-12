import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useChoresStore } from './chores'
import { apiClient } from '../api/client'
import type { Chore } from '../api/types'

vi.mock('../api/client', () => ({
  apiClient: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn()
  }
}))

describe('Chores Store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  const mockChores: Chore[] = [
    {
      id: 'chore-1',
      title: 'Pulire filtri',
      status: 'pending',
      priority: 'high',
      recurrence_type: 'weekly',
      created_at: '',
      updated_at: ''
    },
    {
      id: 'chore-2',
      title: 'Lavare pavimenti',
      status: 'overdue',
      priority: 'urgent',
      recurrence_type: 'none',
      created_at: '',
      updated_at: ''
    },
    {
      id: 'chore-3',
      title: 'Annaffiare piante',
      status: 'completed',
      priority: 'low',
      recurrence_type: 'daily',
      created_at: '',
      updated_at: ''
    }
  ]

  it('fetches chores and filters pending/overdue/completed', async () => {
    const store = useChoresStore()
    vi.mocked(apiClient.get).mockResolvedValueOnce({ items: mockChores, total: 3, page: 1, page_size: 25, total_pages: 1 })

    await store.fetchChores()
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/chores', { page: 1, page_size: 25 })
    expect(store.chores.length).toBe(3)
    expect(store.pendingChores.length).toBe(2) // pending + overdue
    expect(store.overdueChores.length).toBe(1)
    expect(store.completedChores.length).toBe(1)
  })

  it('creates a chore and reloads the current page and aggregate counts', async () => {
    const store = useChoresStore()
    const newChore: Chore = {
      id: 'chore-4',
      title: 'Cambiare sacchetto aspirapolvere',
      status: 'pending',
      priority: 'medium',
      recurrence_type: 'none',
      created_at: '',
      updated_at: ''
    }
    vi.mocked(apiClient.post).mockResolvedValueOnce(newChore)
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce({ items: [newChore], total: 1, page: 1, page_size: 25, total_pages: 1 })
      .mockResolvedValueOnce({ total: 1, pending: 1, overdue: 0, completed: 0 })

    const res = await store.createChore({
      title: 'Cambiare sacchetto aspirapolvere',
      priority: 'medium'
    })
    expect(res.id).toBe('chore-4')
    expect(store.chores[0].title).toBe('Cambiare sacchetto aspirapolvere')
  })

  it('updates an existing chore', async () => {
    const store = useChoresStore()
    store.chores = [...mockChores]
    const updated = { ...mockChores[0], title: 'Pulire i filtri della cappa' }
    vi.mocked(apiClient.put).mockResolvedValueOnce(updated)
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce({ items: [updated], total: 1, page: 1, page_size: 25, total_pages: 1 })
      .mockResolvedValueOnce({ total: 3, pending: 1, overdue: 1, completed: 1 })

    const result = await store.updateChore('chore-1', { title: updated.title })
    expect(apiClient.put).toHaveBeenCalledWith('/api/v1/chores/chore-1', { title: updated.title })
    expect(result.title).toBe(updated.title)
    expect(store.chores[0].title).toBe(updated.title)
  })

  it('reopens a completed chore and reloads the list', async () => {
    const store = useChoresStore()
    store.chores = [...mockChores]
    vi.mocked(apiClient.post).mockResolvedValueOnce({})
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce({
        items: [{ ...mockChores[2], status: 'pending', last_completed_at: undefined }],
        total: 3, page: 1, page_size: 25, total_pages: 1
      })
      .mockResolvedValueOnce({ total: 3, pending: 2, overdue: 0, completed: 1 })

    await store.reopenChore('chore-3')
    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/chores/chore-3/reopen')
    expect(apiClient.get).toHaveBeenCalledWith('/api/v1/chores', { page: 1, page_size: 25 })
    expect(store.chores[0].status).toBe('pending')
  })

  it('completes a chore', async () => {
    const store = useChoresStore()
    store.chores = [...mockChores]
    vi.mocked(apiClient.post).mockResolvedValueOnce({})
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce({
        items: [{ ...mockChores[0], status: 'completed' }],
        total: 3, page: 1, page_size: 25, total_pages: 1
      })
      .mockResolvedValueOnce({ total: 3, pending: 1, overdue: 1, completed: 1 })

    await store.completeChore('chore-1')
    expect(apiClient.post).toHaveBeenCalledWith('/api/v1/chores/chore-1/complete')
  })
})
