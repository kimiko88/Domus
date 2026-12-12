<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{
  page: number
  pageSize: number
  total: number
  loading?: boolean
}>(), { loading: false })

const emit = defineEmits<{
  (event: 'page-change', page: number): void
  (event: 'page-size-change', pageSize: number): void
}>()

const { t } = useI18n()
const totalPages = computed(() => Math.max(1, Math.ceil(props.total / props.pageSize)))
const firstItem = computed(() => props.total === 0 ? 0 : (props.page - 1) * props.pageSize + 1)
const lastItem = computed(() => Math.min(props.total, props.page * props.pageSize))

function changePageSize(event: Event) {
  const size = Number((event.target as HTMLSelectElement).value)
  if ([10, 25, 100].includes(size)) emit('page-size-change', size)
}
</script>

<template>
  <nav class="pagination-controls" :aria-label="t('common.pagination.label')">
    <div class="pagination-summary" aria-live="polite">
      {{ t('common.pagination.summary', { start: firstItem, end: lastItem, total }) }}
    </div>

    <label class="pagination-size">
      <span>{{ t('common.pagination.perPage') }}</span>
      <select :value="pageSize" :disabled="loading" @change="changePageSize">
        <option :value="10">10</option>
        <option :value="25">25</option>
        <option :value="100">100</option>
      </select>
    </label>

    <div class="pagination-navigation">
      <button type="button" :disabled="loading || page <= 1" :aria-label="t('common.pagination.previous')" @click="emit('page-change', page - 1)">
        {{ t('common.pagination.previous') }}
      </button>
      <span>{{ t('common.pagination.pageOf', { page, pages: totalPages }) }}</span>
      <button type="button" :disabled="loading || page >= totalPages" :aria-label="t('common.pagination.next')" @click="emit('page-change', page + 1)">
        {{ t('common.pagination.next') }}
      </button>
    </div>
  </nav>
</template>

<style scoped>
.pagination-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 12px 0;
  color: var(--text-secondary, #777);
  font-size: 0.875rem;
}
.pagination-size,
.pagination-navigation {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.pagination-size select,
.pagination-navigation button {
  min-height: 34px;
  border: 1px solid var(--border-color, #ccc);
  border-radius: 8px;
  padding: 4px 10px;
  color: var(--text-primary, inherit);
  background: var(--surface-card, transparent);
}
.pagination-navigation button:disabled,
.pagination-size select:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.pagination-navigation button:not(:disabled) {
  cursor: pointer;
}
@media (max-width: 640px) {
  .pagination-controls { justify-content: center; }
  .pagination-summary { flex: 1 0 100%; text-align: center; }
}
</style>
