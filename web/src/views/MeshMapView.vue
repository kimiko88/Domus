<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Network,
  Radio,
  Wifi,
  Activity,
  Battery,
  ShieldCheck,
  Info
} from '@lucide/vue'
import { apiClient } from '../api/client'

const { t } = useI18n()

interface MeshNode {
  id: string
  name: string
  protocol: string
  type: 'coordinator' | 'router' | 'end_device'
  lqi: number
  lqi_available: boolean
  battery?: number
  parent_id?: string
}

interface MeshLink {
  source: string
  target: string
  lqi: number
  quality: 'excellent' | 'good' | 'weak' | 'critical'
}

interface MeshTopology {
  protocol: string
  nodes: MeshNode[]
  links: MeshLink[]
}

const currentProtocol = ref<'zigbee' | 'zwave' | 'thread'>('zigbee')

const topology = ref<MeshTopology>({
  protocol: 'zigbee',
  nodes: [],
  links: []
})

const selectedNode = ref<MeshNode | null>(null)

// Compute dynamic (x, y) coordinates for SVG rendering based on node hierarchy
const nodePositions = computed(() => {
  const map = new Map<string, { x: number; y: number }>()
  const nodes = topology.value.nodes || []
  if (nodes.length === 0) return map

  const coordinators = nodes.filter(n => n.type === 'coordinator')
  const routers = nodes.filter(n => n.type === 'router')
  const endDevices = nodes.filter(n => n.type !== 'coordinator' && n.type !== 'router')

  // Top level: Coordinator(s)
  coordinators.forEach((n, idx) => {
    const total = coordinators.length
    const x = 400 + (idx - (total - 1) / 2) * 140
    map.set(n.id, { x, y: 80 })
  })

  // Middle level: Routers
  routers.forEach((n, idx) => {
    const total = routers.length
    const step = 640 / (total + 1)
    const x = 80 + (idx + 1) * step
    map.set(n.id, { x, y: 220 })
  })

  // Bottom level: End devices
  endDevices.forEach((n, idx) => {
    const total = endDevices.length
    const step = 700 / (total + 1)
    const x = 50 + (idx + 1) * step
    map.set(n.id, { x, y: 360 })
  })

  // Any other nodes
  nodes.forEach((n, idx) => {
    if (!map.has(n.id)) {
      map.set(n.id, { x: 100 + ((idx * 100) % 600), y: 220 })
    }
  })

  return map
})

// Zigbee Direct Mesh Binding State
const topologyLoading = ref(true)
const topologyError = ref(false)
const bindings = ref<any[]>([])
const bindingsLoading = ref(true)
const bindingsError = ref(false)
const bindingActionError = ref('')
const isBindingSaving = ref(false)
const deletingBindingId = ref<string | null>(null)
const isBindingModalOpen = ref(false)
const sourceDeviceID = ref('')
const sourceDeviceName = ref('')
const targetDeviceID = ref('')
const targetDeviceName = ref('')
const selectedClusters = ref<string[]>(['genOnOff'])
let topologyRequestId = 0

async function loadBindings() {
  bindingsLoading.value = true
  bindingsError.value = false
  try {
    const list = await apiClient.get<any[]>('/api/v1/devices/bindings')
    bindings.value = Array.isArray(list) ? list : []
  } catch {
    bindingsError.value = true
  } finally {
    bindingsLoading.value = false
  }
}

async function handleCreateBinding() {
  if (!sourceDeviceID.value.trim() || !targetDeviceID.value.trim() || isBindingSaving.value) return
  isBindingSaving.value = true
  bindingActionError.value = ''
  try {
    const binding = await apiClient.post<any>('/api/v1/devices/bindings', {
      source_device_id: sourceDeviceID.value.trim(),
      source_device_name: sourceDeviceName.value.trim() || sourceDeviceID.value.trim(),
      target_device_id: targetDeviceID.value.trim(),
      target_device_name: targetDeviceName.value.trim() || targetDeviceID.value.trim(),
      clusters: selectedClusters.value
    })
    if (binding) bindings.value.push(binding)
    isBindingModalOpen.value = false
    sourceDeviceID.value = ''
    sourceDeviceName.value = ''
    targetDeviceID.value = ''
    targetDeviceName.value = ''
  } catch (error: any) {
    bindingActionError.value = error?.response?.data?.message || error?.message || t('common.errors.actionFailed')
  } finally {
    isBindingSaving.value = false
  }
}

