<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Activity, AlertTriangle, RefreshCw, ShieldCheck, Sparkles } from '@lucide/vue'
import { apiClient } from '../api/client'

interface IntelligenceInsight {
  id: string
  kind: string
  severity: string
  confidence: number
  context_key?: string
  related_event_ids: string[]
  related_event_types: string[]
  first_seen_at: string
  detected_at: string
  expires_at: string
  action_taken: boolean
  explanation: string
}

const { t, locale } = useI18n()
const insights = ref<IntelligenceInsight[]>([])
const loading = ref(false)
const loadError = ref(false)
const lastUpdated = ref<string | null>(null)

async function refresh() {
  loading.value = true
  loadError.value = false
  try {
    const response = await apiClient.get<{ insights: IntelligenceInsight[]; total: number }>('/api/v1/intelligence/insights', { limit: '100' })
    insights.value = response?.insights ?? []
    lastUpdated.value = new Date().toISOString()
  } catch {
    loadError.value = true
  } finally {
    loading.value = false
  }
}

function formatDate(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString(locale.value, { dateStyle: 'medium', timeStyle: 'short' })
}

function severityLabel(value: string) {
  const key = value === 'critical' ? 'critical' : value === 'warning' ? 'warning' : 'info'
  return t(`intelligence.severity.${key}`)
}

onMounted(refresh)
</script>

<template>
  <main id="main-content" class="intelligence-view">
    <header class="view-header">
      <div class="header-content">
        <h1>{{ t('intelligence.title') }}</h1>
        <p class="subtitle">{{ t('intelligence.subtitle') }}</p>
      </div>
      <button class="refresh-button" type="button" :disabled="loading" @click="refresh">
        <RefreshCw :size="16" :class="{ 'is-spinning': loading }" />
        {{ loading ? t('intelligence.refreshing') : t('intelligence.refresh') }}
      </button>
    </header>

    <div class="intelligence-notice">
      <ShieldCheck :size="18" />
      <p>{{ t('intelligence.readOnlyNotice') }}</p>
    </div>

    <section class="insights-list" aria-live="polite">
      <div v-if="loading && insights.length === 0" class="insights-empty">
        <RefreshCw :size="22" class="is-spinning" />
        <p>{{ t('intelligence.loading') }}</p>
      </div>
      <div v-else-if="loadError" class="insights-empty error">
        <AlertTriangle :size="22" />
        <h2>{{ t('intelligence.loadFailed') }}</h2>
        <button class="refresh-button" type="button" @click="refresh">{{ t('intelligence.retry') }}</button>
      </div>
      <div v-else-if="insights.length === 0" class="insights-empty">
        <Sparkles :size="28" />
        <h2>{{ t('intelligence.emptyTitle') }}</h2>
        <p>{{ t('intelligence.emptyDescription') }}</p>
      </div>
      <article v-for="insight in insights" v-else :key="insight.id" class="insight-card">
        <div class="insight-marker" :class="insight.severity">
          <AlertTriangle v-if="insight.severity === 'critical' || insight.severity === 'warning'" :size="18" />
          <Activity v-else :size="18" />
        </div>
        <div class="insight-content">
          <div class="insight-title-row">
            <h2>{{ t(`intelligence.kinds.${insight.kind}`, insight.kind.replaceAll('_', ' ')) }}</h2>
            <span class="severity-pill" :class="insight.severity">{{ severityLabel(insight.severity) }}</span>
          </div>
          <p class="insight-explanation">{{ insight.explanation }}</p>
          <div class="insight-meta">
            <span>{{ t('intelligence.confidence') }}: {{ Math.round(insight.confidence * 100) }}%</span>
            <span>{{ formatDate(insight.detected_at) }}</span>
            <span>{{ t('intelligence.events') }}: {{ insight.related_event_types.join(' · ') }}</span>
          </div>
          <small v-if="insight.context_key" class="context-key">{{ t('intelligence.context') }}: {{ insight.context_key }}</small>
          <small class="no-action">{{ t('intelligence.noActionTaken') }}</small>
        </div>
      </article>
    </section>
    <p v-if="lastUpdated" class="last-updated">{{ t('intelligence.lastUpdated') }}: {{ formatDate(lastUpdated) }}</p>
  </main>
</template>

<style scoped>
.intelligence-view { width: 100%; max-width: 1100px; margin: 0 auto; padding: 18px; }
.view-header { display:flex; justify-content:space-between; align-items:flex-start; gap:16px; margin-bottom:18px; }
.header-content h1 { margin:0; color:var(--text-main); font-size:clamp(22px,3vw,30px); }
.subtitle { margin:6px 0 0; color:var(--text-muted); font-size:13px; }
.refresh-button { display:inline-flex; align-items:center; justify-content:center; gap:8px; min-height:38px; padding:8px 12px; border:1px solid var(--border-card); border-radius:var(--radius-md); background:var(--bg-surface-hover); color:var(--text-main); cursor:pointer; font-size:12px; font-weight:650; }
.refresh-button:disabled { opacity:.55; cursor:wait; }
.intelligence-notice { display:flex; align-items:flex-start; gap:10px; padding:12px 14px; border-radius:var(--radius-md); background:var(--bg-surface-hover); color:var(--text-muted); font-size:12px; margin-bottom:16px; }
.intelligence-notice p { margin:0; line-height:1.55; }
.insights-list { display:grid; gap:12px; }
.insight-card { display:flex; gap:13px; padding:15px; border:1px solid var(--border-card); border-radius:var(--radius-lg); background:var(--bg-card); }
.insight-marker { width:36px; height:36px; flex:0 0 36px; display:grid; place-items:center; border-radius:10px; background:var(--bg-surface-hover); color:var(--text-muted); }
.insight-marker.warning { color:var(--color-warning,#d97706); }
.insight-marker.critical { color:var(--color-danger,#dc2626); }
.insight-content { min-width:0; flex:1; }
.insight-title-row { display:flex; justify-content:space-between; align-items:flex-start; gap:12px; }
.insight-title-row h2 { margin:0; font-size:14px; color:var(--text-main); text-transform:capitalize; }
.severity-pill { border-radius:999px; padding:3px 8px; background:var(--bg-surface-hover); color:var(--text-muted); font-size:10px; white-space:nowrap; }
.severity-pill.warning { color:var(--color-warning,#d97706); }
.severity-pill.critical { color:var(--color-danger,#dc2626); }
.insight-explanation { margin:8px 0; color:var(--text-secondary); font-size:12px; line-height:1.6; }
.insight-meta { display:flex; flex-wrap:wrap; gap:8px 16px; color:var(--text-muted); font-size:10px; }
.context-key,.no-action { display:block; margin-top:7px; color:var(--text-muted); font-size:10px; }
.no-action { color:var(--color-success,#15803d); }
.insights-empty { display:flex; align-items:center; flex-direction:column; gap:8px; padding:46px 18px; border:1px dashed var(--border-card); border-radius:var(--radius-lg); color:var(--text-muted); text-align:center; }
.insights-empty h2 { margin:0; color:var(--text-main); font-size:15px; }
.insights-empty p { max-width:520px; margin:0; font-size:12px; line-height:1.6; }
.insights-empty.error { color:var(--color-danger,#dc2626); }
.last-updated { margin-top:12px; text-align:right; color:var(--text-muted); font-size:10px; }
.is-spinning { animation:intelligence-spin 1s linear infinite; }
@keyframes intelligence-spin { to { transform:rotate(360deg); } }
@media (max-width:620px) { .intelligence-view { padding:12px; } .view-header { flex-direction:column; } .insight-meta { flex-direction:column; gap:4px; } }
</style>
