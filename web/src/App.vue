<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { useAuthStore } from './stores/auth'
import { useWsStore } from './stores/ws'
import { useWebSocket } from './composables/useWebSocket'
import AppSidebar from './components/layout/AppSidebar.vue'
import AppTopbar from './components/layout/AppTopbar.vue'
import BaseToast from './components/ui/BaseToast.vue'
import PwaUpdatePrompt from './components/ui/PwaUpdatePrompt.vue'
import AppTourModal from './components/modals/AppTourModal.vue'
import { useTourStore } from './stores/tour'
import { WifiOff, Home, Pill, CheckSquare, ShoppingCart, Menu } from '@lucide/vue'

const route = useRoute()
const authStore = useAuthStore()
const wsStore = useWsStore()
const tourStore = useTourStore()

const isSidebarOpen = ref(false)

// Hide sidebar and topbar on login, setup, and register pages
const isAuthPage = computed(() => {
  return route?.path === '/login' || route?.path === '/setup' || route?.path === '/register'
})

const pageTitle = computed(() => {
  return (route?.meta?.title as string) || 'Dashboard'
})

// Initialize WebSocket - autoConnect is false so unauthenticated users do not flood connection errors
const { isConnected, isConnecting, subscribe, connect, disconnect } = useWebSocket({
  autoConnect: false
})

// Connect WebSocket only when authenticated; disconnect on logout/unauthenticated
watch(
  () => authStore.isAuthenticated,
  (isAuth) => {
    if (isAuth) {
      connect()
    } else {
      disconnect()
    }
  },
  { immediate: true }
)

// Sync WS connection state with store
watch(
  isConnected,
  (connected) => {
    wsStore.setConnected(connected)
  },
  { immediate: true }
)

watch(
  isConnecting,
  (connecting) => {
    wsStore.setConnecting(connecting)
  },
  { immediate: true }
)

watch(isAuthPage, (isAuth) => {
  if (!isAuth) {
    tourStore.checkAutoStart()
  }
})

onMounted(() => {
  if (!isAuthPage.value) {
    tourStore.checkAutoStart()
  }

  // Subscribe to all WS events and route them to wsStore
  subscribe('*', (payload, raw) => {
    const eventType = raw.event_type || raw.type
    wsStore.handleIncomingEvent(eventType, payload)
  })
})
</script>

<template>
  <div class="app-layout">
    <BaseToast />
    <PwaUpdatePrompt />
    <AppTourModal />

    <!-- Fullscreen Auth / Setup View -->
    <div v-if="isAuthPage" class="auth-wrapper">
      <RouterView />
    </div>

    <!-- Main Dashboard Layout -->
    <div v-else class="main-layout">
      <a href="#main-content" class="skip-link">{{ $t('common.skipToContent') }}</a>
      <AppSidebar
        :is-open="isSidebarOpen"
        :current-path="route?.path || '/'"
        @close="isSidebarOpen = false"
      />

      <div class="content-wrapper">
        <AppTopbar
          :title="pageTitle"
          @toggle-menu="isSidebarOpen = !isSidebarOpen"
        />

        <Transition name="fade-slide">
          <div
            v-if="!isAuthPage && authStore.isAuthenticated && !wsStore.isConnected"
            class="offline-banner"
            role="status"
            aria-live="polite"
          >
            <WifiOff :size="16" class="offline-icon" />
            <span class="offline-text">{{ $t('common.offlineReconnecting') }}</span>
          </div>
        </Transition>

        <main id="main-content" class="page-content" tabindex="-1">
          <RouterView />
        </main>
      </div>
      <nav v-if="authStore.isAuthenticated && !isAuthPage && !isSidebarOpen" class="mobile-bottom-nav" :aria-label="$t('common.navigation')">
        <RouterLink to="/" class="mobile-nav-item" :class="{ active: route.path === '/' }" :aria-current="route.path === '/' ? 'page' : undefined">
          <Home :size="20" /><span>{{ $t('nav.dashboard') }}</span>
        </RouterLink>
        <RouterLink to="/medicines" class="mobile-nav-item" :class="{ active: route.path.startsWith('/medicines') }" :aria-current="route.path.startsWith('/medicines') ? 'page' : undefined">
          <Pill :size="20" /><span>{{ $t('nav.medicines') }}</span>
        </RouterLink>
        <RouterLink to="/chores" class="mobile-nav-item" :class="{ active: route.path.startsWith('/chores') }" :aria-current="route.path.startsWith('/chores') ? 'page' : undefined">
          <CheckSquare :size="20" /><span>{{ $t('nav.chores') }}</span>
        </RouterLink>
        <RouterLink to="/shopping" class="mobile-nav-item" :class="{ active: route.path.startsWith('/shopping') }" :aria-current="route.path.startsWith('/shopping') ? 'page' : undefined">
          <ShoppingCart :size="20" /><span>{{ $t('nav.shopping') }}</span>
        </RouterLink>
        <button type="button" class="mobile-nav-item" :aria-expanded="isSidebarOpen" aria-controls="app-navigation" @click="isSidebarOpen = !isSidebarOpen">
          <Menu :size="20" /><span>{{ $t('common.menu') }}</span>
        </button>
      </nav>
    </div>
  </div>