async function handleDeleteBinding(id: string) {
  if (deletingBindingId.value) return
  deletingBindingId.value = id
  bindingActionError.value = ''
  try {
    await apiClient.delete(`/api/v1/devices/bindings/${id}`)
    bindings.value = bindings.value.filter(binding => binding.id !== id)
  } catch (error: any) {
    bindingActionError.value = error?.response?.data?.message || error?.message || t('common.errors.deleteFailed')
  } finally {
    deletingBindingId.value = null
  }
}

async function loadTopology(proto: 'zigbee' | 'zwave' | 'thread') {
  currentProtocol.value = proto
  selectedNode.value = null
  const requestId = ++topologyRequestId
  topologyLoading.value = true
  topologyError.value = false
  topology.value = { protocol: proto, nodes: [], links: [] }

  try {
    const data = await apiClient.get<MeshTopology>(`/api/v1/mesh/topology?protocol=${proto}`)
    if (requestId !== topologyRequestId) return
    if (!data || !Array.isArray(data.nodes) || !Array.isArray(data.links)) {
      throw new Error('Invalid mesh topology response')
    }
    topology.value = { ...data, protocol: proto }
  } catch {
    if (requestId === topologyRequestId) {
      topologyError.value = true
    }
  } finally {
    if (requestId === topologyRequestId) topologyLoading.value = false
  }
}

onMounted(() => {
  loadTopology('zigbee')
  loadBindings()
})
</script>

