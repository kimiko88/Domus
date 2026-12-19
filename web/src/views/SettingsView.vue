<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '../stores/auth'
import { useSystemStore } from '../stores/system'
import { useTourStore } from '../stores/tour'
import { useTheme } from '../composables/useTheme'
import { getAvailableLanguages, setLanguage, getCurrentLanguage } from '../locales'
import BaseButton from '../components/ui/BaseButton.vue'
import TwoFactorModal from '../components/TwoFactorModal.vue'
import WebPushSettings from '../components/settings/WebPushSettings.vue'
import { apiClient } from '../api/client'
import {
  User, HardDrive, Moon, Sun, Monitor, Smartphone, Palette, Check, LogOut, Globe, Activity, RefreshCw,
  Cpu, Thermometer, Terminal, Download, Key, ShieldCheck,
  Radio, CheckCircle, BookOpen, Sparkles, Battery, Droplet, Plane, Wifi
} from '@lucide/vue'

const { t } = useI18n()
const router = useRouter()
const authStore = useAuthStore()
const systemStore = useSystemStore()
const tourStore = useTourStore()
const { theme: currentTheme, themeOptions, setTheme } = useTheme()

const currentUser = computed(() => authStore.user)
const languages = computed(() => getAvailableLanguages())
const activeLang = computed(() => getCurrentLanguage())
const metrics = computed(() => systemStore.metrics)
const osDiagnostics = computed(() => systemStore.osDiagnostics)
const maintenanceStatus = computed(() => systemStore.maintenanceStatus)

const showTwoFactorModal = ref(false)
const twoFactorData = ref<{ secret: string; qr_url?: string; backup_codes?: string[] }>({
  secret: ''
})
const isTwoFactorEnabled = ref(false)

async function checkTwoFactorStatus() {
  try {
    const res = await apiClient.get<any>('/api/v1/auth/me')
    if (res && res.two_factor) {
      isTwoFactorEnabled.value = true
    }
  } catch {}
}

async function startTwoFactorSetup() {
  const password = window.prompt(t('settings.promptPassword'))
  if (password === null || !password.trim()) return
  try {
    const res = await apiClient.post<any>('/api/v1/auth/2fa/setup', { password })
    twoFactorData.value = {
      secret: res.secret,
      qr_url: res.qr_url,
      backup_codes: res.backup_codes
}
    showTwoFactorModal.value = true
  } catch (err: any) {
    alert(t('settings.twoFactorInitError', { message: err?.message || t('common.error') }))
  }
}

async function disableTwoFactor() {
  if (!confirm(t('settings.confirmDisableTwoFactor'))) return
  const password = window.prompt(t('settings.promptPassword'))
  if (password === null || !password.trim()) return
  const twoFactorCode = isTwoFactorEnabled.value
    ? window.prompt(t('settings.promptTwoFactorCode'))
    : ''
  if (twoFactorCode === null) return
  try {
    await apiClient.post('/api/v1/auth/2fa/disable', {
      password,
      two_factor_code: twoFactorCode.trim()
    })
    isTwoFactorEnabled.value = false
    alert(t('settings.twoFactorDisabled'))
  } catch (err: any) {
    alert(t('settings.twoFactorDisableError', { message: err?.message || t('common.error') }))
  }
}

const maintDuration = ref(30)
const sshPubKey = ref('')

async function handleLogout() {
  await authStore.logout()
}

async function refreshMetrics() {
  try {
    await systemStore.fetchMetrics()
  } catch {
    // handled in store
  }
}

async function refreshOS() {
  try {
    await Promise.all([
      systemStore.fetchOSDiagnostics().catch(() => {}),
      systemStore.fetchMaintenanceStatus().catch(() => {})
    ])
  } catch {
    // handled in store
  }
}

async function handleEnableMaintenance() {
  try {
    await systemStore.enableMaintenance({
      duration_minutes: Number(maintDuration.value),
      authorized_key: sshPubKey.value.trim() || undefined
    })
    sshPubKey.value = ''
  } catch {
    // handled in store
  }
}

async function handleDisableMaintenance() {
  try {
    await systemStore.disableMaintenance()
  } catch {
    // handled in store
  }
}

async function handleExportDiagnostics() {
  try {
    await systemStore.exportDiagnostics()
  } catch {
    // handled in store
  }
}

function selectLanguage(code: any) {
  setLanguage(code)
}

const otaDevices = ref<any[]>([])
const nfcTags = ref<any[]>([])

async function loadOTA() {
  try {
    const list = await apiClient.get<any[]>('/api/v1/ota/devices')
    otaDevices.value = list || []
  } catch {
    otaDevices.value = []
  }
}

async function triggerOTAUpgrade(dev: any) {
  try {
    await apiClient.post(`/api/v1/ota/devices/${dev.id}/upgrade`, {})
    dev.has_update = false
    dev.current_version = dev.latest_version
  } catch {}
}

async function loadTags() {
  try {
    const list = await apiClient.get<any[]>('/api/v1/tags')
    nfcTags.value = list || []
  } catch {
    nfcTags.value = []
  }
}

async function testScanTag(tag: any) {
  try {
    await apiClient.post(`/api/v1/tags/${tag.tag_id}/scan`, { scanned_by: 'settings_ui' })
    alert(t('settings.tagScanned', { name: tag.name }))
  } catch (err: any) {
    alert(t('settings.tagScanError', { message: err?.message || t('common.error') }))
  }
}

interface FailoverStatus {
  node_id: string
  role: 'leader' | 'standby'
  health: 'synced' | 'degraded' | 'failed_over'
  peer_address: string
  virtual_ip?: string
  last_heartbeat: string
  heartbeat_interval_ms: number
  failover_timeout_ms: number
  missed_heartbeats: number
  replication_lag_ms: number
  wal_sequence_number: number
  uptime_sec: number
}

const failoverStatus = ref<FailoverStatus | null>(null)
const isFailoverLoading = ref(true)
const isPromoting = ref(false)

async function loadFailover() {
  try {
    failoverStatus.value = await apiClient.get<FailoverStatus>('/api/v1/system/failover/status')
  } catch {
    failoverStatus.value = null
  } finally {
    isFailoverLoading.value = false
  }
}

async function triggerPromote() {
  const status = failoverStatus.value
  if (!status?.peer_address || status.role !== 'standby') return
  isPromoting.value = true
  try {
    failoverStatus.value = await apiClient.post<FailoverStatus>('/api/v1/system/failover/promote', {})
    alert(t('settings.promoteLeaderSuccess'))
  } catch (err: any) {
    alert(t('settings.promoteError', { message: err?.message || t('common.error') }))
  } finally {
    isPromoting.value = false
  }
}

// --- Remote Backup Management ---
const isBackingUp = ref(false)
const backupRecords = ref<any[]>([])

interface RemoteBackupConfig {
  id?: string
  enabled: boolean
  scheduler_available: boolean
  status?: string
  credentials_configured?: boolean
  passphrase_configured?: boolean
  retention_days?: number
  interval_minutes?: number
  encryption_enabled?: boolean
  destination?: { type?: string; endpoint?: string; path?: string; bucket?: string }
}

const remoteBackupConfig = ref<RemoteBackupConfig | null>(null)
const isBackupConfigLoading = ref(true)
const isSavingBackupConfig = ref(false)
const backupConfigError = ref('')
const backupForm = ref({
  enabled: false,
  destination_type: 'webdav' as 'webdav' | 's3' | 'local_path',
  endpoint: '',
  path: '/DomusBackups',
  bucket: '',
  username: '',
  password: '',
  token: '',
  passphrase: '',
  retention_days: 7,
  interval_hours: 24
})

async function loadRemoteBackupConfig() {
  isBackupConfigLoading.value = true
  try {
    const config = await apiClient.get<RemoteBackupConfig>('/api/v1/system/backup/remote/config')
    remoteBackupConfig.value = config
    backupForm.value.enabled = config.enabled
    backupForm.value.destination_type = (config.destination?.type as 'webdav' | 's3' | 'local_path') || 'webdav'
    backupForm.value.endpoint = config.destination?.endpoint || ''
    backupForm.value.path = config.destination?.path || (backupForm.value.destination_type === 'local_path' ? '/mnt/domus-backups' : '/DomusBackups')
    backupForm.value.bucket = config.destination?.bucket || ''
    backupForm.value.retention_days = config.retention_days || 7
    backupForm.value.interval_hours = Math.max(1, Math.round((config.interval_minutes || 1440) / 60))
    // Secret values are intentionally never returned by the API.
    backupForm.value.username = ''
    backupForm.value.password = ''
    backupForm.value.token = ''
    backupForm.value.passphrase = ''
    backupConfigError.value = ''
  } catch (err: any) {
    remoteBackupConfig.value = null
    backupConfigError.value = err?.message || t('settings.backupConfigLoadError', 'Impossibile caricare la configurazione backup.')
  } finally {
    isBackupConfigLoading.value = false
  }
}

