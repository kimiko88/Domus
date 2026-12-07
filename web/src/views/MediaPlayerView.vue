<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Volume2,
  Play,
  Pause,
  Cast,
  Radio,
  Bluetooth,
  Bell,
  Music,
  Plus,
  Trash2,
  Speaker,
  X,
  CheckCircle,
  AlertCircle,
  Search,
  RefreshCw,
  Square
} from '@lucide/vue'
import { apiClient } from '../api/client'
import type { Area } from '../api/types'

const { t } = useI18n()

type PlayerPlatform = 'cast' | 'airplay' | 'dlna' | 'local' | 'bluetooth'

interface MediaPlayer {
  id: string
  name: string
  platform: PlayerPlatform
  endpoint?: string
  device_id?: string
  state: 'idle' | 'playing' | 'paused' | 'stopped' | 'buffering' | ''
  volume: number
  muted: boolean
  current_title?: string
  current_artist?: string
  current_url?: string
  area_id?: string
  capabilities?: string[]
  control_available?: boolean
  connection_error?: string
  pairing_required?: boolean
  position_seconds?: number
  duration_seconds?: number
}

interface DiscoveredDevice {
  id: string
  name: string
  platform: PlayerPlatform
  endpoint: string
  device_id?: string
  pairing_required?: boolean
  capabilities?: string[]
}

interface BluetoothStatus {
  powered: boolean
  discoverable: boolean
  pairable: boolean
  discovering: boolean
  connected_devices: Array<{ address: string; name: string; paired: boolean; connected: boolean }>
  auto_power_off_minutes: number
  idle_seconds: number
}

interface DiscoveryReport {
  devices?: DiscoveredDevice[]
  errors?: Record<string, string>
}

const players = ref<MediaPlayer[]>([])
const areas = ref<Area[]>([])
const loading = ref(false)
const scanning = ref(false)
const discoveredDevices = ref<DiscoveredDevice[]>([])
const discoveryErrors = ref<Record<string, string>>({})
const discoveryMessage = ref('')
const discoveryError = ref('')
const discoveryAreaID = ref('')
const bluetoothStatus = ref<BluetoothStatus | null>(null)
const bluetoothBusy = ref(false)
const bluetoothError = ref('')
let bluetoothRefreshTimer: ReturnType<typeof setInterval> | undefined

const bluetoothIdleRemainingSeconds = computed(() => {
  const status = bluetoothStatus.value
  if (!status || !status.powered || status.connected_devices.length > 0) return 0
  return Math.max(0, status.auto_power_off_minutes * 60 - status.idle_seconds)
})

const bluetoothIdleLabel = computed(() => {
  const status = bluetoothStatus.value
  if (!status) return ''
  if (!status.powered) return t('media.view.bluetoothOff')
  if (status.connected_devices.length > 0) return t('media.view.bluetoothInUse')
  return t('media.view.bluetoothAutoOffCountdown', {
    minutes: Math.ceil(bluetoothIdleRemainingSeconds.value / 60)
  })
})

// Broadcast is intentionally unavailable until a real TTS pipeline can create an audio URL.
const isBroadcastModalOpen = ref(false)
const broadcastMessage = ref('')
const broadcastStatus = ref('')
const broadcastStatusType = ref<'success' | 'error'>('success')
const commandErrors = ref<Record<string, string>>({})
const mediaURLs = ref<Record<string, string>>({})
const mediaTitles = ref<Record<string, string>>({})
const mediaContentTypes = ref<Record<string, string>>({})
const hasControllablePlayers = computed(() => players.value.some(player => player.control_available === true))

// Manual device registration is a fallback; discovery is the preferred path.
const isAddModalOpen = ref(false)
const newPlayerName = ref('')
const newPlayerPlatform = ref<PlayerPlatform>('cast')
const newPlayerEndpoint = ref('')
const newPlayerDeviceID = ref('')
const newPlayerArea = ref('')
const addError = ref('')
const addSuccess = ref('')

async function fetchPlayers() {
  loading.value = true
  try {
    const [list, areaList] = await Promise.all([
      apiClient.get<MediaPlayer[]>('/api/v1/media/players'),
      apiClient.get<Area[]>('/api/v1/areas').catch(() => [] as Area[])
    ])
    players.value = (list || []).map(player => ({
      ...player,
      control_available: player.control_available === true,
      capabilities: player.capabilities || []
    }))
    areas.value = areaList || []
  } catch {
    players.value = []
  } finally {
    loading.value = false
  }
}

async function fetchBluetoothStatus() {
  try {
    bluetoothStatus.value = await apiClient.get<BluetoothStatus>('/api/v1/media/bluetooth')
    bluetoothError.value = ''
  } catch {
    bluetoothError.value = t('media.view.bluetoothError')
  }
}

async function toggleBluetoothPower() {
  if (!bluetoothStatus.value || bluetoothBusy.value) return
  bluetoothBusy.value = true
  bluetoothError.value = ''
  try {
    bluetoothStatus.value = await apiClient.post<BluetoothStatus>('/api/v1/media/bluetooth/power', {
      powered: !bluetoothStatus.value.powered
    })
  } catch {
    bluetoothError.value = t('media.view.bluetoothPowerError')
    await fetchBluetoothStatus()
  } finally {
    bluetoothBusy.value = false
  }
}

async function toggleBluetoothDiscoverable() {
  if (!bluetoothStatus.value || bluetoothBusy.value || !bluetoothStatus.value.powered) return
  bluetoothBusy.value = true
  bluetoothError.value = ''
  try {
    bluetoothStatus.value = await apiClient.post<BluetoothStatus>('/api/v1/media/bluetooth/discoverable', {
      discoverable: !bluetoothStatus.value.discoverable
    })
  } catch {
    bluetoothError.value = t('media.view.bluetoothDiscoverableError')
    await fetchBluetoothStatus()
  } finally {
    bluetoothBusy.value = false
  }
}