<template>
  <div class="mesh-view-container">
    <header class="mesh-header glass-panel">
      <div class="header-title-box">
        <div class="icon-circle">
          <Network :size="24" class="text-primary" />
        </div>
        <div>
          <h1 class="page-title">{{ t('mesh.title') }}</h1>
          <p class="page-subtitle">{{ t('mesh.subtitle') }}</p>
        </div>
      </div>

      <div class="protocol-pills">
        <button
          :class="['proto-btn', { active: currentProtocol === 'zigbee' }]"
          :aria-pressed="currentProtocol === 'zigbee'"
          type="button"
          @click="loadTopology('zigbee')"
        >
          Zigbee 3.0
        </button>
        <button
          :class="['proto-btn', { active: currentProtocol === 'zwave' }]"
          :aria-pressed="currentProtocol === 'zwave'"
          type="button"
          @click="loadTopology('zwave')"
        >
          Z-Wave JS
        </button>
        <button
          :class="['proto-btn', { active: currentProtocol === 'thread' }]"
          :aria-pressed="currentProtocol === 'thread'"
          type="button"
          @click="loadTopology('thread')"
        >
          Matter / Thread
        </button>
      </div>
    </header>

    <!-- Visual Graph Card -->
    <div class="mesh-canvas-card glass-panel">
      <div class="canvas-legend-bar">
        <div class="legend-item"><span class="dot coordinator" /> {{ t('mesh.view.coordinator') }}</div>
        <div class="legend-item"><span class="dot router" /> {{ t('mesh.view.router') }}</div>
        <div class="legend-item"><span class="dot end-device" /> {{ t('mesh.view.endDevice') }}</div>
        <template v-if="topology.links.length > 0">
          <div class="legend-separator" />
          <div class="legend-item"><span class="link-line excellent" /> LQI &gt; 180 ({{ t('mesh.view.excellent') }})</div>
          <div class="legend-item"><span class="link-line good" /> LQI 100-180 ({{ t('mesh.view.good') }})</div>
          <div class="legend-item"><span class="link-line weak" /> LQI &lt; 100 ({{ t('mesh.view.weak') }})</div>
        </template>
      </div>

      <div v-if="topologyLoading" class="mesh-feedback" role="status" aria-live="polite">
        <Activity :size="28" class="mesh-loading-icon" />
        <p>{{ t('common.loading') }}</p>
      </div>
      <div v-else-if="topologyError" class="mesh-feedback mesh-feedback-error" role="alert">
        <Network :size="36" />
        <p>{{ t('mesh.view.loadError', 'Impossibile caricare la topologia radio.') }}</p>
        <button type="button" class="proto-btn" @click="loadTopology(currentProtocol)">
          {{ t('common.retry', 'Riprova') }}
        </button>
      </div>
      <!-- Empty State only after a successful response -->
      <div v-else-if="topology.nodes.length === 0" class="mesh-feedback" role="status">
        <Network :size="48" />
        <p>{{ t('mesh.view.noDevicesDetected', { protocol: currentProtocol.toUpperCase() }) }}</p>
        <p>{{ t('mesh.view.devicesProtocolHint') }}</p>
      </div>

      <!-- Graph Diagram SVG -->
      <div v-else class="svg-graph-container">
        <svg viewBox="0 0 800 450" class="mesh-svg">
          <!-- Dynamic Links -->
          <g v-for="(link, i) in topology.links" :key="'link-' + i">
            <line
              v-if="nodePositions.get(link.source) && nodePositions.get(link.target)"
              :x1="nodePositions.get(link.source)!.x"
              :y1="nodePositions.get(link.source)!.y"
              :x2="nodePositions.get(link.target)!.x"
              :y2="nodePositions.get(link.target)!.y"
              :stroke="link.quality === 'excellent' ? '#10b981' : link.quality === 'good' ? '#3b82f6' : '#f59e0b'"
              :stroke-width="link.quality === 'excellent' ? 3 : 2"
              :stroke-dasharray="link.quality === 'weak' ? '4' : '0'"
            />
            <text
              v-if="nodePositions.get(link.source) && nodePositions.get(link.target) && link.lqi"
              :x="(nodePositions.get(link.source)!.x + nodePositions.get(link.target)!.x) / 2"
              :y="(nodePositions.get(link.source)!.y + nodePositions.get(link.target)!.y) / 2 - 6"
              :fill="link.quality === 'excellent' ? '#10b981' : link.quality === 'good' ? '#3b82f6' : '#f59e0b'"
              font-size="11"
              font-weight="bold"
              text-anchor="middle"
            >
              LQI {{ link.lqi }}
            </text>
          </g>

          <!-- Dynamic Nodes -->
          <g
            v-for="node in topology.nodes"
            :key="node.id"
            class="node-group"
            :class="node.type"
            role="button"
            tabindex="0"
            :aria-label="`${node.name}, ${t('mesh.view.nodeType')}: ${t(`mesh.view.nodeTypes.${node.type}`)}`"
            @click="selectedNode = node"
            @keydown.enter.prevent="selectedNode = node"
            @keydown.space.prevent="selectedNode = node"
            :transform="`translate(${nodePositions.get(node.id)?.x || 400}, ${nodePositions.get(node.id)?.y || 200})`"
            style="cursor: pointer;"
          >
            <circle
              cx="0"
              cy="0"
              :r="node.type === 'coordinator' ? 30 : node.type === 'router' ? 24 : 20"
              :fill="node.type === 'coordinator' ? '#6366f1' : node.type === 'router' ? '#10b981' : '#f59e0b'"
              :filter="node.type === 'coordinator' ? 'drop-shadow(0 0 10px rgba(99,102,241,0.6))' : 'none'"
            />
            <text x="0" y="4" text-anchor="middle" fill="#fff" font-size="10" font-weight="bold">
              {{ node.type === 'coordinator' ? 'GW' : node.battery ? `${node.battery}%` : node.type === 'router' ? 'RTR' : 'END' }}
            </text>
            <text x="0" y="32" text-anchor="middle" fill="var(--text-primary, #fff)" font-size="11" font-weight="500">
              {{ node.name.length > 15 ? node.name.slice(0, 13) + '...' : node.name }}
            </text>
          </g>
        </svg>
      </div>

      <!-- Node Inspector Drawer (if selected) -->
      <div v-if="selectedNode" class="node-inspector">
        <div class="inspector-header">
          <h3>{{ selectedNode.name }}</h3>
          <button type="button" class="close-btn" :aria-label="t('common.close')" @click="selectedNode = null">✕</button>
        </div>
        <div class="inspector-props">
          <div class="prop-row">
            <span>{{ t('mesh.view.nodeType') }}:</span>
            <strong>{{ t(`mesh.view.nodeTypes.${selectedNode.type}`) }}</strong>
          </div>
          <div class="prop-row">
            <span>{{ t('mesh.view.linkQuality') }}:</span>
            <strong v-if="selectedNode.lqi_available" :class="selectedNode.lqi > 150 ? 'text-success' : 'text-warning'">{{ selectedNode.lqi }} / 255</strong>
            <strong v-else>{{ t('mesh.view.metricUnavailable', 'Non disponibile') }}</strong>
          </div>
          <div v-if="selectedNode.battery !== undefined" class="prop-row">
            <span>{{ t('mesh.view.remainingBattery') }}:</span>
            <strong>{{ selectedNode.battery }}%</strong>
          </div>
        </div>
      </div>
    </div>

    <!-- Zigbee Direct Binding Section -->
    <div class="mesh-binding-section glass-panel">
      <div class="binding-header">
        <div class="header-title-box">
          <div class="icon-circle">
            <Radio :size="24" class="text-primary" />
          </div>
          <div>
            <h2 class="binding-title">{{ t('mesh.view.directBindingTitle') }}</h2>
            <p class="binding-desc">{{ t('mesh.view.directBindingDesc') }}</p>
          </div>
        </div>
        <button class="proto-btn active" @click="isBindingModalOpen = true">
          + {{ t('mesh.view.newDirectBinding') }}
        </button>
      </div>

      <div v-if="bindingActionError" class="binding-error" role="alert">{{ bindingActionError }}</div>
      <div v-if="bindingsLoading" class="binding-empty" role="status">{{ t('common.loading') }}</div>
      <div v-else-if="bindingsError" class="binding-empty" role="alert">
        <p>{{ t('mesh.view.bindingsLoadError', 'Impossibile caricare i collegamenti diretti.') }}</p>
        <button type="button" class="proto-btn" @click="loadBindings">{{ t('common.retry', 'Riprova') }}</button>
      </div>
      <div v-else-if="bindings.length === 0" class="binding-empty">
        <Radio :size="32" class="empty-icon" />
        <p>{{ t('mesh.view.noBindings') }}</p>
      </div>

      <div v-else class="bindings-grid">
        <div v-for="b in bindings" :key="b.id" class="binding-card">
          <div class="binding-card-header">
            <span class="source-tag">{{ t('mesh.view.sourcePrefix') }}: {{ b.source_device_name }}</span>
            <span class="arrow-tag">➜</span>
            <span class="target-tag">{{ t('mesh.view.destinationPrefix') }}: {{ b.target_device_name }}</span>
          </div>
          <div class="binding-card-body">
            <span>{{ t('mesh.view.clusterPrefix') }}: <code>{{ b.clusters?.join(', ') || 'genOnOff' }}</code></span>
            <button
              type="button"
              class="unbind-btn"
              :title="t('mesh.view.removeBinding')"
              :aria-label="`${t('mesh.view.removeBinding')}: ${b.source_device_name} → ${b.target_device_name}`"
              :disabled="deletingBindingId !== null"
              @click="handleDeleteBinding(b.id)"
            >
              {{ deletingBindingId === b.id ? t('common.loading') : t('common.delete') }}
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- Binding Modal -->
    <div v-if="isBindingModalOpen" class="modal-backdrop" @click.self="isBindingModalOpen = false">
      <div class="modal-card glass-panel" role="dialog" aria-modal="true" aria-labelledby="mesh-binding-dialog-title">
        <div class="modal-header">
          <h3 id="mesh-binding-dialog-title">{{ t('mesh.view.newBindingTitle') }}</h3>
          <button type="button" class="close-btn" :aria-label="t('common.close')" @click="isBindingModalOpen = false">✕</button>
        </div>
        <div class="modal-body">
          <div v-if="bindingActionError" class="binding-error" role="alert">{{ bindingActionError }}</div>
          <div class="form-group">
            <label for="mesh-source-name">{{ t('mesh.view.sourceDevice') }}</label>
            <input id="mesh-source-name" v-model="sourceDeviceName" type="text" :placeholder="t('mesh.view.sourceNamePlaceholder')" class="form-input" />
            <label for="mesh-source-id" class="sr-only">{{ t('mesh.view.deviceIdPlaceholder') }}</label>
            <input id="mesh-source-id" v-model="sourceDeviceID" type="text" :placeholder="t('mesh.view.deviceIdPlaceholder')" class="form-input" style="margin-top: 6px;" />
          </div>

          <div class="form-group">
            <label for="mesh-target-name">{{ t('mesh.view.destinationDevice') }}</label>
            <input id="mesh-target-name" v-model="targetDeviceName" type="text" :placeholder="t('mesh.view.destinationNamePlaceholder')" class="form-input" />
            <label for="mesh-target-id" class="sr-only">{{ t('mesh.view.deviceIdPlaceholder') }}</label>
            <input id="mesh-target-id" v-model="targetDeviceID" type="text" :placeholder="t('mesh.view.deviceIdPlaceholder')" class="form-input" style="margin-top: 6px;" />
          </div>

          <div class="form-group">
            <label>{{ t('mesh.view.functionalCluster') }}</label>
            <select v-model="selectedClusters[0]" class="form-input">
              <option value="genOnOff">{{ t('mesh.view.onOffCluster') }}</option>
              <option value="genLevelCtrl">{{ t('mesh.view.levelCluster') }}</option>
              <option value="lightingColorCtrl">{{ t('mesh.view.colorCluster') }}</option>
            </select>
          </div>
        </div>
        <div class="modal-footer">
          <button type="button" class="cancel-btn" :disabled="isBindingSaving" @click="isBindingModalOpen = false">{{ t('common.cancel') }}</button>
          <button type="button" class="submit-btn" :disabled="isBindingSaving || !sourceDeviceID.trim() || !targetDeviceID.trim()" @click="handleCreateBinding">
            {{ isBindingSaving ? t('common.loading') : t('mesh.view.createBinding') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.mesh-view-container {
  display: flex;
  flex-direction: column;
  gap: 24px;
}

@media (max-width: 760px) {
  .mesh-header {
    flex-direction: column;
    align-items: stretch;
    gap: 16px;
    padding: 16px;
  }

  .protocol-pills {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    width: 100%;
  }

  .proto-btn {
    min-width: 0;
    min-height: 44px;
    padding: 8px 6px;
    white-space: normal;
    overflow-wrap: anywhere;
  }

  .mesh-canvas-card {
    padding: 14px;
    min-width: 0;
  }

  .mesh-svg {
    display: block;
    width: 100%;
    height: auto;
  }

  .binding-header {
    flex-wrap: wrap;
    gap: 12px;
  }

  .bindings-grid {
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 260px), 1fr));
  }

  .binding-card-header {
    flex-wrap: wrap;
    overflow-wrap: anywhere;
  }
}

