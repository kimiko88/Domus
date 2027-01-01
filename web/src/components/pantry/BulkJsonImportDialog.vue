<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { useModalScrollLock } from '../../composables/useModalScrollLock'

interface Props {
  isOpen: boolean
  titleId: string
  title: string
  description: string
  versionLabel: string
  closeLabel: string
  cancelLabel: string
  confirmLabel: string
  confirmDisabled: boolean
  validateLabel?: string
  validateDisabled?: boolean
  hasErrors?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  validateLabel: '',
  validateDisabled: true,
  hasErrors: false
})
const emit = defineEmits<{
  (event: 'close'): void
  (event: 'validate'): void
  (event: 'confirm'): void
}>()

useModalScrollLock(() => props.isOpen)

const dialog = ref<HTMLElement | null>(null)
const scrollBody = ref<HTMLDivElement | null>(null)
const errorsPanel = ref<HTMLDivElement | null>(null)
const focusableSelector = [
  'button:not([disabled])',
  'a[href]',
  'input:not([disabled]):not([type="hidden"])',
  'textarea:not([disabled])',
  'select:not([disabled])',
  '[tabindex]:not([tabindex="-1"])'
].join(', ')

watch(
  () => props.isOpen,
  async (open) => {
    if (!open) return
    await nextTick()
    dialog.value?.querySelector<HTMLElement>('.bulk-json-import-close')?.focus({ preventScroll: true })
  },
  { flush: 'post' }
)

watch(
  () => ({ isOpen: props.isOpen, hasErrors: props.hasErrors }),
  async ({ isOpen, hasErrors }) => {
    if (!isOpen || !hasErrors) return
    await nextTick()
    if (scrollBody.value) scrollBody.value.scrollTop = 0
    errorsPanel.value?.focus({ preventScroll: true })
  },
  { flush: 'post' }
)