async function saveRemoteBackupConfig() {
  if (isSavingBackupConfig.value) return
  isSavingBackupConfig.value = true
  backupConfigError.value = ''
  try {
    await apiClient.put('/api/v1/system/backup/remote/config', {
      enabled: backupForm.value.enabled,
      destination: {
        type: backupForm.value.destination_type,
        endpoint: backupForm.value.endpoint.trim(),
        path: backupForm.value.path.trim(),
        bucket: backupForm.value.bucket.trim(),
        username: backupForm.value.username.trim() || undefined,
        password: backupForm.value.password || undefined,
        token: backupForm.value.token || undefined
      },
      retention_days: Number(backupForm.value.retention_days),
      interval_minutes: Math.round(Number(backupForm.value.interval_hours) * 60),
      encryption_enabled: true,
      passphrase: backupForm.value.passphrase || undefined
    })
    await loadRemoteBackupConfig()
    alert(t('settings.backupConfigSaved', 'Configurazione backup salvata.'))
  } catch (err: any) {
    backupConfigError.value = err?.response?.data?.message || err?.message || t('settings.backupConfigSaveError', 'Impossibile salvare la configurazione backup.')
  } finally {
    isSavingBackupConfig.value = false
  }
}

async function loadBackupRecords() {
  try {
    const res = await apiClient.get<any[]>('/api/v1/system/backup/remote/records?limit=5')
    backupRecords.value = Array.isArray(res) ? res : []
  } catch {
    backupRecords.value = []
  }
}

async function triggerCreateBackup() {
  if (!remoteBackupConfig.value?.enabled || !remoteBackupConfig.value.scheduler_available) {
    alert(t('settings.backupNotConfigured', 'Configura prima una destinazione di backup remota.'))
    return
  }
  isBackingUp.value = true
  try {
    await apiClient.post('/api/v1/system/backup/remote/sync', {})
    alert(t('settings.backupSuccess'))
    await Promise.all([loadBackupRecords(), loadRemoteBackupConfig()])
  } catch (err: any) {
    alert(t('settings.backupError', { message: err?.message || t('common.error') }))
  } finally {
    isBackingUp.value = false
  }
}

// --- Vacation Presence Simulator ---
const isVacationActive = ref<boolean | null>(null)
const isVacationLoading = ref(true)
const isVacationUpdating = ref(false)
const vacationJitter = ref(15)

async function loadVacationMode() {
  try {
    const res = await apiClient.get<{ enabled: boolean; jitter_minutes: number }>('/api/v1/presence/vacation')
    isVacationActive.value = res.enabled
    if (Number.isFinite(res.jitter_minutes)) vacationJitter.value = res.jitter_minutes
  } catch {
    isVacationActive.value = null
  } finally {
    isVacationLoading.value = false
  }
}

async function toggleVacationMode() {
  if (isVacationActive.value === null || isVacationUpdating.value) return
  const previous = isVacationActive.value
  const next = !previous
  isVacationUpdating.value = true
  try {
    const res = await apiClient.post<{ enabled?: boolean }>('/api/v1/presence/vacation', { enabled: next })
    isVacationActive.value = typeof res?.enabled === 'boolean' ? res.enabled : next
  } catch (err: any) {
    isVacationActive.value = previous
    alert(t('settings.vacationUpdateError', { message: err?.message || t('common.error') }))
  } finally {
    isVacationUpdating.value = false
  }
}

// --- Live RF Mesh & Device Health ---
interface RFHealthNode {
  id: string
  name: string
  protocol: string
  lqi?: number
  battery?: number
  rssi?: number
  thread_link_quality?: number
  role?: string
}

const rfNodes = ref<RFHealthNode[]>([])
const isRFLoading = ref(true)
const rfLoadFailed = ref(false)
const rfUnavailableProtocols = ref<string[]>([])

async function loadRFHealth() {
  isRFLoading.value = true
  rfLoadFailed.value = false
  rfUnavailableProtocols.value = []
  const requests = [
    { protocol: 'zigbee', request: () => apiClient.get<{ nodes?: Array<any> }>('/api/v1/mesh/topology?protocol=zigbee') },
    { protocol: 'zwave', request: () => apiClient.get<{ nodes?: Array<any> }>('/api/v1/mesh/topology?protocol=zwave') },
    { protocol: 'thread', request: () => apiClient.get<{
      network_name?: string
      local_role?: string
      local_ext_addr?: string
      neighbors?: Array<any>
    }>('/api/v1/mesh/thread/topology') }
  ] as const
  const results = await Promise.allSettled(requests.map(item => item.request()))
  const nodes = new Map<string, RFHealthNode>()
  let successfulResponses = 0

  results.forEach((result, index) => {
    const protocol = requests[index].protocol
    if (result.status !== 'fulfilled') {
      rfUnavailableProtocols.value.push(protocol)
      return
    }
    successfulResponses++

    if (protocol === 'thread') {
      const topology = result.value as {
        network_name?: string
        local_role?: string
        local_ext_addr?: string
        neighbors?: Array<any>
      }
      if (topology.local_ext_addr) {
        const id = `thread:${topology.local_ext_addr}`
        nodes.set(id, {
          id,
          name: topology.network_name || topology.local_ext_addr,
          protocol: 'thread',
          role: topology.local_role
        })
      }
      for (const neighbor of topology.neighbors || []) {
        const address = String(neighbor.ext_address || neighbor.rloc16 || '').trim()
        if (!address) continue
        const id = `thread:${address}`
        const lqi = Number.isFinite(neighbor.lqi) && neighbor.lqi >= 0 && neighbor.lqi <= 255
          ? neighbor.lqi
          : undefined
        const threadLinkQuality = Number.isFinite(neighbor.link_quality_in)
          && neighbor.link_quality_in >= 0 && neighbor.link_quality_in <= 3
          ? neighbor.link_quality_in
          : undefined
        const rssi = Number.isFinite(neighbor.average_rssi) && neighbor.average_rssi < 0
          ? neighbor.average_rssi
          : undefined
        nodes.set(id, {
          id,
          name: neighbor.name || `Thread ${neighbor.role || address}`,
          protocol: 'thread',
          lqi,
          thread_link_quality: threadLinkQuality,
          rssi,
          role: neighbor.role
        })
      }
      return
    }

    const data = result.value as { nodes?: Array<any> }
    for (const node of data?.nodes || []) {
      if (!node?.id) continue
      const lqi = node.lqi_available === false
        ? undefined
        : typeof node.lqi === 'number' && Number.isFinite(node.lqi) && node.lqi >= 0 && node.lqi <= 255
          ? node.lqi
          : undefined
      const battery = typeof node.battery === 'number' && Number.isFinite(node.battery)
        && node.battery >= 0 && node.battery <= 100
        ? node.battery
        : undefined
      const nodeProtocol = node.protocol || protocol
      nodes.set(`${nodeProtocol}:${node.id}`, {
        id: `${nodeProtocol}:${node.id}`,
        name: node.name || node.id,
        protocol: nodeProtocol,
        lqi,
        battery,
        role: node.type
      })
    }
  })
  rfNodes.value = Array.from(nodes.values())
  rfLoadFailed.value = successfulResponses === 0
  isRFLoading.value = false
}

const weakNodesCount = computed(() => rfNodes.value.filter(
  node => (node.lqi !== undefined && node.lqi < 50) || (node.battery !== undefined && node.battery < 15)
).length)

// --- Live Water Meter Status ---
interface WaterMonitorStatus {
  status: 'active' | 'not_configured' | 'stale' | 'unavailable'
  entity_key?: string
  flow_l_min?: number
  unit?: string
  last_seen_at?: string
  message?: string
}

const waterMonitorStatus = ref<WaterMonitorStatus>({ status: 'not_configured' })
const isWaterStatusLoading = ref(true)

async function loadWaterStatus() {
  isWaterStatusLoading.value = true
  try {
    waterMonitorStatus.value = await apiClient.get<WaterMonitorStatus>('/api/v1/anomalies/water')
  } catch {
    waterMonitorStatus.value = { status: 'unavailable' }
  } finally {
    isWaterStatusLoading.value = false
  }
}