.mesh-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 20px 24px;
  border-radius: 16px;
  background: var(--surface-card);
  border: 1px solid var(--border-color);
}

.header-title-box {
  display: flex;
  align-items: center;
  gap: 16px;
}

.icon-circle {
  width: 48px;
  height: 48px;
  border-radius: 12px;
  background: rgba(16, 185, 129, 0.15);
  display: flex;
  align-items: center;
  justify-content: center;
}

.page-title {
  font-size: 1.4rem;
  font-weight: 700;
  color: var(--text-main);
  margin: 0;
}

.page-subtitle {
  font-size: 0.85rem;
  color: var(--text-muted);
  margin: 4px 0 0;
}

.protocol-pills {
  display: flex;
  gap: 8px;
  background: rgba(255, 255, 255, 0.05);
  padding: 4px;
  border-radius: 10px;
}

 .proto-btn {
  min-height: 44px;
  padding: 8px 16px;
  border-radius: 8px;
  border: none;
  background: transparent;
  color: var(--text-muted);
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;
}
.proto-btn:focus-visible,
.unbind-btn:focus-visible,
.close-btn:focus-visible {
  outline: 2px solid var(--primary);
  outline-offset: 2px;
}
.node-group:focus-visible {
  outline: 3px solid var(--primary);
  outline-offset: 6px;
}

