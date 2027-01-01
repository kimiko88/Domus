<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { X, CalendarDays, Users, Clock, ChefHat, BookOpen } from '@lucide/vue'
import type { MealPlan, Recipe } from '../../api/types'
import { useModalScrollLock } from '../../composables/useModalScrollLock'

interface Props {
  isOpen: boolean
  mealPlan: MealPlan | null
  recipe?: Recipe | null
  loading?: boolean
  error?: string | null
}

const props = defineProps<Props>()
const emit = defineEmits<{ (event: 'close'): void; (event: 'cook'): void; (event: 'edit'): void }>()
const { t, locale } = useI18n()
useModalScrollLock(() => props.isOpen)

const title = computed(() => props.recipe?.title || props.mealPlan?.custom_title || t('pantry.view.mealCalendar.detailsTitle'))
const dateLabel = computed(() => {
  const value = props.mealPlan?.plan_date
  if (!value) return ''
  const date = new Date(value + 'T00:00:00')
  return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString(locale.value, {
    weekday: 'long', day: 'numeric', month: 'long', year: 'numeric'
  })
})
const mealTypeLabel = computed(() => {
  const type = props.mealPlan?.meal_type
  return type ? t('pantry.view.mealCalendar.mealTypes.' + type) : ''
})

const scaledIngredients = computed(() => {
  if (!props.recipe) return []
  const plannedPeople = Math.max(1, props.mealPlan?.persons_count || 1)
  const basePortions = Math.max(1, props.recipe.portions_base || 1)
  const multiplier = plannedPeople / basePortions
  return (props.recipe.ingredients ?? []).map(ingredient => ({
    ...ingredient,
    displayQuantity: Math.round(ingredient.quantity * multiplier * 100) / 100
  }))
})

const instructionSteps = computed(() => {
  const raw = props.recipe?.instructions?.trim()
  if (!raw) return []
  if (raw.startsWith('[') && raw.endsWith(']')) {
    try {
      const parsed: unknown = JSON.parse(raw)
      if (Array.isArray(parsed)) {
        const steps = parsed.flatMap((item) => {
          if (typeof item === 'string') return [item.trim()].filter(Boolean)
          if (!item || typeof item !== 'object') return []
          const record = item as Record<string, unknown>
          const value = typeof record.text === 'string'
            ? record.text
            : typeof record.instruction === 'string' ? record.instruction : ''
          return value.trim() ? [value.trim()] : []
        })
        if (steps.length) return steps
      }
    } catch {
      // Older recipes may store plain text rather than structured steps.
    }
  }
  return raw.split(/\r?\n/).map(line => line.trim().replace(/^\d+[.)-]\s*/, '')).filter(Boolean)
})

const recipeImage = computed(() => {
  const value = props.recipe?.image_url?.trim()
  if (!value) return ''
  if (value.startsWith('/') && !value.startsWith('//')) return value
  try {
    const url = new URL(value)
    return url.protocol === 'https:' || url.protocol === 'http:' ? value : ''
  } catch {
    return ''
  }
})

