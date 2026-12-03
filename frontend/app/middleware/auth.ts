import { useAuthStore } from '~/stores/useAuthStore'
import { getBrowserCookie, resolveSafeRedirect, resolveTokenMaxAge, setBrowserCookie } from '~/utils/cookies'

export default defineNuxtRouteMiddleware((to) => {
  const authStore = useAuthStore()
  const token = useCookie<string | null>('auth_token')

  if (authStore.token || token.value) {
    return
  }

  if (import.meta.client) {
    const recovered = getBrowserCookie('auth_token') || (() => {
      try {
        return localStorage.getItem('auth_token')?.trim() || null
      } catch {
        return null
      }
    })()
    if (recovered) {
      authStore.token = recovered
      token.value = recovered
      setBrowserCookie('auth_token', recovered, resolveTokenMaxAge(recovered))
      return
    }
  }

  const redirect = resolveSafeRedirect(to.fullPath, '')
  if (redirect && redirect !== '/') {
    return navigateTo({ path: '/login', query: { redirect } })
  }
  return navigateTo('/login')
})
