<template>
  <div
    class="modal-backdrop"
    role="dialog"
    aria-modal="true"
    aria-labelledby="modal-2fa-title"
    @keydown.esc="close"
  >
    <div class="modal-card">
      <header class="modal-header">
        <h2 id="modal-2fa-title">{{ t('common.twoFactor.title') }}</h2>
        <button class="btn-close" @click="close" :aria-label="t('common.twoFactor.close')">✕</button>
      </header>

      <!-- Step 1: Scan QR & Secret -->
      <section v-if="step === 'setup'" class="modal-body">
        <p class="step-desc">
          {{ t('common.twoFactor.scanQr') }}
        </p>

        <div class="qr-container">
          <!-- This data URL is generated entirely in-browser from the otpauth URI. -->
          <div class="qr-preview" :aria-label="t('common.twoFactor.qrConfig')">
            <img
              v-if="qrDataUrl"
              class="qr-code-image"
              :src="qrDataUrl"
              role="img"
              :alt="t('common.twoFactor.qrSymbol')"
            />
            <p v-else-if="qrError" class="qr-error" role="status">{{ t('common.error') }}</p>
          </div>

          <div class="secret-box">
            <span class="secret-label">{{ t('common.twoFactor.manualKey') }}</span>
            <code class="secret-code">{{ secret }}</code>
            <button type="button" class="btn btn-sm btn-secondary" @click="copySecret">
              {{ copied ? t('common.twoFactor.copied') : t('common.twoFactor.copyKey') }}
            </button>
          </div>
        </div>

        <form @submit.prevent="verifyCode" class="verify-form">
          <label for="totp-code">{{ t('common.twoFactor.enterCode') }}</label>
          <div class="verify-input-group">
            <input
              id="totp-code"
              name="totp_code"
              v-model="totpCode"
              type="text"
              maxlength="6"
              inputmode="numeric"
              pattern="[0-9]*"
              autocomplete="one-time-code"
              required
              :placeholder="t('common.twoFactor.codePlaceholder')"
              class="input-totp font-mono"
            />
            <button type="submit" class="btn btn-primary" :disabled="verifying || totpCode.length < 6">
              <span v-if="verifying">{{ t('common.twoFactor.verifying') }}</span>
              <span v-else>{{ t('common.twoFactor.verifyEnable') }}</span>
            </button>
          </div>
          <p v-if="verifyError" class="error-msg" role="alert">{{ verifyError }}</p>
        </form>
      </section>

      <!-- Step 2: Backup Codes Success -->
      <section v-else-if="step === 'success'" class="modal-body success-body">
        <div class="success-icon" aria-hidden="true">🎉</div>
        <h3>{{ t('common.twoFactor.activated') }}</h3>
        <p class="backup-desc">
          {{ t('common.twoFactor.backupDescription') }}
        </p>

        <div class="backup-codes-grid">
          <code v-for="c in backupCodes" :key="c" class="backup-code-item">{{ c }}</code>
        </div>

        <div class="backup-actions">
          <button type="button" class="btn btn-secondary" @click="downloadBackupCodes">
            💾 {{ t('common.twoFactor.downloadCodes') }}
          </button>
          <button type="button" class="btn btn-primary" @click="close">
            {{ t('common.twoFactor.savedClose') }}
          </button>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import encodeQR from 'qr'
import { useI18n } from 'vue-i18n'
import { apiClient } from '../api/client'
const { t, locale } = useI18n()

const props = defineProps<{
  secret: string
  qrUrl?: string
  initialBackupCodes?: string[]
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'enabled'): void
}>()

const step = ref<'setup' | 'success'>('setup')
const totpCode = ref('')
const verifying = ref(false)
const verifyError = ref('')
const copied = ref(false)
const backupCodes = ref<string[]>(props.initialBackupCodes || [])

const qrDataUrl = ref('')
const qrError = ref(false)

// The URI is already produced by Domus; encode it locally so the shared secret
// never reaches a third-party QR service or image endpoint.
watch(
  () => props.qrUrl,
  (uri) => {
    qrDataUrl.value = ''
    qrError.value = false
    if (!uri || !uri.startsWith('otpauth://totp/')) {
      qrError.value = true
      return
    }

    try {
      qrDataUrl.value = encodeQR(uri, 'data-url', {
        ecc: 'high',
        border: 4,
        scale: 6
      })
    } catch {
      qrError.value = true
    }
  },
  { immediate: true }
)

async function copySecret() {
  await navigator.clipboard.writeText(props.secret)
  copied.value = true
  setTimeout(() => {
    copied.value = false
  }, 2000)
}

async function verifyCode() {
  verifying.value = true
  verifyError.value = ''
  try {
    const res = await apiClient.post<{ status: string; backup_codes?: string[] }>(
      '/api/v1/auth/2fa/verify-and-enable',
      { passcode: totpCode.value }
    )
    if (res.backup_codes && res.backup_codes.length > 0) {
      backupCodes.value = res.backup_codes
    }
    step.value = 'success'
    emit('enabled')
  } catch (err: any) {
    verifyError.value = err?.message || t('common.twoFactor.invalidCode')
  } finally {
    verifying.value = false
  }
}