async function discoverDevices() {
  scanning.value = true
  discoveryError.value = ''
  discoveryMessage.value = ''
  discoveryErrors.value = {}
  try {
    const report = await apiClient.post('/api/v1/media/discover', {}) as DiscoveryReport
    discoveredDevices.value = report.devices || []
    discoveryErrors.value = report.errors || {}
    await fetchBluetoothStatus()
    discoveryMessage.value = discoveredDevices.value.length
      ? t('media.view.discoveryFound', { count: discoveredDevices.value.length })
      : t('media.view.discoveryEmpty')
  } catch {
    discoveryError.value = t('media.view.discoveryFailed')
    discoveredDevices.value = []
  } finally {
    scanning.value = false
  }
}

async function addDiscoveredDevice(device: DiscoveredDevice) {
  discoveryError.value = ''
  try {
    if (device.platform === 'bluetooth') {
      await apiClient.post('/api/v1/media/pair-bluetooth', {
        address: device.device_id || device.id
      })
    }
    if (device.pairing_required && device.platform === 'airplay') {
      const pin = window.prompt(t('media.view.enterPairingPIN', { name: device.name }))
      if (!pin?.trim()) return
      await apiClient.post('/api/v1/media/pair-airplay', {
        endpoint: device.endpoint,
        pin: pin.trim()
      })
    }

    await apiClient.post('/api/v1/media/players', {
      name: device.name,
      platform: device.platform,
      endpoint: device.endpoint,
      device_id: device.device_id || device.id,
      area_id: discoveryAreaID.value || undefined
    })
    discoveredDevices.value = discoveredDevices.value.filter(item => item.id !== device.id)
    discoveryMessage.value = t('media.view.deviceAdded', { name: device.name })
    await fetchPlayers()
    await fetchBluetoothStatus()
  } catch {
    discoveryError.value = device.pairing_required
      ? t('media.view.pairingFailed', { name: device.name })
      : t('media.view.deviceAddFailed', { name: device.name })
  }
}

function playerStateLabel(state: string): string {
  switch (state.toLowerCase()) {
    case 'playing': return t('media.playing')
    case 'idle': return t('media.idle')
    case 'paused': return t('media.view.statePaused')
    case 'stopped': return t('media.view.stateStopped')
    case 'buffering': return t('media.view.stateBuffering')
    default: return t('media.view.stateUnknown')
  }
}

function supports(player: MediaPlayer, capability: string): boolean {
  return player.capabilities?.includes(capability) === true
}

function clearCommandError(playerID: string) {
  const remaining = { ...commandErrors.value }
  delete remaining[playerID]
  commandErrors.value = remaining
}

async function playMedia(player: MediaPlayer) {
  if (!player.control_available || !supports(player, 'play')) return
  const url = (mediaURLs.value[player.id] || '').trim()
  if (!url) {
    commandErrors.value = { ...commandErrors.value, [player.id]: t('media.view.mediaURLRequired') }
    return
  }
  try {
    const updated = await apiClient.post('/api/v1/media/players/' + player.id + '/play', {
      media_url: url,
      title: mediaTitles.value[player.id] || undefined,
      content_type: mediaContentTypes.value[player.id] || undefined
    }) as MediaPlayer
    Object.assign(player, updated)
    mediaURLs.value = { ...mediaURLs.value, [player.id]: url }
    clearCommandError(player.id)
  } catch {
    commandErrors.value = { ...commandErrors.value, [player.id]: t('media.view.playbackFailed') }
  }
}

async function setPlayerState(player: MediaPlayer, state: 'playing' | 'paused' | 'stopped') {
  if (!player.control_available || !supports(player, state === 'playing' ? 'play' : state === 'paused' ? 'pause' : 'stop')) return
  try {
    const updated = await apiClient.post('/api/v1/media/players/' + player.id + '/state', { state }) as MediaPlayer
    Object.assign(player, updated)
    clearCommandError(player.id)
  } catch {
    commandErrors.value = { ...commandErrors.value, [player.id]: t('media.view.commandFailed') }
  }
}

async function handleVolumeChange(player: MediaPlayer, e: Event) {
  if (!player.control_available || !supports(player, 'volume')) return
  const val = parseFloat((e.target as HTMLInputElement).value)
  if (!Number.isFinite(val)) return
  try {
    const updated = await apiClient.post('/api/v1/media/players/' + player.id + '/volume', { volume: val }) as MediaPlayer
    Object.assign(player, updated)
    clearCommandError(player.id)
  } catch {
    commandErrors.value = { ...commandErrors.value, [player.id]: t('media.view.commandFailed') }
    await fetchPlayers()
  }
}

async function sendBroadcast() {
  if (!broadcastMessage.value.trim()) return
  broadcastStatusType.value = 'error'
  broadcastStatus.value = t('media.view.broadcastUnavailable')
}

async function createPlayer() {
  if (!newPlayerName.value.trim()) {
    addError.value = t('media.view.nameRequired')
    return
  }
  addError.value = ''
  try {
    await apiClient.post('/api/v1/media/players', {
      name: newPlayerName.value.trim(),
      platform: newPlayerPlatform.value,
      endpoint: newPlayerEndpoint.value.trim() || undefined,
      device_id: newPlayerDeviceID.value.trim() || undefined,
      area_id: newPlayerArea.value || undefined
    })
    addSuccess.value = t('media.view.playerSuccess')
    newPlayerName.value = ''
    newPlayerEndpoint.value = ''
    newPlayerDeviceID.value = ''
    await fetchPlayers()
    setTimeout(() => {
      addSuccess.value = ''
      isAddModalOpen.value = false
    }, 1200)
  } catch {
    addError.value = t('media.view.playerError')
  }
}

