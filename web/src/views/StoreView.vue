<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { safeExternalUrl } from '../utils/safeUrl'
import {
  ShoppingBag,
  Download,
  CheckCircle,
  PackageCheck,
  Search,
  Box,
  Sun,
  Gauge,
  X,
  ExternalLink,
  ShieldCheck,
  PlusCircle,
  Code,
  Globe,
  Clock,
  Check,
  AlertTriangle,
  Cpu,
  Radio,
  Share2,
  Activity,
  Volume2,
  Smartphone,
  TrendingDown,
  Camera
} from '@lucide/vue'
import { apiClient } from '../api/client'
import type { MarketplacePackage, MarketplaceSource, StorePackage } from '../api/types'

const { t } = useI18n()

const activeTier = ref<string>('')
const activeType = ref<string>('')
const searchQuery = ref<string>('')
const selectedPackage = ref<StorePackage | null>(null)
const showSubmitModal = ref(false)

// Community Submission Form State
const submitForm = ref({
  name: '',
  package_id: '',
  type: 'wasm_plugin' as 'wasm_plugin' | 'blueprint' | 'widget',
  version: '1.0.0',
  author: '',
  repository_url: '',
  license: 'Apache-2.0',
  capabilities: 'wasi:serial-port, events:write',
  description: ''
})
const submitError = ref('')
const isSubmitting = ref(false)

const packages = ref<StorePackage[]>([])

const marketplaceSources = ref<MarketplaceSource[]>([])
const marketplacePackages = ref<MarketplacePackage[]>([])
const repositoryURL = ref('')
const repositoryBusy = ref(false)
const repositoryActionID = ref('')
const marketplaceError = ref('')
const marketplaceNotice = ref('')

async function loadMarketplace() {
  try {
    const [sources, catalog] = await Promise.all([
      apiClient.get<MarketplaceSource[]>('/api/v1/store/repositories'),
      apiClient.get<MarketplacePackage[]>('/api/v1/store/catalog/packages')
    ])
    marketplaceSources.value = sources || []
    marketplacePackages.value = catalog || []
  } catch (err: any) {
    marketplaceError.value = err?.message || t('store.marketplace.loadFailed')
  }
}

async function addRepository() {
  const url = repositoryURL.value.trim()
  marketplaceError.value = ''
  marketplaceNotice.value = ''
  if (!url) return
  repositoryBusy.value = true
  try {
    const source = await apiClient.post<MarketplaceSource>('/api/v1/store/repositories', { url })
    repositoryURL.value = ''
    if (source && !marketplaceSources.value.some(item => item.id === source.id)) {
      marketplaceSources.value.push(source)
    }
    await syncRepository(source.id)
  } catch (err: any) {
    marketplaceError.value = err?.message || t('store.marketplace.addFailed')
  } finally {
    repositoryBusy.value = false
  }
}

async function syncRepository(id: string) {
  repositoryActionID.value = id
  marketplaceError.value = ''
  marketplaceNotice.value = ''
  try {
    const updated = await apiClient.post<MarketplaceSource>(`/api/v1/store/repositories/${encodeURIComponent(id)}/sync`, {})
    const index = marketplaceSources.value.findIndex(item => item.id === id)
    if (index >= 0) marketplaceSources.value[index] = updated
    await loadMarketplacePackages()
    marketplaceNotice.value = t('store.marketplace.syncComplete')
  } catch (err: any) {
    const source = marketplaceSources.value.find(item => item.id === id)
    if (source) source.last_error = err?.message || t('store.marketplace.syncFailed')
    marketplaceError.value = err?.message || t('store.marketplace.syncFailed')
  } finally {
    repositoryActionID.value = ''
  }
}

async function loadMarketplacePackages() {
  const catalog = await apiClient.get<MarketplacePackage[]>('/api/v1/store/catalog/packages')
  marketplacePackages.value = catalog || []
}

async function removeRepository(source: MarketplaceSource) {
  const confirmed = typeof window !== 'undefined' && window.confirm(t('store.marketplace.confirmRemove', { name: source.name || source.url }))
  if (!confirmed) return
  repositoryActionID.value = source.id
  marketplaceError.value = ''
  try {
    await apiClient.delete(`/api/v1/store/repositories/${encodeURIComponent(source.id)}`)
    marketplaceSources.value = marketplaceSources.value.filter(item => item.id !== source.id)
    marketplacePackages.value = marketplacePackages.value.filter(item => item.repository_id !== source.id)
  } catch (err: any) {
    marketplaceError.value = err?.message || t('store.marketplace.removeFailed')
  } finally {
    repositoryActionID.value = ''
  }
}

async function installCatalogPackage(pkg: MarketplacePackage) {
  repositoryActionID.value = pkg.id
  marketplaceError.value = ''
  try {
    const installed = await apiClient.post<MarketplacePackage>(`/api/v1/store/catalog/packages/${encodeURIComponent(pkg.id)}/install`, {})
    const index = marketplacePackages.value.findIndex(item => item.id === pkg.id)
    if (index >= 0) marketplacePackages.value[index] = installed
  } catch (err: any) {
    marketplaceError.value = err?.message || t('store.marketplace.installFailed')
  } finally {
    repositoryActionID.value = ''
  }
}

async function uninstallCatalogPackage(pkg: MarketplacePackage) {
  repositoryActionID.value = pkg.id
  marketplaceError.value = ''
  try {
    const updated = await apiClient.post<MarketplacePackage>(`/api/v1/store/catalog/packages/${encodeURIComponent(pkg.id)}/uninstall`, {})
    const index = marketplacePackages.value.findIndex(item => item.id === pkg.id)
    if (index >= 0) marketplacePackages.value[index] = updated
  } catch (err: any) {
    marketplaceError.value = err?.message || t('store.marketplace.uninstallFailed')
  } finally {
    repositoryActionID.value = ''
  }
}

const countByType = (type: string) => {
  if (!type) return packages.value.length
  return packages.value.filter(p => p.type === type).length
}

const countByTier = (tier: string) => {
  if (!tier) return packages.value.length
  if (tier === 'pending_review') {
    return packages.value.filter(p => p.review_status === 'pending_review').length
  }
  return packages.value.filter(p => (p.tier || 'verified') === tier && p.review_status !== 'pending_review').length
}

const filteredPackages = computed(() => {
  return packages.value.filter(p => {
    // Tier filter
    let matchesTier = true
    if (activeTier.value === 'pending_review') {
      matchesTier = p.review_status === 'pending_review'
    } else if (activeTier.value) {
      matchesTier = (p.tier || 'verified') === activeTier.value && p.review_status !== 'pending_review'
    }

    // Type filter
    const matchesType = !activeType.value || p.type === activeType.value

    // Search query
    const q = searchQuery.value.trim().toLowerCase()
    const matchesSearch = !q ||
      p.name.toLowerCase().includes(q) ||
      p.description.toLowerCase().includes(q) ||
      p.author.toLowerCase().includes(q) ||
      p.package_id.toLowerCase().includes(q) ||
      (p.license && p.license.toLowerCase().includes(q))

    return matchesTier && matchesType && matchesSearch
  })
})