function formatQuantity(value: number): string {
  return new Intl.NumberFormat(locale.value, { maximumFractionDigits: 2 }).format(value)
}
function onKeyDown(event: KeyboardEvent) {
  if (event.key === 'Escape' && props.isOpen) emit('close')
}
onMounted(() => window.addEventListener('keydown', onKeyDown))
onUnmounted(() => window.removeEventListener('keydown', onKeyDown))
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen && mealPlan" class="meal-detail-backdrop" data-testid="meal-detail-backdrop" @click.self="emit('close')">
      <section class="meal-detail-dialog" role="dialog" aria-modal="true" aria-labelledby="meal-detail-title"
        @keydown.esc.stop.prevent="emit('close')">
        <header class="meal-detail-header">
          <div class="meal-detail-heading">
            <p class="meal-detail-eyebrow">{{ t('pantry.view.mealCalendar.detailsTitle') }}</p>
            <h2 id="meal-detail-title" data-testid="meal-detail-title">{{ title }}</h2>
            <div class="meal-detail-meta">
              <span><CalendarDays :size="15" /> {{ dateLabel }}</span>
              <span>{{ mealTypeLabel }}</span>
              <span><Users :size="15" /> {{ mealPlan.persons_count }} {{ t('pantry.view.mealCalendar.people') }}</span>
            </div>
          </div>
          <button type="button" class="meal-detail-close" :aria-label="t('pantry.view.recipeCooking.close')" @click="emit('close')">
            <X :size="19" />
          </button>
        </header>

        <div class="meal-detail-body" data-modal-scrollable data-testid="meal-detail-scrollable">
          <p v-if="mealPlan.notes" class="meal-detail-notes">{{ mealPlan.notes }}</p>
          <p v-if="loading" class="meal-detail-state" role="status">{{ t('pantry.view.mealCalendar.loadingRecipe') }}</p>
          <p v-if="error" class="meal-detail-error" role="alert">{{ error }}</p>

          <template v-if="recipe">
            <img v-if="recipeImage" :src="recipeImage" :alt="recipe.title" class="meal-detail-image" />
            <p v-if="recipe.description" class="meal-detail-description">{{ recipe.description }}</p>
            <div class="meal-detail-recipe-meta">
              <span v-if="recipe.prep_time_minutes > 0"><Clock :size="14" /> {{ t('pantry.view.recipeCooking.prepTime', { minutes: recipe.prep_time_minutes }) }}</span>
              <span v-if="recipe.cook_time_minutes > 0"><Clock :size="14" /> {{ t('pantry.view.recipeCooking.cookTime', { minutes: recipe.cook_time_minutes }) }}</span>
              <span><Users :size="14" /> {{ t('pantry.view.mealCalendar.scaledForPeople', { count: mealPlan.persons_count }) }}</span>
            </div>

            <section class="meal-detail-section">
              <h3>{{ t('pantry.view.recipeCooking.ingredients') }}</h3>
              <p v-if="!recipe.ingredients?.length" class="meal-detail-muted">{{ t('pantry.view.recipeCooking.noIngredients') }}</p>
              <ul v-else class="meal-detail-ingredients" data-testid="meal-recipe-ingredients">
                <li v-for="ingredient in scaledIngredients" :key="ingredient.id || ingredient.name">
                  <span>{{ ingredient.name }}<small v-if="ingredient.is_optional"> · {{ t('pantry.view.recipeCooking.optional') }}</small></span>
                  <strong>{{ formatQuantity(ingredient.displayQuantity) }} {{ ingredient.unit }}</strong>
                </li>
              </ul>
            </section>

            <section class="meal-detail-section">
              <h3>{{ t('pantry.view.recipeCooking.steps') }}</h3>
              <ol v-if="instructionSteps.length" class="meal-detail-steps" data-testid="meal-recipe-steps">
                <li v-for="(step, index) in instructionSteps" :key="index">{{ step }}</li>
              </ol>
              <p v-else class="meal-detail-muted">{{ t('pantry.view.recipeCooking.noSteps') }}</p>
            </section>

            <section v-if="recipe.personal_notes" class="meal-detail-section">
              <h3>{{ t('pantry.view.recipeCooking.personalNotes') }}</h3>
              <p class="meal-detail-notes">{{ recipe.personal_notes }}</p>
            </section>
          </template>

          <div v-else-if="!loading && !error" class="meal-detail-no-recipe" data-testid="meal-no-recipe">
            <BookOpen :size="26" />
            <p>{{ t('pantry.view.mealCalendar.noRecipeForMeal') }}</p>
          </div>
        </div>

        <footer class="meal-detail-footer">
          <button type="button" class="meal-detail-edit" @click="emit('edit')">
            {{ t('pantry.view.mealCalendar.editMeal') }}
          </button>
          <button v-if="recipe" type="button" class="meal-detail-cook" @click="emit('cook')">
            <ChefHat :size="16" /> {{ t('pantry.view.mealCalendar.startCooking') }}
          </button>
          <button v-else type="button" class="meal-detail-cancel" @click="emit('close')">{{ t('pantry.view.recipeCooking.close') }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.meal-detail-backdrop{position:fixed;inset:0;z-index:1080;display:flex;align-items:center;justify-content:center;padding:16px;background:rgba(3,8,18,.78);overscroll-behavior:contain}
.meal-detail-dialog{width:min(760px,100%);max-height:min(92dvh,900px);min-height:0;display:flex;flex-direction:column;overflow:hidden;border:1px solid var(--border-card,rgba(255,255,255,.14));border-radius:20px;background:var(--bg-surface,#111827);color:var(--text-main,#f8fafc);box-shadow:0 24px 80px rgba(0,0,0,.45)}
.meal-detail-header{display:flex;align-items:flex-start;justify-content:space-between;gap:14px;flex:0 0 auto;padding:19px 21px 15px;border-bottom:1px solid var(--border-card,rgba(255,255,255,.12))}
.meal-detail-heading{min-width:0}.meal-detail-eyebrow{margin:0 0 5px;color:var(--primary,#60a5fa);font-size:.72rem;font-weight:750;letter-spacing:.08em;text-transform:uppercase}
.meal-detail-heading h2{margin:0;font-size:1.25rem;overflow-wrap:anywhere}
.meal-detail-meta{display:flex;flex-wrap:wrap;gap:7px 14px;margin-top:10px;color:var(--text-muted,#94a3b8);font-size:.8rem}
.meal-detail-meta span,.meal-detail-recipe-meta span{display:inline-flex;align-items:center;gap:5px}
.meal-detail-close{width:40px;height:40px;flex:0 0 40px;border:1px solid var(--border-card,rgba(255,255,255,.14));border-radius:10px;background:transparent;color:inherit;cursor:pointer}
.meal-detail-body{min-height:0;flex:1 1 auto;overflow-y:auto;overscroll-behavior:contain;-webkit-overflow-scrolling:touch;display:flex;flex-direction:column;gap:16px;padding:18px 21px}
.meal-detail-image{display:block;width:100%;max-height:260px;object-fit:cover;border-radius:12px}
.meal-detail-description,.meal-detail-notes{margin:0;padding:12px 14px;border:1px solid var(--border-card,rgba(255,255,255,.1));border-radius:11px;background:rgba(255,255,255,.035);color:var(--text-main,#f8fafc);line-height:1.5;white-space:pre-wrap;overflow-wrap:anywhere}
.meal-detail-recipe-meta{display:flex;flex-wrap:wrap;gap:8px 14px;color:var(--text-muted,#94a3b8);font-size:.8rem}
.meal-detail-section{display:flex;flex-direction:column;gap:9px}.meal-detail-section h3{margin:0;font-size:.98rem}
.meal-detail-ingredients,.meal-detail-steps{margin:0;padding:0;border:1px solid var(--border-card,rgba(255,255,255,.12));border-radius:12px;overflow:hidden}
.meal-detail-ingredients{list-style:none}
.meal-detail-ingredients li{display:flex;justify-content:space-between;align-items:flex-start;gap:12px;padding:10px 12px;border-bottom:1px solid var(--border-card,rgba(255,255,255,.08));font-size:.86rem}
.meal-detail-ingredients li:last-child{border-bottom:0}.meal-detail-ingredients li span{min-width:0;overflow-wrap:anywhere}.meal-detail-ingredients small{color:var(--text-muted,#94a3b8)}
.meal-detail-ingredients strong{flex:0 0 auto;font-variant-numeric:tabular-nums;text-align:right}
.meal-detail-steps{padding:10px 14px 10px 34px}.meal-detail-steps li{padding:4px 0 7px 4px;line-height:1.5;overflow-wrap:anywhere}.meal-detail-steps li:last-child{padding-bottom:4px}
.meal-detail-muted,.meal-detail-state,.meal-detail-footer-hint{margin:0;color:var(--text-muted,#94a3b8);font-size:.82rem}
.meal-detail-error{margin:0;color:var(--danger,#f87171);font-size:.86rem}
.meal-detail-no-recipe{display:flex;flex-direction:column;align-items:center;gap:9px;padding:28px 18px;border:1px dashed var(--border-card,rgba(255,255,255,.15));border-radius:13px;color:var(--text-muted,#94a3b8);text-align:center}
.meal-detail-no-recipe p{margin:0;max-width:420px;line-height:1.5}
.meal-detail-footer{display:flex;align-items:center;justify-content:space-between;gap:12px;flex:0 0 auto;padding:12px 21px max(12px,env(safe-area-inset-bottom));border-top:1px solid var(--border-card,rgba(255,255,255,.12))}
.meal-detail-cook,.meal-detail-cancel,.meal-detail-edit{min-height:44px;display:inline-flex;align-items:center;justify-content:center;gap:7px;padding:8px 15px;border:1px solid transparent;border-radius:10px;background:var(--primary,#3b82f6);color:#fff;font:inherit;font-size:.86rem;font-weight:700;cursor:pointer}
.meal-detail-edit{border-color:var(--border-card,rgba(255,255,255,.16));background:transparent;color:var(--text-main,#f8fafc)}
.meal-detail-cancel{margin-left:auto}
@media(max-width:768px){
.meal-detail-backdrop{inset:0;align-items:flex-end;padding:env(safe-area-inset-top,0px) 0 calc(66px + env(safe-area-inset-bottom,0px));overflow:hidden;touch-action:pan-y}
.meal-detail-dialog{width:100%;height:calc(100dvh - 66px - env(safe-area-inset-top,0px) - env(safe-area-inset-bottom,0px));max-height:none;min-height:0;border-radius:18px 18px 0 0}
.meal-detail-header{padding:13px 15px 11px}
.meal-detail-heading h2{font-size:1.08rem}
.meal-detail-body{flex:1 1 0%;min-height:0;max-height:100%;overflow-y:scroll;overscroll-behavior-y:contain;-webkit-overflow-scrolling:touch;touch-action:pan-y;padding:14px 15px;gap:13px}
.meal-detail-footer{display:grid;grid-template-columns:1fr 1fr;gap:9px;padding:10px 15px max(10px,env(safe-area-inset-bottom))}
.meal-detail-footer-hint{display:none}
.meal-detail-cook,.meal-detail-cancel,.meal-detail-edit{width:100%;padding:8px 9px;font-size:.8rem}
}
</style>