onMounted(() => {
  refreshMetrics()
  refreshOS()
  loadOTA()
  loadTags()
  loadFailover()
  checkTwoFactorStatus()
  loadBackupRecords()
  loadRemoteBackupConfig()
  loadVacationMode()
  loadRFHealth()
  loadWaterStatus()
})
</script>

<template>
  <div class="settings-view">
    <div class="header-row">
      <div>
        <h2 class="section-title">{{ t('settings.title') }}</h2>
        <p class="section-subtitle">{{ t('settings.subtitle') }}</p>
      </div>
    </div>

    <div class="settings-grid">
      <WebPushSettings />
      <!-- Profile Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box">
            <User :size="20" />
          </div>
          <h3 class="card-title">{{ t('settings.userProfile') }}</h3>
        </div>

        <div v-if="currentUser" class="profile-details">
          <div class="detail-row">
            <span class="detail-label">{{ t('common.name') }}</span>
            <span class="detail-value font-mono">{{ currentUser.username }}</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.role') }}</span>
            <span class="role-badge">{{ currentUser.role }}</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.userId') }}</span>
            <span class="detail-value font-mono text-dim">{{ currentUser.id }}</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.twoFactor') }}</span>
            <div class="two-factor-controls">
              <span class="two-factor-pill" :class="{ enabled: isTwoFactorEnabled }">
                {{ isTwoFactorEnabled ? t('settings.enabled') : t('settings.notEnabled') }}
              </span>
              <button
                v-if="!isTwoFactorEnabled"
                type="button"
                class="btn-2fa-action"
                @click="startTwoFactorSetup"
              >
                {{ t('settings.configure') }}
              </button>
              <button
                v-else
                type="button"
                class="btn-2fa-action disable"
                @click="disableTwoFactor"
              >
                {{ t('settings.disable') }}
              </button>
            </div>
          </div>

          <div class="action-row">
            <BaseButton
              variant="danger"
              class="btn-logout-settings"
              @click="handleLogout"
            >
              <LogOut :size="16" />
              <span>{{ t('nav.logout') }}</span>
            </BaseButton>
          </div>
        </div>
      </div>

      <!-- Theme & Appearance Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-cyan">
            <Palette :size="20" />
          </div>
          <h3 class="card-title">{{ t('settings.appearance') }}</h3>
        </div>

        <div class="profile-details">
          <p class="theme-desc">{{ t('settings.appearanceDescription') }}</p>

          <div class="theme-selector-grid">
            <button
              v-for="opt in themeOptions"
              :key="opt.id"
              class="theme-card-btn"
              :class="{ active: currentTheme === opt.id }"
              type="button"
              @click="setTheme(opt.id)"
            >
              <div class="theme-swatch-box" :style="{ background: opt.previewBg, borderColor: opt.previewBorder }">
                <Moon v-if="opt.id === 'dark'" :size="15" />
                <Sun v-else-if="opt.id === 'light'" :size="15" style="color: #f59e0b;" />
                <Smartphone v-else-if="opt.id === 'oled'" :size="15" style="color: #3b82f6;" />
                <Monitor v-else :size="15" style="color: #a855f7;" />
              </div>
              <div class="theme-btn-info">
                <span class="theme-btn-title">{{ t(opt.nameKey) }}</span>
                <span class="theme-btn-desc">{{ t(opt.descriptionKey) }}</span>
              </div>
              <Check v-if="currentTheme === opt.id" :size="16" class="theme-check-icon" />
            </button>
          </div>
        </div>
      </div>

      <!-- Language Selector Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-cyan">
            <Globe :size="20" />
          </div>
          <h3 class="card-title">{{ t('settings.language') }}</h3>
        </div>

        <div class="profile-details">
          <p class="theme-desc">{{ t('settings.chooseLanguage') }}</p>

          <div class="language-selector">
            <button
              v-for="lang in languages"
              :key="lang.code"
              class="lang-btn"
              :class="{ active: activeLang === lang.code }"
              type="button"
              @click="selectLanguage(lang.code)"
            >
              <span class="lang-flag">{{ lang.flag }}</span>
              <span class="lang-name">{{ lang.name }}</span>
              <span class="lang-subcode">({{ lang.code.toUpperCase() }})</span>
            </button>
          </div>
        </div>
      </div>

      <!-- Guide & Interactive Tour Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-cyan">
            <BookOpen :size="20" />
          </div>
          <h3 class="card-title">{{ t('nav.guide') }}</h3>
        </div>

        <div class="profile-details">
          <p class="theme-desc">{{ t('guide.subtitle') }}</p>

          <div style="display: flex; gap: 10px; margin-top: 14px; flex-wrap: wrap;">
            <BaseButton variant="primary" @click="tourStore.startTour">
              <Sparkles :size="15" />
              <span>{{ t('tour.startTour') }}</span>
            </BaseButton>

            <BaseButton variant="secondary" @click="router.push('/guide')">
              <BookOpen :size="15" />
              <span>{{ t('nav.guide') }}</span>
            </BaseButton>
          </div>
        </div>
      </div>

      <!-- Live Operational Metrics Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-emerald">
            <Activity :size="20" />
          </div>
          <div class="title-with-refresh">
            <h3 class="card-title">{{ t('settings.systemMetrics') }}</h3>
            <button
              class="refresh-icon-btn"
              :title="t('common.refresh')"
              :disabled="systemStore.loading"
              @click="refreshMetrics"
            >
              <RefreshCw :size="15" :class="{ spinning: systemStore.loading }" />
            </button>
          </div>
        </div>

        <div v-if="metrics" class="profile-details">
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.uptime') }}</span>
            <span class="detail-value font-mono text-cyan">{{ systemStore.formattedUptime }}</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('dashboard.totalEntities') }}</span>
            <span class="detail-value font-mono">{{ metrics.entity_count }}</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('dashboard.onlineDevices') }}</span>
            <span class="detail-value font-mono">{{ metrics.device_count }}</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.wsClients') }}</span>
            <span class="detail-value font-mono">{{ metrics.ws_clients }}</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.mqttBroker') }}</span>
            <span
              class="status-indicator-badge"
              :class="metrics.mqtt_connected ? 'badge-online' : 'badge-offline'"
            >
              {{ metrics.mqtt_connected ? 'Connesso' : 'Disconnesso' }}
            </span>
          </div>
        </div>
        <div v-else class="metrics-loading">
          <span>{{ t('common.loading') }}</span>
        </div>
      </div>

      <!-- System Architecture & Static Info Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box">
            <HardDrive :size="20" />
          </div>
          <h3 class="card-title">{{ t('settings.version') }}</h3>
        </div>

        <div class="profile-details">
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.coreVersion') }}</span>
            <span class="detail-value font-mono">v1.0.0 (Go modular monolith)</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.webVersion') }}</span>
            <span class="detail-value font-mono">v0.8.0 (Vue 3 + Vite PWA)</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.database') }}</span>
            <span class="detail-value font-mono">SQLite WAL mode</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.architecture') }}</span>
            <span class="detail-value font-mono">ARM64 / Raspberry Pi 4</span>
          </div>
        </div>
      </div>

      <!-- Domus OS Hardware & Telemetry Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-cyan">
            <Cpu :size="20" />
          </div>
          <div class="title-with-refresh">
            <h3 class="card-title">{{ t('settings.osDiagnostics') }}</h3>
            <button
              class="refresh-icon-btn"
              :title="t('common.refresh')"
              :disabled="systemStore.diagLoading"
              @click="refreshOS"
            >
              <RefreshCw :size="15" :class="{ spinning: systemStore.diagLoading }" />
            </button>
          </div>
        </div>

        <div v-if="osDiagnostics" class="profile-details">
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.socTemp') }}</span>
            <span class="temp-badge" :class="systemStore.tempStatusClass">
              <Thermometer :size="13" />
              <span>{{ osDiagnostics.soc_temp_c }} °C</span>
            </span>
          </div>

          <div class="detail-row">
            <span class="detail-label">{{ t('settings.cpuLoad') }}</span>
            <span class="detail-value font-mono">
              {{ osDiagnostics.cpu_load_1m.toFixed(2) }} / {{ osDiagnostics.cpu_load_5m.toFixed(2) }} ({{ osDiagnostics.cpu_cores }} Cores)
            </span>
          </div>

          <div class="metric-progress-group">
            <div class="detail-row mb-1">
              <span class="detail-label">{{ t('settings.memory') }}</span>
              <span class="detail-value font-mono text-dim">{{ systemStore.formattedMemory }}</span>
            </div>
            <div class="progress-bar-track">
              <div
                class="progress-bar-fill memory-fill"
                :style="{ width: `${Math.min(100, osDiagnostics.memory_used_percent)}%` }"
              ></div>
            </div>
          </div>

          <div class="metric-progress-group">
            <div class="detail-row mb-1">
              <span class="detail-label">{{ t('settings.storage') }}</span>
              <span class="detail-value font-mono text-dim">{{ systemStore.formattedDisk }}</span>
            </div>
            <div class="progress-bar-track">
              <div
                class="progress-bar-fill disk-fill"
                :style="{ width: `${Math.min(100, osDiagnostics.disk_used_percent)}%` }"
              ></div>
            </div>
          </div>

          <div class="detail-row">
            <span class="detail-label">{{ t('settings.activeSlot') }}</span>
            <div class="slot-badge-group">
              <span class="font-mono text-cyan">{{ osDiagnostics.active_slot || 'domus-root-a' }}</span>
              <span
                class="status-indicator-badge"
                :class="osDiagnostics.slot_confirmed ? 'badge-online' : 'badge-warning'"
              >
                {{ osDiagnostics.slot_confirmed ? t('settings.slotConfirmed') : t('settings.slotUnconfirmed') }}
              </span>
            </div>
          </div>

          <div class="detail-row">
            <span class="detail-label">{{ t('settings.containers') }}</span>
            <span class="detail-value font-mono">
              {{ osDiagnostics.running_containers }} / {{ osDiagnostics.total_containers }} ({{ osDiagnostics.installed_apps }} Apps)
            </span>
          </div>

          <div class="action-row">
            <BaseButton
              variant="secondary"
              class="w-full btn-export-diag"
              @click="handleExportDiagnostics"
            >
              <Download :size="16" />
              <span>{{ t('settings.exportDiagnostics') }}</span>
            </BaseButton>
          </div>
        </div>
        <div v-else class="metrics-loading">
          <span>{{ t('common.loading') }}</span>
        </div>
      </div>

      <!-- Maintenance Mode (SSH On-Demand) Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-amber">
            <Terminal :size="20" />
          </div>
          <h3 class="card-title">{{ t('settings.maintenanceMode') }}</h3>
        </div>

        <div class="profile-details">
          <p class="theme-desc">
            {{ t('settings.maintenanceDesc') }}
          </p>

          <div class="detail-row mt-2">
            <span class="detail-label">{{ t('settings.accessStatus') }}</span>
            <span
              class="status-indicator-badge"
              :class="maintenanceStatus?.active ? 'badge-maint-active' : 'badge-maint-inactive'"
            >
              {{ maintenanceStatus?.active ? `${t('settings.sshActive')} (Port 22)` : t('settings.sshDisabled') }}
            </span>
          </div>

          <div v-if="maintenanceStatus?.active" class="maint-active-box">
            <div class="detail-row">
              <span class="detail-label">{{ t('settings.remainingTime') }}</span>
              <span class="countdown-value font-mono text-amber">
                {{ systemStore.formattedMaintenanceRemaining }}
              </span>
            </div>
            <div v-if="maintenanceStatus?.key_fingerprint" class="detail-row">
              <span class="detail-label">{{ t('settings.keyFingerprint') }}</span>
              <span class="detail-value font-mono text-dim text-xs">
                {{ maintenanceStatus.key_fingerprint }}
              </span>
            </div>
            <div class="action-row mt-3">
              <BaseButton
                variant="danger"
                class="w-full"
                :disabled="systemStore.maintLoading"
                @click="handleDisableMaintenance"
              >
                {{ t('settings.disableSsh') }}
              </BaseButton>
            </div>
          </div>

          <div v-else class="maint-enable-form">
            <div class="form-group mb-2">
              <label for="maint-duration-select" class="form-label text-xs">{{ t('settings.durationMinutes') }}</label>
              <select
                id="maint-duration-select"
                name="maint_duration"
                v-model="maintDuration"
                class="maint-select font-mono"
              >
                <option :value="15">{{ t('settings.duration15') }}</option>
                <option :value="30">{{ t('settings.duration30') }}</option>
                <option :value="60">{{ t('settings.duration60') }}</option>
                <option :value="120">{{ t('settings.duration120') }}</option>
              </select>
            </div>

            <div class="form-group mb-3">
              <label for="maint-ssh-key-input" class="form-label text-xs">{{ t('settings.authorizedKey') }}</label>
              <textarea
                id="maint-ssh-key-input"
                name="ssh_authorized_key"
                v-model="sshPubKey"
                rows="2"
                :placeholder="t('settings.authorizedKeyPlaceholder')"
                class="maint-textarea font-mono"
                autocomplete="off"
              ></textarea>
            </div>

            <BaseButton
              variant="primary"
              class="w-full"
              :disabled="systemStore.maintLoading"
              @click="handleEnableMaintenance"
            >
              <Key :size="16" />
              <span>{{ t('settings.enableSsh') }}</span>
            </BaseButton>
          </div>
        </div>
      </div>

      <!-- OTA Firmware Updates Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-cyan">
            <RefreshCw :size="20" />
          </div>
          <h3 class="card-title">{{ t('settings.otaTitle') }}</h3>
        </div>

        <div class="profile-details">
          <p class="theme-desc">{{ t('settings.otaDesc') }}</p>

          <div class="ota-list">
            <p v-if="otaDevices.length === 0" class="text-dim text-xs py-3" style="text-align: center; color: var(--text-muted);">
              {{ t('settings.otaEmpty') }}
            </p>
            <div v-else v-for="dev in otaDevices" :key="dev.id" class="ota-row">
              <div class="ota-info">
                <strong>{{ dev.name }}</strong>
                <span class="text-dim text-xs">{{ dev.platform.toUpperCase() }} • Attuale: {{ dev.current_version }}</span>
              </div>

              <div class="ota-action">
                <button
                  v-if="dev.has_update"
                  class="btn-upgrade"
                  @click="triggerOTAUpgrade(dev)"
                >
                  Aggiorna a v{{ dev.latest_version }}
                </button>
                <span v-else class="status-up-to-date">
                  <CheckCircle :size="14" />
                  <span>{{ t('settings.updated') }}</span>
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- NFC & QR Code Tags Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-amber">
            <Radio :size="20" />
          </div>
          <h3 class="card-title">{{ t('settings.nfcTitle') }}</h3>
        </div>

        <div class="profile-details">
          <p class="theme-desc">{{ t('settings.nfcDesc') }}</p>

          <div class="tags-list">
            <p v-if="nfcTags.length === 0" class="text-dim text-xs py-3" style="text-align: center; color: var(--text-muted);">
              {{ t('settings.nfcEmpty') }}
            </p>
            <div v-else v-for="tag in nfcTags" :key="tag.id" class="tag-row">
              <div class="tag-info">
                <strong>{{ tag.name }}</strong>
                <span class="text-dim text-xs">UID: {{ tag.tag_id }} &rarr; Scena: {{ tag.action_target_id }}</span>
              </div>

              <button class="btn-test-scan" @click="testScanTag(tag)">
                {{ t('settings.testNfcScan') }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- High Availability Dual-Hub Failover Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-emerald"><ShieldCheck :size="20" /></div>
          <div class="ha-card-title-group">
            <h3 class="card-title">{{ t('failover.title') }}</h3>
            <span v-if="failoverStatus" class="ha-role-badge" :class="failoverStatus.role">
              {{ failoverStatus.role === 'leader' ? t('failover.leader') : t('failover.standby') }}
            </span>
            <span v-else class="badge-warning-mini">{{ isFailoverLoading ? t('common.loading') : t('common.error') }}</span>
          </div>
        </div>

        <div v-if="isFailoverLoading" class="metrics-loading"><span>{{ t('common.loading') }}</span></div>
        <div v-else-if="failoverStatus" class="profile-details">
          <p class="theme-desc">
            {{ failoverStatus.peer_address
              ? t('failover.desc')
              : t('failover.singleNodeMode', 'Nodo singolo: nessun peer HA è configurato, quindi replica e failover automatico non sono attivi.') }}
          </p>
          <div class="ha-cluster-details">
            <div class="ha-detail-item">
              <span class="ha-lbl">{{ t('failover.localNode') }}:</span>
              <span class="ha-val font-mono">{{ failoverStatus.node_id }}</span>
            </div>
            <div class="ha-detail-item">
              <span class="ha-lbl">{{ t('failover.peerNode') }}:</span>
              <span class="ha-val font-mono">{{ failoverStatus.peer_address || t('failover.noPeer', 'Non configurato') }}</span>
            </div>
            <div class="ha-detail-item">
              <span class="ha-lbl">{{ t('failover.virtualIp') }}:</span>
              <span class="ha-val font-mono text-info">{{ failoverStatus.virtual_ip || '—' }}</span>
            </div>
            <div class="ha-detail-item">
              <span class="ha-lbl">{{ t('failover.clusterHealth', 'Stato cluster') }}:</span>
              <span class="ha-val" :class="failoverStatus.peer_address ? 'text-emerald' : 'text-dim'">
                {{ failoverStatus.peer_address ? failoverStatus.health : t('failover.singleNode', 'Nodo singolo') }}
              </span>
            </div>
            <div class="ha-detail-item">
              <span class="ha-lbl">{{ t('failover.heartbeat') }}:</span>
              <span class="ha-val">
                {{ failoverStatus.peer_address && failoverStatus.last_heartbeat && new Date(failoverStatus.last_heartbeat).getUTCFullYear() > 2000
                  ? new Date(failoverStatus.last_heartbeat).toLocaleString()
                  : t('failover.noPeer', 'Nessun heartbeat ricevuto') }}
                <template v-if="failoverStatus.peer_address"> · {{ failoverStatus.heartbeat_interval_ms }} ms · {{ failoverStatus.missed_heartbeats }} {{ t('settings.missedHeartbeats', 'heartbeat persi') }}</template>
              </span>
            </div>
          </div>
          <div class="ha-actions-row">
            <button
              v-if="failoverStatus.peer_address && failoverStatus.role === 'standby'"
              type="button" class="btn-ha-promote" :disabled="isPromoting" @click="triggerPromote"
            >
              <RefreshCw :size="14" :class="{ 'spin-anim': isPromoting }" />
              <span>{{ isPromoting ? t('failover.promoting') : t('failover.promoteBtn') }}</span>
            </button>
            <p v-else class="theme-desc">
              {{ t('failover.promotionUnavailable', 'Promozione manuale non disponibile senza un nodo secondario configurato.') }}
            </p>
          </div>
        </div>
        <div v-else class="metrics-loading">
          <span>{{ t('failover.statusUnavailable', 'Stato HA non disponibile. Riprova più tardi.') }}</span>
        </div>
      </div>

      <!-- Remote Backup Management Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-cyan"><HardDrive :size="20" /></div>
          <div class="title-with-refresh">
            <h3 class="card-title">{{ t('settings.backupTitle') }}</h3>
            <span class="status-indicator-badge" :class="remoteBackupConfig?.enabled ? 'badge-online' : 'badge-warning'">
              {{ isBackupConfigLoading
                ? t('common.loading')
                : !remoteBackupConfig?.scheduler_available
                  ? t('settings.backupServiceUnavailable', 'Servizio di backup non disponibile')
                  : remoteBackupConfig?.enabled
                    ? t('settings.backupEnabled', 'Backup attivo')
                    : t('settings.backupDisabled', 'Backup disattivato') }}
            </span>
          </div>
        </div>
        <div class="profile-details">
          <p v-if="remoteBackupConfig && !remoteBackupConfig.scheduler_available" class="theme-desc" role="status">{{ t('settings.backupServiceUnavailable', 'Il servizio di sincronizzazione remota non è configurato su questo hub. Le sincronizzazioni remote non sono disponibili.') }}</p>
          <p class="theme-desc">{{ t('settings.backupDescription') }}</p>
          <div v-if="remoteBackupConfig" class="backup-config-readiness">
            <span>{{ remoteBackupConfig.credentials_configured ? t('settings.backupCredentialsSaved', 'Credenziali salvate') : t('settings.backupCredentialsMissing', 'Credenziali non impostate') }}</span>
            <span>{{ remoteBackupConfig.passphrase_configured ? t('settings.backupPassphraseSaved', 'Passphrase salvata') : t('settings.backupPassphraseMissing', 'Passphrase non impostata') }}</span>
          </div>
          <div class="backup-config-grid">
            <div class="form-group">
              <label class="form-label" for="backup-enabled">{{ t('settings.backupEnable', 'Abilita backup remoto') }}</label>
              <input id="backup-enabled" v-model="backupForm.enabled" type="checkbox" />
            </div>
            <div class="form-group">
              <label class="form-label" for="backup-destination-type">{{ t('settings.backupDestinationType', 'Tipo di destinazione') }}</label>
              <select id="backup-destination-type" v-model="backupForm.destination_type" class="maint-input">
                <option value="webdav">WebDAV / Nextcloud</option>
                <option value="s3">S3-compatible (Bearer token)</option>
                <option value="local_path">{{ t('settings.backupLocalPath', 'Percorso locale / NAS montato') }}</option>
              </select>
            </div>
            <div v-if="backupForm.destination_type !== 'local_path'" class="form-group">
              <label class="form-label" for="backup-endpoint">{{ t('settings.backupEndpoint', 'Endpoint HTTPS') }}</label>
              <input id="backup-endpoint" v-model="backupForm.endpoint" type="url" class="maint-input" placeholder="https://cloud.example.com/remote.php/dav/files/user" />
            </div>
            <div v-if="backupForm.destination_type === 's3'" class="form-group">
              <label class="form-label" for="backup-bucket">{{ t('settings.backupBucket', 'Bucket') }}</label>
              <input id="backup-bucket" v-model="backupForm.bucket" type="text" class="maint-input" />
            </div>
            <div class="form-group">
              <label class="form-label" for="backup-path">{{ backupForm.destination_type === 'local_path' ? t('settings.backupLocalPath', 'Percorso locale assoluto') : t('settings.backupRemotePath', 'Cartella remota') }}</label>
              <input id="backup-path" v-model="backupForm.path" type="text" class="maint-input" :placeholder="backupForm.destination_type === 'local_path' ? '/mnt/domus-backups' : '/DomusBackups'" />
            </div>
            <template v-if="backupForm.destination_type === 'webdav'">
              <div class="form-group">
                <label class="form-label" for="backup-username">{{ t('settings.backupUsername', 'Nome utente') }}</label>
                <input id="backup-username" v-model="backupForm.username" type="text" autocomplete="username" class="maint-input" placeholder="Username salvato: lascia vuoto per mantenerlo" />
              </div>
              <div class="form-group">
                <label class="form-label" for="backup-password">{{ t('settings.backupPassword', 'Password WebDAV') }}</label>
                <input id="backup-password" v-model="backupForm.password" type="password" autocomplete="new-password" class="maint-input" :placeholder="remoteBackupConfig?.credentials_configured ? t('settings.backupSecretKeep', 'Segreto già salvato: lascia vuoto per mantenerlo') : t('settings.backupPassword', 'Password WebDAV')" />
              </div>
            </template>
            <div v-if="backupForm.destination_type === 'webdav' || backupForm.destination_type === 's3'" class="form-group">
              <label class="form-label" for="backup-token">{{ t('settings.backupBearerToken', 'Bearer token (opzionale per WebDAV; richiesto per S3-compatible)') }}</label>
              <input id="backup-token" v-model="backupForm.token" type="password" autocomplete="new-password" class="maint-input" :placeholder="remoteBackupConfig?.credentials_configured ? t('settings.backupSecretKeep', 'Segreto già salvato: lascia vuoto per mantenerlo') : t('settings.backupBearerToken', 'Bearer token')" />
            </div>
            <div class="form-group">
              <label class="form-label" for="backup-passphrase">{{ t('settings.backupPassphrase', 'Passphrase di cifratura archivio') }}</label>
              <input id="backup-passphrase" v-model="backupForm.passphrase" type="password" autocomplete="new-password" class="maint-input" :placeholder="remoteBackupConfig?.passphrase_configured ? t('settings.backupSecretKeep', 'Segreto già salvato: lascia vuoto per mantenerlo') : t('settings.backupPassphrase', 'Passphrase di cifratura')" />
            </div>
            <div class="form-group">
              <label class="form-label" for="backup-retention">{{ t('settings.backupRetention', 'Giorni di conservazione') }}</label>
              <input id="backup-retention" v-model.number="backupForm.retention_days" type="number" min="1" max="3650" class="maint-input" />
            </div>
            <div class="form-group">
              <label class="form-label" for="backup-interval">{{ t('settings.backupIntervalHours', 'Intervallo tra i backup (ore)') }}</label>
              <input id="backup-interval" v-model.number="backupForm.interval_hours" type="number" min="1" max="8760" step="1" class="maint-input" />
              <span class="theme-desc">{{ t('settings.backupIntervalHint', 'La pianificazione viene aggiornata subito dopo il salvataggio.') }}</span>
            </div>
          </div>
          <p v-if="backupConfigError" class="backup-config-error" role="alert">{{ backupConfigError }}</p>
          <div class="action-buttons-pair mt-2">
            <button type="button" class="btn-backup-action secondary" :disabled="isSavingBackupConfig || isBackupConfigLoading" @click="saveRemoteBackupConfig">
              <Check :size="15" :class="{ 'spin-anim': isSavingBackupConfig }" />
              <span>{{ isSavingBackupConfig ? t('common.saving', 'Salvataggio…') : t('settings.saveBackupConfig', 'Salva configurazione') }}</span>
            </button>
            <button
              type="button"
              class="btn-backup-action primary"
              :disabled="isBackingUp || isBackupConfigLoading || !remoteBackupConfig?.enabled || !remoteBackupConfig?.scheduler_available"
              @click="triggerCreateBackup"
            >
              <Download :size="15" :class="{ 'spin-anim': isBackingUp }" />
              <span>{{ isBackingUp ? t('settings.backupRunning', 'Sincronizzazione...') : t('settings.backupSyncAction', 'Esegui backup adesso') }}</span>
            </button>
          </div>
          <div v-if="backupRecords.length > 0" class="backup-records-list mt-3">
            <span class="text-xs text-dim">{{ t('settings.lastSnapshots') }}</span>
            <div v-for="rec in backupRecords" :key="rec.id" class="backup-rec-item">
              <span class="rec-filename font-mono">{{ rec.filename }}</span>
              <span class="rec-status-badge">{{ rec.status }}</span>
            </div>
          </div>
          <p v-else class="theme-desc">{{ t('settings.noBackupRecords', 'Nessun backup registrato.') }}</p>
        </div>
      </div>

      <!-- Vacation Presence Simulator Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-emerald"><Plane :size="20" /></div>
          <div class="title-with-refresh">
            <h3 class="card-title">{{ t('settings.vacationTitle') }}</h3>
            <span
              class="status-indicator-badge"
              :class="isVacationActive === null ? 'badge-warning' : isVacationActive ? 'badge-online' : 'badge-offline'"
            >
              {{ isVacationLoading
                ? t('common.loading')
                : isVacationActive === null
                  ? t('settings.vacationUnknown', 'Stato non disponibile')
                  : isVacationActive ? t('common.active', 'Attiva') : t('common.disabled', 'Disattivata') }}
            </span>
          </div>
        </div>
        <div class="profile-details">
          <p class="theme-desc">{{ t('settings.vacationLightingDescription', { minutes: vacationJitter }) }}</p>
          <div class="detail-row mt-2">
            <span class="detail-label">{{ t('settings.vacationStatus') }}</span>
            <button
              type="button"
              :class="['btn-toggle-vacation', { active: isVacationActive === true }]"
              :disabled="isVacationLoading || isVacationUpdating || isVacationActive === null"
              @click="toggleVacationMode"
            >
              <span>
                {{ isVacationLoading
                  ? t('common.loading')
                  : isVacationUpdating
                    ? t('common.saving', 'Salvataggio...')
                    : isVacationActive === true
                      ? t('settings.disableVacation', 'Disattiva simulazione')
                      : isVacationActive === false
                        ? t('settings.enableVacation', 'Attiva modalità vacanza')
                        : t('settings.vacationUnknown', 'Stato non disponibile') }}
              </span>
            </button>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.timeJitter') }}</span>
            <span class="detail-value font-mono text-cyan">&plusmn;{{ vacationJitter }} minuti</span>
          </div>
          <div class="detail-row">
            <span class="detail-label">{{ t('settings.learningPattern') }}</span>
            <span class="detail-value font-mono">{{ t('settings.learningDays') }}</span>
          </div>
        </div>
      </div>

      <!-- Live RF Mesh & Device Health Card -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-cyan"><Wifi :size="20" /></div>
          <div class="title-with-refresh">
            <h3 class="card-title">{{ t('settings.rfHealthTitle') }}</h3>
            <span v-if="weakNodesCount > 0" class="badge-warning-mini">
              {{ weakNodesCount }} {{ t('settings.rfWarnings', 'avvisi') }}
            </span>
            <button
              type="button" class="refresh-icon-btn" :title="t('common.refresh')"
              :aria-label="t('common.refresh')" :disabled="isRFLoading" @click="loadRFHealth"
            >
              <RefreshCw :size="15" :class="{ spinning: isRFLoading }" />
            </button>
          </div>
        </div>
        <div class="profile-details">
          <p class="theme-desc">{{ t('settings.batteryDiagnosticsDescription') }}</p>
          <div v-if="isRFLoading" class="metrics-loading"><span>{{ t('common.loading') }}</span></div>
          <p v-else-if="rfLoadFailed" class="theme-desc">
            {{ t('settings.rfUnavailable', 'Diagnostica radio non disponibile. Verifica l’integrazione mesh.') }}
          </p>
          <p v-if="!isRFLoading && rfUnavailableProtocols.length > 0 && !rfLoadFailed" class="theme-desc">
            {{ t('settings.rfProtocolUnavailable', { protocols: rfUnavailableProtocols.join(', ') }) }}
          </p>
          <p v-else-if="rfNodes.length === 0" class="theme-desc">
            {{ t('settings.rfNoData', 'Nessun dispositivo mesh rilevato dalle integrazioni configurate.') }}
          </p>
          <div v-else class="rf-nodes-list">
            <div v-for="node in rfNodes" :key="node.id" class="rf-node-item">
              <div class="rf-node-header">
                <strong>{{ node.name }}</strong>
                <span class="rf-proto-tag">{{ node.protocol }}</span>
              </div>
              <div class="rf-node-metrics">
                <span v-if="node.lqi !== undefined" :class="['rf-lqi-badge', node.lqi < 50 ? 'lqi-weak' : 'lqi-good']">
                  LQI: {{ node.lqi }}/255
                </span>
                <span v-if="node.battery !== undefined" :class="['rf-battery-badge', node.battery < 15 ? 'bat-low' : 'bat-ok']">
                  <Battery :size="13" /><span>{{ node.battery }}%</span>
                </span>
                <span v-if="node.rssi !== undefined" class="rf-proto-tag">RSSI {{ node.rssi }} dBm</span>
                <span v-if="node.thread_link_quality !== undefined" class="rf-proto-tag">Thread LQ {{ node.thread_link_quality }}/3</span>
                <span v-if="node.lqi === undefined && node.battery === undefined && node.rssi === undefined && node.thread_link_quality === undefined" class="theme-desc">
                  {{ t('settings.rfMetricsUnknown', 'Metriche radio non esposte dal dispositivo') }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Live Water Meter and Leak Monitoring -->
      <div class="settings-card glass-card">
        <div class="card-header">
          <div class="icon-box text-cyan"><Droplet :size="20" /></div>
          <div class="title-with-refresh">
            <h3 class="card-title">{{ t('settings.waterAnomalyTitle') }}</h3>
            <span
              class="status-indicator-badge"
              :class="waterMonitorStatus.status === 'active' ? 'badge-online' : 'badge-warning'"
            >
              {{ isWaterStatusLoading
                ? t('common.loading')
                : waterMonitorStatus.status === 'active'
                  ? t('settings.waterMonitoringActive', 'Monitoraggio attivo')
                  : waterMonitorStatus.status === 'not_configured'
                    ? t('settings.waterNotConfigured', 'Sensore non configurato')
                    : waterMonitorStatus.status === 'stale'
                      ? t('settings.waterSensorStale', 'Dato non aggiornato')
                      : t('settings.waterSensorUnavailable', 'Sensore non disponibile') }}
            </span>
          </div>
        </div>
        <div class="profile-details">
          <p class="theme-desc">
            {{ waterMonitorStatus.status === 'active'
              ? t('settings.waterFlowLive', 'Portata rilevata dal sensore configurato.')
              : waterMonitorStatus.status === 'not_configured'
                ? t('settings.waterSetupHint', 'Configura DOMUS_WATER_FLOW_ENTITY con una entity la cui misura sia una portata in L/min o m³/h. I contatori cumulativi non sono sufficienti per rilevare il flusso continuo.')
                : waterMonitorStatus.status === 'stale'
                  ? t('settings.waterStaleHint', 'L’ultima misura del contatore è più vecchia di due minuti. Il rilevamento perdite è in pausa finché non arrivano nuovi dati.')
                  : t('settings.waterUnavailableHint', 'La entity del contatore non è disponibile o non contiene una portata numerica valida.') }}
          </p>
          <div v-if="waterMonitorStatus.status === 'active'" class="detail-row">
            <span class="detail-label">{{ t('settings.waterMeterEntity', 'Sensore') }}</span>
            <span class="detail-value font-mono">{{ waterMonitorStatus.entity_key }}</span>
          </div>
          <div v-if="waterMonitorStatus.status === 'active'" class="detail-row">
            <span class="detail-label">{{ t('settings.currentWaterFlow', 'Portata attuale') }}</span>
            <span class="detail-value text-cyan font-semibold">{{ waterMonitorStatus.flow_l_min?.toFixed(2) }} L/min</span>
          </div>
          <div v-if="waterMonitorStatus.status === 'active' && waterMonitorStatus.last_seen_at" class="detail-row">
            <span class="detail-label">{{ t('settings.lastWaterReading', 'Ultima misura') }}</span>
            <span class="detail-value">{{ new Date(waterMonitorStatus.last_seen_at).toLocaleString() }}</span>
          </div>
          <button type="button" class="refresh-icon-btn" :disabled="isWaterStatusLoading" @click="loadWaterStatus">
            <RefreshCw :size="15" :class="{ spinning: isWaterStatusLoading }" />
            {{ t('common.refresh') }}
          </button>
        </div>
      </div>
    </div>

    <!-- 2FA Setup Modal -->
    <TwoFactorModal
      v-if="showTwoFactorModal"
      :secret="twoFactorData.secret"
      :qr-url="twoFactorData.qr_url"
      :initial-backup-codes="twoFactorData.backup_codes"
      @close="showTwoFactorModal = false"
      @enabled="isTwoFactorEnabled = true"
    />
  </div>
</template>

<style scoped>
.backup-config-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 240px), 1fr));
  gap: 14px;
  margin-top: 16px;
}
.backup-config-grid .form-group {
  min-width: 0;
}
.backup-config-grid .maint-input {
  width: 100%;
  min-width: 0;
}
.backup-config-readiness {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 16px;
  color: var(--text-muted);
  font-size: 0.8rem;
}
.backup-config-error {
  padding: 10px 12px;
  border: 1px solid var(--color-danger, #ef4444);
  border-radius: var(--radius-md);
  color: var(--text-main);
  background: var(--bg-surface);
}

.settings-view {
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.header-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.section-title {
  font-size: 24px;
  font-weight: 700;
  color: var(--text-main);
  margin-bottom: 4px;
}

.section-subtitle {
  font-size: 14px;
  color: var(--text-muted);
}

.settings-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 360px), 1fr));
  gap: 20px;
}

 .settings-card {
  min-width: 0;
  padding: 24px;
  border-radius: var(--radius-xl);
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.card-header {
  display: flex;
  align-items: center;
  gap: 12px;
}

.title-with-refresh {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
}

.refresh-icon-btn {
  background: transparent;
  border: none;
  color: #64748b;
  cursor: pointer;
  padding: 4px;
  border-radius: 6px;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: all 0.2s;
}

.refresh-icon-btn:hover {
  color: #f8fafc;
  background: rgba(255, 255, 255, 0.05);
}

.spinning {
  animation: spin 0.8s linear infinite;
}

.icon-box {
  width: 40px;
  height: 40px;
  border-radius: var(--radius-md);
  background: rgba(255, 255, 255, 0.05);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--color-primary);
}

