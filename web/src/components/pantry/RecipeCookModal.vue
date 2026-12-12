<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { X, Clock, Users, RotateCcw, CheckCircle2 } from '@lucide/vue'
import type { Recipe } from '../../api/types'
import { useModalScrollLock } from '../../composables/useModalScrollLock'

interface Props {
  isOpen: boolean
  recipe?: Recipe | null
}

interface CookingStep {
  step: number
  text: string
  time_minutes: number
}

const props = defineProps<Props>()
const emit = defineEmits<{ (event: 'close'): void }>()
const { t } = useI18n()
useModalScrollLock(() => props.isOpen)

const portions = ref(2)
const completedSteps = ref<number[]>([])

function parseRecipeCookingSteps(instructions?: string): CookingStep[] {
  if (!instructions?.trim()) return []
  const trimmed = instructions.trim()
  if (trimmed.startsWith('[') && trimmed.endsWith(']')) {
    try {
      const parsed: unknown = JSON.parse(trimmed)
      if (Array.isArray(parsed)) {
        return parsed.flatMap((item, index) => {
          if (!item || typeof item !== 'object') return []
          const record = item as Record<string, unknown>
          const text = typeof record.text === 'string'
            ? record.text.trim()
            : typeof record.instruction === 'string' ? record.instruction.trim() : ''
          if (!text) return []
          const rawTime = Number(record.time_minutes ?? record.time ?? record.duration ?? 0)
          return [{ step: index + 1, text, time_minutes: Number.isFinite(rawTime) ? Math.max(0, rawTime) : 0 }]
        })
      }
    } catch {
      // Older recipes may contain plain text; fall through to line parsing.
    }
  }
  return trimmed.split(/\\r?\\n/).map(line => line.trim()).filter(Boolean).map((text, index) => ({
    step: index + 1,
    text: text.replace(/^\\d+[.)-]\\s*/, ''),
    time_minutes: 0
  }))
}

const steps = computed(() => parseRecipeCookingSteps(props.recipe?.instructions))
const completedCount = computed(() => completedSteps.value.length)
const progress = computed(() => steps.value.length > 0 ? Math.round(completedCount.value / steps.value.length * 100) : 0)
const scaledIngredients = computed(() => {
  const recipe = props.recipe
  if (!recipe) return []
  const base = Math.max(1, recipe.portions_base || 1)
  const multiplier = Math.max(1, portions.value) / base
  return (recipe.ingredients ?? []).map(ingredient => ({
    ...ingredient,
    scaledQuantity: Math.round(ingredient.quantity * multiplier * 100) / 100
  }))
})
const totalStepMinutes = computed(() => steps.value.reduce((sum, step) => sum + step.time_minutes, 0))

function initializeCooking() {
  portions.value = Math.max(1, props.recipe?.portions_base || 2)
  completedSteps.value = []
}

watch(() => [props.isOpen, props.recipe?.id] as const, ([open]) => {
  if (open) initializeCooking()
})

function handleStepChange(step: number, event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  completedSteps.value = checked
    ? [...new Set([...completedSteps.value, step])]
    : completedSteps.value.filter(item => item !== step)
}