async function toggleInstall(pkg: StorePackage, event?: Event) {
  if (event) {
    event.stopPropagation()
  }
  try {
    if (pkg.installed) {
      await apiClient.post(`/api/v1/store/packages/${pkg.id}/uninstall`, {})
      pkg.installed = false
      pkg.installed_at = undefined
    } else {
      await apiClient.post(`/api/v1/store/packages/${pkg.id}/install`, {})
      pkg.installed = true
      pkg.installed_at = new Date().toISOString()
    }
  } catch (err) {
    console.error('Failed to toggle install package:', err)
  }
}

async function approvePackage(pkg: StorePackage, event?: Event) {
  if (event) event.stopPropagation()
  try {
    await apiClient.post(`/api/v1/store/community/${pkg.id}/approve`, {})
    pkg.review_status = 'approved'
  } catch (err) {
    console.error('Failed to approve package:', err)
  }
}

async function rejectPackage(pkg: StorePackage, event?: Event) {
  if (event) event.stopPropagation()
  try {
    await apiClient.post(`/api/v1/store/community/${pkg.id}/reject`, { reason: t('store.view.rejectedByAdministrator') })
    pkg.review_status = 'rejected'
  } catch (err) {
    console.error('Failed to reject package:', err)
  }
}

async function handleCommunitySubmit() {
  submitError.value = ''
  if (!submitForm.value.name.trim() || !submitForm.value.package_id.trim()) {
    submitError.value = t('store.view.requiredPackageFields')
    return
  }
  const repo = submitForm.value.repository_url.trim()
  if (!repo || (!repo.startsWith('http://') && !repo.startsWith('https://'))) {
    submitError.value = t('store.view.repositoryRequired')
    return
  }
  if (!submitForm.value.license.trim()) {
    submitError.value = t('store.view.licenseRequired')
    return
  }

  isSubmitting.value = true
  try {
    const caps = submitForm.value.capabilities
      .split(',')
      .map(c => c.trim())
      .filter(c => c.length > 0)

    const created = await apiClient.post<StorePackage>('/api/v1/store/community/submit', {
      name: submitForm.value.name.trim(),
      package_id: submitForm.value.package_id.trim(),
      type: submitForm.value.type,
      version: submitForm.value.version.trim() || '1.0.0',
      author: submitForm.value.author.trim() || 'Community Developer',
      description: submitForm.value.description.trim(),
      repository_url: repo,
      license: submitForm.value.license.trim(),
      capabilities: caps,
      icon: submitForm.value.type === 'wasm_plugin' ? 'box' : 'sun'
    })

    if (created) {
      packages.value.unshift(created)
      showSubmitModal.value = false
      submitForm.value = {
        name: '',
        package_id: '',
        type: 'wasm_plugin',
        version: '1.0.0',
        author: '',
        repository_url: '',
        license: 'Apache-2.0',
        capabilities: 'wasi:serial-port, events:write',
        description: ''
      }
    }
  } catch (err: any) {
    submitError.value = err?.message || t('store.view.submissionFailed')
  } finally {
    isSubmitting.value = false
  }
}

function openDetails(pkg: StorePackage) {
  selectedPackage.value = pkg
}

function closeDetails() {
  selectedPackage.value = null
}

onMounted(async () => {
  try {
    const list = await apiClient.get<StorePackage[]>('/api/v1/store/packages')
    packages.value = list || []
  } catch {
    packages.value = []
  }
  await loadMarketplace()
})
</script>