.text-cyan { color: #06b6d4; }
.text-emerald { color: #10b981; }

.card-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--text-main);
}

.profile-details {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.detail-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 8px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.05);
}

.detail-label {
  font-size: 13px;
  color: var(--text-muted);
}

.detail-value {
  font-size: 13px;
  color: var(--text-main);
}

.font-mono {
  font-family: monospace;
}

.text-dim {
  color: #64748b;
  font-size: 11px;
}

.role-badge {
  padding: 2px 8px;
  border-radius: var(--radius-full);
  background: rgba(56, 189, 248, 0.15);
  color: var(--color-primary);
  font-size: 11px;
  font-weight: 600;
  text-transform: uppercase;
}

.status-indicator-badge {
  padding: 2px 8px;
  border-radius: var(--radius-full);
  font-size: 12px;
  font-weight: 500;
}

.badge-online {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
}

.badge-offline {
  background: rgba(239, 68, 68, 0.15);
  color: #ef4444;
}

.action-row {
  margin-top: 8px;
}

.btn-logout-settings {
  width: 100%;
}

.theme-desc {
  font-size: 13px;
  color: var(--text-muted);
  line-height: 1.5;
  margin: 0;
}

/* Theme Selector Grid */
.theme-selector-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 10px;
  margin-top: 12px;
}

