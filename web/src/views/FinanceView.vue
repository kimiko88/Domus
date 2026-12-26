<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Wallet,
  Plus,
  PiggyBank,
  Search,
  Filter,
  Trash2,
  Edit2,
  Calendar,
  AlertCircle,
  Tag,
  ShoppingBag,
  Zap,
  Fuel,
  Wrench,
  Shield
} from '@lucide/vue'
import { useFinanceStore } from '@/stores/finance'
import { apiClient } from '@/api/client'
import { downloadJsonFile } from '@/utils/jsonExport'
import FinanceKpiCards from '@/components/finance/FinanceKpiCards.vue'
import FinanceCategoryChart from '@/components/finance/FinanceCategoryChart.vue'
import FinanceTrendChart from '@/components/finance/FinanceTrendChart.vue'
import FinanceSavingsInsights from '@/components/finance/FinanceSavingsInsights.vue'
import ExpenseModal from '@/components/finance/ExpenseModal.vue'
import BudgetModal from '@/components/finance/BudgetModal.vue'
import PaginationControls from '@/components/ui/PaginationControls.vue'
import type { Expense, ExpenseCategory, BudgetTarget } from '@/api/types'

const { t, locale } = useI18n()
const financeStore = useFinanceStore()

const isExpenseModalOpen = ref(false)
const isBudgetModalOpen = ref(false)
const financeJsonInput = ref<HTMLInputElement | null>(null)
const financeJsonBusy = ref(false)
const expenseToEdit = ref<Expense | null>(null)
const searchQuery = ref('')

const periods: { value: 'day' | 'week' | 'month' | 'year'; labelKey: string }[] = [
  { value: 'day', labelKey: 'finance.periods.day' },
  { value: 'week', labelKey: 'finance.periods.week' },
  { value: 'month', labelKey: 'finance.periods.month' },
  { value: 'year', labelKey: 'finance.periods.year' }
]

const categoriesFilterList: { category: ExpenseCategory | 'all'; labelKey: string; icon?: any }[] = [
  { category: 'all', labelKey: 'finance.categories.all' },
  { category: 'food', labelKey: 'finance.categories.food', icon: ShoppingBag },
  { category: 'utilities', labelKey: 'finance.categories.utilities', icon: Zap },
  { category: 'transport', labelKey: 'finance.categories.transport', icon: Fuel },
  { category: 'home_maintenance', labelKey: 'finance.categories.home_maintenance', icon: Wrench },
  { category: 'insurance', labelKey: 'finance.categories.insurance', icon: Shield },
  { category: 'other', labelKey: 'finance.categories.other', icon: Tag }
]

const filteredExpensesList = computed(() => {
  let list = financeStore.filteredExpenses
  if (searchQuery.value.trim()) {
    const q = searchQuery.value.toLowerCase()
    list = list.filter(
      (e) =>
        e.title.toLowerCase().includes(q) ||
        (e.notes && e.notes.toLowerCase().includes(q)) ||
        (e.payment_method && e.payment_method.toLowerCase().includes(q))
    )
  }
  return list
})

const financeInitialLoading = ref(true)
const summaryLoadFailed = ref(false)
const expensesLoadFailed = ref(false)
const budgetsLoadFailed = ref(false)
const summaryRefreshing = ref(false)

async function loadFinanceData() {
  financeInitialLoading.value = true
  const results = await Promise.allSettled([
    financeStore.fetchSummary(),
    financeStore.fetchExpenses({ page: 1, search: searchQuery.value }),
    financeStore.fetchBudgets('all')
  ])
  summaryLoadFailed.value = results[0].status === 'rejected'
  expensesLoadFailed.value = results[1].status === 'rejected'
  budgetsLoadFailed.value = results[2].status === 'rejected'
  financeInitialLoading.value = false
}

onMounted(loadFinanceData)