async function deletePlayer(id: string, name: string) {
  if (!confirm(t('media.view.confirmDelete', { name }))) return
  try {
    await apiClient.delete('/api/v1/media/players/' + id)
    players.value = players.value.filter(player => player.id !== id)
  } catch (err) {
    console.error(t('media.view.deleteFailed'), err)
  }
}

onMounted(() => {
  fetchPlayers()
  fetchBluetoothStatus()
  bluetoothRefreshTimer = setInterval(() => {
    fetchBluetoothStatus()
  }, 15000)
})

onUnmounted(() => {
  if (bluetoothRefreshTimer !== undefined) clearInterval(bluetoothRefreshTimer)
})
</script>

<template>
  <div class="media-view-container">
    <header class="media-header glass-panel">
      <div class="header-title-box">
        <div class="icon-circle">
          <Music :size="24" class="text-primary" />
        </div>
        <div>
          <h1 class="page-title">{{ t('media.title') }}</h1>
          <p class="page-subtitle">{{ t('media.subtitle') }}</p>
        </div>
      </div>

      <div class="header-actions">
        <button class="discover-btn" :disabled="scanning" @click="discoverDevices">
          <RefreshCw :size="18" :class="{ 'spin': scanning }" />
          <span>{{ scanning ? t('media.view.scanning') : t('media.view.discover') }}</span>
        </button>

        <button class="add-player-btn" @click="isAddModalOpen = true">
          <Plus :size="18" />
          <span>{{ t('media.view.addManual') }}</span>
        </button>

        <button class="broadcast-trigger-btn" disabled :title="t('media.view.broadcastUnavailable')">
          <Bell :size="18" />
          <span>{{ t('media.view.broadcast') }}</span>
        </button>
      </div>
    </header>

    <section class="discovery-panel glass-panel bluetooth-panel" aria-labelledby="bluetooth-title">
      <div class="discovery-heading">
        <div>
          <h2 id="bluetooth-title">{{ t('media.view.bluetoothTitle') }}</h2>
          <p>{{ t('media.view.bluetoothDescription') }}</p>
        </div>
        <div class="header-actions">
          <button class="bluetooth-power-btn" :disabled="bluetoothBusy || !bluetoothStatus" @click="toggleBluetoothPower">
            {{ bluetoothStatus?.powered ? t('media.view.bluetoothOff') : t('media.view.bluetoothOn') }}
          </button>
          <button class="bluetooth-discoverable-btn" :disabled="bluetoothBusy || !bluetoothStatus?.powered" @click="toggleBluetoothDiscoverable">
            {{ bluetoothStatus?.discoverable ? t('media.view.bluetoothHide') : t('media.view.bluetoothMakeVisible') }}
          </button>
        </div>
      </div>
      <p v-if="bluetoothStatus" class="discovery-message" role="status">
        {{ t('media.view.bluetoothConnected') }}: {{ bluetoothStatus.connected_devices.length }}
        <span v-if="bluetoothStatus.connected_devices.length">
          — {{ bluetoothStatus.connected_devices.map(device => device.name || device.address).join(', ') }}
        </span>
        · {{ bluetoothIdleLabel }}
      </p>
      <p v-if="bluetoothError" class="status-banner error" role="alert">
        <AlertCircle :size="18" />
        <span>{{ bluetoothError }}</span>
      </p>
    </section>

    <div v-if="!hasControllablePlayers" class="transport-notice glass-panel" role="status">
      <AlertCircle :size="20" />
      <div>
        <strong>{{ t('media.view.noTransportTitle') }}</strong>
        <p>{{ t('media.view.noTransportHint') }}</p>
      </div>
    </div>

    <section class="discovery-panel glass-panel" aria-labelledby="discovery-title">
      <div class="discovery-heading">
        <div>
          <h2 id="discovery-title">{{ t('media.view.discoveryTitle') }}</h2>
          <p>{{ t('media.view.discoverySubtitle') }}</p>
        </div>
        <div class="discovery-area">
          <label class="sr-only" for="discovery-area">{{ t('media.view.area') }}</label>
          <select id="discovery-area" v-model="discoveryAreaID" class="form-select">
            <option value="">{{ t('media.view.noArea') }}</option>
            <option v-for="area in areas" :key="area.id" :value="area.id">{{ area.name }}</option>
          </select>
        </div>
      </div>

      <p v-if="discoveryMessage" class="discovery-message" role="status">{{ discoveryMessage }}</p>
      <div v-if="discoveryError" class="status-banner error" role="alert">
        <AlertCircle :size="18" />
        <span>{{ discoveryError }}</span>
      </div>
      <div v-if="Object.keys(discoveryErrors).length" class="discovery-errors">
        <p v-for="(message, protocol) in discoveryErrors" :key="protocol">
          <strong>{{ protocol.toUpperCase() }}:</strong> {{ message }}
        </p>
      </div>

      <div v-if="discoveredDevices.length" class="discovered-grid">
        <article v-for="device in discoveredDevices" :key="device.platform + ':' + device.id" class="discovered-device">
          <div class="discovered-device-icon">
            <Cast v-if="device.platform === 'cast'" :size="21" />
            <Radio v-else-if="device.platform === 'airplay'" :size="21" />
            <Bluetooth v-else-if="device.platform === 'bluetooth'" :size="21" />
            <Speaker v-else-if="device.platform === 'local'" :size="21" />
            <Music v-else :size="21" />
          </div>
          <div class="discovered-device-info">
            <strong>{{ device.name }}</strong>
            <span class="platform-badge">{{ device.platform.toUpperCase() }}</span>
            <small>{{ device.endpoint }}</small>
            <small v-if="device.pairing_required" class="pairing-warning">{{ t('media.view.pairingRequired') }}</small>
          </div>
          <button class="device-add-btn" :title="device.pairing_required ? t('media.view.pairingHelp') : t('media.view.addDiscovered')" @click="addDiscoveredDevice(device)">
            <Plus :size="17" />
            <span>{{ device.pairing_required ? t('media.view.pairAndAdd') : t('media.view.addDiscovered') }}</span>
          </button>
        </article>
      </div>
    </section>

    <!-- Registered renderers -->
    <div v-if="players.length === 0" class="empty-players glass-panel">
      <Speaker :size="48" class="empty-icon text-muted" />
      <p class="empty-state">{{ t('media.view.empty') }}</p>
      <p class="empty-sub">{{ t('media.view.emptyDesc') }}</p>
      <button class="discover-empty-btn" :disabled="scanning" @click="discoverDevices">
        <Search :size="18" />
        <span>{{ t('media.view.discover') }}</span>
      </button>
    </div>

    <div v-else class="players-grid">
      <div v-for="p in players" :key="p.id" class="player-card glass-panel">
        <div class="card-head">
          <div class="player-meta">
            <Cast v-if="p.platform === 'cast'" :size="22" class="text-primary" />
            <Radio v-else-if="p.platform === 'airplay'" :size="22" class="text-warning" />
            <Bluetooth v-else-if="p.platform === 'bluetooth'" :size="22" class="text-info" />
            <Speaker v-else-if="p.platform === 'local'" :size="22" class="text-success" />
            <Music v-else :size="22" class="text-info" />
            <div class="player-heading">
              <h3 class="player-name">{{ p.name }}</h3>
              <span class="platform-badge">{{ p.platform.toUpperCase() }}</span>
              <small v-if="p.endpoint" class="player-endpoint">{{ p.endpoint }}</small>
            </div>
          </div>

          <div class="head-right">
            <span v-if="p.control_available" class="state-pill" :class="p.state || 'unknown'">{{ playerStateLabel(p.state) }}</span>
            <span v-else class="state-pill unavailable">{{ t('media.view.registeredOnly') }}</span>
            <button
              class="delete-player-btn"
              :title="t('media.view.deleteTitle')"
              :aria-label="t('media.view.deleteAria')"
              @click="deletePlayer(p.id, p.name)"
            >
              <Trash2 :size="16" />
            </button>
          </div>
        </div>

        <div v-if="!p.control_available && p.connection_error" class="status-banner error" role="status">
          <AlertCircle :size="18" />
          <span>{{ p.connection_error }}</span>
        </div>

        <div class="track-info-box">
          <span class="track-title">{{ p.control_available ? (p.current_title || t('media.view.noTrack')) : t('media.view.trackUnavailable') }}</span>
          <span class="track-artist">{{ p.control_available ? (p.current_artist || t('media.view.ready')) : t('media.view.transportUnavailable') }}</span>
        </div>

        <form class="player-play-form" @submit.prevent="playMedia(p)">
          <label class="form-label" :for="'media-url-' + p.id">{{ t('media.view.playURL') }}</label>
          <input
            :id="'media-url-' + p.id"
            v-model="mediaURLs[p.id]"
            type="url"
            class="form-input"
            :disabled="!p.control_available || !supports(p, 'play')"
            :placeholder="t('media.view.playURLPlaceholder')"
            required
          />
          <div class="player-play-options">
            <input
              v-model="mediaTitles[p.id]"
              type="text"
              class="form-input"
              :disabled="!p.control_available || !supports(p, 'play')"
              :placeholder="t('media.view.trackTitleOptional')"
              :aria-label="t('media.view.trackTitleOptional')"
            />
            <select
              v-model="mediaContentTypes[p.id]"
              class="form-select"
              :disabled="!p.control_available || !supports(p, 'play')"
              :aria-label="t('media.view.contentType')"
            >
              <option value="">{{ t('media.view.autoContentType') }}</option>
              <option value="audio/mpeg">MP3</option>
              <option value="audio/wav">WAV</option>
              <option value="audio/flac">FLAC</option>
              <option value="audio/ogg">OGG</option>
            </select>
          </div>
          <button class="player-play-submit" type="submit" :disabled="!p.control_available || !supports(p, 'play')">
            <Play :size="16" />
            <span>{{ t('media.view.play') }}</span>
          </button>
        </form>

        <div class="player-controls-row">
          <div class="player-transport-actions">
            <button
              v-if="p.state !== 'playing' && mediaURLs[p.id] && supports(p, 'play')"
              class="transport-btn"
              :disabled="!p.control_available"
              :title="t('media.view.resume')"
              @click="setPlayerState(p, 'playing')"
            >
              <Play :size="17" />
              <span>{{ t('media.view.resume') }}</span>
            </button>
            <button
              v-if="p.state === 'playing' && supports(p, 'pause')"
              class="transport-btn"
              :disabled="!p.control_available"
              :title="t('media.view.pause')"
              @click="setPlayerState(p, 'paused')"
            >
              <Pause :size="17" />
              <span>{{ t('media.view.pause') }}</span>
            </button>
            <button
              v-if="supports(p, 'stop')"
              class="transport-btn stop"
              :disabled="!p.control_available"
              :title="t('media.view.stop')"
              @click="setPlayerState(p, 'stopped')"
            >
              <Square :size="15" />
              <span>{{ t('media.view.stop') }}</span>
            </button>
          </div>

          <div v-if="supports(p, 'volume')" class="volume-slider-group">
            <Volume2 :size="18" class="vol-icon" />
            <input
              type="range"
              min="0"
              max="1"
              step="0.05"
              :value="p.control_available ? p.volume : 0"
              :disabled="!p.control_available"
              :aria-label="t('media.view.volume')"
              class="vol-slider"
              @change="handleVolumeChange(p, $event)"
            />
            <span class="vol-percent">{{ p.control_available ? Math.round(p.volume * 100) + '%' : '—' }}</span>
          </div>
          <span v-else class="volume-unavailable">{{ t('media.view.volumeUnavailable') }}</span>
        </div>

        <div v-if="commandErrors[p.id]" class="status-banner error" role="status">
          <AlertCircle :size="18" />
          <span>{{ commandErrors[p.id] }}</span>
        </div>
      </div>
    </div>

    <!-- Announcement Modal -->
    <div v-if="isBroadcastModalOpen" class="modal-backdrop" @click="isBroadcastModalOpen = false">
      <div class="modal-dialog" @click.stop>
        <div class="modal-top">
          <div class="modal-title-box">
            <div class="modal-icon-badge warning">
              <Bell :size="20" />
            </div>
            <h3>{{ t('media.view.broadcastTitle') }}</h3>
          </div>
          <button class="close-btn" :aria-label="t('media.view.close')" @click="isBroadcastModalOpen = false">
            <X :size="18" />
          </button>
        </div>

        <p class="modal-desc">
          {{ t('media.view.broadcastDesc') }}
        </p>

        <div class="form-group">
          <label class="form-label" for="broadcast-text">{{ t('media.view.message') }}</label>
          <textarea
            id="broadcast-text"
            v-model="broadcastMessage"
            class="broadcast-textarea"
            rows="3"
            :placeholder="t('media.view.messagePlaceholder')"
          />
        </div>

        <div v-if="broadcastStatus" class="status-banner" :class="broadcastStatusType" role="status">
          <CheckCircle v-if="broadcastStatusType === 'success'" :size="18" />
          <AlertCircle v-else :size="18" />
          <span>{{ broadcastStatus }}</span>
        </div>

        <div class="modal-actions">
          <button class="btn-cancel" @click="isBroadcastModalOpen = false">{{ t('media.view.cancel') }}</button>
          <button class="btn-send" :disabled="!hasControllablePlayers" @click="sendBroadcast">{{ t('media.view.send') }}</button>
        </div>
      </div>
    </div>

    <!-- Add Media Player Modal -->
    <div v-if="isAddModalOpen" class="modal-backdrop" @click="isAddModalOpen = false">
      <div class="modal-dialog" @click.stop>
        <div class="modal-top">
          <div class="modal-title-box">
            <div class="modal-icon-badge primary">
              <Plus :size="20" />
            </div>
            <h3>{{ t('media.view.addTitle') }}</h3>
          </div>
          <button class="close-btn" :aria-label="t('media.view.closeWindow')" @click="isAddModalOpen = false">
            <X :size="18" />
          </button>
        </div>

        <p class="modal-desc">
          {{ t('media.view.addDesc') }}
        </p>

        <form class="modal-form" @submit.prevent="createPlayer">
          <div class="form-group">
            <label class="form-label" for="player-name">{{ t('media.view.speakerName') }}</label>
            <input
              id="player-name"
              v-model="newPlayerName"
              type="text"
              class="form-input"
              :placeholder="t('media.view.speakerPlaceholder')"
              required
            />
          </div>

          <div class="form-row">
            <div class="form-group">
              <label class="form-label" for="player-platform">{{ t('media.view.platform') }}</label>
              <select id="player-platform" v-model="newPlayerPlatform" class="form-select">
                <option value="cast">{{ t('media.view.cast') }}</option>
                <option value="airplay">{{ t('media.view.airplay') }}</option>
                <option value="dlna">{{ t('media.view.dlna') }}</option>
                <option value="local">{{ t('media.view.local') }}</option>
                <option value="bluetooth">{{ t('media.view.bluetooth') }}</option>
              </select>
            </div>

            <div class="form-group">
              <label class="form-label" for="player-area">{{ t('media.view.area') }}</label>
              <select id="player-area" v-model="newPlayerArea" class="form-select">
                <option value="">{{ t('media.view.noArea') }}</option>
                <option v-for="area in areas" :key="area.id" :value="area.id">{{ area.name }}</option>
              </select>
            </div>
          </div>

          <div class="form-group">
            <label class="form-label" for="player-endpoint">{{ t('media.view.endpoint') }}</label>
            <input
              id="player-endpoint"
              v-model="newPlayerEndpoint"
              type="text"
              class="form-input"
              :placeholder="t('media.view.endpointPlaceholder')"
              autocomplete="off"
            />
            <p class="field-hint">{{ t('media.view.endpointHint') }}</p>
          </div>

          <div class="form-group">
            <label class="form-label" for="player-device-id">{{ t('media.view.deviceID') }}</label>
            <input
              id="player-device-id"
              v-model="newPlayerDeviceID"
              type="text"
              class="form-input"
              :placeholder="t('media.view.deviceIDPlaceholder')"
              autocomplete="off"
            />
          </div>

          <div v-if="addError" class="status-banner error">
            <AlertCircle :size="18" />
            <span>{{ addError }}</span>
          </div>

          <div v-if="addSuccess" class="status-banner success">
            <CheckCircle :size="18" />
            <span>{{ addSuccess }}</span>
          </div>

          <div class="modal-actions">
            <button type="button" class="btn-cancel" @click="isAddModalOpen = false">{{ t('media.view.cancel') }}</button>
            <button type="submit" class="btn-primary">{{ t('media.view.saveDb') }}</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>