.theme-card-btn {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  background: var(--bg-surface);
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  color: var(--text-main);
  cursor: pointer;
  text-align: left;
  transition: all 0.2s ease;
}

.theme-card-btn:hover {
  background: var(--bg-surface-hover);
  border-color: var(--primary);
  transform: translateY(-1px);
}

.theme-card-btn.active {
  background: var(--primary-light);
  border-color: var(--primary);
  box-shadow: 0 0 12px var(--primary-light);
}

.theme-swatch-box {
  width: 34px;
  height: 34px;
  border-radius: var(--radius-sm);
  border: 2px solid;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.theme-btn-info {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.theme-btn-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-main);
}

.theme-btn-desc {
  font-size: 11px;
  color: var(--text-muted);
  line-height: 1.3;
}

.theme-check-icon {
  color: var(--primary);
  flex-shrink: 0;
}

/* Language Selector */
.language-selector {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(135px, 1fr));
  gap: 10px;
  margin-top: 12px;
}

.lang-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 10px 12px;
  background: var(--bg-surface);
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  color: var(--text-muted);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.2s ease;
}

.lang-btn:hover {
  background: var(--bg-surface-hover);
  border-color: var(--primary);
  color: var(--text-main);
}

.lang-btn.active {
  background: var(--primary-light);
  border-color: var(--primary);
  color: var(--primary);
  font-weight: 600;
}