let expenseFilterTimer: ReturnType<typeof setTimeout> | undefined
watch([searchQuery, () => financeStore.selectedCategory], () => {
  if (expenseFilterTimer) clearTimeout(expenseFilterTimer)
  expenseFilterTimer = setTimeout(() => {
    void financeStore.fetchExpenses({ page: 1, search: searchQuery.value })
      .then(() => { expensesLoadFailed.value = false })
      .catch(() => { expensesLoadFailed.value = true })
  }, 250)
})
onBeforeUnmount(() => {
  if (expenseFilterTimer) clearTimeout(expenseFilterTimer)
})

function changeExpensePage(page: number) {
  void financeStore.fetchExpenses({ page, search: searchQuery.value })
    .then(() => { expensesLoadFailed.value = false })
    .catch(() => { expensesLoadFailed.value = true })
}

function changeExpensePageSize(pageSize: number) {
  void financeStore.fetchExpenses({ page: 1, pageSize, search: searchQuery.value })
    .then(() => { expensesLoadFailed.value = false })
    .catch(() => { expensesLoadFailed.value = true })
}

async function onPeriodChange(p: 'day' | 'week' | 'month' | 'year') {
  summaryRefreshing.value = true
  try {
    await financeStore.fetchSummary(p)
    summaryLoadFailed.value = false
  } catch {
    summaryLoadFailed.value = true
  } finally {
    summaryRefreshing.value = false
  }
}

function openCreateExpense() {
  expenseToEdit.value = null
  isExpenseModalOpen.value = true
}

function openEditExpense(exp: Expense) {
  expenseToEdit.value = exp
  isExpenseModalOpen.value = true
}

async function handleSaveExpense(payload: Partial<Expense>) {
  if (expenseToEdit.value) {
    await financeStore.updateExpense(expenseToEdit.value.id, payload)
  } else {
    await financeStore.createExpense(payload)
  }
}

async function handleDeleteExpense(id: string) {
  if (window.confirm(t('finance.confirmDelete'))) {
    await financeStore.deleteExpense(id)
  }
}

async function handleSaveBudget(limit: number) {
  await financeStore.setBudget('total', limit)
}

function formatCurrency(val: number): string {
  return new Intl.NumberFormat(locale.value, {
    style: 'currency',
    currency: 'EUR',
    minimumFractionDigits: 2
  }).format(val)
}

function formatDate(iso: string): string {
  if (!iso) return ''
  return new Intl.DateTimeFormat(locale.value, {
    day: '2-digit',
    month: 'short',
    year: 'numeric'
  }).format(new Date(iso))
}

async function exportFinanceJson() {
  financeJsonBusy.value = true
  try {
    const expenses = await apiClient.get<Expense[]>('/api/v1/finance/expenses', { limit: 100000 })
    const budgets = await financeStore.fetchBudgets("all")
    downloadJsonFile('domus-finance-export.json', {
      schema: 'domus.finance.v1',
      exported_at: new Date().toISOString(),
      expenses: expenses ?? [],
      budgets
    })
  } catch (error) {
    console.error('Esportazione JSON finanza non riuscita:', error)
    window.alert('Impossibile esportare i dati finanziari.')
  } finally {
    financeJsonBusy.value = false
  }
}

async function handleDeleteBudget(id: string) {
  if (!window.confirm('Eliminare questo budget?')) return
  try {
    await financeStore.deleteBudget(id)
    await financeStore.fetchBudgets('all')
  } catch (error) {
    window.alert(error instanceof Error ? error.message : 'Impossibile eliminare il budget.')
  }
}

