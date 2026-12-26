<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { X, Check, PiggyBank, Trash2 } from '@lucide/vue'
import type { BudgetTarget } from '../../api/types'

const { t } = useI18n()

const props = defineProps<{
  isOpen: boolean
  currentBudget: number
  budgets?: BudgetTarget[]
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'save', limit: number): void
  (e: 'delete-budget', id: string): void
}>()

const limit = ref<number | ''>(props.currentBudget || 1500)

watch(
  () => props.currentBudget,
  (val) => {
    limit.value = val || 1500
  }
)

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.isOpen) {
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleKeydown)
})

function submit() {
  if (limit.value && Number(limit.value) > 0) {
    emit('save', Number(limit.value))
    emit('close')
  }
}
</script>

<template>
  <div
    v-if="isOpen"
    class="modal-backdrop"
    @click.self="emit('close')"
    @keydown.esc="emit('close')"
  >
    <div
      class="modal-dialog glass-panel"
      role="dialog"
      aria-modal="true"
      aria-labelledby="modal-budget-title"
      @click.stop
    >
      <div class="modal-header">
        <div class="header-left">
          <PiggyBank :size="20" class="piggy-icon" aria-hidden="true" />
          <h3 id="modal-budget-title" class="modal-title">{{ t('finance.budgetForm.title') }}</h3>
        </div>
        <button
          class="close-btn"
          :aria-label="t('finance.budgetForm.close')"
          @click="emit('close')"
        >
          <X :size="20" aria-hidden="true" />
        </button>
      </div>

      <form class="modal-form" @submit.prevent="submit">
        <div v-if="props.budgets?.length" class="saved-budgets-list">
          <h4>Budget salvati</h4>
          <div v-for="budget in props.budgets" :key="budget.id" class="saved-budget-row">
            <span>{{ budget.category }} · {{ budget.month_year }}: {{ budget.monthly_limit.toFixed(2) }} €</span>
            <button type="button" class="btn-icon-danger" :aria-label="`Elimina budget ${budget.category}`" @click="emit('delete-budget', budget.id)">
              <Trash2 :size="14" />
            </button>
          </div>
        </div>
        <p class="budget-desc">
          {{ t('finance.budgetForm.description') }}
        </p>

        <div class="form-group">
          <label for="budget-limit" class="form-label">{{ t('finance.budgetForm.limit') }}</label>
          <input
            id="budget-limit"
            v-model="limit"
            type="number"
            step="10"
            min="10"
            required
            class="form-input budget-input"
            :placeholder="t('finance.budgetForm.placeholder')"
          />
        </div>

        <div class="modal-footer">
          <button type="button" class="btn btn-secondary" @click="emit('close')">
            {{ t('finance.budgetForm.cancel') }}
          </button>
          <button type="submit" class="btn btn-primary">
            <Check :size="16" aria-hidden="true" />
            <span>{{ t('finance.budgetForm.save') }}</span>
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: var(--bg-overlay);
  backdrop-filter: blur(8px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 1000;
  padding: 1rem;
}

.modal-dialog {
  width: 100%;
  max-width: 440px;
  border-radius: var(--radius-xl);
  padding: 1.5rem;
  background: var(--bg-secondary);
  border: 1px solid var(--border-card);
  box-shadow: 0 20px 40px rgba(0, 0, 0, 0.5);
}

.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 1rem;
  padding-bottom: 0.75rem;
  border-bottom: 1px solid var(--border-subtle);
}

.header-left {
  display: flex;
  align-items: center;
  gap: 0.5rem;
}

.piggy-icon {
  color: var(--color-success);
}

.modal-title {
  font-size: 1.15rem;
  font-weight: 700;
  color: var(--text-main);
  margin: 0;
}

.close-btn {
  background: none;
  border: none;
  color: var(--text-muted);
  cursor: pointer;
  padding: 0.4rem;
  border-radius: var(--radius-sm);
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 44px;
  min-width: 44px;
  transition: color var(--transition-fast);
}

.close-btn:hover {
  color: var(--text-main);
}

.saved-budgets-list {
  margin: 0 0 1rem;
  padding: .75rem;
  border: 1px solid var(--border-color);
  border-radius: var(--radius-md);
}
.saved-budgets-list h4 {
  margin: 0 0 .5rem;
  font-size: .875rem;
}
.saved-budget-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: .75rem;
  padding: .35rem 0;
  font-size: .8rem;
}
.budget-desc {
  font-size: 0.85rem;
  color: var(--text-muted);
  line-height: 1.45;
  margin: 0 0 1rem 0;
}

.form-group {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
}

.form-label {
  font-size: 0.8125rem;
  font-weight: 500;
  color: var(--text-muted);
}

.form-input {
  width: 100%;
  padding: 0.65rem 0.85rem;
  min-height: 44px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  color: var(--text-main);
  font-size: 1.1rem;
  font-weight: 700;
  transition: border-color var(--transition-fast);
}

.form-input:focus {
  outline: none;
  border-color: var(--primary);
  box-shadow: 0 0 0 2px var(--primary-light);
}

.budget-input {
  color: var(--color-success);
}

.modal-footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 0.75rem;
  margin-top: 1.25rem;
  padding-top: 1rem;
  border-top: 1px solid var(--border-subtle);
}

.btn {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.65rem 1.25rem;
  min-height: 44px;
  border-radius: var(--radius-md);
  font-size: 0.875rem;
  font-weight: 600;
  cursor: pointer;
  border: none;
  transition: opacity var(--transition-fast);
}

.btn-primary {
  background: var(--primary);
  color: #fff;
}

.btn-primary:hover {
  opacity: 0.9;
}

.btn-secondary {
  background: rgba(255, 255, 255, 0.06);
  color: var(--text-muted);
}

.btn-secondary:hover {
  background: rgba(255, 255, 255, 0.1);
  color: var(--text-main);
}

/* Mobile bottom sheet; scrolling remains available when the keyboard is open. */
@media (max-width: 600px) {
  .modal-backdrop { align-items: flex-end; padding: 0; overflow-y: auto; overscroll-behavior: contain; }
  .modal-dialog { width: 100%; max-width: none; max-height: calc(100dvh - env(safe-area-inset-top) - env(safe-area-inset-bottom)); overflow-y: auto; overscroll-behavior: contain; border-radius: 18px 18px 0 0; padding: 18px 14px max(18px, env(safe-area-inset-bottom)); }
  .modal-header { gap: 10px; }
  .modal-title { min-width: 0; font-size: 1.05rem; overflow-wrap: anywhere; }
  .modal-footer { flex-wrap: wrap; }
  .modal-footer > * { flex: 1 1 130px; justify-content: center; }
}

</style>