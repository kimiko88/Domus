import { defineStore } from 'pinia'
import i18n from '../locales'
import { ref, computed } from 'vue'
import { apiClient } from '../api/client'
import type {
  Expense,
  ExpenseCategory,
  BudgetTarget,
  PaginatedResponse,
  FinancialSummary,
  SavingsInsight,
  CategoryBreakdown,
  MonthlyTrend,
  FixedVsVariable
} from '../api/types'

export const useFinanceStore = defineStore('finance', () => {
  const summary = ref<FinancialSummary | null>(null)
  const expenses = ref<Expense[]>([])
  const expensesTotal = ref(0)
  const expensesPage = ref(1)
  const expensesPageSize = ref(25)
  let expenseSearch = ''
  const budgets = ref<BudgetTarget[]>([])
  const selectedPeriod = ref<'day' | 'week' | 'month' | 'year'>('month')
  const selectedCategory = ref<ExpenseCategory | 'all'>('all')
  const loading = ref(false)
  const error = ref<string | null>(null)

  // Computed
  const totalSpent = computed(() => summary.value?.total_spent ?? 0)
  const monthlyBudget = computed(() => summary.value?.monthly_budget ?? 0)
  const remainingBudget = computed(() => summary.value?.remaining_budget ?? 0)
  const percentageChange = computed(() => summary.value?.percentage_change ?? 0)
  const dailyAverage = computed(() => summary.value?.daily_average ?? 0)

  const budgetUsagePercent = computed(() => {
    if (!monthlyBudget.value || monthlyBudget.value <= 0) return 0
    return Math.min(Math.round((totalSpent.value / monthlyBudget.value) * 100), 100)
  })

  const isOverBudget = computed(() => {
    return monthlyBudget.value > 0 && totalSpent.value > monthlyBudget.value
  })

  const categoryBreakdown = computed<CategoryBreakdown[]>(() => {
    return summary.value?.categories ?? []
  })

  const monthlyTrends = computed<MonthlyTrend[]>(() => {
    return summary.value?.monthly_trends ?? []
  })

  const fixedVsVariable = computed<FixedVsVariable>(() => {
    return (
      summary.value?.fixed_vs_variable ?? {
        fixed_amount: 0,
        variable_amount: 0,
        fixed_percentage: 0,
        variable_percentage: 0
      }
    )
  })

  const savingsInsights = computed<SavingsInsight[]>(() => {
    return summary.value?.insights ?? []
  })

  const filteredExpenses = computed(() => {
    if (selectedCategory.value === 'all') {
      return expenses.value
    }
    return expenses.value.filter((e) => e.category === selectedCategory.value)
  })

  // Actions
  async function fetchSummary(
    period: 'day' | 'week' | 'month' | 'year' = selectedPeriod.value,
    refDate?: string
  ): Promise<FinancialSummary | null> {
    try {
      loading.value = true
      error.value = null
      selectedPeriod.value = period
      const params: Record<string, string> = { period }
      if (refDate) {
        params.ref_date = refDate
      }
      const data = await apiClient.get<FinancialSummary>('/api/v1/finance/summary', params)
      summary.value = data
      return data
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function fetchExpenses(options: { page?: number; pageSize?: number; search?: string } = {}): Promise<Expense[]> {
    try {
      loading.value = true
      error.value = null
      if (options.search !== undefined) expenseSearch = options.search.trim()
      const page = Math.max(1, options.page ?? expensesPage.value)
      const pageSize = [10, 25, 100].includes(options.pageSize ?? expensesPageSize.value)
        ? (options.pageSize ?? expensesPageSize.value)
        : 25
      const params: Record<string, string | number> = { page, page_size: pageSize }
      if (selectedCategory.value !== 'all') params.category = selectedCategory.value
      if (expenseSearch) params.q = expenseSearch
      const response = await apiClient.get<PaginatedResponse<Expense>>('/api/v1/finance/expenses', params)
      expenses.value = response?.items ?? []
      expensesTotal.value = response?.total ?? expenses.value.length
      expensesPage.value = response?.page ?? page
      expensesPageSize.value = response?.page_size ?? pageSize
      return expenses.value
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function refreshCurrentExpensePage(): Promise<void> {
    const lastPage = Math.max(1, Math.ceil(expensesTotal.value / expensesPageSize.value))
    await fetchExpenses({ page: Math.min(expensesPage.value, lastPage), pageSize: expensesPageSize.value })
  }

  async function createExpense(payload: Partial<Expense>): Promise<Expense> {
    try {
      loading.value = true
      error.value = null
      const created = await apiClient.post<Expense>('/api/v1/finance/expenses', payload)
      expensesTotal.value += 1
      await refreshCurrentExpensePage()
      // refresh summary asynchronously
      fetchSummary().catch(() => {})
      return created
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.createFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function updateExpense(id: string, payload: Partial<Expense>): Promise<Expense> {
    try {
      loading.value = true
      error.value = null
      const updated = await apiClient.put<Expense>(`/api/v1/finance/expenses/${id}`, payload)
      await refreshCurrentExpensePage()
      fetchSummary().catch(() => {})
      return updated
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.updateFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function deleteExpense(id: string): Promise<void> {
    try {
      loading.value = true
      error.value = null
      await apiClient.delete(`/api/v1/finance/expenses/${id}`)
      expensesTotal.value = Math.max(0, expensesTotal.value - 1)
      await refreshCurrentExpensePage()
      fetchSummary().catch(() => {})
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.deleteFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function fetchBudgets(monthYear?: string): Promise<BudgetTarget[]> {
    try {
      loading.value = true
      error.value = null
      const params = monthYear ? { month_year: monthYear } : undefined
      const raw = await apiClient.get<BudgetTarget[] | null>('/api/v1/finance/budgets', params)
      const data = raw ?? []
      budgets.value = data
      return data
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.loadFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function deleteBudget(id: string): Promise<void> {
    try {
      loading.value = true
      error.value = null
      await apiClient.delete(`/api/v1/finance/budgets/${encodeURIComponent(id)}`)
      budgets.value = budgets.value.filter(budget => budget.id !== id)
      fetchSummary().catch(() => {})
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.deleteFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function setBudget(
    category: string,
    monthlyLimit: number,
    monthYear: string = 'global'
  ): Promise<BudgetTarget> {
    try {
      loading.value = true
      error.value = null
      const res = await apiClient.post<BudgetTarget>('/api/v1/finance/budgets', {
        category,
        monthly_limit: monthlyLimit,
        month_year: monthYear
      })
      const idx = budgets.value.findIndex((b) => b.category === category && b.month_year === monthYear)
      if (idx !== -1) {
        budgets.value[idx] = res
      } else {
        budgets.value.push(res)
      }
      fetchSummary().catch(() => {})
      return res
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  function setCategory(cat: ExpenseCategory | 'all') {
    selectedCategory.value = cat
  }

  return {
    summary,
    expenses,
    expensesTotal,
    expensesPage,
    expensesPageSize,
    budgets,
    selectedPeriod,
    selectedCategory,
    loading,
    error,
    // Computed
    totalSpent,
    monthlyBudget,
    remainingBudget,
    percentageChange,
    dailyAverage,
    budgetUsagePercent,
    isOverBudget,
    categoryBreakdown,
    monthlyTrends,
    fixedVsVariable,
    savingsInsights,
    filteredExpenses,
    // Actions
    fetchSummary,
    fetchExpenses,
    createExpense,
    updateExpense,
    deleteExpense,
    fetchBudgets,
    setBudget,
    deleteBudget,
    setCategory
  }
})