async function importFinanceJson(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  financeJsonBusy.value = true
  try {
    const parsed = JSON.parse(await file.text()) as { expenses?: Expense[]; budgets?: BudgetTarget[] } | Expense[]
    const expenses = Array.isArray(parsed) ? parsed : parsed.expenses
    const budgets = Array.isArray(parsed) ? [] : (parsed.budgets ?? [])
    if (!Array.isArray(expenses) || expenses.length === 0) throw new Error('Il JSON non contiene expenses.')
    let created = 0
    let updated = 0
    let skipped = 0
    let failed = 0
    for (let offset = 0; offset < expenses.length; offset += 100) {
      const result = await apiClient.post<{ created_count: number; updated_count: number; skipped_count: number; failed_count: number }>(
        '/api/v1/finance/expenses/import',
        { expenses: expenses.slice(offset, offset + 100) }
      )
      created += result.created_count
      updated += result.updated_count
      skipped += result.skipped_count
      failed += result.failed_count
    }
    for (const budget of budgets) {
      await apiClient.post<BudgetTarget>('/api/v1/finance/budgets', {
        category: budget.category,
        monthly_limit: budget.monthly_limit,
        month_year: budget.month_year
      })
    }
    await Promise.all([financeStore.fetchExpenses({ page: 1 }), financeStore.fetchSummary(), financeStore.fetchBudgets('all')])
    window.alert(`Importazione completata: ${created} spese create, ${updated} aggiornate, ${skipped} duplicate ignorate, ${failed} non valide, ${budgets.length} budget importati/aggiornati.`)
  } catch (error) {
    console.error('Importazione JSON finanza non riuscita:', error)
    window.alert('Importazione non riuscita. Verifica il formato JSON e riprova.')
  } finally {
    financeJsonBusy.value = false
    input.value = ''
  }
}

function getCategoryIcon(cat: ExpenseCategory) {
  switch (cat) {
    case 'food':
      return ShoppingBag
    case 'utilities':
      return Zap
    case 'transport':
      return Fuel
    case 'home_maintenance':
      return Wrench
    case 'insurance':
      return Shield
    default:
      return Tag
  }
}

function getCategoryBadgeColor(cat: ExpenseCategory): string {
  switch (cat) {
    case 'food':
      return 'badge-food'
    case 'utilities':
      return 'badge-utilities'
    case 'transport':
      return 'badge-transport'
    case 'home_maintenance':
      return 'badge-maintenance'
    case 'insurance':
      return 'badge-insurance'
    default:
      return 'badge-other'
  }
}
</script>