function trapFocus(event: KeyboardEvent) {
  if (event.key !== 'Tab' || !dialog.value) return
  const candidates = Array.from(dialog.value.querySelectorAll<HTMLElement>(focusableSelector))
    .filter(element => element.getClientRects().length > 0)
  if (candidates.length === 0) {
    event.preventDefault()
    dialog.value.focus()
    return
  }
  const first = candidates[0]
  const last = candidates[candidates.length - 1]
  if (event.shiftKey && document.activeElement === first) {
    event.preventDefault()
    last.focus()
  } else if (!event.shiftKey && document.activeElement === last) {
    event.preventDefault()
    first.focus()
  }
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  event.preventDefault()
  event.stopPropagation()
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="isOpen" class="bulk-json-import-backdrop" @click.self="emit('close')">
      <section
        ref="dialog"
        class="bulk-json-import-dialog"
        role="dialog"
        aria-modal="true"
        :aria-labelledby="titleId"
        tabindex="-1"
        data-testid="bulk-json-import-dialog"
        @keydown="handleKeydown"
        @keydown.tab="trapFocus"
      >
        <header class="bulk-json-import-header">
          <div class="bulk-json-import-heading">
            <p class="bulk-json-import-eyebrow">{{ versionLabel }}</p>
            <h2 :id="titleId">{{ title }}</h2>
            <p>{{ description }}</p>
            <slot name="header-extra" />
          </div>
          <button type="button" class="bulk-json-import-close" data-testid="bulk-json-import-close" :aria-label="closeLabel" @click="emit('close')">×</button>
        </header>

        <div ref="scrollBody" class="bulk-json-import-body" data-testid="bulk-json-import-body" data-modal-scrollable>
          <div
            v-if="hasErrors"
            ref="errorsPanel"
            class="bulk-json-import-errors"
            role="alert"
            aria-live="assertive"
            tabindex="-1"
            data-testid="bulk-json-import-errors"
          >
            <slot name="errors" />
          </div>
          <slot name="tools" />
          <slot />
          <slot name="preview" />
        </div>

        <footer class="bulk-json-import-footer" :class="{ 'has-validate': !!validateLabel }">
          <button type="button" class="bulk-json-import-cancel" @click="emit('close')">{{ cancelLabel }}</button>
          <button
            v-if="validateLabel"
            type="button"
            class="bulk-json-import-validate"
            data-testid="bulk-json-import-validate"
            :disabled="validateDisabled"
            @click="emit('validate')"
          >{{ validateLabel }}</button>
          <button
            type="button"
            class="bulk-json-import-confirm"
            data-testid="bulk-json-import-confirm"
            :disabled="confirmDisabled"
            @click="emit('confirm')"
          >{{ confirmLabel }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.bulk-json-import-backdrop {
  position: fixed;
  inset: 0;
  z-index: 1200;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: max(14px, env(safe-area-inset-top, 0px)) 14px max(14px, env(safe-area-inset-bottom, 0px));
  background: rgba(5, 10, 20, .78);
  overscroll-behavior: contain;
}
.bulk-json-import-dialog {
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  width: min(760px, 100%);
  height: min(92dvh, 900px);
  max-height: min(92dvh, 900px);
  min-height: 0;
  overflow: hidden;
  border: 1px solid var(--border-card, rgba(255,255,255,.14));
  border-radius: 18px;
  background: var(--bg-surface, #111827);
  color: var(--text-main, #f8fafc);
  box-shadow: 0 24px 80px rgba(0,0,0,.4);
}
.bulk-json-import-header {
  display: flex;
  flex: 0 0 auto;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  padding: 20px 22px 14px;
  border-bottom: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.bulk-json-import-heading { min-width: 0; }
:deep(.bulk-json-import-allowed) { margin-top: 6px; color: var(--text-muted, #94a3b8); font-size: .77rem; }
.bulk-json-import-header h2 { margin: 0; font-size: 1.2rem; }
.bulk-json-import-header p { margin: 6px 0 0; color: var(--text-muted, #94a3b8); font-size: .88rem; line-height: 1.45; }
.bulk-json-import-eyebrow { font-size: .72rem !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; }
.bulk-json-import-close {
  width: 44px; height: 44px; flex: 0 0 44px;
  border: 1px solid var(--border-card, rgba(255,255,255,.15));
  border-radius: 10px; background: transparent; color: inherit; font-size: 24px; cursor: pointer;
}
.bulk-json-import-body {
  box-sizing: border-box; flex: 1 1 0; min-height: 0; padding: 18px 22px;
  overflow-x: hidden; overflow-y: auto; overscroll-behavior: contain; -webkit-overflow-scrolling: touch;
}
:deep(.bulk-json-import-tools) { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; }
:deep(.bulk-json-import-file) {
  display: inline-flex; align-items: center; justify-content: center; min-height: 44px;
  padding: 0 14px; border-radius: 10px; background: var(--primary, #3b82f6); color: #fff; font-weight: 650; cursor: pointer;
}
:deep(.bulk-json-import-file input) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0,0,0,0); }
:deep(.bulk-json-import-template) { display: inline-flex; align-items: center; min-height: 44px; color: var(--primary, #60a5fa); font-size: .88rem; text-decoration: underline; text-underline-offset: 3px; }
:deep(.bulk-json-import-label) { display: block; margin-bottom: 7px; color: var(--text-muted, #cbd5e1); font-size: .85rem; font-weight: 650; }
:deep(.bulk-json-import-textarea) {
  box-sizing: border-box; display: block; width: 100%; min-height: 190px; resize: vertical; padding: 12px;
  border: 1px solid var(--border-card, rgba(255,255,255,.16)); border-radius: 10px;
  background: var(--bg-surface-hover, rgba(255,255,255,.05)); color: var(--text-main, #f8fafc);
  font: 12px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
:deep(.bulk-json-import-textarea:focus-visible) { outline: 2px solid var(--primary, #3b82f6); outline-offset: 2px; }
:deep(.bulk-json-import-hint), :deep(.bulk-json-import-checking) { margin: 8px 0 0; color: var(--text-muted, #94a3b8); font-size: .8rem; }
:deep(.bulk-json-import-checking) { color: var(--primary, #60a5fa); }
.bulk-json-import-errors, :deep(.bulk-json-import-valid) { margin-top: 12px; padding: 11px 13px; border-radius: 10px; font-size: .82rem; }
.bulk-json-import-errors {
  border: 1px solid rgba(239,68,68,.4);
  background: color-mix(in srgb, var(--bg-surface, #111827) 94%, #ef4444 6%);
  overflow-wrap: anywhere; scroll-margin-top: 8px;
}
.bulk-json-import-errors:focus { outline: 2px solid rgba(239,68,68,.55); outline-offset: 2px; }
:deep(.bulk-json-import-errors ul) { margin: 7px 0 0; padding-left: 20px; }
:deep(.bulk-json-import-errors li) { margin: 3px 0; overflow-wrap: anywhere; }
:deep(.bulk-json-import-errors p) { margin: 7px 0 0; }
:deep(.bulk-json-import-valid) { border: 1px solid rgba(16,185,129,.35); background: rgba(16,185,129,.09); }
:deep(.bulk-json-import-preview) { display: grid; gap: 7px; margin-top: 14px; }
:deep(.bulk-json-import-preview h3) { margin: 0 0 2px; font-size: .95rem; }
:deep(.bulk-json-import-preview-card) { display: grid; gap: 3px; padding: 10px 12px; border: 1px solid var(--border-card, rgba(255,255,255,.12)); border-radius: 9px; }
:deep(.bulk-json-import-preview-card strong) { font-size: .88rem; }
:deep(.bulk-json-import-preview-card span), :deep(.bulk-json-import-preview-card pre) { margin: 0; color: var(--text-muted, #94a3b8); font-size: .76rem; overflow-wrap: anywhere; }
:deep(.bulk-json-import-preview-card pre) { font: 11px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace; white-space: pre-wrap; }
.bulk-json-import-footer {
  display: flex; flex: 0 0 auto; justify-content: flex-end; flex-wrap: wrap; gap: 10px;
  padding: 14px 22px; border-top: 1px solid var(--border-card, rgba(255,255,255,.12));
}
.bulk-json-import-footer button {
  min-height: 44px; padding: 0 16px; border-radius: 10px; font: inherit; font-size: .88rem; font-weight: 650; cursor: pointer;
}
.bulk-json-import-cancel { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: transparent; color: inherit; }
.bulk-json-import-validate { border: 1px solid var(--border-card, rgba(255,255,255,.16)); background: var(--bg-surface-hover, rgba(255,255,255,.08)); color: inherit; }
.bulk-json-import-confirm { border: 1px solid var(--primary, #3b82f6); background: var(--primary, #3b82f6); color: #fff; }
.bulk-json-import-footer button:disabled { opacity: .45; cursor: not-allowed; }
@media (max-width: 560px) {
  .bulk-json-import-backdrop {
    align-items: flex-end; overflow: hidden;
    padding: max(8px, env(safe-area-inset-top, 0px)) 0 max(8px, env(safe-area-inset-bottom, 0px));
  }
  .bulk-json-import-dialog {
    width: 100%;
    height: calc(100dvh - max(8px, env(safe-area-inset-top, 0px)) - max(8px, env(safe-area-inset-bottom, 0px)));
    max-height: none; border-radius: 18px 18px 0 0;
  }
  .bulk-json-import-header, .bulk-json-import-body, .bulk-json-import-footer { padding-left: 16px; padding-right: 16px; }
  .bulk-json-import-footer { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .bulk-json-import-footer.has-validate { grid-template-columns: minmax(0, 1fr) minmax(0, 1.35fr); }
  .bulk-json-import-footer.has-validate .bulk-json-import-cancel { grid-column: 1 / -1; }
  .bulk-json-import-footer button { width: 100%; min-width: 0; }
  :deep(.bulk-json-import-textarea) { min-height: 160px; }
}
</style>