.proto-btn.active {
  background: var(--primary);
  color: #fff;
}

.mesh-canvas-card {
  padding: 24px;
  border-radius: 16px;
  background: var(--surface-card);
  border: 1px solid var(--border-color);
  position: relative;
}

.canvas-legend-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 16px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--border-color);
  margin-bottom: 16px;
  font-size: 0.8rem;
  color: var(--text-muted);
}

.legend-item {
  display: flex;
  align-items: center;
  gap: 6px;
}

.dot {
  width: 10px;
  height: 10px;
  border-radius: 50%;
}

.dot.coordinator { background: #6366f1; }
.dot.router { background: #10b981; }
.dot.end-device { background: #f59e0b; }

.link-line {
  width: 24px;
  height: 3px;
  border-radius: 2px;
}

.link-line.excellent { background: #10b981; }
.link-line.good { background: #3b82f6; }
.link-line.weak { background: #f59e0b; }

.legend-separator {
  width: 1px;
  height: 16px;
  background: var(--border-color);
}

.svg-graph-container {
  width: 100%;
  display: flex;
  justify-content: center;
}

.mesh-svg {
  width: 100%;
  max-width: 900px;
  height: auto;
}

 .mesh-feedback {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  min-height: 380px;
  padding: 24px;
  color: var(--text-muted);
  text-align: center;
}
.mesh-feedback p { margin: 0; }
.mesh-loading-icon { animation: mesh-pulse 1.2s ease-in-out infinite; }
@keyframes mesh-pulse { 50% { opacity: 0.35; } }
.mesh-feedback-error { color: var(--text-main); }
.mesh-feedback-error p { color: var(--text-main); }
.binding-error {
  margin-bottom: 12px;
  padding: 10px 12px;
  border: 1px solid var(--color-danger, #ef4444);
  border-radius: var(--radius-md);
  color: var(--text-main);
  background: color-mix(in srgb, var(--color-danger, #ef4444) 9%, transparent);
}
.node-group {
  cursor: pointer;
  transition: transform 0.2s;
}

.node-group:hover circle {
  stroke: #fff;
  stroke-width: 2px;
}

.node-inspector {
  position: absolute;
  bottom: 24px;
  right: 24px;
  width: 280px;
  background: rgba(18, 18, 28, 0.95);
  backdrop-filter: blur(12px);
  border: 1px solid var(--border-color);
  border-radius: 12px;
  padding: 16px;
}

.inspector-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 12px;
}

.inspector-header h3 {
  font-size: 0.95rem;
  margin: 0;
}

.close-btn {
  background: transparent;
  border: none;
  color: var(--text-muted);
  cursor: pointer;
}

.inspector-props {
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: 0.85rem;
}

.prop-row {
  display: flex;
  justify-content: space-between;
}
</style>