<template>
  <div class="finance-view" role="main" :aria-label="t('finance.pageAria')">
    <!-- Top Action Bar -->
    <header class="finance-header">
      <div class="header-left">
        <div class="title-row">
          <div class="header-icon-box">
            <Wallet :size="24" class="header-icon" aria-hidden="true" />
          </div>
          <div>
            <h1 class="page-title">{{ t('finance.title') }}</h1>
            <p class="page-subtitle">{{ t('finance.subtitle') }}</p>
          </div>
        </div>
      </div>

      <div class="header-right">
        <!-- Period Selector -->
        <div class="period-selector-pills" role="radiogroup" :aria-label="t('finance.selectPeriod')">
          <button
            v-for="p in periods"
            :key="p.value"
            type="button"
            class="period-pill"
            :disabled="summaryRefreshing"
            :class="{ 'is-active': financeStore.selectedPeriod === p.value }"
            :aria-checked="financeStore.selectedPeriod === p.value"
            role="radio"
            @click="onPeriodChange(p.value)"
          >
            {{ t(p.labelKey) }}
          </button>
        </div>

        <!-- Action Buttons -->
        <div class="action-buttons">
          <input ref="financeJsonInput" type="file" accept="application/json,.json" class="sr-only" aria-label="Importa JSON finanza" @change="importFinanceJson" />
          <button type="button" class="btn-budget" :disabled="financeJsonBusy" @click="exportFinanceJson">Esporta JSON</button>
          <button type="button" class="btn-budget" :disabled="financeJsonBusy" @click="financeJsonInput?.click()">Importa JSON</button>
          <button
            type="button"
            class="btn-budget"
             :aria-label="t('finance.budgetAria')"
            @click="isBudgetModalOpen = true"
          >
            <PiggyBank :size="16" aria-hidden="true" />
            <span>{{ t('finance.budget') }}</span>
          </button>
          <button
            type="button"
            class="btn-primary-action"
             :aria-label="t('finance.newExpenseAria')"
            @click="openCreateExpense"
          >
            <Plus :size="18" aria-hidden="true" />
            <span>{{ t('finance.newExpense') }}</span>
          </button>
        </div>
      </div>
    </header>

    <div v-if="financeInitialLoading" class="finance-feedback" role="status" aria-live="polite">
      {{ t('common.loading') }}
    </div>
    <div v-else-if="summaryLoadFailed" class="finance-feedback finance-feedback-error" role="alert">
      <span>{{ t('finance.summaryLoadFailed', 'Impossibile caricare il riepilogo finanziario.') }}</span>
      <button type="button" class="btn-primary-action" @click="loadFinanceData">{{ t('common.retry', 'Riprova') }}</button>
    </div>

    <!-- KPI Summary Cards -->
    <FinanceKpiCards
      v-if="financeStore.summary && !summaryLoadFailed"
      :summary="financeStore.summary"
      :period="financeStore.selectedPeriod"
    />

    <div v-if="budgetsLoadFailed" class="finance-inline-warning" role="alert">
      {{ t('finance.budgetsLoadFailed', 'Impossibile caricare i budget.') }}
      <button type="button" @click="financeStore.fetchBudgets().then(() => { budgetsLoadFailed = false }).catch(() => { budgetsLoadFailed = true })">
        {{ t('common.retry', 'Riprova') }}
      </button>
    </div>

    <!-- Smart Savings Insights (La Chicca di Domus) -->
    <FinanceSavingsInsights
      v-if="financeStore.summary && !summaryLoadFailed"
      :insights="financeStore.savingsInsights"
    />

    <!-- Interactive Charts Grid -->
    <section v-if="financeStore.summary && !summaryLoadFailed" class="charts-section-grid">
      <!-- 1. Donut Chart (Breakdown Categorie) -->
      <FinanceCategoryChart
        :categories="financeStore.categoryBreakdown"
        :selected-category="financeStore.selectedCategory"
        @select-category="financeStore.setCategory"
      />

      <!-- 2. 12-Month Seasonality Trend (Istogramma) -->
      <FinanceTrendChart
        :trends="financeStore.monthlyTrends"
      />
    </section>

    <!-- Recent Expenses & Transactions Section -->
    <section class="transactions-section glass-panel" role="region" :aria-label="t('finance.transactionsRegion')">
      <div class="section-top">
        <div>
          <h2 class="section-title">{{ t('finance.transactionsTitle') }}</h2>
          <span class="section-count">{{ t('finance.movementsCount', { count: financeStore.expensesTotal }) }}</span>
        </div>

        <div class="filters-row">
          <!-- Category Filter Dropdown -->
          <div class="category-filter-box">
            <select
              id="category-filter-select"
              v-model="financeStore.selectedCategory"
              class="category-select"
               :aria-label="t('finance.categoryFilter')"
            >
              <option
                v-for="cat in categoriesFilterList"
                :key="cat.category"
                :value="cat.category"
              >
                {{ t(cat.labelKey) }}
              </option>
            </select>
          </div>

          <!-- Search input -->
          <div class="search-box">
            <Search :size="16" class="search-icon" aria-hidden="true" />
            <input
              v-model="searchQuery"
              type="text"
              class="search-input"
               :placeholder="t('finance.searchPlaceholder')"
               :aria-label="t('finance.searchAria')"
            />
          </div>
        </div>
      </div>

      <!-- Expenses Table / List -->
      <div v-if="financeInitialLoading" class="finance-feedback" role="status">{{ t('common.loading') }}</div>
      <div v-else-if="expensesLoadFailed" class="finance-feedback finance-feedback-error" role="alert">
        <span>{{ t('finance.expensesLoadFailed', 'Impossibile caricare le spese.') }}</span>
        <button type="button" @click="financeStore.fetchExpenses({ page: 1, search: searchQuery }).then(() => { expensesLoadFailed = false }).catch(() => { expensesLoadFailed = true })">
          {{ t('common.retry', 'Riprova') }}
        </button>
      </div>
      <div v-else-if="filteredExpensesList.length === 0" class="no-expenses">
        <AlertCircle :size="32" class="no-exp-icon" aria-hidden="true" />
        <p class="no-exp-title">{{ t('finance.noExpenses') }}</p>
        <p class="no-exp-sub">{{ t('finance.noExpensesDesc') }}</p>
        <button type="button" class="btn-create-first" @click="openCreateExpense">
          <Plus :size="16" aria-hidden="true" />
          <span>{{ t('finance.recordNow') }}</span>
        </button>
      </div>

      <div v-else class="table-container">
        <table class="expenses-table">
          <thead>
            <tr>
              <th scope="col">{{ t('finance.date') }}</th>
              <th scope="col">{{ t('finance.description') }}</th>
              <th scope="col">{{ t('finance.category') }}</th>
              <th scope="col">{{ t('finance.type') }}</th>
              <th scope="col" class="text-right">{{ t('finance.amount') }}</th>
              <th scope="col" class="text-center">{{ t('finance.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="exp in filteredExpensesList" :key="exp.id" class="table-row">
              <td class="date-cell">
                <Calendar :size="14" class="date-icon" aria-hidden="true" />
                <span>{{ formatDate(exp.expense_date) }}</span>
              </td>
              <td class="title-cell">
                <span class="exp-title-text">{{ exp.title }}</span>
                <span v-if="exp.notes" class="exp-notes-text">{{ exp.notes }}</span>
                <span v-if="exp.energy_kwh" class="exp-kwh-badge">
                  {{ exp.energy_kwh }} kWh ({{ (exp.amount / exp.energy_kwh).toFixed(2) }} €/kWh)
                </span>
                <span v-if="exp.contract_expiry_date" class="exp-expiry-badge">
                  {{ t('finance.expiry', { date: formatDate(exp.contract_expiry_date) }) }}
                </span>
              </td>
              <td>
                <span class="category-badge" :class="getCategoryBadgeColor(exp.category)">
                  <component :is="getCategoryIcon(exp.category)" :size="13" aria-hidden="true" />
                  <span>{{ t('finance.categories.' + exp.category) }}</span>
                </span>
              </td>
              <td>
                <span :class="['cost-pill', exp.is_fixed ? 'fixed-pill' : 'variable-pill']">
                  {{ exp.is_fixed ? t('finance.fixed') : t('finance.variable') }}
                </span>
              </td>
              <td class="amount-cell text-right">
                {{ formatCurrency(exp.amount) }}
              </td>
              <td class="actions-cell text-center">
                <div class="row-actions">
                  <button
                    class="action-icon-btn edit-btn"
                    :aria-label="t('finance.editExpenseAria', { title: exp.title })"
                    @click="openEditExpense(exp)"
                  >
                    <Edit2 :size="16" aria-hidden="true" />
                  </button>
                  <button
                    class="action-icon-btn delete-btn"
                    :aria-label="t('finance.deleteExpenseAria', { title: exp.title })"
                    @click="handleDeleteExpense(exp.id)"
                  >
                    <Trash2 :size="16" aria-hidden="true" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <PaginationControls
        v-if="financeStore.expensesTotal > 0"
        :page="financeStore.expensesPage"
        :page-size="financeStore.expensesPageSize"
        :total="financeStore.expensesTotal"
        :loading="financeStore.loading"
        @page-change="changeExpensePage"
        @page-size-change="changeExpensePageSize"
      />
    </section>

    <!-- Modals -->
    <ExpenseModal
      :is-open="isExpenseModalOpen"
      :expense-to-edit="expenseToEdit"
      @close="isExpenseModalOpen = false"
      @save="handleSaveExpense"
    />

    <BudgetModal
      :is-open="isBudgetModalOpen"
      :current-budget="financeStore.monthlyBudget"
      :budgets="financeStore.budgets"
      @close="isBudgetModalOpen = false"
      @save="handleSaveBudget"
      @delete-budget="handleDeleteBudget"
    />
  </div>
</template>

<style scoped>
 .finance-feedback,
.finance-inline-warning {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 14px 16px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  color: var(--text-main);
}
.finance-feedback-error { border-color: var(--color-danger, #ef4444); }
.finance-feedback button,
.finance-inline-warning button {
  min-height: 44px;
  padding: 8px 12px;
}

.finance-view {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 1.5rem;
  padding: 1.5rem;
  max-width: 1400px;
  margin: 0 auto;
  width: 100%;
}

@media (max-width: 768px) {
  .finance-view {
    padding: 1rem;
  }
}

.finance-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 1rem;
  padding-bottom: 1rem;
  border-bottom: 1px solid var(--border-subtle);
}

.header-left {
  display: flex;
  align-items: center;
}

.title-row {
  display: flex;
  align-items: center;
  gap: 0.85rem;
}

.header-icon-box {
  width: 48px;
  height: 48px;
  border-radius: var(--radius-lg);
  background: var(--primary-light);
  color: var(--primary);
  display: flex;
  align-items: center;
  justify-content: center;
}

.page-title {
  font-size: 1.6rem;
  font-weight: 700;
  color: var(--text-main);
  margin: 0;
  letter-spacing: -0.02em;
}

.page-subtitle {
  font-size: 0.85rem;
  color: var(--text-muted);
  margin: 0.2rem 0 0 0;
}

.header-right {
  display: flex;
  align-items: center;
  gap: 0.85rem;
  flex-wrap: wrap;
}

.period-selector-pills {
  display: flex;
  align-items: center;
  background: rgba(255, 255, 255, 0.04);
  padding: 0.25rem;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
}

.period-pill {
  padding: 0.4rem 0.85rem;
  min-height: 44px;
  border: none;
  background: transparent;
  color: var(--text-muted);
  font-size: 0.8125rem;
  font-weight: 500;
  border-radius: var(--radius-sm);
  cursor: pointer;
  transition: all var(--transition-fast);
}

.period-pill:hover {
  color: var(--text-main);
}

.period-pill.is-active {
  background: var(--primary);
  color: #fff;
  font-weight: 600;
  box-shadow: 0 2px 8px var(--primary-glow);
}

.action-buttons {
  display: flex;
  align-items: center;
  gap: 0.5rem;
}

.btn-budget {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.55rem 0.95rem;
  min-height: 44px;
  border-radius: var(--radius-md);
  background: var(--color-success-bg);
  color: var(--color-success);
  border: 1px solid rgba(16, 185, 129, 0.3);
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;
  transition: all var(--transition-fast);
}

.btn-budget:hover {
  background: var(--color-success);
  color: #fff;
}

.btn-primary-action {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.55rem 1.15rem;
  min-height: 44px;
  border-radius: var(--radius-md);
  background: var(--primary);
  color: #fff;
  border: none;
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;
  box-shadow: 0 4px 12px var(--primary-glow);
  transition: all var(--transition-fast);
}

.btn-primary-action:hover {
  background: var(--primary-hover);
  transform: translateY(-1px);
}

.charts-section-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(380px, 1fr));
  gap: 1.25rem;
  margin-bottom: 1.5rem;
}

@media (max-width: 640px) {
  .charts-section-grid {
    grid-template-columns: 1fr;
  }
}

.transactions-section {
  padding: 1.5rem;
  border-radius: var(--radius-xl);
}

.section-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 1rem;
  margin-bottom: 1.25rem;
}

.section-title {
  font-size: 1.15rem;
  font-weight: 700;
  color: var(--text-main);
  margin: 0;
}

.section-count {
  font-size: 0.8125rem;
  color: var(--text-dim);
}

.filters-row {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  flex-wrap: wrap;
}

.category-select {
  padding: 0.5rem 0.85rem;
  min-height: 44px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  color: var(--text-main);
  font-size: 0.85rem;
}

.search-box {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0 0.85rem;
  min-height: 44px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
}

.search-icon {
  color: var(--text-dim);
}

.search-input {
  background: none;
  border: none;
  color: var(--text-main);
  font-size: 0.85rem;
  min-width: 180px;
}

.search-input:focus {
  outline: none;
}

.no-expenses {
  padding: 3rem 1.5rem;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.5rem;
}

.no-exp-icon {
  color: var(--text-dim);
}

.no-exp-title {
  font-size: 1.05rem;
  font-weight: 600;
  color: var(--text-main);
  margin: 0;
}

.no-exp-sub {
  font-size: 0.85rem;
  color: var(--text-muted);
  max-width: 400px;
  margin: 0 0 1rem 0;
}

.btn-create-first {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.6rem 1.25rem;
  min-height: 44px;
  border-radius: var(--radius-md);
  background: var(--primary);
  color: #fff;
  border: none;
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;
}

.table-container {
  overflow-x: auto;
}

.expenses-table {
  width: 100%;
  border-collapse: collapse;
  text-align: left;
}

.expenses-table th {
  padding: 0.75rem 1rem;
  font-size: 0.75rem;
  font-weight: 600;
  color: var(--text-dim);
  text-transform: uppercase;
  border-bottom: 1px solid var(--border-subtle);
}

.expenses-table td {
  padding: 1rem;
  font-size: 0.875rem;
  color: var(--text-main);
  border-bottom: 1px solid rgba(255, 255, 255, 0.04);
}

.table-row:hover {
  background: rgba(255, 255, 255, 0.02);
}

.date-cell {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  color: var(--text-muted);
  font-size: 0.8125rem;
}

.date-icon {
  color: var(--text-dim);
}

.title-cell {
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
}

.exp-title-text {
  font-weight: 600;
  color: var(--text-main);
}

.exp-notes-text {
  font-size: 0.75rem;
  color: var(--text-dim);
}

.exp-kwh-badge {
  display: inline-block;
  font-size: 0.7rem;
  color: var(--primary);
  background: var(--primary-light);
  padding: 0.1rem 0.4rem;
  border-radius: var(--radius-sm);
  width: fit-content;
}

.exp-expiry-badge {
  display: inline-block;
  font-size: 0.7rem;
  color: var(--color-warning);
  background: var(--color-warning-bg);
  padding: 0.1rem 0.4rem;
  border-radius: var(--radius-sm);
  width: fit-content;
}

.category-badge {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  padding: 0.25rem 0.6rem;
  border-radius: var(--radius-sm);
  font-size: 0.75rem;
  font-weight: 500;
  text-transform: capitalize;
}

.badge-food {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
}

.badge-utilities {
  background: rgba(14, 165, 233, 0.15);
  color: #0ea5e9;
}

.badge-transport {
  background: rgba(245, 158, 11, 0.15);
  color: #f59e0b;
}

.badge-maintenance {
  background: rgba(139, 92, 246, 0.15);
  color: #8b5cf6;
}

.badge-insurance {
  background: rgba(244, 63, 94, 0.15);
  color: #f43f5e;
}

.badge-other {
  background: rgba(100, 116, 139, 0.2);
  color: #94a3b8;
}

.cost-pill {
  font-size: 0.75rem;
  padding: 0.2rem 0.5rem;
  border-radius: var(--radius-full);
}

.fixed-pill {
  background: var(--color-warning-bg);
  color: var(--color-warning);
}

.variable-pill {
  background: var(--color-success-bg);
  color: var(--color-success);
}

.amount-cell {
  font-weight: 700;
  color: var(--text-main);
  font-size: 0.95rem;
}

.text-right {
  text-align: right;
}

.text-center {
  text-align: center;
}

.row-actions {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 0.35rem;
}

.action-icon-btn {
  background: none;
  border: none;
  padding: 0.4rem;
  min-height: 44px;
  min-width: 44px;
  border-radius: var(--radius-sm);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-dim);
  transition: all var(--transition-fast);
}

.edit-btn:hover {
  background: rgba(255, 255, 255, 0.08);
  color: var(--text-main);
}

.delete-btn:hover {
  background: var(--color-danger-bg);
  color: var(--color-danger);
}
</style>