<style scoped>
.media-view-container {
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.media-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 22px 28px;
  border-radius: var(--radius-xl, 20px);
  background: var(--bg-surface);
  border: 1.5px solid var(--border-card);
  box-shadow: var(--shadow-sm);
  flex-wrap: wrap;
  gap: 16px;
}

.header-title-box {
  display: flex;
  align-items: center;
  gap: 16px;
}

.icon-circle {
  width: 50px;
  height: 50px;
  border-radius: 14px;
  background: rgba(14, 165, 233, 0.15);
  display: flex;
  align-items: center;
  justify-content: center;
}

.page-title {
  font-size: 1.45rem;
  font-weight: 700;
  margin: 0;
  color: var(--text-main);
}

.page-subtitle {
  font-size: 0.88rem;
  color: var(--text-muted);
  margin: 4px 0 0;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.discover-btn,
.discover-empty-btn,
.bluetooth-power-btn,
.bluetooth-discoverable-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 44px;
  padding: 10px 16px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-md);
  background: var(--bg-surface-elevated);
  color: var(--text-main);
  font-size: 0.92rem;
  font-weight: 650;
  cursor: pointer;
}

.discover-btn:hover:not(:disabled),
.discover-empty-btn:hover:not(:disabled),
.bluetooth-power-btn:hover:not(:disabled),
.bluetooth-discoverable-btn:hover:not(:disabled) {
  background: var(--bg-surface-hover);
  border-color: var(--primary);
}

