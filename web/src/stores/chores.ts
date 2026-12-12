import { defineStore } from 'pinia'
import i18n from '../locales'
import { ref, computed } from 'vue'
import { apiClient } from '../api/client'
import type { Chore, ChorePriority, ChoreRecurrence, PaginatedResponse } from '../api/types'

export const useChoresStore = defineStore('chores', () => {
  const chores = ref<Chore[]>([])
  const choresTotal = ref(0)
  const choresPage = ref(1)
  const choresPageSize = ref(25)
  const choreStats = ref({ total: 0, pending: 0, overdue: 0, completed: 0 })
  let currentFilter: { status?: string; user_id?: string; area_id?: string; from?: string; before?: string } = {}
  const loading = ref(false)
  const error = ref<string | null>(null)

  const pendingChores = computed(() =>
    chores.value.filter((c) => c.status === 'pending' || c.status === 'overdue')
  )

  const overdueChores = computed(() =>
    chores.value.filter((c) => c.status === 'overdue')
  )

  const completedChores = computed(() =>
    chores.value.filter((c) => c.status === 'completed')
  )

  async function fetchChores(
    filter?: { status?: string; user_id?: string; area_id?: string; from?: string; before?: string },
    options: { page?: number; pageSize?: number } = {}
  ): Promise<Chore[]> {
    try {
      if (filter !== undefined) currentFilter = { ...filter }
      loading.value = true
      error.value = null
      const page = Math.max(1, options.page ?? choresPage.value)
      const pageSize = [10, 25, 100].includes(options.pageSize ?? choresPageSize.value)
        ? (options.pageSize ?? choresPageSize.value)
        : 25
      const params: Record<string, string | number> = { ...currentFilter, page, page_size: pageSize }
      const response = await apiClient.get<PaginatedResponse<Chore>>('/api/v1/chores', params)
      chores.value = response?.items ?? []
      choresTotal.value = response?.total ?? chores.value.length
      choresPage.value = response?.page ?? page
      choresPageSize.value = response?.page_size ?? pageSize
      return chores.value
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function fetchAllChores(filter?: { status?: string; user_id?: string; area_id?: string; from?: string; before?: string }): Promise<Chore[]> {
    if (filter !== undefined) currentFilter = { ...filter }
    try {
      loading.value = true
      error.value = null
      const all: Chore[] = []
      let total = 0
      let page = 1
      do {
        const response = await apiClient.get<PaginatedResponse<Chore>>('/api/v1/chores', {
          ...currentFilter, page, page_size: 100
        })
        const received = response?.items ?? []
        all.push(...received)
        total = response?.total ?? all.length
        if (received.length === 0) break
        page += 1
      } while (all.length < total)
      chores.value = all
      choresTotal.value = total
      choresPage.value = 1
      return chores.value
    } finally {
      loading.value = false
    }
  }

  async function fetchSummary(): Promise<void> {
    try {
      choreStats.value = (await apiClient.get<typeof choreStats.value>('/api/v1/chores/summary')) ?? { total: 0, pending: 0, overdue: 0, completed: 0 }
    } catch (err) {
      console.warn('Impossibile recuperare il riepilogo delle attività:', err)
    }
  }

  async function refreshCurrentChorePage(): Promise<void> {
    const lastPage = Math.max(1, Math.ceil(choresTotal.value / choresPageSize.value))
    await fetchChores(undefined, { page: Math.min(choresPage.value, lastPage) })
    await fetchSummary()
  }

  async function createChore(payload: {
    title: string
    description?: string
    area_id?: string
    assigned_user_id?: string
    priority?: ChorePriority
    due_date?: string
    recurrence_type?: ChoreRecurrence
    recurrence_rule?: string
  }): Promise<Chore> {
    try {
      loading.value = true
      error.value = null
      const created = await apiClient.post<Chore>('/api/v1/chores', payload)
      await refreshCurrentChorePage()
      return created
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.createFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function updateChore(id: string, payload: Partial<Chore>): Promise<Chore> {
    try {
      loading.value = true
      error.value = null
      const updated = await apiClient.put<Chore>(`/api/v1/chores/${id}`, payload)
      await refreshCurrentChorePage()
      return updated
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.updateFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function completeChore(id: string): Promise<void> {
    try {
      await apiClient.post(`/api/v1/chores/${id}/complete`)
      const chore = chores.value.find((c) => c.id === id)
      if (chore) {
        chore.status = 'completed'
        chore.last_completed_at = new Date().toISOString()
      }
      // Re-fetch the selected page to pull a newly spawned recurring instance.
      await refreshCurrentChorePage()
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    }
  }

  async function reopenChore(id: string): Promise<void> {
    try {
      await apiClient.post(`/api/v1/chores/${id}/reopen`)
      await refreshCurrentChorePage()
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    }
  }

  async function deleteChore(id: string): Promise<void> {
    try {
      loading.value = true
      error.value = null
      await apiClient.delete(`/api/v1/chores/${id}`)
      choresTotal.value = Math.max(0, choresTotal.value - 1)
      await refreshCurrentChorePage()
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.deleteFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function syncGoogleCalendar(calendarUrl: string): Promise<{ synced_count: number; message: string }> {
    try {
      loading.value = true
      error.value = null
      const res = await apiClient.post<{ synced_count: number; message: string }>('/api/v1/chores/sync/google', {
        calendar_url: calendarUrl
      })
      await refreshCurrentChorePage()
      return res
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.syncFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  function getICalSubscriptionUrl(): string {
    return `${window.location.origin}/api/v1/chores/calendar.ics`
  }

  return {
    chores,
    choresTotal,
    choresPage,
    choresPageSize,
    choreStats,
    loading,
    error,
    pendingChores,
    overdueChores,
    completedChores,
    fetchChores,
    fetchAllChores,
    fetchSummary,
    createChore,
    updateChore,
    completeChore,
    reopenChore,
    deleteChore,
    syncGoogleCalendar,
    getICalSubscriptionUrl
  }
})