function downloadBackupCodes() {
  const content = `=== ${t('common.twoFactor.backupFileTitle')} ===\n${t('common.twoFactor.backupFileDate')}: ${new Date().toLocaleString(locale.value)}\n\n` +
    backupCodes.value.join('\n') +
    `\n\n${t('common.twoFactor.backupFileWarning')}`
  const blob = new Blob([content], { type: 'text/plain' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = 'domus-2fa-backup-codes.txt'
  a.click()
  URL.revokeObjectURL(url)
}

function close() {
  emit('close')
}
</script>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.75);
  display: flex;
  justify-content: center;
  align-items: center;
  z-index: 1000;
  backdrop-filter: blur(4px);
}

.modal-card {
  background: #1e293b;
  border: 1px solid rgba(255, 255, 255, 0.12);
  border-radius: 12px;
  padding: 1.5rem;
  width: 90%;
  max-width: 500px;
  color: #ffffff;
}

.modal-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 1rem;
}

.modal-header h2 {
  font-size: 1.25rem;
  font-weight: 700;
  margin: 0;
}

.btn-close {
  background: transparent;
  border: none;
  color: #94a3b8;
  font-size: 1.2rem;
  cursor: pointer;
  padding: 0.25rem 0.5rem;
}

.step-desc {
  font-size: 0.95rem;
  color: #cbd5e1;
  margin-bottom: 1rem;
}

.qr-container {
  display: flex;
  align-items: center;
  gap: 1.25rem;
  background: rgba(15, 23, 42, 0.6);
  padding: 1rem;
  border-radius: 8px;
  margin-bottom: 1.25rem;
  border: 1px solid rgba(255, 255, 255, 0.05);
}

.qr-preview {
  flex-shrink: 0;
  width: 176px;
  height: 176px;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 8px;
  box-sizing: border-box;
  background: #ffffff;
  border-radius: 8px;
}

.qr-code-image {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: contain;
  image-rendering: pixelated;
}

.qr-error {
  margin: 0;
  color: #475569;
  font-size: 0.85rem;
  text-align: center;
}

.secret-box {
  display: flex;
  flex-direction: column;
  gap: 0.4rem;
}

.secret-label {
  font-size: 0.8rem;
  color: #94a3b8;
}

.secret-code {
  font-size: 0.95rem;
  color: #38bdf8;
  word-break: break-all;
  letter-spacing: 0.05em;
}

.verify-form {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.verify-form label {
  font-size: 0.9rem;
  color: #cbd5e1;
}

.verify-input-group {
  display: flex;
  gap: 0.5rem;
}

.input-totp {
  flex: 1;
  padding: 0.6rem 1rem;
  font-size: 1.25rem;
  letter-spacing: 0.25em;
  text-align: center;
  background: #090d16;
  border: 1px solid rgba(255, 255, 255, 0.15);
  border-radius: 6px;
  color: #ffffff;
}

.input-totp:focus-visible {
  outline: 2px solid #38bdf8;
}

.error-msg {
  color: #f87171;
  font-size: 0.85rem;
  margin-top: 0.25rem;
}

.success-body {
  text-align: center;
}

.success-icon {
  font-size: 2.5rem;
  margin-bottom: 0.5rem;
}

.backup-desc {
  font-size: 0.9rem;
  color: #94a3b8;
  margin-bottom: 1rem;
}

.backup-codes-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.5rem;
  background: #090d16;
  padding: 1rem;
  border-radius: 8px;
  margin-bottom: 1.25rem;
}

.backup-code-item {
  color: #38bdf8;
  font-size: 1rem;
  letter-spacing: 0.05em;
}

.backup-actions {
  display: flex;
  justify-content: center;
  gap: 0.75rem;
}

.btn {
  padding: 0.5rem 1rem;
  border-radius: 6px;
  cursor: pointer;
  font-weight: 600;
  min-height: 44px;
}

.btn-primary {
  background: #38bdf8;
  color: #0f172a;
  border: none;
}

.btn-secondary {
  background: rgba(255, 255, 255, 0.1);
  color: #ffffff;
  border: none;
}

.btn-sm {
  min-height: 32px;
  padding: 0.2rem 0.5rem;
  font-size: 0.8rem;
}

/* Mobile: keep setup, verification and recovery codes usable above the keyboard. */
@media (max-width: 640px) {
  .modal-backdrop { align-items: flex-end; padding: 0; overflow-y: auto; overscroll-behavior: contain; }
  .modal-card { width: 100%; max-width: none; max-height: calc(100dvh - env(safe-area-inset-top) - env(safe-area-inset-bottom)); overflow-y: auto; overscroll-behavior: contain; border-radius: 18px 18px 0 0; padding: 18px 14px max(18px, env(safe-area-inset-bottom)); }
  .modal-header { gap: 10px; }
  .modal-header h2 { min-width: 0; font-size: 1.1rem; }
  .qr-container { flex-direction: column; align-items: stretch; gap: 12px; padding: 14px; }
  .qr-preview { display: flex; justify-content: center; }
  .secret-box { min-width: 0; overflow-wrap: anywhere; }
  .verify-input-group { flex-direction: column; }
  .verify-input-group > * { width: 100%; min-width: 0; min-height: 44px; }
  .backup-actions { flex-direction: column; }
  .backup-actions > * { width: 100%; }
  .backup-codes-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .backup-code-item { min-width: 0; overflow-wrap: anywhere; }
}

</style>