.discover-btn:disabled,
.discover-empty-btn:disabled,
.bluetooth-power-btn:disabled,
.bluetooth-discoverable-btn:disabled {
  opacity: 0.6;
  cursor: wait;
}

.spin {
  animation: media-spin 1s linear infinite;
}

@keyframes media-spin {
  to { transform: rotate(360deg); }
}

.add-player-btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 10px 18px;
  border-radius: var(--radius-md, 10px);
  background: var(--primary);
  color: #ffffff;
  border: none;
  font-weight: 600;
  font-size: 0.92rem;
  cursor: pointer;
  box-shadow: 0 4px 14px var(--primary-glow);
  min-height: 44px;
  transition: all var(--transition-fast);
}

.add-player-btn:hover {
  filter: brightness(1.1);
  transform: translateY(-1px);
}

.broadcast-trigger-btn {
  display: inline-flex;
  min-height: 44px;
  align-items: center;
  gap: 8px;
  padding: 10px 18px;
  border-radius: var(--radius-md, 10px);
  background: linear-gradient(135deg, #9a3412, #991b1b);
  color: #ffffff;
  border: none;
  font-weight: 600;
  font-size: 0.92rem;
  cursor: pointer;
  box-shadow: 0 4px 14px rgba(245, 158, 11, 0.3);
  transition: all var(--transition-fast);
}

.broadcast-trigger-btn:hover:not(:disabled) {
  filter: brightness(1.1);
  transform: translateY(-1px);
}

.broadcast-trigger-btn:disabled,
.play-btn:disabled,
.vol-slider:disabled {
  cursor: not-allowed;
}

.broadcast-trigger-btn:disabled,
.play-btn:disabled,
.btn-send:disabled {
  opacity: 0.58;
  box-shadow: none;
}

.transport-notice {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 16px 18px;
  border: 1px solid var(--border-card);
  border-left: 4px solid var(--primary);
  border-radius: var(--radius-lg, 14px);
  background: var(--bg-surface);
  color: var(--text-main);
}

.transport-notice > :first-child {
  flex: 0 0 auto;
  color: var(--primary);
  margin-top: 2px;
}

.transport-notice strong {
  display: block;
  font-size: 0.92rem;
  font-weight: 700;
}

.transport-notice p {
  margin: 4px 0 0;
  color: var(--text-muted);
  font-size: 0.88rem;
  line-height: 1.5;
}

.discovery-panel {
  padding: 20px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-xl, 20px);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.discovery-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 14px;
}