<template>
  <div class="store-view-container">
    <header class="store-header glass-panel">
      <div class="header-main-row">
        <div class="header-title-box">
          <div class="icon-circle">
            <ShoppingBag :size="24" class="text-primary" />
          </div>
          <div>
            <h1 class="page-title">{{ t('store.title') }}</h1>
            <p class="page-subtitle">{{ t('store.subtitle') }}</p>
          </div>
        </div>

        <div class="header-actions">
          <!-- Proponi Plugin Community Button -->
          <button
            type="button"
            class="btn-propose-community"
            @click="showSubmitModal = true"
            :aria-label="t('store.view.proposeCommunityPlugin')"
          >
            <PlusCircle :size="18" />
            <span>{{ t('store.view.proposeCommunityPlugin') }}</span>
          </button>
        </div>
      </div>

      <!-- Search Bar -->
      <div class="search-wrapper">
        <Search :size="16" class="search-icon" aria-hidden="true" />
        <input
          id="store-search"
          name="store_search"
          v-model="searchQuery"
          type="search"
          :placeholder="t('store.view.searchPlaceholder')"
          class="store-search-input"
          autocomplete="off"
          :aria-label="t('store.view.searchAria')"
        />
        <button
          v-if="searchQuery"
          type="button"
          class="clear-search-btn"
          @click="searchQuery = ''"
          :aria-label="t('store.view.clearSearch')"
        >
          ✕
        </button>
      </div>

      <!-- Dual Tier & Type Filter System -->
      <div class="filters-container">
        <!-- Tier / Source Filters -->
        <div class="filter-group">
          <span class="filter-group-label">{{ t('store.view.sourceVerification') }}</span>
          <div class="filter-pills" role="tablist" :aria-label="t('store.view.verificationFilter')">
            <button
              type="button"
              :class="['pill-btn', { active: activeTier === '' }]"
              @click="activeTier = ''"
            >
              {{ t('store.view.all') }} <span class="pill-badge">{{ packages.length }}</span>
            </button>
            <button
              type="button"
              :class="['pill-btn tier-verified', { active: activeTier === 'verified' }]"
              @click="activeTier = 'verified'"
            >
              <ShieldCheck :size="14" />
              {{ t('store.view.domusVerified') }} <span class="pill-badge">{{ countByTier('verified') }}</span>
            </button>
            <button
              type="button"
              :class="['pill-btn tier-community', { active: activeTier === 'community' }]"
              @click="activeTier = 'community'"
            >
              <Globe :size="14" />
              {{ t('store.view.communityOpenSource') }} <span class="pill-badge">{{ countByTier('community') }}</span>
            </button>
            <button
              v-if="countByTier('pending_review') > 0"
              type="button"
              :class="['pill-btn tier-pending', { active: activeTier === 'pending_review' }]"
              @click="activeTier = 'pending_review'"
            >
              <Clock :size="14" />
              {{ t('store.view.pendingReview') }} <span class="pill-badge pending-badge">{{ countByTier('pending_review') }}</span>
            </button>
          </div>
        </div>

        <!-- Extension Type Filters -->
        <div class="filter-group">
          <span class="filter-group-label">{{ t('store.view.moduleType') }}</span>
          <div class="filter-pills" role="tablist" :aria-label="t('store.view.extensionTypeFilter')">
            <button
              type="button"
              :class="['pill-btn', { active: activeType === '' }]"
              @click="activeType = ''"
            >
              {{ t('store.view.allTypes') }}
            </button>
            <button
              type="button"
              :class="['pill-btn', { active: activeType === 'wasm_plugin' }]"
              @click="activeType = 'wasm_plugin'"
            >
              {{ t('store.view.wasmPlugins') }} <span class="pill-badge">{{ countByType('wasm_plugin') }}</span>
            </button>
            <button
              type="button"
              :class="['pill-btn', { active: activeType === 'blueprint' }]"
              @click="activeType = 'blueprint'"
            >
              {{ t('store.view.blueprints') }} <span class="pill-badge">{{ countByType('blueprint') }}</span>
            </button>
            <button
              type="button"
              :class="['pill-btn', { active: activeType === 'widget' }]"
              @click="activeType = 'widget'"
            >
              {{ t('store.view.dashboardWidgets') }} <span class="pill-badge">{{ countByType('widget') }}</span>
            </button>
          </div>
        </div>
      </div>
    </header>

    <section class="repository-manager glass-panel" aria-labelledby="repository-manager-title">
      <div class="repository-manager-heading">
        <div>
          <h2 id="repository-manager-title">{{ t('store.marketplace.title') }}</h2>
          <p>{{ t('store.marketplace.subtitle') }}</p>
        </div>
        <span class="repository-count">{{ marketplaceSources.length }} {{ t('store.marketplace.repositories') }}</span>
      </div>

      <form class="repository-add-row" @submit.prevent="addRepository">
        <label class="sr-only" for="plugin-repository-url">{{ t('store.marketplace.repositoryURL') }}</label>
        <input
          id="plugin-repository-url"
          v-model="repositoryURL"
          type="url"
          inputmode="url"
          autocomplete="url"
          placeholder="https://example.org/domus-plugins"
          required
        />
        <button type="submit" class="repository-action-btn" :disabled="repositoryBusy">
          {{ repositoryBusy ? t('store.marketplace.adding') : t('store.marketplace.addRepository') }}
        </button>
      </form>

      <p v-if="marketplaceError" class="marketplace-error" role="alert">{{ marketplaceError }}</p>
      <p v-else-if="marketplaceNotice" class="marketplace-notice" role="status">{{ marketplaceNotice }}</p>

      <div v-if="marketplaceSources.length" class="repository-list">
        <article v-for="source in marketplaceSources" :key="source.id" class="repository-row">
          <div class="repository-details">
            <strong>{{ source.name || source.url }}</strong>
            <a :href="safeExternalUrl(source.url)" target="_blank" rel="noopener noreferrer">{{ source.url }}</a>
            <span :class="['repository-trust', source.trusted ? 'trusted' : 'untrusted']">
              {{ source.trusted ? t('store.marketplace.signedRepository') : t('store.marketplace.unsignedRepository') }}
            </span>
            <small v-if="source.last_synced_at">{{ t('store.marketplace.lastSync') }}: {{ new Date(source.last_synced_at).toLocaleString() }}</small>
            <small v-if="source.last_error" class="marketplace-error">{{ source.last_error }}</small>
          </div>
          <div class="repository-actions">
            <button type="button" class="repository-action-btn secondary" :disabled="!!repositoryActionID" @click="syncRepository(source.id)">
              {{ repositoryActionID === source.id ? t('store.marketplace.syncing') : t('store.marketplace.refresh') }}
            </button>
            <button type="button" class="repository-remove-btn" :disabled="!!repositoryActionID" @click="removeRepository(source)">
              {{ t('store.marketplace.remove') }}
            </button>
          </div>
        </article>
      </div>
      <p v-else class="repository-empty">{{ t('store.marketplace.noRepositories') }}</p>

      <div v-if="marketplacePackages.length" class="catalog-packages">
        <h3>{{ t('store.marketplace.availablePackages') }}</h3>
        <article v-for="pkg in marketplacePackages" :key="pkg.id" class="catalog-package-row">
          <div class="catalog-package-info">
            <strong>{{ pkg.name }}</strong>
            <span>{{ pkg.id }} · v{{ pkg.version }} · {{ pkg.runtime.toUpperCase() }}</span>
            <p>{{ pkg.description }}</p>
            <small>{{ pkg.trusted ? t('store.marketplace.signedArtifact') : t('store.marketplace.unverifiedArtifact') }} · SHA-256: {{ pkg.artifact.sha256.slice(0, 12) }}…</small>
            <small v-if="!pkg.compatible" class="marketplace-error">{{ t('store.marketplace.incompatible') }}</small>
            <small v-if="pkg.installed_path">{{ t('store.marketplace.stagedAt') }}: {{ pkg.installed_path }}</small>
          </div>
          <div class="catalog-package-actions">
            <button v-if="!pkg.installed_path" type="button" class="repository-action-btn" :disabled="!!repositoryActionID || !pkg.compatible" @click="installCatalogPackage(pkg)">
              {{ repositoryActionID === pkg.id ? t('store.marketplace.installing') : t('store.marketplace.stageArtifact') }}
            </button>
            <button v-else type="button" class="repository-remove-btn" :disabled="!!repositoryActionID" @click="uninstallCatalogPackage(pkg)">
              {{ t('store.marketplace.unstageArtifact') }}
            </button>
          </div>
        </article>
      </div>
    </section>

    <!-- Empty State -->
    <div v-if="filteredPackages.length === 0" class="empty-state glass-panel">
      <PackageCheck :size="48" class="empty-icon text-muted" />
      <p class="empty-title">{{ searchQuery ? t('store.view.noSearchResults') : t('store.view.noPackages') }}</p>
      <p class="empty-desc">
        {{ searchQuery ? t('store.view.searchHint') : t('store.view.packagesHint') }}
      </p>
    </div>

    <!-- Packages Grid -->
    <div v-else class="packages-grid">
      <article
        v-for="pkg in filteredPackages"
        :key="pkg.id"
        class="package-card glass-panel"
        tabindex="0"
        role="button"
        :aria-label="t('store.view.packageDetails', { name: pkg.name })"
        @click="openDetails(pkg)"
        @keydown.enter="openDetails(pkg)"
      >
        <div class="card-top">
          <div class="pkg-icon-box" :class="pkg.type">
            <Cpu v-if="pkg.icon === 'cpu'" :size="22" />
            <Radio v-else-if="pkg.icon === 'radio'" :size="22" />
            <Sun v-else-if="pkg.icon === 'sun'" :size="22" />
            <Share2 v-else-if="pkg.icon === 'share-2'" :size="22" />
            <Activity v-else-if="pkg.icon === 'activity'" :size="22" />
            <Volume2 v-else-if="pkg.icon === 'volume-2'" :size="22" />
            <Smartphone v-else-if="pkg.icon === 'smartphone'" :size="22" />
            <TrendingDown v-else-if="pkg.icon === 'trending-down'" :size="22" />
            <Camera v-else-if="pkg.icon === 'camera'" :size="22" />
            <Box v-else-if="pkg.type === 'wasm_plugin'" :size="22" />
            <Sun v-else-if="pkg.type === 'blueprint'" :size="22" />
            <Gauge v-else :size="22" />
          </div>

          <div class="pkg-badges">
            <!-- Review Status / Tier Badge -->
            <span v-if="pkg.review_status === 'pending_review'" class="badge-pending">
              <Clock :size="12" /> {{ t('store.view.pendingReview') }}
            </span>
            <span v-else-if="pkg.review_status === 'rejected'" class="badge-rejected">
              {{ t('store.view.rejected') }}
            </span>
            <span v-else-if="pkg.tier === 'community'" class="badge-community">
              <Globe :size="12" /> {{ t('store.view.communityLabel') }}
            </span>
            <span v-else class="badge-verified">
              <ShieldCheck :size="12" /> {{ t('store.view.verifiedLabel') }}
            </span>

            <span class="type-tag">{{ pkg.type.replace('_', ' ').toUpperCase() }}</span>
            <span class="ver-tag">v{{ pkg.version }}</span>
          </div>
        </div>

        <div class="card-content">
          <h3 class="pkg-title">{{ pkg.name }}</h3>
          <div class="pkg-meta-row">
            <span class="pkg-author">{{ t('store.view.author') }}: {{ pkg.author }}</span>
            <span v-if="pkg.license" class="pkg-license-tag">{{ pkg.license }}</span>
          </div>
          <p class="pkg-desc">{{ pkg.description }}</p>

          <!-- Capabilities badges -->
          <div v-if="pkg.capabilities && pkg.capabilities.length > 0" class="caps-tags-row">
            <span v-for="cap in pkg.capabilities.slice(0, 3)" :key="cap" class="cap-tag">
              {{ cap }}
            </span>
            <span v-if="pkg.capabilities.length > 3" class="cap-tag more-caps">
              +{{ pkg.capabilities.length - 3 }}
            </span>
          </div>

          <!-- Open Source Code Link -->
          <div v-if="pkg.repository_url" class="source-link-box">
            <a
              :href="safeExternalUrl(pkg.repository_url)"
              target="_blank"
              rel="noopener noreferrer"
              class="source-link"
              @click.stop
              :aria-label="t('store.view.viewSourceFor', { name: pkg.name })"
            >
              <Code :size="14" />
              <span>{{ t('store.view.openSourceCode') }}</span>
              <ExternalLink :size="12" />
            </a>
          </div>
        </div>

        <div class="card-bottom">
          <!-- Pending review approval controls -->
          <div v-if="pkg.review_status === 'pending_review'" class="review-actions-row">
            <button
              type="button"
              class="btn-approve"
              @click="approvePackage(pkg, $event)"
              :aria-label="t('store.view.approvePackage')"
            >
              <Check :size="14" /> {{ t('store.view.approve') }}
            </button>
            <button
              type="button"
              class="btn-reject"
              @click="rejectPackage(pkg, $event)"
              :aria-label="t('store.view.rejectPackage')"
            >
              <X :size="14" /> {{ t('store.view.reject') }}
            </button>
          </div>

          <!-- Normal install button -->
          <button
            v-else
            type="button"
            :class="['install-btn', { installed: pkg.installed }]"
            @click="toggleInstall(pkg, $event)"
          >
            <CheckCircle v-if="pkg.installed" :size="16" />
            <Download v-else :size="16" />
            <span>{{ pkg.installed ? `${t('store.installed', 'Installato')} (${t('store.uninstall', 'Disinstalla')})` : `${t('store.install', 'Installa')} con 1 Click` }}</span>
          </button>
        </div>
      </article>
    </div>

    <!-- Modal: Proponi Plugin Community (Open Source) -->
    <div
      v-if="showSubmitModal"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="submit-modal-title"
      @click.self="showSubmitModal = false"
      @keydown.esc="showSubmitModal = false"
    >
      <div class="modal-card glass-panel modal-lg">
        <header class="modal-header">
          <div class="modal-title-box">
            <div class="pkg-icon-box wasm_plugin">
              <PlusCircle :size="24" />
            </div>
            <div>
              <h2 id="submit-modal-title" class="modal-title">{{ t('store.view.proposeTitle') }}</h2>
              <span class="pkg-id-code">{{ t('store.view.proposeSubtitle') }}</span>
            </div>
          </div>
          <button
            type="button"
            class="btn-close"
            :aria-label="t('store.view.closeWindow')"
            @click="showSubmitModal = false"
          >
            <X :size="20" />
          </button>
        </header>

        <form @submit.prevent="handleCommunitySubmit" class="modal-body form-body">
          <div class="open-source-alert">
            <ShieldCheck :size="20" class="text-primary" />
            <div>
              <strong>{{ t('store.view.openSourceRequirementTitle') }}</strong> {{ t('store.view.openSourceRequirementDesc') }}
            </div>
          </div>

          <div v-if="submitError" class="error-banner">
            <AlertTriangle :size="16" />
            <span>{{ submitError }}</span>
          </div>

          <div class="form-grid">
            <div class="form-field">
              <label for="pkg-name">{{ t('store.view.packageName') }} *</label>
              <input
                id="pkg-name"
                v-model="submitForm.name"
                type="text"
                :placeholder="t('store.view.packageNamePlaceholder')"
                required
                class="form-input"
              />
            </div>

            <div class="form-field">
              <label for="pkg-id">{{ t('store.view.packageId') }} *</label>
              <input
                id="pkg-id"
                v-model="submitForm.package_id"
                type="text"
                :placeholder="t('store.view.packageIdPlaceholder')"
                required
                class="form-input font-mono"
              />
            </div>

            <div class="form-field">
              <label for="pkg-type">{{ t('store.view.extensionType') }} *</label>
              <select id="pkg-type" v-model="submitForm.type" class="form-input">
                <option value="wasm_plugin">{{ t('store.view.wasmPluginOption') }}</option>
                <option value="blueprint">{{ t('store.view.blueprintOption') }}</option>
                <option value="widget">{{ t('store.view.widgetOption') }}</option>
              </select>
            </div>

            <div class="form-field">
              <label for="pkg-author">{{ t('store.view.authorCommunity') }}</label>
              <input
                id="pkg-author"
                v-model="submitForm.author"
                type="text"
                :placeholder="t('store.view.authorPlaceholder')"
                class="form-input"
              />
            </div>

            <div class="form-field full-width">
              <label for="pkg-repo">{{ t('store.view.publicRepository') }} *</label>
              <input
                id="pkg-repo"
                v-model="submitForm.repository_url"
                type="url"
                :placeholder="t('store.view.repositoryPlaceholder')"
                required
                class="form-input font-mono"
              />
            </div>

            <div class="form-field">
              <label for="pkg-license">{{ t('store.view.openSourceLicense') }} *</label>
              <select id="pkg-license" v-model="submitForm.license" class="form-input">
                <option value="Apache-2.0">Apache 2.0</option>
                <option value="MIT">MIT</option>
                <option value="GPL-3.0">{{ t('store.view.gplLicense') }}</option>
                <option value="BSD-3-Clause">{{ t('store.view.bsdLicense') }}</option>
                <option value="MPL-2.0">{{ t('store.view.mplLicense') }}</option>
              </select>
            </div>

            <div class="form-field">
              <label for="pkg-caps">{{ t('store.view.requiredCapabilities') }}</label>
              <input
                id="pkg-caps"
                v-model="submitForm.capabilities"
                type="text"
                placeholder="wasi:serial-port, events:write"
                class="form-input font-mono"
              />
            </div>

            <div class="form-field full-width">
              <label for="pkg-desc">{{ t('store.view.descriptionFeatures') }}</label>
              <textarea
                id="pkg-desc"
                v-model="submitForm.description"
                rows="3"
                :placeholder="t('store.view.descriptionPlaceholder')"
                class="form-input"
              ></textarea>
            </div>
          </div>

          <footer class="modal-footer">
            <button
              type="button"
              class="btn-secondary"
              @click="showSubmitModal = false"
            >
              {{ t('store.view.cancel') }}
            </button>
            <button
              type="submit"
              class="btn-primary-action"
              :disabled="isSubmitting"
            >
              <CheckCircle v-if="!isSubmitting" :size="16" />
              <span>{{ isSubmitting ? t('store.view.publishing') : t('store.view.submitForReview') }}</span>
            </button>
          </footer>
        </form>
      </div>
    </div>

    <!-- Detail & Manifest Inspection Modal -->
    <div
      v-if="selectedPackage"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="package-modal-title"
      @click.self="closeDetails"
      @keydown.esc="closeDetails"
    >
      <div class="modal-card glass-panel">
        <header class="modal-header">
          <div class="modal-title-box">
            <div class="pkg-icon-box modal-icon" :class="selectedPackage.type">
              <Box v-if="selectedPackage.type === 'wasm_plugin'" :size="24" />
              <Sun v-else-if="selectedPackage.type === 'blueprint'" :size="24" />
              <Gauge v-else :size="24" />
            </div>
            <div>
              <h2 id="package-modal-title" class="modal-title">{{ selectedPackage.name }}</h2>
              <span class="pkg-id-code font-mono">{{ selectedPackage.package_id }}</span>
            </div>
          </div>
          <button
            type="button"
            class="btn-close"
            :aria-label="t('store.view.closeWindow')"
            @click="closeDetails"
          >
            <X :size="20" />
          </button>
        </header>

        <div class="modal-body">
          <div class="info-row">
            <span class="info-label">{{ t('store.view.packageType') }}:</span>
            <span class="type-pill" :class="selectedPackage.type">{{ selectedPackage.type.toUpperCase() }}</span>
          </div>

          <div class="info-row">
            <span class="info-label">{{ t('store.view.verificationTier') }}:</span>
            <span v-if="selectedPackage.review_status === 'pending_review'" class="badge-pending">
              {{ t('store.view.pendingReview') }}
            </span>
            <span v-else-if="selectedPackage.tier === 'community'" class="badge-community">
              {{ t('store.view.communityOpenSource') }}
            </span>
            <span v-else class="badge-verified">
              {{ t('store.view.domusVerified') }}
            </span>
          </div>

          <div class="info-row">
            <span class="info-label">{{ t('store.view.version') }}:</span>
            <span class="font-mono">v{{ selectedPackage.version }}</span>
          </div>
          <div class="info-row">
            <span class="info-label">{{ t('store.view.authorPublisher') }}:</span>
            <span>{{ selectedPackage.author }}</span>
          </div>
          <div v-if="selectedPackage.license" class="info-row">
            <span class="info-label">{{ t('store.view.softwareLicense') }}:</span>
            <span class="pkg-license-tag">{{ selectedPackage.license }}</span>
          </div>

          <!-- Open Source Repository Link in Modal -->
          <div v-if="selectedPackage.repository_url" class="info-row">
            <span class="info-label">{{ t('store.view.sourceCode') }}:</span>
            <a
              :href="safeExternalUrl(selectedPackage.repository_url)"
              target="_blank"
              rel="noopener noreferrer"
              class="source-link"
            >
              <Code :size="14" />
              <span>{{ t('store.view.viewPublicRepository') }}</span>
              <ExternalLink :size="12" />
            </a>
          </div>

          <div class="info-row">
            <span class="info-label">{{ t('store.view.installationStatus') }}:</span>
            <span :class="selectedPackage.installed ? 'text-success' : 'text-muted'">
              {{ selectedPackage.installed ? t('store.view.installedActive') : t('store.view.notInstalled') }}
            </span>
          </div>

          <!-- Capabilities -->
          <div v-if="selectedPackage.capabilities && selectedPackage.capabilities.length > 0" class="desc-section">
            <h4 class="section-title">{{ t('store.view.sandboxPermissions') }}</h4>
            <div class="caps-tags-row">
              <span v-for="cap in selectedPackage.capabilities" :key="cap" class="cap-tag">
                {{ cap }}
              </span>
            </div>
          </div>

          <div class="desc-section">
            <h4 class="section-title">{{ t('store.view.descriptionFeatures') }}</h4>
            <p class="section-text">{{ selectedPackage.description }}</p>
          </div>

          <div class="security-box">
            <ShieldCheck :size="18" class="text-success" />
            <div class="security-text">
              <strong>{{ t('store.view.verifiedSecurityTitle') }}</strong> {{ t('store.view.verifiedSecurityDesc') }}
            </div>
          </div>
        </div>

        <footer class="modal-footer">
          <button
            type="button"
            class="btn-secondary"
            @click="closeDetails"
          >
            {{ t('store.view.close') }}
          </button>
          <button
            v-if="selectedPackage.review_status !== 'pending_review'"
            type="button"
            :class="['install-btn modal-install-btn', { installed: selectedPackage.installed }]"
            @click="toggleInstall(selectedPackage)"
          >
            <CheckCircle v-if="selectedPackage.installed" :size="16" />
            <Download v-else :size="16" />
            <span>{{ selectedPackage.installed ? t('store.view.uninstall') : t('store.view.installOneClick') }}</span>
          </button>
        </footer>
      </div>
    </div>
  </div>
