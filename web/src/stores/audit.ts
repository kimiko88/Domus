import { defineStore } from 'pinia'
import i18n from '../locales'
import { ref } from 'vue'
import { apiClient } from '../api/client'
import type { AuditEntry, AuditListResponse } from '../api/types'

export const useAuditStore = defineStore('audit', () => {
  const entries = ref<AuditEntry[]>([])
  const total = ref<number>(0)
  const page = ref(1)
  const pageSize = ref(25)
  const totalPages = ref(0)
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)

  async function fetchAuditLogs(nextPage: number = page.value, nextPageSize: number = pageSize.value): Promise<void> {
    loading.value = true
    error.value = null
    try {
      const safePageSize = [10, 25, 100].includes(nextPageSize) ? nextPageSize : 25
      const safePage = Math.max(1, nextPage)
      const response = await apiClient.get<AuditListResponse>('/api/v1/audit', {
        page: safePage,
        page_size: safePageSize
      })
      entries.value = response.entries || []
      total.value = response.total ?? entries.value.length
      page.value = response.page ?? safePage
      pageSize.value = response.page_size ?? safePageSize
      totalPages.value = response.total_pages ?? Math.ceil(total.value / pageSize.value)
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      entries.value = []
    } finally {
      loading.value = false
    }
  }

  return {
    entries,
    total,
    page,
    pageSize,
    totalPages,
    loading,
    error,
    fetchAuditLogs
  }
})