.discovery-heading h2 {
  margin: 0;
  color: var(--text-main);
  font-size: 1.05rem;
  font-weight: 700;
}

.discovery-heading p {
  margin: 4px 0 0;
  color: var(--text-muted);
  font-size: 0.86rem;
  line-height: 1.45;
}

.discovery-area {
  min-width: 190px;
}

.discovery-message {
  margin: 0;
  color: var(--color-success);
  font-size: 0.88rem;
  font-weight: 600;
}

.discovery-errors {
  display: grid;
  gap: 4px;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-surface-elevated);
  color: var(--text-muted);
  font-size: 0.8rem;
  overflow-wrap: anywhere;
}

.discovery-errors p {
  margin: 0;
}

.discovered-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 300px), 1fr));
  gap: 12px;
}

.discovered-device {
  min-width: 0;
  display: grid;
  grid-template-columns: 38px minmax(0, 1fr);
  gap: 10px;
  align-items: start;
  padding: 14px;
  border: 1px solid var(--border-card);
  border-radius: var(--radius-lg, 14px);
  background: var(--bg-card);
}

.discovered-device-icon {
  width: 38px;
  height: 38px;
  display: grid;
  place-items: center;
  border-radius: 10px;
  background: var(--primary-light);
  color: var(--primary);
}

.discovered-device-info {
  min-width: 0;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 8px;
}

.discovered-device-info strong {
  width: 100%;
  color: var(--text-main);
  overflow-wrap: anywhere;
}

.discovered-device-info small {
  width: 100%;
  color: var(--text-muted);
  overflow-wrap: anywhere;
}

.discovered-device-info .pairing-warning {
  color: var(--color-warning);
  font-weight: 700;
}

.device-add-btn {
  grid-column: 2;
  justify-self: start;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 40px;
  padding: 8px 12px;
  border: 1px solid var(--primary);
  border-radius: var(--radius-md);
  background: var(--primary);
  color: var(--primary-foreground);
  font-weight: 650;
  cursor: pointer;
}

.device-add-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.player-heading {
  min-width: 0;
}

.player-endpoint {
  display: block;
  max-width: 250px;
  margin-top: 3px;
  color: var(--text-muted);
  font-size: 0.72rem;
  overflow-wrap: anywhere;
}