function resetSteps() {
  completedSteps.value = []
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen && recipe" class="recipe-cook-backdrop" @click.self="emit('close')">
      <section class="recipe-cook-dialog" role="dialog" aria-modal="true" aria-labelledby="recipe-cook-title">
        <header class="recipe-cook-header">
          <div class="recipe-cook-title-group">
            <p class="recipe-cook-eyebrow">{{ t('pantry.view.recipeCooking.mode') }}</p>
            <h2 id="recipe-cook-title">{{ recipe.title }}</h2>
            <div class="recipe-cook-meta">
              <span v-if="recipe.prep_time_minutes"><Clock :size="14" /> {{ t('pantry.view.recipeCooking.prepTime', { minutes: recipe.prep_time_minutes }) }}</span>
              <span v-if="recipe.cook_time_minutes"><Clock :size="14" /> {{ t('pantry.view.recipeCooking.cookTime', { minutes: recipe.cook_time_minutes }) }}</span>
              <span><Users :size="14" /> {{ portions }} {{ t('pantry.view.recipeCooking.portions') }}</span>
            </div>
          </div>
          <button type="button" class="recipe-cook-close" :aria-label="t('pantry.view.recipeCooking.close')" @click="emit('close')"><X :size="20" /></button>
        </header>

        <div class="recipe-cook-body" data-modal-scrollable>
          <div class="recipe-cook-progress" role="status" aria-live="polite">
            <div class="recipe-cook-progress-top">
              <strong>{{ t('pantry.view.recipeCooking.progress') }}</strong>
              <span>{{ completedCount }}/{{ steps.length }} · {{ progress }}%</span>
            </div>
            <div class="recipe-cook-progress-track"><span :style="{ width: progress + '%' }"></span></div>
          </div>

          <section class="recipe-cook-section recipe-cook-portions">
            <label for="recipe-cook-portions">{{ t('pantry.view.recipeCooking.adjustPortions') }}</label>
            <input id="recipe-cook-portions" v-model.number="portions" type="number" min="1" max="100" inputmode="numeric" />
          </section>

          <section v-if="recipe.appliances?.length" class="recipe-cook-section">
            <h3>{{ t('pantry.view.recipeCooking.appliances') }}</h3>
            <ul class="recipe-cook-chip-list"><li v-for="item in recipe.appliances" :key="item">{{ item }}</li></ul>
          </section>
          <section v-if="recipe.equipment?.length" class="recipe-cook-section">
            <h3>{{ t('pantry.view.recipeCooking.equipment') }}</h3>
            <ul class="recipe-cook-chip-list"><li v-for="item in recipe.equipment" :key="item">{{ item }}</li></ul>
          </section>

          <section class="recipe-cook-section">
            <h3>{{ t('pantry.view.recipeCooking.ingredients') }}</h3>
            <ul class="recipe-cook-ingredients">
              <li v-for="(ingredient, index) in scaledIngredients" :key="ingredient.id || ingredient.name + index">
                <span>{{ ingredient.name }}<small v-if="ingredient.is_optional"> · {{ t('pantry.view.recipeCooking.optional') }}</small></span>
                <strong>{{ ingredient.scaledQuantity }} {{ ingredient.unit }}</strong>
              </li>
            </ul>
          </section>

          <section class="recipe-cook-section">
            <div class="recipe-cook-section-heading">
              <h3>{{ t('pantry.view.recipeCooking.steps') }}</h3>
              <button v-if="completedCount" type="button" class="recipe-cook-reset" @click="resetSteps"><RotateCcw :size="14" /> {{ t('pantry.view.recipeCooking.reset') }}</button>
            </div>
            <p v-if="steps.length === 0" class="recipe-cook-empty">{{ t('pantry.view.recipeCooking.noSteps') }}</p>
            <label v-for="step in steps" :key="step.step" :class="['recipe-cook-step', { completed: completedSteps.includes(step.step) }]">
              <input type="checkbox" :checked="completedSteps.includes(step.step)" @change="handleStepChange(step.step, $event)" />
              <span class="recipe-cook-step-number">{{ step.step }}</span>
              <span class="recipe-cook-step-content">
                <span class="recipe-cook-step-text">{{ step.text }}</span>
                <small v-if="step.time_minutes"><Clock :size="12" /> {{ t('pantry.view.recipeCooking.stepTime', { minutes: step.time_minutes }) }}</small>
              </span>
              <CheckCircle2 v-if="completedSteps.includes(step.step)" :size="19" class="recipe-cook-step-done" />
            </label>
            <p v-if="steps.length && progress === 100" class="recipe-cook-finished" role="status">{{ t('pantry.view.recipeCooking.allDone') }}</p>
          </section>
        </div>

        <footer class="recipe-cook-footer">
          <span v-if="totalStepMinutes > 0">{{ t('pantry.view.recipeCooking.stepTimeTotal', { minutes: totalStepMinutes }) }}</span>
          <button type="button" class="recipe-cook-close-action" @click="emit('close')">{{ t('pantry.view.recipeCooking.close') }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.recipe-cook-backdrop {
  position: fixed; inset: 0; z-index: 1090; display: flex; align-items: center; justify-content: center;
  padding: 16px; background: rgba(3, 8, 18, .78); overscroll-behavior: contain;
}
.recipe-cook-dialog {
  width: min(760px, 100%); max-height: min(92dvh, 960px); min-height: 0; display: flex; flex-direction: column;
  overflow: hidden; border: 1px solid var(--border-card, rgba(255,255,255,.14)); border-radius: 20px;
  background: var(--bg-surface, #111827); color: var(--text-main, #f8fafc); box-shadow: 0 24px 80px rgba(0,0,0,.45);
}
.recipe-cook-header { display:flex; align-items:flex-start; justify-content:space-between; gap:14px; padding:20px 22px 16px; border-bottom:1px solid var(--border-card,rgba(255,255,255,.12)); flex:0 0 auto; }
.recipe-cook-title-group { min-width:0; }
.recipe-cook-eyebrow { margin:0 0 5px; color:var(--primary,#60a5fa); font-size:.72rem; font-weight:750; letter-spacing:.08em; text-transform:uppercase; }
.recipe-cook-header h2 { margin:0; font-size:1.35rem; overflow-wrap:anywhere; }
.recipe-cook-meta { display:flex; flex-wrap:wrap; gap:10px 16px; margin-top:10px; color:var(--text-muted,#94a3b8); font-size:.82rem; }
.recipe-cook-meta span { display:inline-flex; align-items:center; gap:5px; }
.recipe-cook-close { width:42px; height:42px; flex:0 0 42px; border:1px solid var(--border-card,rgba(255,255,255,.14)); border-radius:11px; background:transparent; color:inherit; cursor:pointer; }
.recipe-cook-body { min-height:0; flex:1 1 auto; overflow-y:auto; overscroll-behavior:contain; -webkit-overflow-scrolling:touch; padding:18px 22px; display:flex; flex-direction:column; gap:16px; }
.recipe-cook-progress { padding:13px 15px; border:1px solid var(--border-card,rgba(255,255,255,.12)); border-radius:13px; }
.recipe-cook-progress-top { display:flex; justify-content:space-between; gap:12px; font-size:.86rem; }
.recipe-cook-progress-top span { color:var(--text-muted,#94a3b8); font-variant-numeric:tabular-nums; }
.recipe-cook-progress-track { height:8px; margin-top:10px; overflow:hidden; border-radius:10px; background:rgba(148,163,184,.18); }
.recipe-cook-progress-track span { display:block; height:100%; border-radius:inherit; background:var(--success,#10b981); transition:width .2s ease; }
.recipe-cook-section { display:flex; flex-direction:column; gap:9px; }
.recipe-cook-section h3 { margin:0; font-size:.98rem; }
.recipe-cook-portions { flex-direction:row; align-items:center; justify-content:space-between; }
.recipe-cook-portions label { font-weight:650; font-size:.9rem; }
.recipe-cook-portions input { width:88px; min-height:42px; padding:5px 10px; border:1px solid var(--border-card,rgba(255,255,255,.16)); border-radius:9px; background:rgba(255,255,255,.04); color:inherit; font:inherit; }
.recipe-cook-chip-list { display:flex; flex-wrap:wrap; gap:7px; padding:0; margin:0; list-style:none; }
.recipe-cook-chip-list li { padding:7px 10px; border-radius:9px; background:rgba(59,130,246,.11); border:1px solid rgba(59,130,246,.22); font-size:.83rem; }
.recipe-cook-ingredients { display:grid; gap:0; padding:0; margin:0; list-style:none; border:1px solid var(--border-card,rgba(255,255,255,.12)); border-radius:12px; overflow:hidden; }
.recipe-cook-ingredients li { display:flex; align-items:center; justify-content:space-between; gap:12px; padding:10px 13px; border-bottom:1px solid var(--border-card,rgba(255,255,255,.08)); font-size:.86rem; }
.recipe-cook-ingredients li:last-child { border-bottom:0; }
.recipe-cook-ingredients small { color:var(--text-muted,#94a3b8); }
.recipe-cook-ingredients strong { flex:0 0 auto; font-variant-numeric:tabular-nums; }
.recipe-cook-section-heading { display:flex; align-items:center; justify-content:space-between; gap:12px; }
.recipe-cook-reset { display:inline-flex; align-items:center; gap:6px; min-height:36px; border:0; background:transparent; color:var(--primary,#60a5fa); cursor:pointer; font:inherit; font-size:.8rem; }
.recipe-cook-empty { margin:0; color:var(--text-muted,#94a3b8); font-size:.86rem; }
.recipe-cook-step { display:flex; align-items:flex-start; gap:11px; min-height:64px; padding:12px; border:1px solid var(--border-card,rgba(255,255,255,.12)); border-radius:12px; cursor:pointer; transition:background .15s,border-color .15s; }
.recipe-cook-step input { width:20px; height:20px; flex:0 0 20px; margin:2px 0 0; accent-color:var(--success,#10b981); }
.recipe-cook-step-number { display:grid; place-items:center; width:27px; height:27px; flex:0 0 27px; border-radius:9px; background:rgba(59,130,246,.16); color:var(--primary,#60a5fa); font-size:.82rem; font-weight:750; }
.recipe-cook-step-content { display:flex; flex:1; min-width:0; flex-direction:column; gap:6px; font-size:.9rem; line-height:1.45; }
.recipe-cook-step-content small { display:inline-flex; align-items:center; gap:4px; color:var(--text-muted,#94a3b8); font-size:.77rem; }
.recipe-cook-step.completed { border-color:rgba(16,185,129,.35); background:rgba(16,185,129,.07); }
.recipe-cook-step.completed .recipe-cook-step-text { color:var(--text-muted,#94a3b8); text-decoration:line-through; }
.recipe-cook-step-done { flex:0 0 auto; color:var(--success,#10b981); }
.recipe-cook-finished { margin:0; color:var(--success,#10b981); font-weight:650; font-size:.9rem; }
.recipe-cook-footer { display:flex; align-items:center; justify-content:space-between; gap:12px; padding:13px 22px max(13px,env(safe-area-inset-bottom)); border-top:1px solid var(--border-card,rgba(255,255,255,.12)); color:var(--text-muted,#94a3b8); font-size:.82rem; flex:0 0 auto; }
.recipe-cook-close-action { min-height:44px; padding:0 18px; border:0; border-radius:10px; background:var(--primary,#3b82f6); color:#fff; font:inherit; font-weight:700; cursor:pointer; }
@media (max-width:768px) {
  .recipe-cook-backdrop { inset:0 0 calc(66px + env(safe-area-inset-bottom,0px)); z-index:1090; align-items:flex-end; padding:max(8px,env(safe-area-inset-top,0px)) 0 0; overflow:hidden; }
  .recipe-cook-dialog { width:100%; max-height:calc(100dvh - 66px - env(safe-area-inset-top,0px) - env(safe-area-inset-bottom,0px)); border-radius:18px 18px 0 0; }
  .recipe-cook-header { padding:13px 15px 11px; }
  .recipe-cook-header h2 { font-size:1.08rem; }
  .recipe-cook-body { padding:14px 15px; gap:13px; }
  .recipe-cook-footer { padding:10px 15px; }
}
</style>