</template>

<style scoped>
.store-view-container {
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.repository-manager {
  padding: 20px;
  border: 1px solid var(--border-color, rgba(255,255,255,.1));
  border-radius: 16px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.repository-manager-heading, .repository-row, .catalog-package-row {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
}
.repository-manager-heading h2, .catalog-packages h3 {
  margin: 0;
  color: var(--text-main);
  font-size: 1rem;
}
.repository-manager-heading p, .repository-empty {
  margin: 5px 0 0;
  color: var(--text-muted);
  font-size: .85rem;
}
.repository-count {
  color: var(--text-muted);
  font-size: .8rem;
  white-space: nowrap;
}
.repository-add-row {
  display: flex;
  gap: 10px;
}
.repository-add-row input {
  min-width: 0;
  flex: 1;
  padding: 10px 12px;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  color: var(--text-main);
  background: var(--surface-input, transparent);
}
.repository-action-btn, .repository-remove-btn {
  border: 1px solid var(--primary, #0ea5e9);
  border-radius: 8px;
  padding: 8px 12px;
  color: var(--text-main);
  background: rgba(14,165,233,.12);
  cursor: pointer;
  white-space: nowrap;
  font-size: .82rem;
}
.repository-action-btn.secondary { background: transparent; }
.repository-remove-btn {
  border-color: var(--border-color);
  background: transparent;
}
.repository-action-btn:disabled, .repository-remove-btn:disabled { opacity: .5; cursor: wait; }
.repository-list, .catalog-packages { display: flex; flex-direction: column; gap: 10px; }
.catalog-packages { padding-top: 12px; border-top: 1px solid var(--border-color); }
.repository-row, .catalog-package-row {
  padding: 12px;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: var(--surface-card, rgba(19,28,46,.25));
}
.repository-details, .catalog-package-info {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.repository-details strong, .catalog-package-info strong { color: var(--text-main); font-size: .9rem; }
.repository-details a, .catalog-package-info span, .catalog-package-info small, .repository-details small {
  color: var(--text-muted);
  font-size: .77rem;
  overflow-wrap: anywhere;
}
.catalog-package-info p { margin: 3px 0; color: var(--text-muted); font-size: .83rem; }
.repository-trust { font-size: .75rem; font-weight: 700; }
.repository-trust.trusted { color: var(--success, #16a34a); }
.repository-trust.untrusted, .marketplace-error { color: var(--danger, #dc2626); }
.marketplace-notice { color: var(--success, #16a34a); font-size: .84rem; margin: 0; }
.repository-actions, .catalog-package-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.catalog-package-actions { align-items: center; }
@media (max-width: 700px) {
  .repository-manager { padding: 14px; }
  .repository-manager-heading, .repository-row, .catalog-package-row { flex-direction: column; }
  .repository-actions, .catalog-package-actions { width: 100%; }
  .repository-actions button, .catalog-package-actions button { flex: 1; }
  .repository-add-row { flex-direction: column; }
}

.store-header {
  padding: 24px;
  display: flex;
  flex-direction: column;
  gap: 20px;
  border-radius: 16px;
  background: var(--surface-card, rgba(19, 28, 46, 0.6));
  backdrop-filter: blur(12px);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.1));
}

.header-main-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 16px;
}

.header-title-box {
  display: flex;
  align-items: center;
  gap: 14px;
}

.icon-circle {
  width: 48px;
  height: 48px;
  border-radius: 12px;
  background: rgba(14, 165, 233, 0.15);
  display: flex;
  align-items: center;
  justify-content: center;
}

.page-title {
  font-size: 1.4rem;
  font-weight: 700;
  margin: 0;
  color: var(--text-main, #ffffff);
}

.page-subtitle {
  font-size: 0.88rem;
  color: var(--text-muted, #94a3b8);
  margin: 4px 0 0;
}

.btn-propose-community {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 10px 18px;
  background: linear-gradient(135deg, rgba(99, 102, 241, 0.2), rgba(14, 165, 233, 0.2));
  border: 1.5px solid var(--primary, #0ea5e9);
  border-radius: 10px;
  color: #38bdf8;
  font-weight: 700;
  font-size: 0.9rem;
  cursor: pointer;
  transition: all 0.2s;
  min-height: 44px;
}

.btn-propose-community:hover {
  background: var(--primary, #0ea5e9);
  border-color: var(--primary, #0ea5e9);
  color: #ffffff;
  box-shadow: 0 4px 14px var(--primary-glow);
  transform: translateY(-1px);
}

.btn-propose-community:focus-visible {
  outline: 2px solid var(--primary);
  outline-offset: 2px;
}

:root[data-theme="light"] .btn-propose-community {
  background: rgba(14, 165, 233, 0.1);
  border-color: #0284c7;
  color: #0369a1;
}

:root[data-theme="light"] .btn-propose-community:hover {
  background: #0284c7;
  border-color: #0284c7;
  color: #ffffff;
}

.search-wrapper {
  position: relative;
  display: flex;
  align-items: center;
}

.search-icon {
  position: absolute;
  left: 14px;
  color: var(--text-muted, #94a3b8);
  pointer-events: none;
}

.store-search-input {
  width: 100%;
  padding: 12px 38px;
  background: rgba(0, 0, 0, 0.25);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.1));
  border-radius: 10px;
  color: var(--text-main, #fff);
  font-size: 0.95rem;
  outline: none;
  transition: border-color 0.2s;
}

.store-search-input:focus {
  border-color: var(--primary, #0ea5e9);
}

.clear-search-btn {
  position: absolute;
  right: 12px;
  background: transparent;
  border: none;
  color: var(--text-muted);
  font-size: 14px;
  cursor: pointer;
  padding: 4px 8px;
}

.filters-container {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding-top: 6px;
}

.filter-group {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.filter-group-label {
  font-size: 0.8rem;
  font-weight: 600;
  color: var(--text-muted, #94a3b8);
  min-width: 120px;
}

.filter-pills {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.pill-btn {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 14px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.05);
  border: 1px solid rgba(255, 255, 255, 0.08);
  color: var(--text-muted, #94a3b8);
  font-size: 0.82rem;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s;
  min-height: 38px;
}

.pill-btn:hover {
  background: rgba(255, 255, 255, 0.1);
  color: var(--text-main, #fff);
}

.pill-btn.active {
  background: var(--primary, #0ea5e9);
  border-color: var(--primary, #0ea5e9);
  color: #fff;
}

.pill-btn.tier-verified.active {
  background: #059669;
  border-color: #10b981;
}

.pill-btn.tier-community.active {
  background: #6366f1;
  border-color: #818cf8;
}

.pill-btn.tier-pending.active {
  background: #d97706;
  border-color: #f59e0b;
}

.pill-badge {
  font-size: 0.72rem;
  padding: 2px 6px;
  border-radius: 6px;
  background: rgba(0, 0, 0, 0.25);
}

.pending-badge {
  background: #f59e0b;
  color: #000;
  font-weight: 700;
}

/* Packages Grid */
.packages-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(330px, 1fr));
  gap: 20px;
}

.package-card {
  border-radius: 16px;
  background: var(--surface-card, rgba(19, 28, 46, 0.6));
  backdrop-filter: blur(12px);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.1));
  padding: 20px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 16px;
  cursor: pointer;
  transition: transform 0.2s, box-shadow 0.2s;
}

.package-card:hover {
  transform: translateY(-2px);
  box-shadow: 0 10px 25px rgba(0, 0, 0, 0.3);
}

.package-card:focus-visible {
  outline: 2px solid var(--primary, #0ea5e9);
  outline-offset: 2px;
}

.card-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.pkg-icon-box {
  width: 44px;
  height: 44px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.pkg-icon-box.wasm_plugin { background: rgba(99, 102, 241, 0.2); color: #818cf8; }
.pkg-icon-box.blueprint { background: rgba(245, 158, 11, 0.2); color: #f59e0b; }
.pkg-icon-box.widget { background: rgba(16, 185, 129, 0.2); color: #10b981; }

.pkg-badges {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.badge-verified {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.7rem;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 6px;
  background: rgba(16, 185, 129, 0.15);
  color: #34d399;
  border: 1px solid rgba(16, 185, 129, 0.3);
}

.badge-community {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.7rem;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 6px;
  background: rgba(99, 102, 241, 0.15);
  color: #a5b4fc;
  border: 1px solid rgba(99, 102, 241, 0.3);
}

.badge-pending {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.7rem;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 6px;
  background: rgba(245, 158, 11, 0.15);
  color: #fbbf24;
  border: 1px solid rgba(245, 158, 11, 0.3);
}

.badge-rejected {
  font-size: 0.7rem;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 6px;
  background: rgba(239, 68, 68, 0.15);
  color: #f87171;
}

.type-tag {
  font-size: 0.7rem;
  font-weight: 700;
  padding: 2px 6px;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.08);
  color: var(--text-muted);
}

.ver-tag {
  font-size: 0.7rem;
  color: var(--text-muted);
}

.card-content {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.pkg-title {
  font-size: 1.05rem;
  font-weight: 700;
  margin: 0;
  color: var(--text-main, #fff);
  line-height: 1.35;
}

.pkg-meta-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pkg-author {
  font-size: 0.78rem;
  color: var(--text-muted, #94a3b8);
}

.pkg-license-tag {
  font-size: 0.7rem;
  padding: 1px 6px;
  border-radius: 4px;
  background: rgba(255, 255, 255, 0.07);
  color: var(--text-muted);
  font-family: monospace;
}

.pkg-desc {
  font-size: 0.85rem;
  color: var(--text-muted, #94a3b8);
  margin: 6px 0 0;
  line-height: 1.45;
}

.caps-tags-row {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 8px;
}

.cap-tag {
  font-size: 0.7rem;
  font-family: monospace;
  padding: 2px 6px;
  border-radius: 4px;
  background: rgba(14, 165, 233, 0.1);
  color: #38bdf8;
  border: 1px solid rgba(14, 165, 233, 0.2);
}

.cap-tag.more-caps {
  background: rgba(255, 255, 255, 0.05);
  color: var(--text-muted);
  border-color: transparent;
}

.source-link-box {
  margin-top: 8px;
}

.source-link {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 0.78rem;
  color: #818cf8;
  text-decoration: none;
  font-weight: 600;
  transition: color 0.15s;
}

.source-link:hover {
  color: #c7d2fe;
  text-decoration: underline;
}

.card-bottom {
  margin-top: 8px;
}

.install-btn {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 10px;
  border-radius: 10px;
  border: none;
  background: var(--primary, #0ea5e9);
  color: #fff;
  font-weight: 600;
  font-size: 0.9rem;
  cursor: pointer;
  transition: all 0.2s;
  min-height: 44px;
}

.install-btn:hover {
  filter: brightness(1.1);
}

.install-btn.installed {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
  border: 1px solid rgba(16, 185, 129, 0.3);
}

.install-btn.installed:hover {
  background: rgba(239, 68, 68, 0.15);
  color: #ef4444;
  border-color: rgba(239, 68, 68, 0.3);
}

.review-actions-row {
  display: flex;
  gap: 8px;
}

.btn-approve {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 9px;
  border-radius: 8px;
  border: none;
  background: #059669;
  color: #fff;
  font-weight: 600;
  font-size: 0.85rem;
  cursor: pointer;
  min-height: 44px;
}

.btn-reject {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 9px;
  border-radius: 8px;
  border: 1px solid rgba(239, 68, 68, 0.4);
  background: rgba(239, 68, 68, 0.15);
  color: #f87171;
  font-weight: 600;
  font-size: 0.85rem;
  cursor: pointer;
  min-height: 44px;
}

/* Modals */
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.75);
  backdrop-filter: blur(6px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 1000;
  padding: 16px;
}

.modal-card {
  width: 100%;
  max-width: 580px;
  border-radius: 20px;
  background: var(--surface-card, #131c2e);
  border: 1px solid var(--border-color, rgba(255, 255, 255, 0.15));
  box-shadow: 0 20px 50px rgba(0, 0, 0, 0.5);
  overflow: hidden;
  color: var(--text-main, #fff);
  max-height: 90vh;
  display: flex;
  flex-direction: column;
}

.modal-card.modal-lg {
  max-width: 680px;
}

.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 20px 24px;
  border-bottom: 1px solid var(--border-color, rgba(255, 255, 255, 0.08));
}

.modal-title-box {
  display: flex;
  align-items: center;
  gap: 14px;
}

.modal-icon {
  width: 48px;
  height: 48px;
}

.modal-title {
  margin: 0;
  font-size: 1.15rem;
  font-weight: 700;
  color: var(--text-main);
}

.pkg-id-code {
  font-size: 0.75rem;
  color: var(--text-muted);
}

.btn-close {
  background: transparent;
  border: none;
  color: var(--text-muted);
  cursor: pointer;
  padding: 6px;
  border-radius: 8px;
  transition: all 0.15s;
}

.btn-close:hover {
  color: var(--text-main);
  background: rgba(255, 255, 255, 0.1);
}

.modal-body {
  padding: 20px 24px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  overflow-y: auto;
}

.info-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 0.85rem;
}

.info-label {
  color: var(--text-muted);
}

.type-pill {
  font-size: 0.7rem;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.1);
}

.type-pill.wasm_plugin { background: rgba(99, 102, 241, 0.25); color: #a5b4fc; }
.type-pill.blueprint { background: rgba(245, 158, 11, 0.25); color: #fcd34d; }
.type-pill.widget { background: rgba(16, 185, 129, 0.25); color: #6ee7b7; }

.desc-section {
  margin-top: 6px;
}

.section-title {
  margin: 0 0 6px 0;
  font-size: 0.85rem;
  font-weight: 700;
  color: var(--text-main);
}

.section-text {
  margin: 0;
  font-size: 0.85rem;
  line-height: 1.5;
  color: var(--text-muted);
}

.security-box {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px;
  border-radius: 10px;
  background: rgba(16, 185, 129, 0.08);
  border: 1px solid rgba(16, 185, 129, 0.2);
  margin-top: 6px;
}

.security-text {
  font-size: 0.78rem;
  color: #10b981;
  line-height: 1.4;
}

.open-source-alert {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 14px 16px;
  border-radius: 12px;
  background: var(--color-info-bg, rgba(99, 102, 241, 0.12));
  border: 1px solid rgba(99, 102, 241, 0.35);
  font-size: 0.85rem;
  line-height: 1.5;
  color: var(--text-main);
}

.open-source-alert strong {
  color: var(--text-main);
  font-weight: 700;
}

:root[data-theme="light"] .open-source-alert {
  background: rgba(99, 102, 241, 0.08);
  border-color: rgba(99, 102, 241, 0.4);
  color: #1e1b4b;
}

:root[data-theme="light"] .open-source-alert strong {
  color: #312e81;
}

.error-banner {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: 8px;
  background: var(--color-danger-bg, rgba(239, 68, 68, 0.15));
  border: 1px solid rgba(239, 68, 68, 0.4);
  color: var(--color-danger, #ef4444);
  font-size: 0.85rem;
  font-weight: 600;
}

:root[data-theme="light"] .error-banner {
  background: #fef2f2;
  border-color: #fca5a5;
  color: #991b1b;
}

.form-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 16px;
}

.form-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.form-field.full-width {
  grid-column: 1 / -1;
}

.form-field label {
  font-size: 0.82rem;
  font-weight: 600;
  color: var(--text-main);
}

:root[data-theme="light"] .form-field label {
  color: #1e293b;
}

.form-input {
  padding: 10px 14px;
  background: var(--bg-surface);
  border: 1px solid var(--border-card);
  border-radius: 8px;
  color: var(--text-main);
  font-size: 0.88rem;
  outline: none;
  transition: all 0.2s;
  min-height: 42px;
}

.form-input:focus {
  border-color: var(--primary, #0ea5e9);
  box-shadow: 0 0 0 3px var(--primary-light);
}

.form-input::placeholder {
  color: var(--text-dim);
}

select.form-input option {
  background: var(--bg-surface);
  color: var(--text-main);
}

:root[data-theme="light"] .form-input {
  background: #ffffff;
  border-color: #cbd5e1;
  color: #0f172a;
}

:root[data-theme="light"] .form-input:focus {
  background: #ffffff;
  border-color: #0284c7;
  box-shadow: 0 0 0 3px rgba(14, 165, 233, 0.2);
}

:root[data-theme="light"] .form-input::placeholder {
  color: #64748b;
  opacity: 0.9;
}

:root[data-theme="light"] select.form-input option {
  background: #ffffff;
  color: #0f172a;
}

.modal-footer {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 12px;
  padding: 16px 24px;
  border-top: 1px solid var(--border-card);
  background: var(--bg-surface-elevated, var(--bg-surface));
}

:root[data-theme="light"] .modal-footer {
  background: #f8fafc;
  border-top-color: #e2e8f0;
}

.btn-secondary {
  padding: 9px 18px;
  border-radius: 10px;
  background: var(--bg-surface);
  border: 1px solid var(--border-card);
  color: var(--text-main);
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;
  min-height: 44px;
  transition: all 0.2s;
}

.btn-secondary:hover {
  background: var(--bg-surface-hover);
  color: var(--text-main);
}

.btn-secondary:focus-visible {
  outline: 2px solid var(--primary);
  outline-offset: 2px;
}

:root[data-theme="light"] .btn-secondary {
  background: #ffffff;
  border-color: #cbd5e1;
  color: #334155;
}

:root[data-theme="light"] .btn-secondary:hover {
  background: #f1f5f9;
  border-color: #94a3b8;
  color: #0f172a;
}

.btn-primary-action {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 9px 20px;
  border-radius: 10px;
  border: 1px solid var(--primary);
  background: var(--primary, #0ea5e9);
  color: #ffffff;
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;
  min-height: 44px;
  transition: all 0.2s;
}

.btn-primary-action:hover:not(:disabled) {
  background: var(--primary-hover);
  border-color: var(--primary-hover);
  box-shadow: 0 4px 14px var(--primary-glow);
}

.btn-primary-action:focus-visible {
  outline: 2px solid var(--primary);
  outline-offset: 2px;
}

.btn-primary-action:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

:root[data-theme="light"] .btn-primary-action {
  background: #0284c7;
  border-color: #0284c7;
  color: #ffffff;
}

:root[data-theme="light"] .btn-primary-action:hover:not(:disabled) {
  background: #0369a1;
  border-color: #0369a1;
}

.modal-install-btn {
  width: auto;
  min-width: 170px;
  padding: 9px 20px;
}

/* Light mode overrides for modal and cards */
:root[data-theme="light"] .modal-card {
  background: #ffffff;
  border: 1.5px solid rgba(15, 23, 42, 0.16);
  box-shadow: 0 20px 45px -8px rgba(15, 23, 42, 0.22), 0 0 0 1px rgba(15, 23, 42, 0.08);
  color: #0f172a;
}

:root[data-theme="light"] .modal-header {
  border-bottom-color: #e2e8f0;
}

:root[data-theme="light"] .modal-title {
  color: #0f172a;
}

:root[data-theme="light"] .pkg-id-code {
  color: #475569;
}

:root[data-theme="light"] .btn-close {
  color: #64748b;
}

:root[data-theme="light"] .btn-close:hover {
  color: #0f172a;
  background: #f1f5f9;
}

:root[data-theme="light"] .pkg-icon-box.wasm_plugin {
  background: rgba(99, 102, 241, 0.15);
  color: #4f46e5;
}
</style>