.player-play-form {
  display: grid;
  gap: 8px;
  padding: 14px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--bg-surface-elevated);
}

.player-play-options {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(110px, 0.45fr);
  gap: 8px;
}

.player-play-form .form-input,
.player-play-form .form-select {
  min-width: 0;
  padding: 9px 10px;
  background: var(--bg-surface);
  color: var(--text-main);
  border: 1px solid var(--border-card);
}

.player-play-submit,
.transport-btn {
  min-height: 40px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  padding: 8px 12px;
  border: 1px solid var(--primary);
  border-radius: var(--radius-md);
  background: var(--primary);
  color: var(--primary-foreground);
  font-size: 0.84rem;
  font-weight: 650;
  cursor: pointer;
}

.player-play-submit:disabled,
.transport-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.player-transport-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.transport-btn {
  background: var(--bg-surface);
  color: var(--text-main);
  border-color: var(--border-card);
}

.transport-btn:hover:not(:disabled) {
  border-color: var(--primary);
  background: var(--bg-surface-hover);
}

.transport-btn.stop {
  color: var(--color-danger);
  border-color: rgba(185, 28, 28, 0.45);
}

.volume-unavailable {
  color: var(--text-muted);
  font-size: 0.82rem;
}

.field-hint {
  margin: -2px 0 0;
  color: var(--text-muted);
  font-size: 0.78rem;
  line-height: 1.45;
}

.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}

.empty-players {
  padding: 60px 24px;
  text-align: center;
  border-radius: var(--radius-xl, 20px);
  background: var(--bg-surface);
  border: 1.5px dashed var(--border-card);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
}

.empty-icon {
  opacity: 0.5;
  margin-bottom: 8px;
}

.empty-state {
  font-size: 1.15rem;
  font-weight: 600;
  color: var(--text-main);
}

.empty-sub {
  font-size: 0.9rem;
  color: var(--text-muted);
  max-width: 480px;
}

.add-first-btn {
  margin-top: 10px;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 10px 20px;
}

.players-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 320px), 1fr));
  gap: 20px;
}

.player-card {
  padding: 22px;
  border-radius: var(--radius-xl, 20px);
  background: var(--bg-surface);
  border: 1.5px solid var(--border-card);
  box-shadow: var(--shadow-sm);
  display: flex;
  flex-direction: column;
  gap: 16px;
  transition: transform var(--transition-normal), box-shadow var(--transition-normal);
}

.player-card:hover {
  box-shadow: var(--shadow-md);
  transform: translateY(-2px);
}

.card-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.player-meta {
  display: flex;
  align-items: center;
  gap: 14px;
}

.player-name {
  font-size: 1.05rem;
  font-weight: 600;
  margin: 0;
  color: var(--text-main);
}

.platform-badge {
  font-size: 0.72rem;
  font-weight: 600;
  color: var(--primary);
  background: rgba(14, 165, 233, 0.12);
  padding: 2px 6px;
  border-radius: 4px;
  letter-spacing: 0.05em;
}

.head-right {
  display: flex;
  align-items: center;
  gap: 10px;
}

.state-pill {
  font-size: 0.72rem;
  font-weight: 700;
  padding: 3px 9px;
  border-radius: var(--radius-full);
}

.state-pill.playing {
  background: rgba(16, 185, 129, 0.18);
  color: #10b981;
  border: 1px solid rgba(16, 185, 129, 0.35);
}

.state-pill.paused {
  background: rgba(245, 158, 11, 0.18);
  color: #f59e0b;
  border: 1px solid rgba(245, 158, 11, 0.35);
}

.state-pill.idle,
.state-pill.unavailable {
  background: rgba(148, 163, 184, 0.15);
  color: var(--text-muted);
  border: 1px solid var(--border-subtle);
}

.delete-player-btn {
  background: transparent;
  border: 1px solid transparent;
  color: var(--text-dim);
  width: 44px;
  height: 44px;
  min-width: 44px;
  min-height: 44px;
  border-radius: var(--radius-md);
  display: flex;
  align-items: center;
  justify-content: center;
  transition: all var(--transition-fast);
  cursor: pointer;
}

.delete-player-btn:hover {
  background: rgba(244, 63, 94, 0.15);
  border-color: rgba(244, 63, 94, 0.3);
  color: var(--color-danger);
}

.track-info-box {
  padding: 14px 16px;
  background: var(--bg-surface-elevated, rgba(255, 255, 255, 0.04));
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md, 10px);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.track-title {
  font-size: 0.95rem;
  font-weight: 600;
  color: var(--text-main);
}

.track-artist {
  font-size: 0.82rem;
  color: var(--text-muted);
}

.player-controls-row {
  display: flex;
  align-items: center;
  gap: 16px;
}

.play-btn {
  width: 44px;
  height: 44px;
  min-width: 44px;
  min-height: 44px;
  border-radius: var(--radius-full);
  background: var(--primary);
  border: none;
  color: #ffffff;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  box-shadow: 0 4px 12px var(--primary-glow);
  transition: transform var(--transition-fast), filter var(--transition-fast);
}

.play-btn:hover {
  filter: brightness(1.12);
  transform: scale(1.05);
}

.volume-slider-group {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 10px;
}

.vol-icon {
  color: var(--text-muted);
}

.vol-slider {
  flex: 1;
  accent-color: var(--primary);
  height: 6px;
  border-radius: 3px;
  cursor: pointer;
}

.vol-slider:disabled {
  opacity: 0.55;
}

.vol-percent {
  font-size: 0.82rem;
  font-weight: 600;
  color: var(--text-muted);
  min-width: 36px;
  text-align: right;
}

/* ── Modal Dialogs ─────────────────────────────────────────────────────── */
.modal-dialog {
  width: 95%;
  max-width: 540px;
  max-height: calc(100dvh - 32px);
  padding: 28px;
  box-sizing: border-box;
  overflow-y: auto;
}