.lang-flag {
  font-size: 16px;
}

.lang-name {
  font-weight: 500;
}

.lang-subcode {
  font-size: 11px;
  color: var(--text-muted);
}

.metrics-loading {
  padding: 1rem;
  text-align: center;
  color: #64748b;
  font-size: 0.9rem;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

.temp-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: var(--radius-full);
  font-size: 12px;
  font-weight: 600;
}

.temp-normal {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
}

.temp-warning {
  background: rgba(245, 158, 11, 0.15);
  color: #f59e0b;
}

.temp-danger {
  background: rgba(239, 68, 68, 0.2);
  color: #ef4444;
}

.badge-warning {
  background: rgba(245, 158, 11, 0.15);
  color: #f59e0b;
}

.badge-maint-active {
  background: rgba(245, 158, 11, 0.2);
  color: #f59e0b;
  border: 1px solid rgba(245, 158, 11, 0.4);
}

.badge-maint-inactive {
  background: rgba(100, 116, 139, 0.15);
  color: #94a3b8;
}

.metric-progress-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.mb-1 {
  margin-bottom: 2px;
}

.progress-bar-track {
  width: 100%;
  height: 6px;
  background: rgba(255, 255, 255, 0.08);
  border-radius: 3px;
  overflow: hidden;
}

