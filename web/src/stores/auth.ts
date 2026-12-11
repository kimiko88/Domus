import { defineStore } from 'pinia'
import i18n from '../locales'
import { ref, computed } from 'vue'
import { apiClient, ApiError } from '../api/client'
import type { User, SetupStatus, RegisterWithInviteRequest, InviteValidationResponse } from '../api/types'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<User | null>(null)
  const isSetupRequired = ref<boolean>(false)
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)

  const isAuthenticated = computed(() => user.value !== null)
  const isAdmin = computed(() => user.value?.role === 'admin')
  const isOperator = computed(() => user.value?.role === 'admin' || user.value?.role === 'operator')
  const isKid = computed(() => user.value?.role === 'kid')
  const isGuest = computed(() => user.value?.role === 'guest' || user.value?.is_guest === true)

  function canAccessRoute(routePath: string): boolean {
    if (!user.value) return false
    if (user.value.role === 'admin') return true

    // A child may open only a specific medication reminder deep link.
    // The API still checks patient/household scope and the confirmation actor;
    // this must not grant access to the medicine cabinet or regimen editor.
    if (
      user.value.role === 'kid' &&
      !user.value.is_guest &&
      /^\\/medicines\\/intake\\/[^/]+$/.test(routePath)
    ) return true

    const permissions = user.value.permissions
    if (permissions && routePath.startsWith('/cameras') && !permissions.can_view_cameras) return false
    if (permissions && routePath.startsWith('/automations') && !permissions.can_manage_automations) return false
    if (permissions && routePath.startsWith('/settings') && !permissions.can_manage_settings) return false
    const configuredViews = user.value.permissions?.allowed_views ?? user.value.allowed_views
    if (configuredViews !== undefined && configuredViews !== null) {
      return configuredViews.includes(routePath) || configuredViews.some(p => p !== '/' && routePath.startsWith(p))
    }
    if (user.value.role === 'kid') {
      const allowed = ['/', '/media', '/chores', '/custom-dashboards']
      return allowed.includes(routePath) || allowed.some(p => p !== '/' && routePath.startsWith(p))
    }
    if (user.value.role === 'guest' || user.value.is_guest) {
      const allowed = ['/', '/custom-dashboards', '/media']
      return allowed.includes(routePath) || allowed.some(p => p !== '/' && routePath.startsWith(p))
    }
    return true
  }

  async function checkSetup(): Promise<boolean> {
    try {
      loading.value = true
      const data = await apiClient.get<SetupStatus>('/api/v1/auth/setup')
      isSetupRequired.value = data.setup_required
      return data.setup_required
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      return false
    } finally {
      loading.value = false
    }
  }

  async function fetchMe(): Promise<User | null> {
    try {
      loading.value = true
      error.value = null
      const userData = await apiClient.get<User>('/api/v1/auth/me')
      user.value = userData
      return userData
    } catch (err: any) {
      user.value = null
      if (err instanceof ApiError && err.status === 401) {
        // Expected when unauthenticated
      } else {
        error.value = i18n.global.t('common.errors.loadFailed')
      }
      return null
    } finally {
      loading.value = false
    }
  }

  async function login(username: string, password: string): Promise<boolean> {
    try {
      loading.value = true
      error.value = null
      await apiClient.post('/api/v1/auth/login', { username, password })
      const authenticatedUser = await fetchMe()
      if (!authenticatedUser) {
        throw new Error(error.value || i18n.global.t('common.errors.loadFailed'))
      }
      return true
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function kioskLogin(pinCode: string): Promise<boolean> {
    try {
      loading.value = true
      error.value = null
      await apiClient.post('/api/v1/auth/kiosk-login', { pin: pinCode })
      const authenticatedUser = await fetchMe()
      if (!authenticatedUser) {
        throw new Error(error.value || i18n.global.t('common.errors.loadFailed'))
      }
      return true
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function registerFirstAdmin(username: string, password: string): Promise<boolean> {
    try {
      loading.value = true
      error.value = null
      await apiClient.post('/api/v1/auth/setup', { username, password })
      isSetupRequired.value = false
      const authenticatedUser = await fetchMe()
      if (!authenticatedUser) {
        throw new Error(error.value || i18n.global.t('common.errors.loadFailed'))
      }
      return true
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.actionFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function validateInvite(token: string): Promise<InviteValidationResponse> {
    return await apiClient.get<InviteValidationResponse>(`/api/v1/auth/invite/${encodeURIComponent(token)}`)
  }

  async function registerWithInvite(data: RegisterWithInviteRequest): Promise<boolean> {
    try {
      loading.value = true
      error.value = null
      await apiClient.post('/api/v1/auth/register', data)
      const authenticatedUser = await fetchMe()
      if (!authenticatedUser) {
        throw new Error(error.value || i18n.global.t('common.errors.loadFailed'))
      }
      return true
    } catch (err: any) {
      error.value = i18n.global.t('common.errors.createFailed')
      throw err
    } finally {
      loading.value = false
    }
  }

  async function logout(): Promise<void> {
    try {
      loading.value = true
      await apiClient.post('/api/v1/auth/logout')
    } catch (err) {
      console.warn('Logout request failed:', err)
    } finally {
      user.value = null
      loading.value = false
    }
  }

  return {
    user,
    isAuthenticated,
    isAdmin,
    isOperator,
    isKid,
    isGuest,
    canAccessRoute,
    isSetupRequired,
    loading,
    error,
    checkSetup,
    fetchMe,
    login,
    kioskLogin,
    registerFirstAdmin,
    validateInvite,
    registerWithInvite,
    logout
  }
})