.modal-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 14px;
}

.modal-title-box {
  display: flex;
  align-items: center;
  gap: 12px;
}

.modal-title-box h3 {
  font-size: 1.2rem;
  font-weight: 700;
  margin: 0;
  color: var(--text-main);
}

.modal-icon-badge {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.modal-icon-badge.warning {
  background: rgba(245, 158, 11, 0.18);
  color: #f59e0b;
  border: 1px solid rgba(245, 158, 11, 0.35);
}

.modal-icon-badge.primary {
  background: rgba(14, 165, 233, 0.18);
  color: var(--primary);
  border: 1px solid rgba(14, 165, 233, 0.35);
}

.modal-desc {
  font-size: 0.92rem;
  color: var(--text-main);
  opacity: 0.9;
  line-height: 1.5;
  margin-bottom: 20px;
}

.modal-desc code {
  background: rgba(255, 255, 255, 0.1);
  padding: 2px 6px;
  border-radius: 4px;
  font-size: 0.85em;
  color: var(--primary);
}

.modal-form {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.form-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.form-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px;
}

.form-label {
  font-size: 0.85rem;
  font-weight: 600;
  color: var(--text-main);
}

.form-input,
.form-select,
.broadcast-textarea {
  width: 100%;
  background: var(--bg-surface-elevated, #1e293b);
  border: 1.5px solid var(--border-card);
  border-radius: var(--radius-md, 10px);
  color: var(--text-main);
  padding: 12px 14px;
  font-size: 0.92rem;
  box-sizing: border-box;
  transition: border-color var(--transition-fast), box-shadow var(--transition-fast);
}

.form-input:focus,
.form-select:focus,
.broadcast-textarea:focus {
  border-color: var(--primary);
  outline: none;
  box-shadow: 0 0 0 3px rgba(14, 165, 233, 0.25);
}

.broadcast-textarea {
  resize: vertical;
  min-height: 85px;
}

.status-banner {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 16px;
  border-radius: var(--radius-md);
  font-size: 0.88rem;
  font-weight: 500;
  margin-top: 10px;
}

.status-banner.success {
  background: rgba(16, 185, 129, 0.15);
  border: 1px solid rgba(16, 185, 129, 0.4);
  color: #10b981;
}

.status-banner.error {
  background: rgba(244, 63, 94, 0.15);
  border: 1px solid rgba(244, 63, 94, 0.4);
  color: var(--color-danger);
}

.modal-actions {
  display: flex;
  justify-content: flex-end;
  gap: 12px;
  margin-top: 22px;
}

.btn-cancel {
  min-height: 44px;
  background: transparent;
  border: 1.5px solid var(--border-card);
  color: var(--text-main);
  padding: 10px 18px;
  border-radius: var(--radius-md);
  font-weight: 600;
  font-size: 0.92rem;
  cursor: pointer;
  transition: all var(--transition-fast);
}

.btn-cancel:hover {
  background: rgba(255, 255, 255, 0.08);
}

.btn-send,
.btn-primary {
  min-height: 44px;
  background: var(--primary);
  border: none;
  color: #ffffff;
  padding: 10px 20px;
  border-radius: var(--radius-md);
  font-weight: 600;
  font-size: 0.92rem;
  cursor: pointer;
  box-shadow: 0 4px 12px var(--primary-glow);
  transition: all var(--transition-fast);
}

.btn-send:hover:not(:disabled),
.btn-primary:hover:not(:disabled) {
  filter: brightness(1.1);
  transform: translateY(-1px);
}

:global(:root[data-theme="light"] .media-view-container .state-pill.playing) {
  color: #047857;
}

:global(:root[data-theme="light"] .media-view-container .state-pill.paused) {
  color: #92400e;
}

:global(:root[data-theme="light"] .media-view-container .status-banner.success) {
  color: #047857;
}

:global(:root[data-theme="light"] .media-view-container .status-banner.error) {
  color: #b91c1c;
}

:global(:root[data-theme="light"] .media-view-container .modal-icon-badge.warning) {
  color: #92400e;
}

:global(:root[data-theme="light"] .media-view-container .form-input),
:global(:root[data-theme="light"] .media-view-container .form-select),
:global(:root[data-theme="light"] .media-view-container .broadcast-textarea) {
  color: #0f172a;
  background: #ffffff;
  border-color: #94a3b8;
}

:global(:root[data-theme="light"] .media-view-container .form-input::placeholder),
:global(:root[data-theme="light"] .media-view-container .broadcast-textarea::placeholder) {
  color: #475569;
  opacity: 1;
}

:global(:root[data-theme="light"] .media-view-container .btn-cancel) {
  color: #0f172a;
  border-color: #64748b;
}

@media (max-width: 600px) {
  .media-header {
    padding: 16px;
  }

  .header-title-box {
    align-items: flex-start;
  }

  .header-actions {
    width: 100%;
  }

  .header-actions > button {
    flex: 1;
    justify-content: center;
    padding-inline: 12px;
  }

  .discovery-panel {
    padding: 14px;
  }

  .discovery-area {
    width: 100%;
  }

  .player-play-options {
    grid-template-columns: 1fr;
  }

  .player-play-submit,
  .transport-btn {
    width: 100%;
  }

  .player-card {
    min-width: 0;
    padding: 18px;
  }

  .card-head {
    align-items: flex-start;
    flex-wrap: wrap;
  }

  .head-right {
    margin-left: auto;
  }

  .form-row {
    grid-template-columns: 1fr;
  }

  .modal-dialog {
    padding: 20px;
  }

  .modal-actions {
    flex-wrap: wrap;
  }

  .modal-actions > button {
    flex: 1;
  }
}
</style>