.progress-bar-fill {
  height: 100%;
  border-radius: 3px;
  transition: width 0.4s ease;
}

.memory-fill {
  background: linear-gradient(90deg, #06b6d4, #3b82f6);
}

.disk-fill {
  background: linear-gradient(90deg, #10b981, #06b6d4);
}

.slot-badge-group {
  display: flex;
  align-items: center;
  gap: 8px;
}

.maint-select,
.maint-textarea {
  width: 100%;
  padding: 8px 12px;
  background: var(--bg-surface);
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  color: var(--text-main);
  font-size: 13px;
}

.maint-select:focus,
.maint-textarea:focus {
  outline: none;
  border-color: #f59e0b;
}

.maint-textarea {
  resize: vertical;
}

.countdown-value {
  font-size: 14px;
  font-weight: 600;
}

.w-full {
  width: 100%;
}

.ota-list, .tags-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-top: 10px;
}

.ota-row, .tag-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 10px 14px;
  background: rgba(255, 255, 255, 0.03);
  border-radius: 8px;
}

.ota-info, .tag-info {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.btn-upgrade {
  background: var(--primary);
  border: none;
  color: #fff;
  padding: 6px 12px;
  border-radius: 6px;
  font-size: 0.75rem;
  font-weight: 600;
  cursor: pointer;
}

.status-up-to-date {
  display: flex;
  align-items: center;
  gap: 4px;
  color: #10b981;
  font-size: 0.75rem;
  font-weight: 600;
}

.btn-test-scan {
  background: rgba(245, 158, 11, 0.15);
  border: 1px solid rgba(245, 158, 11, 0.3);
  color: #f59e0b;
  padding: 6px 12px;
  border-radius: 6px;
  font-size: 0.75rem;
  font-weight: 600;
  cursor: pointer;
}

/* High Availability Failover Dual-Hub */
.ha-card-title-group {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  flex-wrap: wrap;
  gap: 0.5rem;
}

.ha-role-badge {
  font-size: 0.7rem;
  font-weight: 700;
  padding: 0.2rem 0.55rem;
  border-radius: 0.4rem;
  letter-spacing: 0.04em;
}

.ha-role-badge.leader {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
  border: 1px solid rgba(16, 185, 129, 0.3);
}

.ha-role-badge.standby {
  background: rgba(245, 158, 11, 0.15);
  color: #f59e0b;
  border: 1px solid rgba(245, 158, 11, 0.3);
}

.ha-cluster-details {
  display: flex;
  flex-direction: column;
  gap: 0.65rem;
  margin-top: 1rem;
  background: rgba(255, 255, 255, 0.02);
  border: 1px solid rgba(255, 255, 255, 0.05);
  border-radius: 0.65rem;
  padding: 0.85rem 1rem;
}

.ha-detail-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 0.8rem;
  gap: 1rem;
  flex-wrap: wrap;
}

