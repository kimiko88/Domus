<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertCircle, CheckCircle2, Clock, Users, X } from '@lucide/vue'
import type { MealPlan, Recipe } from '../../api/types'
import { useModalScrollLock } from '../../composables/useModalScrollLock'

interface Props {
  isOpen: boolean
  mealPlan: MealPlan | null
  recipe?: Recipe | null
  loading?: boolean
  error?: string | null
  processing?: boolean
}
const props = defineProps<Props>()
const emit = defineEmits<{
  (event: 'cancel'): void
  (event: 'confirm'): void
  (event: 'retry'): void
}>()
const { t, locale } = useI18n()
useModalScrollLock(() => props.isOpen)

const title = computed(() => props.recipe?.title || props.mealPlan?.custom_title || '')
const dateLabel = computed(() => {
  const value = props.mealPlan?.plan_date
  if (!value) return ''
  const date = new Date(value + 'T00:00:00')
  return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString(locale.value, {
    weekday: 'long', day: 'numeric', month: 'long', year: 'numeric'
  })
})
const scaledIngredients = computed(() => {
  if (!props.recipe || !props.mealPlan) return []
  const multiplier = Math.max(1, props.mealPlan.persons_count) / Math.max(1, props.recipe.portions_base || 1)
  return (props.recipe.ingredients ?? []).map(ingredient => ({
    ...ingredient,
    scaledQuantity: Math.round(ingredient.quantity * multiplier * 100) / 100
  }))
})
const canConfirm = computed(() => {
  if (props.loading || props.processing) return false
  if (props.error && props.mealPlan?.recipe_id) return false
  return true
})
function formatQuantity(value: number): string {
  return new Intl.NumberFormat(locale.value, { maximumFractionDigits: 2 }).format(value)
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen && mealPlan" class="meal-consume-backdrop" data-testid="meal-consume-backdrop" @click.self="!processing && emit('cancel')">
      <section class="meal-consume-dialog" role="dialog" aria-modal="true" aria-labelledby="meal-consume-title">
        <header class="meal-consume-header">
          <div class="meal-consume-heading">
            <p class="meal-consume-eyebrow">{{ t('pantry.view.mealConsume.confirmationEyebrow') }}</p>
            <h2 id="meal-consume-title">{{ t('pantry.view.mealConsume.title') }}</h2>
          </div>
          <button type="button" class="meal-consume-close" :aria-label="t('pantry.view.mealPlanForm.close')" :disabled="processing" @click="emit('cancel')"><X :size="19" /></button>
        </header>

        <div class="meal-consume-body">
          <div class="meal-consume-summary">
            <strong>{{ title }}</strong>
            <span><Clock :size="14" /> {{ dateLabel }}</span>
            <span><Users :size="14" /> {{ t('pantry.view.mealConsume.people', { count: mealPlan.persons_count }) }}</span>
          </div>

          <p class="meal-consume-explanation">{{ t('pantry.view.mealConsume.explanation') }}</p>
          <p v-if="loading" class="meal-consume-state" role="status">{{ t('pantry.view.mealConsume.loadingRecipe') }}</p>
          <div v-else-if="error" class="meal-consume-error" role="alert">
            <AlertCircle :size="17" />
            <span>{{ error }}</span>
            <button type="button" @click="emit('retry')">{{ t('pantry.view.mealConsume.retry') }}</button>
          </div>

          <section v-else-if="recipe && scaledIngredients.length" class="meal-consume-ingredients">
            <div class="meal-consume-section-title">
              <h3>{{ t('pantry.view.mealConsume.ingredientsToDeduct') }}</h3>
              <span>{{ scaledIngredients.length }}</span>
            </div>
            <ul data-testid="meal-consume-ingredients">
              <li v-for="ingredient in scaledIngredients" :key="ingredient.id || ingredient.name">
                <span>{{ ingredient.name }}<small v-if="ingredient.is_optional"> · {{ t('pantry.view.recipeCooking.optional') }}</small></span>
                <strong>{{ formatQuantity(ingredient.scaledQuantity) }} {{ ingredient.unit }}</strong>
              </li>
            </ul>
          </section>

          <p v-else class="meal-consume-empty" data-testid="meal-consume-no-ingredients">
            {{ recipe ? t('pantry.view.mealConsume.recipeHasNoIngredients') : t('pantry.view.mealConsume.noRecipeIngredients') }}
          </p>
          <p class="meal-consume-warning">{{ t('pantry.view.mealConsume.warning') }}</p>
        </div>

        <footer class="meal-consume-footer">
          <button type="button" class="meal-consume-cancel" :disabled="processing" @click="emit('cancel')">{{ t('pantry.view.mealPlanForm.cancel') }}</button>
          <button type="button" class="meal-consume-confirm" data-testid="meal-consume-confirm" :disabled="!canConfirm" @click="emit('confirm')">
            <CheckCircle2 :size="16" />
            {{ processing ? t('pantry.view.mealConsume.processing') : t('pantry.view.mealConsume.confirm') }}
          </button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.meal-consume-backdrop{position:fixed;inset:0;z-index:1095;display:flex;align-items:center;justify-content:center;padding:16px;background:rgba(3,8,18,.78);overscroll-behavior:contain}
.meal-consume-dialog{width:min(560px,100%);max-height:min(90dvh,780px);min-height:0;display:flex;flex-direction:column;overflow:hidden;border:1px solid var(--border-card,rgba(255,255,255,.14));border-radius:20px;background:var(--bg-surface,#111827);color:var(--text-main,#f8fafc);box-shadow:0 24px 80px rgba(0,0,0,.45)}
.meal-consume-header{display:flex;align-items:flex-start;justify-content:space-between;gap:12px;padding:17px 19px;border-bottom:1px solid var(--border-card,rgba(255,255,255,.12))}
.meal-consume-heading{min-width:0}.meal-consume-eyebrow{margin:0 0 4px;color:var(--primary,#60a5fa);font-size:.7rem;font-weight:750;letter-spacing:.08em;text-transform:uppercase}.meal-consume-heading h2{margin:0;font-size:1.15rem}
.meal-consume-close{width:40px;height:40px;flex:0 0 40px;border:1px solid var(--border-card,rgba(255,255,255,.14));border-radius:10px;background:transparent;color:inherit;cursor:pointer}
.meal-consume-body{min-height:0;overflow-y:auto;overscroll-behavior:contain;-webkit-overflow-scrolling:touch;display:flex;flex-direction:column;gap:14px;padding:17px 19px}
.meal-consume-summary{display:flex;flex-direction:column;gap:7px;padding:13px;border:1px solid var(--border-card,rgba(255,255,255,.12));border-radius:12px;background:rgba(255,255,255,.035)}
.meal-consume-summary strong{font-size:1rem;overflow-wrap:anywhere}.meal-consume-summary span{display:inline-flex;align-items:center;gap:6px;color:var(--text-muted,#94a3b8);font-size:.82rem}
.meal-consume-explanation,.meal-consume-warning{margin:0;color:var(--text-muted,#94a3b8);font-size:.82rem;line-height:1.45}
.meal-consume-ingredients{display:flex;flex-direction:column;gap:9px}.meal-consume-section-title{display:flex;align-items:center;justify-content:space-between;gap:10px}.meal-consume-section-title h3{margin:0;font-size:.94rem}.meal-consume-section-title span{display:grid;place-items:center;min-width:26px;height:26px;padding:0 6px;border-radius:20px;background:rgba(59,130,246,.13);color:var(--primary,#60a5fa);font-size:.75rem;font-weight:700}
.meal-consume-ingredients ul{list-style:none;padding:0;margin:0;border:1px solid var(--border-card,rgba(255,255,255,.12));border-radius:11px;overflow:hidden}.meal-consume-ingredients li{display:flex;align-items:flex-start;justify-content:space-between;gap:12px;padding:10px 12px;border-bottom:1px solid var(--border-card,rgba(255,255,255,.08));font-size:.85rem}.meal-consume-ingredients li:last-child{border-bottom:0}.meal-consume-ingredients li span{min-width:0;overflow-wrap:anywhere}.meal-consume-ingredients small{color:var(--text-muted,#94a3b8)}.meal-consume-ingredients strong{flex:0 0 auto;font-variant-numeric:tabular-nums;text-align:right}
.meal-consume-state,.meal-consume-empty{margin:0;padding:16px;border:1px dashed var(--border-card,rgba(255,255,255,.15));border-radius:11px;color:var(--text-muted,#94a3b8);font-size:.84rem;line-height:1.45}
.meal-consume-error{display:flex;align-items:flex-start;gap:8px;padding:12px;border:1px solid var(--danger,#ef4444);border-radius:10px;color:var(--danger,#f87171);font-size:.82rem}.meal-consume-error span{flex:1}.meal-consume-error button{border:0;background:transparent;color:var(--primary,#60a5fa);font:inherit;font-weight:700;text-decoration:underline;cursor:pointer}
.meal-consume-footer{display:grid;grid-template-columns:1fr 1.3fr;gap:9px;padding:12px 19px max(12px,env(safe-area-inset-bottom));border-top:1px solid var(--border-card,rgba(255,255,255,.12))}
.meal-consume-cancel,.meal-consume-confirm{display:inline-flex;align-items:center;justify-content:center;gap:7px;min-height:46px;padding:8px 12px;border:1px solid var(--border-card,rgba(255,255,255,.15));border-radius:10px;background:transparent;color:var(--text-main,#f8fafc);font:inherit;font-size:.85rem;font-weight:700;cursor:pointer}.meal-consume-confirm{border-color:transparent;background:var(--primary,#3b82f6);color:#fff}.meal-consume-cancel:disabled,.meal-consume-confirm:disabled{opacity:.5;cursor:not-allowed}
@media(max-width:600px){.meal-consume-backdrop{inset:0 0 calc(66px + env(safe-area-inset-bottom,0px));align-items:flex-end;padding:max(8px,env(safe-area-inset-top,0px)) 0 0;overflow:hidden}.meal-consume-dialog{width:100%;max-height:calc(100dvh - 66px - env(safe-area-inset-top,0px) - env(safe-area-inset-bottom,0px));border-radius:18px 18px 0 0}.meal-consume-header{padding:12px 15px}.meal-consume-body{padding:14px 15px;gap:12px}.meal-consume-footer{padding:10px 15px max(10px,env(safe-area-inset-bottom))}}
</style>