</template>

<style scoped>
.app-layout {
  min-height: 100vh;
  min-height: 100dvh;
  display: flex;
  flex-direction: column;
}

.auth-wrapper {
  min-height: 100vh;
  min-height: 100dvh;
  display: flex;
  flex-direction: column;
}

.main-layout {
  display: flex;
  min-height: 100vh;
  min-height: 100dvh;
  min-width: 0;
  width: 100%;
}

 .content-wrapper {
  flex: 1;
  width: 0;
  display: flex;
  flex-direction: column;
  min-width: 0;
  margin-left: var(--sidebar-width);
  transition: margin-left var(--transition-normal);
}

@media (max-width: 1024px) {
  .content-wrapper {
    margin-left: 0;
  }
}

.offline-banner {
  background: linear-gradient(90deg, rgba(245, 158, 11, 0.2) 0%, rgba(244, 63, 94, 0.2) 100%);
  border-bottom: 1px solid rgba(245, 158, 11, 0.4);
  color: #fcd34d;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 10px 16px;
  font-size: 13px;
  font-weight: 600;
  backdrop-filter: var(--blur-card);
  -webkit-backdrop-filter: var(--blur-card);
}

.offline-icon {
  flex-shrink: 0;
  animation: pulse-subtle 2s infinite;
}

.page-content {
  flex: 1;
  padding: 24px 24px calc(24px + env(safe-area-inset-bottom, 0px));
  max-width: 1400px;
  width: 100%;
  margin: 0 auto;
}

@media (max-width: 640px) {
  .page-content {
    padding: 16px 12px calc(16px + env(safe-area-inset-bottom, 0px));
  }
}

@media (max-width: 420px) {
  .page-content {
    padding: 12px 10px calc(12px + env(safe-area-inset-bottom, 0px));
  }
}

.mobile-bottom-nav { display:none; }
@media (max-width: 768px) {
  .page-content { padding-bottom: calc(88px + env(safe-area-inset-bottom, 0px)); }
  .mobile-bottom-nav {
    position:fixed; z-index:1100; inset:auto 0 0; display:grid;
    grid-template-columns:repeat(5,minmax(0,1fr)); gap:0;
    padding:6px 6px calc(6px + env(safe-area-inset-bottom, 0px));
    border-top:1px solid var(--border-subtle,rgba(148,163,184,.25));
    background:var(--bg-primary,rgba(15,23,42,.96));
    -webkit-backdrop-filter:blur(16px); backdrop-filter:blur(16px);
  }
  .mobile-nav-item {
    min-width:0; min-height:52px; display:flex; flex-direction:column; align-items:center; justify-content:center;
    gap:3px; border:0; border-radius:10px; background:transparent; color:var(--text-muted);
    text-decoration:none; font:inherit; font-size:11px; line-height:1.15; cursor:pointer;
  }
  .mobile-nav-item span { max-width:100%; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
   .mobile-nav-item.active, .mobile-nav-item[aria-expanded="true"] { color:var(--accent,#38bdf8); background:var(--bg-surface-hover,rgba(148,163,184,.12)); font-weight:750; }
}
</style>