.ha-lbl {
  color: var(--text-muted);
}

.ha-val {
  color: #f1f5f9;
  font-weight: 500;
  display: flex;
  align-items: center;
  gap: 0.35rem;
}

.status-dot-active {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #10b981;
  box-shadow: 0 0 6px #10b981;
}

.ha-actions-row {
  margin-top: 1rem;
  display: flex;
  justify-content: flex-end;
}

.btn-ha-promote {
  display: flex;
  align-items: center;
  gap: 0.45rem;
  background: rgba(99, 102, 241, 0.15);
  color: #818cf8;
  border: 1px solid rgba(99, 102, 241, 0.3);
  padding: 0.5rem 0.9rem;
  border-radius: 0.55rem;
  font-size: 0.75rem;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s ease;
}

.btn-ha-promote:hover:not(:disabled) {
  background: rgba(99, 102, 241, 0.25);
  color: #ffffff;
}

.btn-ha-promote:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.two-factor-controls {
  display: flex;
  align-items: center;
  gap: 10px;
}

.two-factor-pill {
  font-size: 11px;
  font-weight: 600;
  padding: 3px 8px;
  border-radius: 9999px;
  background: rgba(239, 68, 68, 0.15);
  color: #f87171;
  border: 1px solid rgba(239, 68, 68, 0.3);
  text-transform: uppercase;
  letter-spacing: 0.05em;
}

.two-factor-pill.enabled {
  background: rgba(16, 185, 129, 0.15);
  color: #34d399;
  border-color: rgba(16, 185, 129, 0.3);
}

.btn-2fa-action {
  background: var(--surface);
  border: 1px solid var(--border);
  color: var(--text-main);
  padding: 4px 10px;
  border-radius: var(--radius-sm);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.2s ease;
  min-height: 44px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.btn-2fa-action:hover {
  background: var(--surface-hover);
  border-color: var(--primary);
  color: var(--primary);
}

.btn-2fa-action.disable:hover {
  border-color: #ef4444;
  color: #ef4444;
}

/* Disaster Recovery & Encrypted Backup Styles */
.maint-input {
  width: 100%;
  padding: 8px 12px;
  border-radius: var(--radius-md);
  background: rgba(0, 0, 0, 0.2);
  border: 1px solid var(--border-card);
  color: var(--text-main);
  font-size: 13px;
  outline: none;
}

.maint-input:focus {
  border-color: var(--primary);
}

.action-buttons-pair {
  display: flex;
  gap: 10px;
}

.btn-backup-action {
  flex: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: var(--radius-md);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: all var(--transition-fast);
  border: none;
}

.btn-backup-action.primary {
  background: var(--primary);
  color: #ffffff;
}

.btn-backup-action.primary:hover:not(:disabled) {
  background: var(--primary-hover, #0284c7);
}

.btn-backup-action.secondary {
  background: var(--bg-surface-hover);
  border: 1px solid var(--border-card);
  color: var(--text-main);
}

.btn-backup-action.secondary:hover:not(:disabled) {
  background: var(--bg-surface);
  border-color: var(--text-muted);
}

.btn-backup-action:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.backup-records-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-top: 8px;
  border-top: 1px solid var(--border-subtle);
}

.backup-rec-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 10px;
  border-radius: var(--radius-sm);
  background: rgba(0, 0, 0, 0.15);
  font-size: 11px;
}

.rec-filename {
  color: var(--text-dim);
}

.rec-status-badge {
  color: var(--color-success);
  font-weight: 600;
  text-transform: uppercase;
}

/* Vacation Presence Simulator Styles */
.btn-toggle-vacation {
  padding: 7px 14px;
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  border: 1px solid var(--border-card);
  color: var(--text-main);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: all var(--transition-fast);
}

.btn-toggle-vacation.active {
  background: rgba(16, 185, 129, 0.2);
  border-color: #10b981;
  color: #10b981;
}

/* RF Mesh & Device Health Styles */
.badge-warning-mini {
  font-size: 11px;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: var(--radius-full);
  background: rgba(245, 158, 11, 0.15);
  color: #f59e0b;
  border: 1px solid rgba(245, 158, 11, 0.3);
}

.rf-nodes-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.rf-node-item {
  padding: 10px 14px;
  border-radius: var(--radius-md);
  background: rgba(255, 255, 255, 0.03);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.rf-node-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  color: var(--text-main);
}

.rf-proto-tag {
  font-size: 10px;
  font-family: var(--font-mono);
  padding: 1px 6px;
  border-radius: var(--radius-sm);
  background: rgba(14, 165, 233, 0.15);
  color: var(--primary);
}

.rf-node-metrics {
  display: flex;
  align-items: center;
  gap: 8px;
}

.rf-lqi-badge {
  font-size: 11px;
  font-family: var(--font-mono);
  padding: 2px 8px;
  border-radius: var(--radius-sm);
}

.rf-lqi-badge.lqi-good {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
}

.rf-lqi-badge.lqi-weak {
  background: rgba(239, 68, 68, 0.15);
  color: #ef4444;
  font-weight: 700;
}

.rf-battery-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  padding: 2px 8px;
  border-radius: var(--radius-sm);
}

.rf-battery-badge.bat-ok {
  background: rgba(255, 255, 255, 0.05);
  color: var(--text-dim);
}

.rf-battery-badge.bat-low {
  background: rgba(239, 68, 68, 0.2);
  color: #f87171;
  font-weight: 700;
  animation: pulse-low 1.5s ease-in-out infinite;
}

@keyframes pulse-low {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.6; }
}

.rf-recommendation-box {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: #fbbf24;
  background: rgba(245, 158, 11, 0.1);
  padding: 5px 8px;
  border-radius: var(--radius-sm);
}

/* Water Valve Toggle */
.btn-valve-toggle {
  padding: 7px 14px;
  border-radius: var(--radius-md);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: all var(--transition-fast);
  border: none;
}

.btn-valve-toggle.open {
  background: rgba(239, 68, 68, 0.2);
  color: #f87171;
  border: 1px solid rgba(239, 68, 68, 0.4);
}

.btn-valve-toggle.open:hover {
  background: #ef4444;
  color: #ffffff;
}

.btn-valve-toggle.closed {
  background: #10b981;
  color: #ffffff;
}

/* Light Theme Contrast Overrides */
[data-theme="light"] .maint-input {
  background: #ffffff;
  border-color: #cbd5e1;
  color: #0f172a;
}

[data-theme="light"] .rf-node-item {
  background: #f8fafc;
  border-color: #e2e8f0;
}

[data-theme="light"] .rf-node-header {
  color: #0f172a;
}

[data-theme="light"] .rf-recommendation-box {
  background: rgba(245, 158, 11, 0.15);
  color: #b45309;
}

[data-theme="light"] .backup-rec-item {
  background: #f1f5f9;
}

[data-theme="light"] .btn-toggle-vacation {
  background: #f1f5f9;
  border-color: #cbd5e1;
  color: #0f172a;
}
</style>
